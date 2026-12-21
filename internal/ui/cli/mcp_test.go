package cli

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
)

func TestMCPManagement(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	t.Setenv("TEST_PI_KEY", "secret-example")
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		if r.Header.Get("Authorization") != "Bearer secret-example" {
			t.Error("wrong token")
		}
		var req struct {
			ID     int
			Method string
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		var result string
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}`
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = `{"tools":[{"name":"fetch","inputSchema":{"type":"object"}}]}`
		default:
			t.Error(req.Method)
			return
		}
		_, _ = fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":%s}`, req.ID, result)
	}))
	defer srv.Close()
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(
		path,
		[]byte(`{"autoEnableCodemode":false,"mcpServers":{"off":{"enabled":false}}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	run := func(args ...string) {
		t.Helper()
		out.Reset()
		if err := runCommand(t.Context(), append([]string{"mcp"}, args...), &out, &out); err != nil {
			t.Fatal(err, out.String())
		}
	}
	run("add", "docs", "--url", srv.URL, "--exposure", "deferred", "--bearer-token-env-var", "TEST_PI_KEY")
	run("add", "-l", "bad", "--env", "X=y=z", "--", "missing-server-for-tests", "--arg")
	if calls.Load() != 0 {
		t.Fatal("connected during add")
	}
	run("list", "--json")
	if calls.Load() != 3 || !strings.Contains(out.String(), `"tools":["fetch"]`) ||
		strings.Contains(out.String(), "secret-example") ||
		strings.Contains(out.String(), "bad") {
		t.Fatal(out.String())
	}
	if err := os.WriteFile(
		filepath.Join(dir, "settings.json"),
		[]byte(`{"defaultProjectTrust":"always"}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := mcpCommand(
		t.Context(),
		[]string{"list", "--json"},
		nil,
		&out,
	); err == nil || !strings.Contains(out.String(), "fetch") ||
		!strings.Contains(out.String(), "bad") {
		t.Fatal(out.String(), err)
	}
	run("remove", "bad", "-l")
	run("remove", "docs")
	data, err := os.ReadFile(path)
	if err != nil || !strings.Contains(string(data), "autoEnableCodemode") || strings.Contains(string(data), "docs") {
		t.Fatal(string(data), err)
	}
}

func TestInvalidMCPConfigPreserved(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := mcpCommand(t.Context(), []string{"add", "docs", "--", "server"}, nil, new(bytes.Buffer)); err == nil {
		t.Fatal("accepted invalid configuration")
	}
	if b, err := os.ReadFile(path); err != nil || string(b) != "{" {
		t.Fatal(err, string(b))
	}
}
