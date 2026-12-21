package oauth

import (
	"bytes"
	"io"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestRadiusAuthorizationAndRotation(t *testing.T) {
	t.Setenv("PI_RADIUS_GATEWAY", "TEAM.Example.invalid/")
	var out bytes.Buffer
	var challenge, redirect string
	var requests int
	transport := vertexTransport(func(req *http.Request) (*http.Response, error) {
		requests++
		if req.URL.Host != "team.example.invalid" || req.URL.Scheme != "https" {
			t.Fatal("wrong issuer", req.URL)
		}
		if requests == 1 && req.Method == http.MethodGet && req.URL.Path == "/v1/oauth" {
			return deviceReply(200, `{"authorizationEndpoint":"https://login.example.invalid/authorize"}`)
		}
		if req.URL.Path != "/v1/oauth/token" || req.Method != http.MethodPost || req.ParseForm() != nil ||
			req.Form.Get("client_id") != "pi-gateway" {
			t.Fatal("wrong token request")
		}
		switch req.Form.Get("grant_type") {
		case "authorization_code":
			if req.Form.Get("code") != "fixture" || req.Form.Get("redirect_uri") != redirect ||
				oauth2.S256ChallengeFromVerifier(req.Form.Get("code_verifier")) != challenge {
				t.Fatal("invalid code exchange")
			}
			return deviceReply(200, `{"access_token":"a","refresh_token":"b","expires_in":900,"scope":"gateway"}`)
		case "refresh_token":
			if req.Form.Get("refresh_token") != "b" {
				t.Fatal("wrong refresh token")
			}
			return deviceReply(200, `{"access_token":"c","refresh_token":"d","expires_in":7200}`)
		default:
			t.Fatal("invalid grant")
		}
		return nil, nil
	})
	store := Store{Dir: t.TempDir(), client: &client{http: &http.Client{Transport: transport}}}
	store.ManualCode = func() (string, error) {
		link, _, _ := strings.Cut(out.String(), "\n")
		u, err := url.Parse(link)
		if err != nil || u.Host != "login.example.invalid" || u.Path != "/authorize" {
			t.Fatal("missing sign-in URL")
		}
		q := u.Query()
		challenge, redirect = q.Get("code_challenge"), q.Get("redirect_uri")
		if q.Get("client_id") != "pi-gateway" || q.Get("state") == "" || q.Get("scope") != "gateway offline_access" ||
			q.Get("handoff") != "url" || q.Get("code_challenge_method") != "S256" || challenge == "" ||
			!strings.HasPrefix(redirect, "http://127.0.0.1:") || !strings.HasSuffix(redirect, "/oauth/callback") {
			t.Fatal("invalid browser link")
		}
		return redirect + "?state=" + q.Get("state") + "&code=fixture", nil
	}
	if err := store.Login(t.Context(), "radius", &out); err != nil {
		t.Fatal(err)
	}
	c, err := store.Get("radius")
	if err != nil || c.Gateway != "https://team.example.invalid" || c.Scope != "gateway" || c.Access != "a" ||
		c.Refresh != "b" || time.Until(time.UnixMilli(c.Expires)) > 840*time.Second {
		t.Fatal("wrong saved credential", err)
	}
	t.Setenv("PI_RADIUS_GATEWAY", "https://other.invalid")
	for _, minimum := range []time.Duration{0, time.Hour} {
		if value, err := store.Token(t.Context(), "radius", minimum, true); err == nil || value != "" || requests != 2 {
			t.Fatal("credential crossed origin")
		}
	}
	t.Setenv("PI_RADIUS_GATEWAY", c.Gateway)
	value, err := store.Token(t.Context(), "radius", time.Hour, true)
	if err != nil || value != "c" || requests != 3 {
		t.Fatal("rotation failed", err)
	}
	next, err := store.Get("radius")
	if err != nil || next.Refresh != "d" || next.Gateway != c.Gateway {
		t.Fatal("rotation lost issuer", err)
	}
}

func TestRadiusDeviceCode(t *testing.T) {
	t.Setenv("PI_RADIUS_GATEWAY", "")
	transport := vertexTransport(func(req *http.Request) (*http.Response, error) {
		if req.URL.Host != "radius.pi.dev" || req.Method != http.MethodPost || req.ParseForm() != nil ||
			req.Form.Get("client_id") != "pi-gateway" {
			t.Fatal("unexpected device endpoint")
		}
		switch req.URL.Path {
		case "/v1/oauth/device":
			if req.Form.Get("scope") != "gateway offline_access" {
				t.Fatal("wrong scope")
			}
			return deviceReply(
				200,
				`{"device_code":"test","verification_uri":"https://pi.dev/device","user_code":"ABCD","expires_in":5,"interval":60}`,
			)
		case "/v1/oauth/token":
			if req.Form.Get("device_code") != "test" || req.Form.Get("grant_type") != deviceGrant {
				t.Fatal("bad device grant")
			}
			return deviceReply(200, `{"access_token":"active","refresh_token":"refresh","expires_in":3600}`)
		default:
			t.Fatal("wrong device path")
		}
		return nil, nil
	})
	store := Store{Dir: t.TempDir(), DeviceCode: true, client: &client{http: &http.Client{Transport: transport}}}
	var out bytes.Buffer
	if err := store.Login(t.Context(), "radius", &out); err != nil || !strings.Contains(out.String(), "ABCD") {
		t.Fatal("device approval", err)
	}
	if value, err := store.Token(t.Context(), "radius", 0, false); err != nil || value != "active" {
		t.Fatal("missing token", err)
	}
}

func TestRadiusIssuerValidation(t *testing.T) {
	for _, invalid := range []string{"http://example.invalid", "ftp://127.0.0.1", "https://user@issuer.invalid", "https://example.invalid/api", "example.invalid?mode=test", "https://example.invalid#path"} {
		t.Setenv("PI_RADIUS_GATEWAY", invalid)
		if _, err := RadiusOrigin(); err == nil {
			t.Error("allowed", invalid)
		}
	}
	for _, valid := range []string{"http://127.0.0.1:5999", "http://[::1]:4999", "https://issuer.invalid"} {
		if origin, err := ParseRadiusOrigin(valid); err != nil || origin != valid {
			t.Error(valid, err)
		}
	}
	var legacy Credential
	if legacy.CheckRadiusOrigin(radiusDefault) != nil || legacy.CheckRadiusOrigin("https://other.invalid") == nil {
		t.Fatal("wrong legacy issuer")
	}
	t.Setenv("PI_RADIUS_GATEWAY", "")
	store := Store{
		Dir: t.TempDir(),
		client: &client{http: &http.Client{Transport: vertexTransport(func(*http.Request) (*http.Response, error) {
			return deviceReply(200, `{"authorizationEndpoint":"http://insecure.invalid"}`)
		})}},
	}
	if err := store.Login(t.Context(), "radius", io.Discard); err == nil {
		t.Fatal("followed invalid discovery")
	}
}
