package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/api/service/toolsearch"
)

func liveSet(t *testing.T, server object) *Set {
	t.Helper()
	data, err := json.Marshal(object{"mcpServers": object{"live": server}})
	if err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(t.TempDir(), "mcp.json")
	if err = os.WriteFile(file, data, 0o600); err != nil {
		t.Fatal(err)
	}
	local, err := tools.New("read", "")
	if err != nil {
		t.Fatal(err)
	}
	s, err := (Files{Paths: file}).Connect(t.Context(), local)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func hasTool(defs []agent.Tool, name string) bool {
	return slices.ContainsFunc(defs, func(t agent.Tool) bool { return t.Name == name })
}

func waitCatalog(t *testing.T, s *Set, name string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	for !hasTool(s.Definitions(), name) {
		select {
		case <-ctx.Done():
			t.Fatalf("missing %s in %v", name, s.Definitions())
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func stdioCatalog() {
	enc := json.NewEncoder(os.Stdout)
	scan := bufio.NewScanner(os.Stdin)
	version := 0
	for scan.Scan() {
		var req struct {
			ID     int
			Method string
		}
		if err := json.Unmarshal(scan.Bytes(), &req); err != nil {
			os.Exit(1)
		}
		var result object
		switch req.Method {
		case "initialize":
			result = object{
				"protocolVersion": "2025-06-18",
				"capabilities":    object{"tools": object{"listChanged": true}},
			}
		case "notifications/initialized":
			continue
		case "tools/list":
			version++
			result = object{
				"tools": []object{{"name": fmt.Sprintf("v%d", version), "inputSchema": object{"type": "object"}}},
			}
		case "tools/call":
			result = object{"content": []object{{"type": "text", "text": "current"}}}
		default:
			os.Exit(2)
		}
		if err := enc.Encode(object{"id": req.ID, "result": result}); err != nil {
			os.Exit(3)
		}
		if req.Method == "tools/list" && version == 1 {
			if err := enc.Encode(object{"method": "notifications/tools/list_changed"}); err != nil {
				os.Exit(4)
			}
		}
	}
}

func TestIdleStdioCatalog(t *testing.T) {
	if os.Getenv("PI_GO_MCP_IDLE") == "1" {
		stdioCatalog()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	s := liveSet(t, object{
		"command": exe, "args": []string{"-test.run=^TestIdleStdioCatalog$"},
		"env": object{"PI_GO_MCP_IDLE": "1"}, "exposure": "direct",
	})
	// No request is sent between discovery and the notification.
	waitCatalog(t, s, "mcp__live__v2")
	if hasTool(s.Definitions(), "mcp__live__v1") {
		t.Fatal("retained old tool")
	}
	if out, err := s.Execute(t.Context(), "mcp__live__v2", []byte("{}")); err != nil || out != "current" {
		t.Fatal(out, err)
	}
}

func TestCatalogChangeAcrossSSEAndExtensionLayers(t *testing.T) {
	var generation atomic.Int32
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			w.WriteHeader(http.StatusMethodNotAllowed)
			return
		}
		var req struct {
			ID     int
			Method string
			Params struct{ Cursor, Name string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		reply := func(result object) {
			if err := json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result}); err != nil {
				t.Error(err)
			}
		}
		switch req.Method {
		case "initialize":
			reply(object{"protocolVersion": "2025-06-18", "capabilities": object{"tools": object{"listChanged": true}}})
		case "notifications/initialized":
			w.WriteHeader(202)
		case "tools/list":
			switch generation.Load() {
			case 0:
				reply(object{"tools": []object{{"name": "original"}}})
			case 1:
				if req.Params.Cursor == "" {
					reply(object{"tools": []object{{"name": "find_item"}, {"name": "ignored"}}, "nextCursor": "two"})
				} else {
					reply(object{"tools": []object{{"name": "now"}, {"name": "secret"}}})
				}
			case 2:
				reply(object{"tools": []object{{"name": "bad-name"}, {"name": "bad_name"}}})
			case 3:
				reply(object{"tools": []object{{"name": "partial"}}, "nextCursor": "again"})
			case 4:
				reply(object{"tools": []object{}})
			}
		case "tools/call":
			calls.Add(1)
			if req.Params.Name != "original" {
				t.Error(req.Params.Name)
			}
			generation.Store(1)
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprintf(
				w,
				"data: {\"method\":\"notifications/tools/list_changed\"}\n\ndata: {\"id\":%d,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}\n\n",
				req.ID,
			)
		default:
			t.Error(req.Method)
		}
	}))
	t.Cleanup(srv.Close)
	s := liveSet(
		t,
		object{
			"url":          srv.URL,
			"exposure":     "direct",
			"toolExposure": object{"find_item": "deferred", "secret": "hidden"},
		},
	)
	s.Select([]string{"mcp__live__*"}, []string{"*__ignored"})
	old := s.Definitions()
	base, err := extensions.New(t.Context(), s, nil, false, "")
	if err != nil {
		t.Fatal(err)
	}
	active := toolsearch.NewLive(base, s, false, true)
	if out, err := active.Execute(t.Context(), "mcp__live__original", []byte("{}")); err != nil || out != "ok" {
		t.Fatal(out, err)
	}
	waitCatalog(t, s, "mcp__live__now")
	if !hasTool(old, "mcp__live__original") || calls.Load() != 1 {
		t.Fatal("original definition changed or call replayed")
	}
	defs := active.Definitions()
	for _, key := range []string{"original", "secret", "ignored", "find_item"} {
		if hasTool(defs, "mcp__live__"+key) {
			t.Fatal(key, defs)
		}
	}
	if !hasTool(defs, "tool_search") || !hasTool(defs, "mcp__live__now") {
		t.Fatal(defs)
	}
	if _, err := active.Execute(t.Context(), "mcp__live__find_item", []byte("{}")); err == nil {
		t.Fatal("deferred call allowed")
	}
	out, err := active.Execute(t.Context(), "tool_search", []byte(`{"query":"find_item"}`))
	if err != nil || !strings.Contains(out, "mcp__live__find_item") ||
		!hasTool(active.Definitions(), "mcp__live__find_item") {
		t.Fatal(out, err)
	}
	for _, n := range []int32{2, 3} {
		generation.Store(n)
		if err := s.refresh(t.Context(), s.servers[0]); err == nil {
			t.Fatal("invalid catalog accepted")
		}
		if !hasTool(s.Definitions(), "mcp__live__now") || hasTool(s.Definitions(), "mcp__live__partial") {
			t.Fatal("failed refresh changed definitions")
		}
	}
	generation.Store(4)
	if err := s.refresh(t.Context(), s.servers[0]); err != nil {
		t.Fatal(err)
	}
	if defs := active.Definitions(); len(defs) != 1 || defs[0].Name != "read" {
		t.Fatal(defs)
	}
}
