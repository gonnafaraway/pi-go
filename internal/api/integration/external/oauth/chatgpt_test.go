package oauth

import (
	"context"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"
)

func TestChatGPTSubscription(t *testing.T) {
	const device = "60dce7dc-e27e-4326-9132-88189737ba18"
	var challenge atomic.Value
	var calls atomic.Int32
	api := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost || r.URL.Path != "/api/accounts/oauth/token" ||
			r.FormValue("client_id") != "issued" ||
			r.FormValue("resource") != chatGPTResource ||
			r.FormValue("client_secret") != "" {
			t.Error("wrong client or resource")
		}
		calls.Add(1)
		switch r.FormValue("grant_type") {
		case "authorization_code":
			if r.FormValue("code") != "fixture-code" || r.FormValue("redirect_uri") != chatGPTRedirect ||
				oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != challenge.Load() {
				t.Error("PKCE exchange did not match")
			}
			_, _ = fmt.Fprint(
				w,
				`{"access_token":"access-first","refresh_token":"refresh-first","id_token":"never-store","scope":"openid chatgpt.tokens.use.direct","expires_in":3600}`,
			)
		case "refresh_token":
			if r.FormValue("refresh_token") != "refresh-first" {
				t.Error("wrong refresh token")
			}
			_, _ = fmt.Fprint(
				w,
				`{"access_token":"access-next","refresh_token":"refresh-next","scope":"chatgpt.tokens.use.direct","expires_in":3600}`,
			)
		default:
			w.WriteHeader(400)
		}
	}))
	defer api.Close()
	var out strings.Builder
	store := Store{Dir: t.TempDir(), DeviceID: device, client: &client{codex: api.URL, http: api.Client()}}
	store.ManualCode = func() (string, error) {
		link, err := url.Parse(strings.TrimSpace(out.String()))
		if err != nil {
			return "", err
		}
		q := link.Query()
		if link.Path != "/api/accounts/authorize" ||
			q.Get("ext_agent_host_id") != "urn:uuid:"+device ||
			q.Get("client_id") != "dynamic_agent_client" ||
			q.Get("resource") != chatGPTResource || q.Get("redirect_uri") != chatGPTRedirect ||
			q.Get("nonce") == "" ||
			q.Get("nonce") == q.Get("state") ||
			q.Get("code_challenge_method") != "S256" ||
			!slices.Contains(strings.Fields(q.Get("scope")), directScope) {
			t.Fatal("invalid login parameters")
		}
		challenge.Store(q.Get("code_challenge"))
		return chatGPTRedirect + "?code=fixture-code&client_id=issued&state=" + q.Get("state"), nil
	}
	ctx := t.Context()
	before := time.Now()
	if err := store.Login(ctx, "openai", &out); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(filepath.Join(store.Dir, "auth.json"))
	if err != nil || strings.Contains(string(raw), "never-store") || strings.Contains(string(raw), "fixture-code") {
		t.Fatal("unexpected saved data", err)
	}
	cred, err := store.Get("openai")
	if err != nil || cred.ClientID != "issued" || !slices.Contains(cred.Scopes, directScope) ||
		cred.Expires < before.Add(57*time.Minute).UnixMilli() ||
		cred.Expires > time.Now().Add(57*time.Minute).UnixMilli() {
		t.Fatal("invalid credential", err)
	}
	cred.Expires = 0
	if err := store.Save(ctx, "openai", cred); err != nil {
		t.Fatal(err)
	}
	value, err := store.Token(ctx, "openai", time.Minute, true)
	if err != nil || value != "access-next" || calls.Load() != 2 {
		t.Fatal("refresh failed", err)
	}
	cred, err = store.Get("openai")
	if err != nil || cred.Refresh != "refresh-next" || cred.ClientID != "issued" {
		t.Fatal("rotation failed", err)
	}
}

func TestChatGPTRejectsInvalidCallbacks(t *testing.T) {
	redirect, err := url.Parse(chatGPTRedirect)
	if err != nil {
		t.Fatal(err)
	}
	const params = "?code=fixture&state=state&client_id=issued"
	for _, input := range []string{
		"fixture", "https://other.invalid/auth/callback" + params, chatGPTRedirect + "?code=foo&state=state",
		chatGPTRedirect + params + "&state=state", chatGPTRedirect + params + "&error=denied",
		chatGPTRedirect + "?state=different&client_id=foo&code=bar",
	} {
		if _, err := chatGPTCallback(
			t.Context(),
			nil,
			*redirect,
			"state",
			func() (string, error) { return input, nil },
		); err == nil {
			t.Fatal("accepted invalid callback")
		}
	}
}

func TestChatGPTLoopback(t *testing.T) {
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = ln.Close() }()
	redirect := url.URL{Scheme: "http", Host: ln.Addr().String(), Path: "/auth/callback"}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		reply, err := chatGPTCallback(ctx, ln, redirect, "state", nil)
		if err == nil && (reply.code != "fixture" || reply.clientID != "issued") {
			err = fmt.Errorf("wrong callback")
		}
		done <- err
	}()
	for _, state := range []string{"wrong", "state"} {
		req, err := http.NewRequestWithContext(
			ctx,
			http.MethodGet,
			redirect.String()+"?code=fixture&client_id=issued&state="+state,
			nil,
		)
		if err != nil {
			t.Fatal(err)
		}
		res, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.Copy(io.Discard, res.Body)
		_ = res.Body.Close()
		if (res.StatusCode == 200) != (state == "state") {
			t.Fatal(res.StatusCode)
		}
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func TestChatGPTRejectsIncompleteGrant(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(
			w,
			`{"access_token":"a","refresh_token":"r","scope":%q,"expires_in":7200}`,
			r.FormValue("scope"),
		)
	}))
	defer srv.Close()
	c := client{codex: srv.URL, http: srv.Client()}
	for _, form := range []url.Values{
		{"grant_type": {"authorization_code"}, "scope": {directScope}},
		{"grant_type": {"refresh_token"}, "scope": {"openid"}},
	} {
		if _, err := c.chatGPTToken(t.Context(), "issued", form); err == nil {
			t.Fatal("accepted incomplete grant")
		}
	}
}
