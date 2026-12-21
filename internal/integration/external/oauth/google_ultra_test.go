package oauth

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	jose "github.com/go-jose/go-jose/v4"
	"golang.org/x/oauth2"
)

func inspectProof(t *testing.T, raw string) (proofClaims, string) {
	t.Helper()
	signed, err := jose.ParseSignedCompact(raw, []jose.SignatureAlgorithm{jose.ES256})
	if err != nil || len(signed.Signatures) != 1 {
		t.Fatal("invalid DPoP header")
	}
	header := signed.Signatures[0].Protected
	jwk := header.JSONWebKey
	if header.ExtraHeaders["typ"] != "dpop+jwt" || jwk == nil || !jwk.IsPublic() {
		t.Fatal("expected public DPoP key")
	}
	payload, err := signed.Verify(jwk)
	if err != nil {
		t.Fatal(err)
	}
	var claims proofClaims
	if err := json.Unmarshal(payload, &claims); err != nil || claims.ID == "" || claims.Method != "POST" ||
		claims.Target != ultraTokenURL || claims.IssuedAt == 0 {
		t.Fatal("invalid proof claims")
	}
	data, err := json.Marshal(jwk)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]any
	if json.Unmarshal(data, &fields) != nil || len(fields) != 4 || fields["crv"] != "P-256" || fields["kty"] != "EC" {
		t.Fatal("unexpected proof key fields")
	}
	return claims, string(data)
}

func identityResponse(t *testing.T, nonce string, expiry int64) string {
	t.Helper()
	claims := map[string]any{"iss": "https://accounts.google.com", "exp": expiry, "aud": "fixture", "nonce": nonce}
	payload, err := json.Marshal(claims)
	if err != nil {
		t.Fatal(err)
	}
	return "header." + base64.RawURLEncoding.EncodeToString(payload) + ".signature"
}

func TestUltraLoginAndProofBoundRefresh(t *testing.T) {
	t.Setenv("PI_GOOGLE_AI_ULTRA_CLIENT_ID", "fixture")
	t.Setenv("PI_GOOGLE_AI_ULTRA_CLIENT_SECRET", "test-secret")
	dir := t.TempDir()
	store := Store{Dir: dir}
	var link url.Values
	var out bytes.Buffer
	store.ManualCode = func() (string, error) {
		raw, _, _ := strings.Cut(out.String(), "\n")
		u, err := url.Parse(raw)
		if err != nil || !trustedLogin(raw) {
			t.Fatal("unexpected login link")
		}
		link = u.Query()
		redirect, err := url.Parse(link.Get("redirect_uri"))
		if err != nil || redirect.Hostname() != "127.0.0.1" || redirect.Port() == "" ||
			redirect.Path != "/oauth2callback" {
			t.Fatal("invalid callback address")
		}
		if link.Get("client_id") != "fixture" ||
			link.Get("state") == "" ||
			link.Get("nonce") == "" ||
			link.Get("code_challenge_method") != "S256" ||
			!strings.Contains(link.Get("scope"), ultraScope) {
			t.Fatal("invalid authorization parameters")
		}
		return redirect.String() + "?code=one-use&state=" + link.Get("state"), nil
	}
	serverTime := time.Now().UTC().Add(-2 * time.Minute).Truncate(time.Second)
	ids := map[string]bool{}
	var public string
	calls := 0
	store.client = &client{http: &http.Client{Transport: vertexTransport(func(r *http.Request) (*http.Response, error) {
		if r.URL.String() != ultraTokenURL || r.Method != "POST" || r.FormValue("client_id") != "fixture" ||
			r.FormValue("client_secret") != "test-secret" {
			t.Fatal("invalid token request")
		}
		claims, pub := inspectProof(t, r.Header.Get("DPoP"))
		if ids[claims.ID] {
			t.Fatal("replayed proof")
		}
		ids[claims.ID] = true
		calls++
		if calls == 1 {
			public = pub
		} else if public != pub || r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "refresh" {
			t.Fatal("unbound refresh")
		}
		respond := func(code int, nonce, body string) (*http.Response, error) {
			header := make(http.Header)
			header.Set("DPoP-Nonce", nonce)
			header.Set("Date", serverTime.Format(http.TimeFormat))
			return &http.Response{
				StatusCode: code,
				Header:     header,
				Body:       io.NopCloser(strings.NewReader(body)),
				Request:    r,
			}, nil
		}
		switch calls {
		case 1:
			digest := sha256.Sum256([]byte("one-use"))
			if claims.ID != base64.RawURLEncoding.EncodeToString(digest[:]) || claims.Nonce != "" ||
				r.FormValue("grant_type") != "authorization_code" || r.FormValue("code") != "one-use" ||
				oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != link.Get("code_challenge") ||
				r.FormValue("redirect_uri") != link.Get("redirect_uri") {
				t.Fatal("invalid code exchange")
			}
			id := identityResponse(t, link.Get("nonce"), time.Now().Unix()+3600)
			return respond(
				200,
				"discard",
				fmt.Sprintf(
					`{"access_token":"access","refresh_token":"refresh","expires_in":120,"scope":%q,"id_token":%q}`,
					ultraScope,
					id,
				),
			)
		case 2:
			if claims.Nonce != "" {
				t.Fatal("exchange nonce reused")
			}
			return respond(400, "server-nonce", `{"error":"use_dpop_nonce"}`)
		case 3:
			if claims.Nonce != "server-nonce" {
				t.Fatal("missing server nonce")
			}
			return respond(400, "", `{"error":"invalid_dpop_proof"}`)
		case 4:
			if claims.Nonce != "server-nonce" || claims.IssuedAt != serverTime.Unix() {
				t.Fatal("clock adjustment failed")
			}
			return respond(200, "next", `{"access_token":"updated","expires_in":3600}`)
		default:
			t.Fatal("unexpected token exchange")
			return nil, nil
		}
	})}}
	const provider = "google-ai-ultra"
	if err := store.Login(t.Context(), provider, &out); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out.String(), "test-secret") || !strings.Contains(out.String(), "Unpaid Services") {
		t.Fatal("unsafe login output")
	}
	for range 2 {
		got, err := store.Token(t.Context(), provider, time.Second, true)
		if err != nil || got != "updated" {
			t.Fatal("missing rotated access", err)
		}
	}
	saved, err := store.Get(provider)
	if err != nil || saved.DPoPKey == nil || saved.DPoPNonce != "next" || saved.Refresh != "refresh" || calls != 4 {
		t.Fatal("incomplete credential", err, calls)
	}
	data, err := os.ReadFile(filepath.Join(dir, "auth.json"))
	if err != nil || bytes.Contains(data, []byte("test-secret")) {
		t.Fatal("client secret persisted", err)
	}
}

func TestUltraRejectsWrongIdentityAndMissingRegistration(t *testing.T) {
	t.Setenv("PI_GOOGLE_AI_ULTRA_CLIENT_ID", "")
	t.Setenv("PI_GOOGLE_AI_ULTRA_CLIENT_SECRET", "")
	store := Store{Dir: t.TempDir()}
	if err := store.Login(
		t.Context(),
		"google-ai-ultra",
		io.Discard,
	); err == nil ||
		!strings.Contains(err.Error(), "CLIENT_ID") {
		t.Fatal("expected registration error", err)
	}
	g := ultraClient{id: "fixture"}
	if g.validIdentity(identityResponse(t, "wrong", time.Now().Unix()+3600), "expected") ||
		g.validIdentity(identityResponse(t, "expected", time.Now().Unix()-61), "expected") {
		t.Fatal("invalid identity accepted")
	}
	for _, raw := range []string{`{}`, `{"kty":"EC","crv":"P-256","d":"invalid"}`, `{"kty":"oct","k":"c2VjcmV0"}`} {
		key := json.RawMessage(raw)
		if _, err := ultraSigningKey(&key); err == nil {
			t.Fatal("invalid DPoP key accepted")
		}
	}
}
