package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"golang.org/x/oauth2"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestOAuthSignInRefreshAndLogout(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 12*time.Second)
	defer cancel()
	var challenge, redirect atomic.Value
	var grants, refreshes atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	serverURL := srv.URL + "/tools/mcp"
	mux.HandleFunc("/tools/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Private") != "mcp-only" {
			t.Error("missing MCP header")
		}
		bearer := r.Header.Get("Authorization")
		if bearer != "Bearer session-a" && bearer != "Bearer session-b" {
			w.Header().
				Set("WWW-Authenticate", `Bearer resource_metadata="`+srv.URL+`/resource", scope="read offline_access"`)
			w.WriteHeader(401)
			return
		}
		var req struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`,
				req.ID,
			)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"lookup","inputSchema":{"type":"object"}}]}}`,
				req.ID,
			)
		default:
			t.Errorf("unexpected method %s", req.Method)
		}
	})
	mux.HandleFunc("/resource", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-Private") != "" || r.Header.Get("Authorization") != "" {
			t.Error("leaked headers into discovery")
		}
		_ = json.NewEncoder(w).
			Encode(protectedResource{Resource: srv.URL + "/tools", Issuers: []string{srv.URL + "/tenant"}})
	})
	mux.HandleFunc("/.well-known/openid-configuration/tenant", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).
			Encode(authServer{Issuer: srv.URL + "/tenant", Authorization: srv.URL + "/login", Token: srv.URL + "/token", Registration: srv.URL + "/register", ResponseTypes: []string{"code"}, PKCE: []string{"S256"}, RequireIssuer: true})
	})
	mux.HandleFunc("/register", func(w http.ResponseWriter, r *http.Request) {
		var client oauthClient
		if err := json.NewDecoder(r.Body).
			Decode(&client); err != nil || len(client.Redirects) != 1 ||
			client.Method != "none" {
			t.Error("invalid public registration")
			w.WriteHeader(400)
			return
		}
		redirect.Store(client.Redirects[0])
		client.ID = "registered"
		w.WriteHeader(http.StatusCreated)
		_ = json.NewEncoder(w).Encode(client)
	})
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("client_id") != "registered" || r.FormValue("resource") != srv.URL+"/tools" ||
			r.Header.Get("X-Private") != "" {
			t.Error("incorrect token parameters")
		}
		switch r.FormValue("grant_type") {
		case "authorization_code":
			grants.Add(1)
			if r.FormValue("redirect_uri") != redirect.Load() || r.FormValue("code") != "fixture-code" ||
				oauth2.S256ChallengeFromVerifier(r.FormValue("code_verifier")) != challenge.Load() {
				t.Error("incorrect code exchange")
			}
			_, _ = io.WriteString(
				w,
				`{"access_token":"session-a","refresh_token":"rotation-a","token_type":"Bearer","expires_in":120}`,
			)
		case "refresh_token":
			refreshes.Add(1)
			if r.FormValue("refresh_token") != "rotation-a" {
				t.Error("incorrect refresh")
			}
			_, _ = io.WriteString(w, `{"access_token":"session-b","refresh_token":"rotation-b","token_type":"Bearer"}`)
		default:
			w.WriteHeader(400)
		}
	})
	dir := t.TempDir()
	files := Files{Paths: filepath.Join(dir, "mcp.json"), AgentDir: dir}
	if err := Edit(
		files.Paths,
		"my-docs",
		object{"url": serverURL, "headers": object{"X-Private": "mcp-only"}},
	); err != nil {
		t.Fatal(err)
	}
	authPath := filepath.Join(dir, "mcp-auth.json")
	if err := os.WriteFile(authPath, []byte(`{"keep":{"other":"unrelated"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	show := func(link string) error {
		u, err := url.Parse(link)
		if err != nil {
			return err
		}
		q := u.Query()
		if q.Get("client_id") != "registered" || q.Get("scope") != "read offline_access" ||
			q.Get("prompt") != "consent" ||
			q.Get("redirect_uri") != redirect.Load() ||
			q.Get("code_challenge_method") != "S256" ||
			q.Get("resource") != srv.URL+"/tools" {
			return errors.New("incorrect authorization request")
		}
		challenge.Store(q.Get("code_challenge"))
		testCallback(t, ctx, q.Get("redirect_uri"), "invalid", srv.URL+"/tenant", 400)
		testCallback(t, ctx, q.Get("redirect_uri"), q.Get("state"), srv.URL+"/tenant", 200)
		return nil
	}
	local, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	session, err := files.OpenSession(ctx, local)
	if err != nil {
		t.Fatal(err)
	}
	defer session.Set.Close()
	check := func(want string, present bool) {
		t.Helper()
		rows := session.Servers()
		if len(rows) != 1 || rows[0].State != want || !rows[0].OAuth || (rows[0].Tools == 1) != present {
			t.Fatal(rows)
		}
		defs := session.Set.Definitions()
		if hasTool(defs, "mcp__my_docs__lookup") != present || !hasTool(defs, "read") {
			t.Fatal(defs)
		}
	}
	check("needs-auth", false)
	if err = session.Manage(ctx, "login", "my-docs", LoginPrompt{Show: show}); err != nil || grants.Load() != 1 {
		t.Fatal(err, grants.Load())
	}
	check("connected", true)
	count, err := files.Login(
		ctx,
		"my-docs",
		false,
		LoginPrompt{Show: func(string) error { return errors.New("redundant prompt") }},
	)
	if err != nil || count != 1 {
		t.Fatal(count, err)
	}
	if info, err := os.Stat(authPath); err != nil || runtime.GOOS != "windows" && info.Mode().Perm() != 0o600 {
		t.Fatal(info, err)
	}
	spec, a, err := files.target("my-docs", false)
	if err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 6 {
		wg.Go(func() {
			if err := spec.auth.OnUnauthorized(
				ctx,
				UnauthorizedContext{Token: "session-a", StatusCode: 401},
			); err != nil {
				t.Error(err)
			}
		})
	}
	wg.Wait()
	if refreshes.Load() != 1 {
		t.Fatalf("%d refreshes", refreshes.Load())
	}
	entries, err := a.read()
	if err != nil {
		t.Fatal(err)
	}
	raw := entries["mcp__my_docs|"+serverURL]
	state, err := a.decode(raw)
	if err != nil || state.Tokens.Access != "session-b" || state.Tokens.Refresh != "rotation-b" || state.Expires != 0 ||
		strings.Contains(string(raw), "fixture-code") {
		t.Fatal("invalid rotated state", err)
	}
	if root := os.Getenv("PI_TEST_PI_NPM"); root != "" {
		runner := filepath.Join("..", "..", "..", "..", "..", "benchmarks", "mcp-store.mjs")
		cmd := exec.CommandContext(ctx, "node", runner, root, authPath, serverURL)
		if output, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("Pi credential fixture: %v %s", err, output)
		}
		if value, err := spec.auth.Token(ctx); err != nil || value != "written-by-pi" {
			t.Fatal("did not observe Pi's update", err)
		}
	}
	if err := session.Manage(ctx, "logout", "my-docs", LoginPrompt{}); err != nil {
		t.Fatal(err)
	}
	check("needs-auth", false)
	if err := files.Logout(ctx, "my-docs", false); err != nil {
		t.Fatal(err)
	}
	entries, err = a.read()
	if err != nil || len(entries) != 1 || entries["keep"] == nil {
		t.Fatal("removed unrelated state", err)
	}
}

func testCallback(t *testing.T, ctx context.Context, redirect, state, issuer string, want int) {
	t.Helper()
	q := url.Values{"state": {state}, "code": {"fixture-code"}, "iss": {issuer}}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, redirect+"?"+q.Encode(), nil)
	if err != nil {
		t.Fatal(err)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	_ = resp.Body.Close()
	if resp.StatusCode != want {
		t.Fatalf("expected callback status %d, got %d", want, resp.StatusCode)
	}
}

func TestOAuthCallbackChecksIssuerAndCloses(t *testing.T) {
	ln, cb, err := (oauthSettings{}).listen()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 4*time.Second)
	defer cancel()
	_, err = awaitCallback(
		ctx,
		ln,
		cb,
		"nonce",
		authServer{RequireIssuer: true, Issuer: "https://identity.example"},
		func() error {
			testCallback(t, ctx, cb.String(), "nonce", "https://other.example", 400)
			return nil
		},
		nil,
	)
	if err == nil || !strings.Contains(err.Error(), "issuer mismatch") {
		t.Fatal(err)
	}
}

func TestOAuthRejectsUnsafeEndpoints(t *testing.T) {
	for _, raw := range []string{"http://example.org/token", "https://name:pw@example.org/", "file:///tmp/user", "https://example.org/#token"} {
		if _, err := oauthURL(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	for _, raw := range []string{"http://0.0.0.0:8000", "http://example.org/cb", "http://127.0.0.1/callback?token=a"} {
		if ln, _, err := (oauthSettings{CallbackURL: raw}).listen(); err == nil {
			_ = ln.Close()
			t.Errorf("accepted %q", raw)
		}
	}
}

func TestOAuthResourcePathBoundary(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(protectedResource{Resource: "http://" + r.Host + "/org"})
	}))
	defer srv.Close()
	a := account{server: srv.URL + "/organization"}
	if _, err := a.discover(t.Context(), ""); err == nil || !strings.Contains(err.Error(), "does not match") {
		t.Fatal(err)
	}
}
