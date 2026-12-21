package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/codemode"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func stagedServer(t *testing.T, exposure string) (*Session, func()) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	t.Cleanup(cancel)
	started := make(chan struct{})
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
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
			if r.URL.Path == "/slow" {
				select {
				case <-started:
				default:
					close(started)
				}
				select {
				case <-gate:
				case <-r.Context().Done():
					return
				case <-ctx.Done():
					return
				}
			}
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"tools":{}}}}`,
				req.ID,
			)
		case "tools/list":
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"tools":[{"name":"read","inputSchema":{"type":"object"}}]}}`,
				req.ID,
			)
		case "tools/call":
			_, _ = fmt.Fprintf(
				w,
				`{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"read ok"}]}}`,
				req.ID,
			)
		default:
			t.Errorf("unexpected method %q", req.Method)
		}
	}))
	t.Cleanup(srv.Close)
	t.Cleanup(release)
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	config := fmt.Sprintf(
		`{"mcpServers":{"slow":{"url":"%s/slow",%s},"fast":{"url":"%s/fast","exposure":"direct"},"off":{"enabled":false}}}`,
		srv.URL,
		exposure,
		srv.URL,
	)
	if err := os.WriteFile(path, []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := (Files{Paths: path, Background: true}).OpenSession(ctx, tools.Set{})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Set.Close)
	select {
	case <-started:
	case <-ctx.Done():
		t.Fatal("slow server never started")
	}
	select {
	case <-s.pending["fast"].ready:
	case <-ctx.Done():
		t.Fatal("slow server blocked parallel startup")
	}
	return s, release
}

func TestDirectStartupTimeout(t *testing.T) {
	for _, config := range []string{`"exposure":"direct"`, `"exposure":"deferred","toolExposure":{"read":"direct"}`} {
		t.Run(config, func(t *testing.T) {
			s, release := stagedServer(t, config)
			changed, timeout := s.WaitStartup(t.Context(), time.Millisecond)
			rows := s.Servers()
			if !changed || !timeout || !s.Pending() || len(rows) != 3 || rows[0].State != "connected" ||
				rows[1].State != "disabled" ||
				rows[2].State != "connecting" {
				t.Fatal(rows, changed, timeout)
			}
			if _, again := s.WaitStartup(t.Context(), time.Millisecond); again {
				t.Fatal("second turn waited again")
			}
			release()
			select {
			case <-s.pending["slow"].ready:
			case <-time.After(5 * time.Second):
				t.Fatal("late connection did not settle")
			}
			if !s.PollStartup() || s.Pending() || s.Servers()[2].Tools != 1 || s.PollStartup() {
				t.Fatal(s.Servers())
			}
		})
	}
}

func TestDeferredStartupAndClose(t *testing.T) {
	s, _ := stagedServer(t, `"exposure":"deferred"`)
	if changed, timeout := s.WaitStartup(t.Context(), time.Second); !changed || timeout || !s.Pending() {
		t.Fatal(changed, timeout, s.Servers())
	}
	ready := s.pending["slow"].ready
	s.Set.Close()
	select {
	case <-ready:
	default:
		t.Fatal("worker still running after close")
	}
	if s.Pending() {
		t.Fatal("stale pending connection")
	}
}

func TestDisableWhileConnecting(t *testing.T) {
	s, release := stagedServer(t, `"exposure":"direct"`)
	if err := s.Manage(t.Context(), "disable", "slow", LoginPrompt{}); err != nil {
		t.Fatal(err)
	}
	release()
	s.PollStartup()
	if s.Servers()[2].State != "disabled" || s.Pending() {
		t.Fatal("stale listing reinstated", s.Servers())
	}
}

func TestScriptResolvesPendingServerByName(t *testing.T) {
	for _, script := range []string{
		`return await tools[["mcp","sl"+"ow","read"].join("__")]({})`,
		`return (await describeTool("mcp__sl"+"ow__read")).name`,
		`return (await describeNamespace("sl"+"ow"))[0].name`,
		`return (await searchTools("read")).map(t=>t.name)`,
		`return ALL_TOOLS.map(t=>t.name)`,
		`return Object.keys(tools)`,
	} {
		t.Run(script, func(t *testing.T) {
			s, release := stagedServer(t, `"exposure":"codemode"`)
			s.WaitStartup(t.Context(), time.Second)
			s.Set.Select(nil, nil)
			msg := &agent.Message{Role: "assistant", Content: []agent.Block{{
				Type: "toolCall", Name: "codemode", Arguments: json.RawMessage(`{"code":"return 'slow'"}`),
			}}}
			ctx, cancel := context.WithTimeout(t.Context(), time.Second)
			defer cancel()
			if s.WaitForCalls(ctx, msg) || ctx.Err() != nil {
				t.Fatal("mere text triggered a connection wait")
			}
			lookedUp := false
			scriptTools := codemode.NewLive(s.Set, func(ctx context.Context, name string) bool {
				lookedUp = true
				release()
				return s.ResolveScript(ctx, name)
			})
			data, err := json.Marshal(map[string]string{"code": script})
			if err != nil {
				t.Fatal(err)
			}
			result, err := scriptTools.Execute(t.Context(), "codemode", data)
			if err != nil || !lookedUp ||
				(!strings.Contains(result, "mcp__slow__read") && !strings.Contains(result, `"text":"read ok"`)) {
				t.Fatal(result, err)
			}
			if s.Pending() || !s.PollStartup() || s.PollStartup() {
				t.Fatal("missing or duplicate prompt refresh")
			}
		})
	}
}

func TestScriptStartupRespectsSelectionAndCancellation(t *testing.T) {
	s, release := stagedServer(t, `"exposure":"codemode"`)
	s.WaitStartup(t.Context(), time.Second)
	s.Set.Select(nil, []string{"mcp__slow__*"})
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if s.ResolveScript(ctx, "mcp__fast__read") || ctx.Err() != nil {
		t.Fatal("unrelated connection delayed a script")
	}
	cancel()
	if s.ResolveScript(ctx, "mcp__slow__read") || !s.Pending() {
		t.Fatal("cancelled script disrupted server startup")
	}
	release()
	script := codemode.NewLive(s.Set, s.ResolveScript)
	out, err := script.Execute(
		t.Context(),
		"codemode",
		json.RawMessage(`{"code":"return typeof tools['mcp__slow__read']"}`),
	)
	if err != nil || !strings.HasSuffix(out, "undefined") || s.Pending() {
		t.Fatal(out, err)
	}
}

func TestDeferredDiscoveryDuringStartup(t *testing.T) {
	s, release := stagedServer(t, `"exposure":"deferred"`)
	s.WaitStartup(t.Context(), time.Second)
	lines, script, search := s.Discovery()
	if len(lines) != 1 || lines[0] != "slow (connecting)" || script || !search {
		t.Fatal(lines, script, search)
	}
	call := func(name string) *agent.Message {
		return &agent.Message{Role: "assistant", Content: []agent.Block{{Type: "toolCall", Name: name}}}
	}
	ctx, cancel := context.WithTimeout(t.Context(), time.Second)
	defer cancel()
	if s.WaitForCalls(ctx, call("mcp__fast__read")) || ctx.Err() != nil {
		t.Fatal("unrelated connection delayed a call")
	}
	stopped, abort := context.WithCancel(ctx)
	abort()
	if s.WaitForCalls(stopped, call("tool_search")) || !s.Pending() {
		t.Fatal("cancelled search disrupted background connection")
	}
	release()
	if !s.WaitForCalls(ctx, call("tool_search")) || s.Pending() || !s.Set.HasDeferred() {
		t.Fatal(s.Servers())
	}
	if lines, _, search := s.Discovery(); len(lines) > 0 || search {
		t.Fatal("pending listing survived publication")
	}
}
