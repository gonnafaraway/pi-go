package acceptance_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
)

func TestMCPAccountCommands(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	var refreshed atomic.Int32
	mux := http.NewServeMux()
	srv := httptest.NewServer(mux)
	defer srv.Close()
	mux.HandleFunc("/token", func(w http.ResponseWriter, r *http.Request) {
		if r.FormValue("grant_type") != "refresh_token" || r.FormValue("refresh_token") != "refresh-fixture" ||
			r.FormValue("client_id") != "existing-client" {
			t.Error("unexpected token exchange")
		}
		refreshed.Add(1)
		_, _ = fmt.Fprint(w, `{"token_type":"Bearer","access_token":"access-new"}`)
	})
	mux.HandleFunc("/mcp", func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer access-new" {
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
		if req.Method == "notifications/initialized" {
			w.WriteHeader(202)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = fmt.Fprintf(
			w,
			`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{}}}`,
			req.ID,
		)
	})
	var out bytes.Buffer
	run := func(args ...string) error {
		t.Helper()
		out.Reset()
		err := app.Run(t.Context(), append([]string{"mcp"}, args...), nil, &out, &out)
		if strings.Contains(out.String(), "access-new") || strings.Contains(out.String(), "refresh-fixture") {
			t.Fatal("command printed credentials")
		}
		return err
	}
	server := srv.URL + "/mcp"
	if err := run("add", "profile", "--url", server, "--oauth-client-id", "existing-client"); err != nil {
		t.Fatal(err)
	}
	raw := fmt.Sprintf(
		`{%q:{"serverUrl":%q,"tokens":{"access_token":"old","refresh_token":"refresh-fixture","token_type":"bearer"},"discovery":{"authorizationServerUrl":%q,"authorizationServerMetadata":{"issuer":%q,"token_endpoint":%q}}}}`,
		server,
		server,
		srv.URL,
		srv.URL,
		srv.URL+"/token",
	)
	path := filepath.Join(dir, "mcp-auth.json")
	if err := os.WriteFile(path, []byte(raw), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"login", "profile", "--timeout", "0"}, {"logout", "profile", "-l"}, {"login", "profile", "--", "unexpected"}} {
		if err := run(args...); err == nil {
			t.Fatal(args)
		}
	}
	if err := run(
		"login",
		"profile",
		"--timeout",
		"10",
	); err != nil || refreshed.Load() != 1 ||
		!strings.Contains(out.String(), "0 tools") {
		t.Fatal(err, out.String())
	}
	if err := run("list", "--json"); err != nil || !strings.Contains(out.String(), `"state":"connected"`) {
		t.Fatal(err, out.String())
	}
	data, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(data, []byte("mcp__profile|"+server)) ||
		!bytes.Contains(data, []byte("refresh-fixture")) {
		t.Fatal("legacy store not migrated or refresh token lost", err)
	}
	if err := run("logout", "profile"); err != nil {
		t.Fatal(err)
	}
	if err := run("list"); err == nil || !strings.Contains(out.String(), "pi mcp login") {
		t.Fatal(err, out.String())
	}
	if refreshed.Load() != 1 {
		t.Fatal("logout refreshed credentials")
	}
}
