package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	jose "github.com/go-jose/go-jose/v4"
)

type proofClaims struct {
	ID       string `json:"jti"`
	Method   string `json:"htm"`
	Target   string `json:"htu"`
	IssuedAt int64  `json:"iat"`
	Nonce    string `json:"nonce,omitempty"`
}

func (p proofClaims) sign(key *ecdsa.PrivateKey) (string, error) {
	opts := (&jose.SignerOptions{EmbedJWK: true}).WithType("dpop+jwt")
	signer, err := jose.NewSigner(jose.SigningKey{Algorithm: jose.ES256, Key: key}, opts)
	if err != nil {
		return "", err
	}
	p.Method = http.MethodPost
	p.Target = ultraTokenURL
	if p.IssuedAt == 0 {
		p.IssuedAt = time.Now().Unix()
	}
	raw, err := json.Marshal(p)
	if err != nil {
		return "", err
	}
	signed, err := signer.Sign(raw)
	if err != nil {
		return "", err
	}
	return signed.CompactSerialize()
}

type ultraResponse struct {
	token
	Scope      string `json:"scope"`
	Identity   string `json:"id_token"`
	status     int
	nonce      string
	serverTime time.Time
}

func (r ultraResponse) expiry() int64 {
	lifetime := r.Expires
	if lifetime <= 0 {
		lifetime = 3599
	}
	return time.Now().Add(time.Duration(lifetime) * time.Second).UnixMilli()
}

func (r ultraResponse) failure() error {
	if r.Error == "invalid_grant" || r.Error == "unauthorized_client" {
		return errUltraLogin
	}
	return fmt.Errorf("token request for Google AI Ultra failed with HTTP %d", r.status)
}

func (g ultraClient) post(
	ctx context.Context,
	key *ecdsa.PrivateKey,
	form url.Values,
	claims proofClaims,
) (ultraResponse, error) {
	var result ultraResponse
	proof, err := claims.sign(key)
	if err != nil {
		return result, err
	}
	form.Set("client_id", g.id)
	form.Set("client_secret", g.secret)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, ultraTokenURL, strings.NewReader(form.Encode()))
	if err != nil {
		return result, err
	}
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("DPoP", proof)
	resp, err := g.http.Do(req)
	if err != nil {
		return result, err
	}
	defer func() { _ = resp.Body.Close() }()
	result.status = resp.StatusCode
	result.nonce = resp.Header.Get("DPoP-Nonce")
	result.serverTime, _ = http.ParseTime(resp.Header.Get("Date"))
	if err := json.NewDecoder(io.LimitReader(resp.Body, 1<<20)).Decode(&result); err != nil {
		return result, errors.New("invalid Google AI Ultra token response")
	}
	return result, nil
}

func ultraSigningKey(raw *json.RawMessage) (*ecdsa.PrivateKey, error) {
	var jwk jose.JSONWebKey
	if raw == nil || json.Unmarshal(*raw, &jwk) != nil || !jwk.Valid() {
		return nil, errUltraLogin
	}
	key, ok := jwk.Key.(*ecdsa.PrivateKey)
	if !ok || key.Curve != elliptic.P256() {
		return nil, errUltraLogin
	}
	encoded, err := key.Bytes()
	if err != nil {
		return nil, errUltraLogin
	}
	derived, err := ecdsa.ParseRawPrivateKey(elliptic.P256(), encoded)
	if err != nil || !derived.Equal(key) {
		return nil, errUltraLogin
	}
	return derived, nil
}

func (c *client) refreshUltra(ctx context.Context, current Credential) (Credential, error) {
	g, err := c.ultraClient()
	if err != nil {
		return Credential{}, err
	}
	key, err := ultraSigningKey(current.DPoPKey)
	if err != nil {
		return Credential{}, err
	}
	form := url.Values{"grant_type": {"refresh_token"}, "refresh_token": {current.Refresh}}
	claims := proofClaims{Nonce: current.DPoPNonce}
	var res ultraResponse
	// A stale nonce and clock skew can occur in either order. Never replay
	// another failure or reuse a proof id on the next POST.
	for attempt := 0; attempt < 3; attempt++ {
		claims.ID = rand.Text()
		res, err = g.post(ctx, key, form, claims)
		if err != nil {
			return Credential{}, err
		}
		switch {
		case res.status == http.StatusOK && res.Access != "":
			current.Access, current.Expires = res.Access, res.expiry()
			current.DPoPNonce = claims.Nonce
			if res.nonce != "" {
				current.DPoPNonce = res.nonce
			}
			if res.Refresh != "" {
				current.Refresh = res.Refresh
			}
			return current, nil
		case res.Error == "use_dpop_nonce" && res.nonce != "" && res.nonce != claims.Nonce:
			claims.Nonce = res.nonce
		case res.Error == "invalid_dpop_proof" && claims.IssuedAt == 0 && !res.serverTime.IsZero():
			claims.IssuedAt = res.serverTime.Unix()
		default:
			return Credential{}, res.failure()
		}
	}
	return Credential{}, res.failure()
}
