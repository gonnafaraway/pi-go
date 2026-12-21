package coding

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/external/llm"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

func TestReconnectMCPServerBetweenTurns(t *testing.T) {
	var ready atomic.Bool
	var fixed, denied, requests, second atomic.Int32
	script, err := filepath.Abs("../../integration/external/mcp/testdata/mcp-store.mjs")
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/chat/completions" {
			var body struct {
				Tools []struct{ Function struct{ Name string } }
			}
			if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
				t.Error(err)
			}
			var docs []string
			for _, tool := range body.Tools {
				if strings.HasPrefix(tool.Function.Name, "mcp__docs__") {
					docs = append(docs, tool.Function.Name)
				}
			}
			var want string
			switch requests.Add(1) {
			case 2, 3:
				want = "mcp__docs__read"
			case 4, 5:
				want = "mcp__docs__search"
			}
			if strings.Join(docs, ",") != want {
				t.Errorf("visible tools %v, want %s", docs, want)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintln(w, `data: {"choices":[{"delta":{"content":"done"}}]}`+"\n\ndata: [DONE]")
			return
		}
		other := r.URL.Path == "/docs" && r.Header.Get("Authorization") == "Bearer second-account"
		if r.URL.Path == "/docs" && !ready.Load() && !other &&
			r.Header.Get("Authorization") != "Bearer external-login" {
			denied.Add(1)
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
			if other {
				second.Add(1)
			}
			if r.URL.Path == "/fixed" {
				fixed.Add(1)
			}
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`,
				req.ID,
			)
		case "tools/list":
			name := "read"
			if other {
				name = "search"
			}
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"%s","inputSchema":{"type":"object"}},{"name":"deny","inputSchema":{"type":"object"}}]}}`,
				req.ID,
				name,
			)
		default:
			t.Error(req.Method)
		}
	}))
	defer srv.Close()
	dir := t.TempDir()
	t.Chdir(t.TempDir())
	path := filepath.Join(dir, "mcp.json")
	fileConfig := fmt.Sprintf(
		`{"mcpServers":{"docs":{"url":"%s/docs","exposure":"direct"},"fixed":{"url":"%s/fixed","exposure":"direct"}}}`,
		srv.URL,
		srv.URL,
	)
	if err := os.WriteFile(path, []byte(fileConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := config.Parse(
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
	rt := &Runtime{ctx: t.Context(), base: o, stderr: io.Discard, interactive: true}
	if err := rt.load(t.Context()); err != nil {
		t.Fatal(err)
	}
	defer rt.Close()
	client := &llm.Client{
		Provider: "fixture",
		Model:    "demo",
		API:      "openai-completions",
		HTTP:     srv.Client(),
		BaseURL:  srv.URL,
	}
	control := newController(client)
	history := []agent.Message{{Role: "user", Content: agent.Text("keep this")}}
	c := chat.New(client, rt.current.active, new(session.Log), history)
	rt.bind(c, control)
	if rows := control.MCPServers(); len(rows) != 2 || rows[0].State != "connecting" || rows[1].State != "connecting" {
		t.Fatal("expected staged connections", rows)
	}
	if changed, err := syncMCP(t.Context(), control.session, "agent_start"); err != nil || !changed {
		t.Fatal("startup", changed, err)
	}
	control.refresh()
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
	before := denied.Load()
	auth := filepath.Join(dir, "mcp-auth.json")
	if err := os.WriteFile(auth, []byte(`{"fixture":{"test":true}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	run := func() {
		t.Helper()
		if err := c.Prompt(t.Context(), "next", func(agent.Event) {}); err != nil {
			t.Fatal(err)
		}
	}
	run()
	changeAccount := func(action, token string) {
		t.Helper()
		if root := os.Getenv("PI_TEST_PI_NPM"); root != "" {
			cmd := exec.CommandContext(t.Context(), "node", script, root, auth, srv.URL+"/docs", action)
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
			return
		}
		data := "{}"
		if token != "" {
			data = fmt.Sprintf(
				`{"mcp__docs|%[1]s/docs":{"serverUrl":"%[1]s/docs","tokens":{"access_token":"%[2]s","token_type":"Bearer"}}}`,
				srv.URL,
				token,
			)
		}
		if err := os.WriteFile(auth, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	changeAccount("sign-in", "external-login")
	run()
	run()
	if requests.Load() != 3 || fixed.Load() != 1 || denied.Load() != before ||
		control.MCPServers()[0].State != "connected" ||
		len(c.History()) != 7 {
		t.Fatal(requests.Load(), fixed.Load(), denied.Load(), before, control.MCPServers(), len(c.History()))
	}

	changeAccount("switch", "second-account")
	run()
	run()
	changeAccount("sign-out", "")
	run()
	run()
	if requests.Load() != 7 || fixed.Load() != 1 || second.Load() != 1 || denied.Load() != before+1 ||
		control.MCPServers()[0].State != "needs-auth" || len(c.History()) != 15 {
		t.Fatal(
			requests.Load(),
			fixed.Load(),
			second.Load(),
			denied.Load(),
			before,
			control.MCPServers(),
			len(c.History()),
		)
	}
}
