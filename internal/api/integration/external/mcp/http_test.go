package mcp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
)

func TestHTTPServer(t *testing.T) {
	var closed atomic.Bool
	t.Setenv("PI_TEST_HEADER", "example")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer example" {
			t.Error("wrong header")
		}
		if r.Method == http.MethodDelete {
			closed.Store(true)
			w.WriteHeader(204)
			return
		}
		var req struct {
			ID     int
			Method string
			Params struct{ Cursor, URI string }
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if req.Method != "initialize" &&
			(r.Header.Get("Mcp-Session-Id") != "sid" || r.Header.Get("Mcp-Protocol-Version") != "2025-06-18") {
			t.Error("lost session")
		}
		var result any
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sid")
			result = object{
				"protocolVersion": "2025-06-18",
				"capabilities":    object{"tools": object{}, "resources": object{}},
			}
		case "notifications/initialized":
			w.WriteHeader(202)
			return
		case "tools/list":
			result = object{"tools": []object{{"name": "test", "inputSchema": object{"type": "object"}}}}
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
			_, _ = fmt.Fprintf(
				w,
				"data: {\"method\":\"notifications/message\"}\n\ndata: {\"id\":%d,\"result\":{\"content\":[{\"type\":\"text\",\"text\":\"ok\"}]}}\n\n",
				req.ID,
			)
			return
		case "resources/list":
			page := object{"resources": []object{{"uri": "test://" + req.Params.Cursor}}}
			if req.Params.Cursor == "" {
				page["nextCursor"] = "page2"
			}
			result = page
		case "resources/read":
			result = object{"contents": []object{{"text": req.Params.URI}}}
			if req.Params.URI == "test://image" {
				result = object{
					"contents": []object{{"text": "caption"}, {"mimeType": "image/png", "blob": sampleImage}},
				}
			}
		default:
			t.Error(req.Method)
		}
		_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer srv.Close()
	path := filepath.Join(t.TempDir(), "mcp.json")
	data, err := json.Marshal(
		object{
			"mcpServers": object{
				"docs": object{"url": srv.URL, "headers": object{"Authorization": "Bearer ${PI_TEST_HEADER}"}},
			},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	local, err := tools.New("", "")
	if err != nil {
		t.Fatal(err)
	}
	set, err := (Files{Paths: path}).Connect(t.Context(), local)
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct{ name, args, want string }{
		{"list_mcp_resources", "{}", "test://page2"},
		{"read_mcp_resource", `{"server":"docs","uri":"test://read"}`, "test://read"},
		{"mcp__docs__test", "{}", "ok"},
	} {
		got, err := set.Execute(t.Context(), tt.name, json.RawMessage(tt.args))
		if err != nil || !strings.Contains(got, tt.want) {
			t.Errorf("%s: %s %v", tt.name, got, err)
		}
	}
	blocks, err := set.ExecuteContent(
		t.Context(),
		"read_mcp_resource",
		json.RawMessage(`{"server":"docs","uri":"test://image"}`),
	)
	if err != nil || len(blocks) != 2 || blocks[0].Text != "caption" || blocks[1].Type != "image" {
		t.Fatal(blocks, err)
	}
	set.Select(nil, []string{"*mcp*"})
	for _, name := range []string{"read_mcp_resource", "list_mcp_resources", "mcp__docs__test"} {
		if _, err := set.Execute(
			t.Context(),
			name,
			json.RawMessage(`{"server":"docs","uri":"test://read"}`),
		); err == nil {
			t.Errorf("%s still callable", name)
		}
	}
	set.Close()
	if !closed.Load() {
		t.Fatal("remote session leaked")
	}
}
