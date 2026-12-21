package oauth

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestAnthropicCopyCodeAndRefresh(t *testing.T) {
	var out bytes.Buffer
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["client_id"] != anthropicClient {
			t.Error("missing OAuth client ID", err)
		}
		switch body["grant_type"] {
		case "authorization_code":
			u, err := url.Parse(strings.TrimSpace(out.String()))
			if err != nil || !trustedLogin(u.String()) {
				t.Error("untrusted sign-in URL")
				return
			}
			q := u.Query()
			if body["code"] != "sample" || body["redirect_uri"] != "https://platform.claude.com/oauth/code/callback" ||
				q.Get("state") == "" || q.Get("state") != body["state"] || q.Get("state") == body["code_verifier"] ||
				q.Get("code_challenge") != oauth2.S256ChallengeFromVerifier(body["code_verifier"]) ||
				q.Get("code_challenge_method") != "S256" || q.Get("redirect_uri") != body["redirect_uri"] {
				t.Error("invalid code exchange")
			}
			_, _ = io.WriteString(w, `{"access_token":"access","refresh_token":"first","expires_in":3600}`)
		case "refresh_token":
			if body["refresh_token"] != "first" || body["code"] != "" {
				t.Error("invalid refresh request")
			}
			_, _ = io.WriteString(w, `{"access_token":"new","refresh_token":"rotated","expires_in":3600}`)
		default:
			t.Error("unexpected OAuth grant")
		}
	}))
	defer server.Close()
	s := Store{Dir: t.TempDir(), client: &client{http: server.Client(), anthropic: server.URL}}
	s.ManualCode = func() (string, error) {
		u, err := url.Parse(strings.TrimSpace(out.String()))
		if err != nil {
			return "", err
		}
		return "sample#" + u.Query().Get("state"), nil
	}
	if err := s.Login(t.Context(), "anthropic", &out); err != nil {
		t.Fatal(err)
	}
	cred, err := s.Get("anthropic")
	if err != nil || cred.Access != "access" || cred.Refresh != "first" ||
		cred.Expires < time.Now().Add(54*time.Minute).UnixMilli() {
		t.Fatal("incomplete credentials", err)
	}
	cred.Expires = 1
	if err := s.Save(t.Context(), "anthropic", cred); err != nil {
		t.Fatal(err)
	}
	if access, err := s.Token(t.Context(), "anthropic", time.Minute, true); err != nil || access != "new" {
		t.Fatal("refresh failed", err)
	}
	if cred, err = s.Get("anthropic"); err != nil || cred.Refresh != "rotated" {
		t.Fatal("refresh token was not rotated", err)
	}
}

func TestManualRedirect(t *testing.T) {
	a := authorization{redirect: url.URL{Scheme: "http", Host: "localhost:1234", Path: "/callback"}, state: "ok"}
	for _, input := range []string{
		"", "code#bad", "http://localhost:1234/callback?code=x&state=no",
		"http://localhost:1234/callback?code=x", "http://other/callback?code=x&state=ok",
		"http://localhost:1234/other?code=x&state=ok", "?code=x&code=y&state=ok",
		"code=x&state=ok&error=access_denied", "code=x&state=ok&state=no",
	} {
		if _, err := a.parseInput(input); err == nil {
			t.Errorf("accepted %q", input)
		}
	}
	for _, input := range []string{"value", "value#ok", "?code=value&state=ok", "http://localhost:1234/callback?code=value&state=ok"} {
		if got, err := a.parseInput(input); err != nil || got != "value" {
			t.Error("valid code was rejected", err)
		}
	}
}

func TestOpenRouterManualLogin(t *testing.T) {
	var out bytes.Buffer
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]string
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil || body["code"] != "example" {
			t.Error("invalid exchange", err)
		}
		_, _ = io.WriteString(w, `{"key":"sample"}`)
	}))
	defer server.Close()
	s := Store{Dir: t.TempDir(), client: &client{http: server.Client(), router: server.URL}}
	s.ManualCode = func() (string, error) {
		u, err := url.Parse(strings.TrimSpace(out.String()))
		if err != nil {
			return "", err
		}
		return u.Query().Get("callback_url") + "?code=example", nil
	}
	if err := s.Login(t.Context(), "openrouter", &out); err != nil {
		t.Fatal(err)
	}
	if cred, err := s.Get("openrouter"); err != nil || cred.Access != "sample" {
		t.Fatal("missing key", err)
	}
}
