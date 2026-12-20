package oauth

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strings"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"
)

const (
	ultraTokenURL = "https://oauth2.googleapis.com/token"
	ultraScope    = "https://www.googleapis.com/auth/generative-language.peruserquota"
)

var errUltraLogin = errors.New("invalid or expired Google AI Ultra sign-in, sign in again")

type ultraClient struct {
	id, secret string
	http       *http.Client
}

func (c *client) ultraClient() (ultraClient, error) {
	g := ultraClient{
		id:     os.Getenv("PI_GOOGLE_AI_ULTRA_CLIENT_ID"),
		secret: os.Getenv("PI_GOOGLE_AI_ULTRA_CLIENT_SECRET"),
		http:   c.http,
	}
	if g.id == "" || g.secret == "" {
		return ultraClient{}, errors.New(
			"set PI_GOOGLE_AI_ULTRA_CLIENT_ID and PI_GOOGLE_AI_ULTRA_CLIENT_SECRET for an approved desktop OAuth client",
		)
	}
	return g, nil
}

func (c *client) ultraLogin(parent context.Context, out io.Writer, manual func() (string, error)) (Credential, error) {
	g, err := c.ultraClient()
	if err != nil {
		return Credential{}, err
	}
	ctx, cancel := context.WithTimeout(parent, 10*time.Minute)
	defer cancel()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return Credential{}, err
	}
	defer func() { _ = ln.Close() }()
	a := authorization{
		state: oauth2.GenerateVerifier(), verifier: oauth2.GenerateVerifier(),
		redirect: url.URL{Scheme: "http", Host: ln.Addr().String(), Path: "/oauth2callback"},
	}
	nonce := oauth2.GenerateVerifier()
	params := url.Values{
		"client_id": {g.id}, "redirect_uri": {a.redirect.String()}, "response_type": {"code"},
		"scope": {"openid email profile " + ultraScope}, "state": {a.state}, "nonce": {nonce},
		"code_challenge": {oauth2.S256ChallengeFromVerifier(a.verifier)}, "code_challenge_method": {"S256"},
	}
	link := "https://accounts.google.com/o/oauth2/v2/auth?" + params.Encode()
	if err := c.showLogin(out, link, ""); err != nil {
		return Credential{}, err
	}
	if _, err := fmt.Fprintln(out, "Google may log and review prompts and responses under its Unpaid Services terms.",
		"https://ai.google.dev/gemini-api/terms#unpaid-services"); err != nil {
		return Credential{}, err
	}
	var code string
	if manual != nil {
		input, err := manual()
		if err != nil {
			return Credential{}, err
		}
		input = strings.TrimSpace(input)
		if !strings.HasPrefix(input, "http://") {
			return Credential{}, errors.New("paste the complete Google redirect URL")
		}
		code, err = a.parseInput(input)
		if err != nil {
			return Credential{}, err
		}
	} else {
		code, err = a.wait(ctx, ln)
		if err != nil {
			return Credential{}, err
		}
	}
	return g.exchange(ctx, a, nonce, code)
}

func (g ultraClient) exchange(ctx context.Context, a authorization, nonce, code string) (Credential, error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return Credential{}, err
	}
	raw, err := json.Marshal(jose.JSONWebKey{Key: key})
	if err != nil {
		return Credential{}, err
	}
	encoded := json.RawMessage(raw)
	digest := sha256.Sum256([]byte(code))
	form := url.Values{
		"grant_type":    {"authorization_code"},
		"code":          {code},
		"code_verifier": {a.verifier},
		"redirect_uri":  {a.redirect.String()},
	}
	res, err := g.post(ctx, key, form, proofClaims{ID: base64.RawURLEncoding.EncodeToString(digest[:])})
	if err != nil {
		return Credential{}, err
	}
	if res.status != http.StatusOK || res.Access == "" || res.Refresh == "" {
		return Credential{}, res.failure()
	}
	if !slices.Contains(strings.Fields(res.Scope), ultraScope) {
		return Credential{}, errors.New("missing quota scope for Google AI Ultra")
	}
	if !g.validIdentity(res.Identity, nonce) {
		return Credential{}, errors.New("invalid Google ID token")
	}
	return Credential{
		Type:    "oauth",
		Access:  res.Access,
		Refresh: res.Refresh,
		Expires: res.expiry(),
		DPoPKey: &encoded,
	}, nil
}

// Only the direct HTTPS token response enters this check. The browser
// supplies a one-use code, never identity claims or an access token.
func (g ultraClient) validIdentity(raw, nonce string) bool {
	parts := strings.Split(raw, ".")
	if len(parts) != 3 || parts[0] == "" || parts[2] == "" {
		return false
	}
	payload, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return false
	}
	var claims struct {
		Iss, Aud, Nonce string
		Exp             int64
	}
	if json.Unmarshal(payload, &claims) != nil {
		return false
	}
	return (claims.Iss == "accounts.google.com" || claims.Iss == "https://accounts.google.com") &&
		claims.Aud == g.id && claims.Nonce == nonce && claims.Exp > time.Now().Unix()-60
}
