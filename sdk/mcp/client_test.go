package mcp_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/sdk/mcp"
)

type object = map[string]any

type request struct {
	ID     int64
	Method string
	Params struct {
		Cursor, Name, URI string
		Notifications     mcp.Changes
		Arguments         map[string]any
		Meta              map[string]any `json:"_meta"`
	}
}

const revision = "2026-07-28"

func TestPromptResourceDiscoveryAndWatch(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var lists atomic.Int32
	stopped := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req request
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if r.Header.Get("Mcp-Method") != req.Method || r.Header.Get("X-Literal") != "$TEST_TOKEN" {
			t.Error("request headers changed")
		}
		if caps, _ := req.Params.Meta["io.modelcontextprotocol/clientCapabilities"].(object); caps["roots"] != nil {
			t.Error("shared roots by default")
		}
		result := object{}
		switch req.Method {
		case "server/discover":
			result = object{
				"supportedVersions": []string{revision},
				"capabilities": object{
					"resources": object{"listChanged": true},
					"prompts":   object{"listChanged": true},
				},
			}
		case "subscriptions/listen":
			watch := req.Params.Notifications
			if !watch.Prompts || !watch.Resources || !watch.Tools {
				t.Error("missing filters")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			notify := func(id int64, method string) {
				msg := object{"jsonrpc": "2.0", "method": "notifications/" + method, "params": object{
					"_meta":         object{"io.modelcontextprotocol/subscriptionId": id},
					"notifications": object{"promptsListChanged": true, "resourcesListChanged": true},
				}}
				data, _ := json.Marshal(msg)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
				w.(http.Flusher).Flush()
			}
			notify(req.ID, "tools/list_changed")
			notify(req.ID, "subscriptions/acknowledged")
			notify(req.ID, "tools/list_changed")
			notify(req.ID+1, "resources/list_changed")
			notify(req.ID, "prompts/list_changed")
			notify(req.ID, "resources/list_changed")
			<-r.Context().Done()
			close(stopped)
			return
		case "resources/list":
			page := lists.Add(1)
			if req.Params.Cursor == "" {
				result = object{"resources": []object{{"uri": "test://one", "name": "one"}}, "nextCursor": "p2"}
			} else {
				if req.Params.Cursor != "p2" {
					t.Error("wrong cursor")
				}
				result = object{"resources": []object{{"uri": "test://two", "name": "two", "size": 12}}}
				if page > 2 {
					result["nextCursor"] = "p2"
				}
			}
		case "resources/templates/list":
			result = object{"resourceTemplates": []object{{"name": "doc", "uriTemplate": "test://{id}"}}}
		case "resources/read":
			if req.Params.URI != "test://one" || r.Header.Get("Mcp-Name") != "test://one" {
				t.Error("wrong resource")
			}
			result = object{"contents": []object{{"uri": "test://one", "blob": "AQID"}}}
		case "prompts/list":
			result = object{
				"prompts": []object{{"name": "summary", "arguments": []object{{"name": "title", "required": true}}}},
			}
		case "prompts/get":
			if req.Params.Name != "summary" || req.Params.Arguments["title"] != "example" ||
				r.Header.Get("Mcp-Name") != "summary" {
				t.Error("wrong prompt")
			}
			result = object{
				"messages": []object{{"role": "user", "content": object{"type": "text", "text": "prompt text"}}},
			}
		default:
			t.Error("unexpected request", req.Method)
		}
		_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
	}))
	defer srv.Close()
	client, err := mcp.Dial(ctx, mcp.Options{
		URL: srv.URL, Protocol: revision, Headers: map[string]string{"X-Literal": "$TEST_TOKEN"},
		Watch: mcp.Changes{Tools: true, Prompts: true, Resources: true},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	var prompts, resources bool
	for !prompts || !resources {
		select {
		case event, ok := <-client.Changes():
			if !ok || event.Tools {
				t.Fatal("unacknowledged list", event)
			}
			prompts = prompts || event.Prompts
			resources = resources || event.Resources
		case <-ctx.Done():
			t.Fatal("did not receive notifications")
		}
	}
	items, err := client.ListResources(ctx)
	if err != nil || len(items) != 2 || items[1].Size == nil || *items[1].Size != 12 {
		t.Fatal(items, err)
	}
	if partial, err := client.ListResources(ctx); err == nil || partial != nil {
		t.Fatal("accepted repeated cursor")
	}
	templates, err := client.ListResourceTemplates(ctx)
	if err != nil || len(templates) != 1 || templates[0].URITemplate != "test://{id}" {
		t.Fatal(templates, err)
	}
	data, err := client.ReadResource(ctx, "test://one")
	if err != nil || !strings.Contains(string(data), "AQID") {
		t.Fatal(string(data), err)
	}
	list, err := client.ListPrompts(ctx)
	if err != nil || len(list) != 1 || len(list[0].Arguments) != 1 || !list[0].Arguments[0].Required {
		t.Fatal(list, err)
	}
	data, err = client.GetPrompt(ctx, list[0].Name, map[string]string{"title": "example"})
	if err != nil || !strings.Contains(string(data), "prompt text") {
		t.Fatal(string(data), err)
	}
	client.Close()
	select {
	case <-stopped:
	case <-ctx.Done():
		t.Fatal("subscription leaked")
	}
	if _, ok := <-client.Changes(); ok {
		t.Fatal("unexpected notification after close")
	}
	if _, err := client.ListPrompts(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal("closed connection still usable", err)
	}
}

func TestHeaderMismatchRebindsOnlyOnce(t *testing.T) {
	for _, code := range []int{-32020, -32603} {
		var calls, lists atomic.Int32
		server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			var req request
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				t.Error(err)
				return
			}
			reply := object{"jsonrpc": "2.0", "id": req.ID}
			switch req.Method {
			case "server/discover":
				reply["result"] = object{
					"supportedVersions": []string{revision},
					"capabilities":      object{"tools": object{}},
				}
			case "tools/list":
				name := fmt.Sprintf("Tag%d", lists.Add(1))
				reply["result"] = object{
					"tools": []object{
						{
							"name": "example",
							"inputSchema": object{
								"type":       "object",
								"properties": object{"value": object{"type": "integer", "x-mcp-header": name}},
							},
						},
					},
				}
			case "tools/call":
				n := calls.Add(1)
				if r.Header.Get(fmt.Sprintf("Mcp-Param-Tag%d", n)) != "42" {
					t.Error("missing updated header")
				}
				reply["error"] = object{"code": code, "message": "rejected"}
			default:
				t.Error(req.Method)
			}
			_ = json.NewEncoder(w).Encode(reply)
		}))
		c, err := mcp.Dial(t.Context(), mcp.Options{URL: server.URL, Protocol: revision})
		if err != nil {
			t.Fatal(err)
		}
		tools, err := c.ListTools(t.Context())
		if err != nil || len(tools) != 1 {
			t.Fatal(tools, err)
		}
		_, err = c.CallTool(t.Context(), tools[0].Name, object{"value": 42})
		c.Close()
		server.Close()
		want := int32(1)
		if code == -32020 {
			want = 2
		}
		if err == nil || lists.Load() != want || calls.Load() != want {
			t.Fatal(code, lists.Load(), calls.Load(), err)
		}
	}
}
