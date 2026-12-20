package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestReconnectMCPServerBetweenTurns(t *testing.T) {
	var ready atomic.Bool
	var fixed atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/docs" && !ready.Load() {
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
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "initialize":
			if r.URL.Path == "/fixed" {
				fixed.Add(1)
			}
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`,
				req.ID,
			)
		case "tools/list":
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"read","inputSchema":{"type":"object"}},{"name":"deny","inputSchema":{"type":"object"}}]}}`,
				req.ID,
			)
		default:
			t.Error(req.Method)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	path := filepath.Join(dir, "mcp.json")
	config := fmt.Sprintf(
		`{"mcpServers":{"docs":{"url":"%s/docs","exposure":"direct"},"fixed":{"url":"%s/fixed","exposure":"direct"}}}`,
		srv.URL,
		srv.URL,
	)
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := env.Parse(
		[]string{
			"--provider",
			"ollama",
			"--agent-dir",
			dir,
			"--no-approve",
			"--no-context-files",
			"--exclude-tools",
			"mcp__*__deny",
		},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	rt := &sessionRuntime{ctx: t.Context(), base: o, stderr: io.Discard, interactive: true}
	if err := rt.load(); err != nil {
		t.Fatal(err)
	}
	defer rt.close()
	client := new(llm.Client)
	control := newController(client)
	history := []agent.Message{{Role: "user", Content: agent.Text("keep this")}}
	c := chat.New(client, rt.current.active, new(session.Log), history)
	rt.bind(c, control)
	check := func(want string, visible bool) {
		t.Helper()
		rows := control.MCPServers()
		if len(rows) != 2 || rows[0].Name != "docs" || rows[0].State != want || fixed.Load() != 1 {
			t.Fatal(rows, fixed.Load())
		}
		has := map[string]bool{}
		for _, tool := range rt.current.active.Definitions() {
			has[tool.Name] = true
		}
		if has["mcp__docs__read"] != visible || !has["mcp__fixed__read"] || has["mcp__docs__deny"] ||
			has["mcp__fixed__deny"] {
			t.Fatal(has)
		}
		if len(c.History()) != 1 || session.Text(c.History()[0]) != "keep this" {
			t.Fatal(c.History())
		}
	}
	check("needs-auth", false)
	// Reconnecting must never execute commands written to disk after startup.
	if err := os.WriteFile(path, []byte("invalid"), 0o600); err != nil {
		t.Fatal(err)
	}
	ready.Store(true)
	if err := control.ManageMCP(t.Context(), "reconnect", "docs", nil, io.Discard); err != nil {
		t.Fatal(err)
	}
	check("connected", true)
	ready.Store(false)
	if err := control.ManageMCP(t.Context(), "reconnect", "docs", nil, io.Discard); err == nil {
		t.Fatal("missing auth error")
	}
	check("needs-auth", false)
}
