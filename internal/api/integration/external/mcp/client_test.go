package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestStatefulPromptNotificationOverStdio(t *testing.T) {
	if os.Getenv("PI_GO_MCP_PROMPT") == "1" {
		scan := bufio.NewScanner(os.Stdin)
		enc := json.NewEncoder(os.Stdout)
		for scan.Scan() {
			var req request
			if json.Unmarshal(scan.Bytes(), &req) != nil {
				os.Exit(1)
			}
			switch req.Method {
			case "initialize":
				_ = enc.Encode(
					object{
						"id":     req.ID,
						"result": object{"protocolVersion": "2025-06-18", "capabilities": object{"prompts": object{}}},
					},
				)
			case "notifications/initialized":
				_ = enc.Encode(object{"method": "notifications/resources/list_changed"})
				_ = enc.Encode(object{"method": "notifications/prompts/list_changed"})
			case "prompts/list":
				_ = enc.Encode(object{"id": req.ID, "result": object{"prompts": []object{{"name": "test"}}}})
			default:
				os.Exit(2)
			}
		}
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 6*time.Second)
	defer cancel()
	client, err := Dial(
		ctx,
		Options{
			Command: exe,
			Args:    []string{"-test.run=^TestStatefulPromptNotificationOverStdio$"},
			Env:     map[string]string{"PI_GO_MCP_PROMPT": "1"},
			Watch:   Changes{Prompts: true},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	select {
	case got := <-client.Changes():
		if got != (Changes{Prompts: true}) {
			t.Fatal(got)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	prompts, err := client.ListPrompts(ctx)
	if err != nil || len(prompts) != 1 || prompts[0].Name != "test" {
		t.Fatal(prompts, err)
	}
}

func TestHeaderMismatchRefreshesBinding(t *testing.T) {
	for _, removed := range []bool{false, true} {
		t.Run(fmt.Sprintf("removed-%v", removed), func(t *testing.T) {
			var lists, calls atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				var req request
				if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
					t.Error(err)
					return
				}
				reply := object{"id": req.ID}
				switch req.Method {
				case "server/discover":
					reply["result"] = object{
						"supportedVersions": []string{statelessVersion},
						"capabilities":      object{"tools": object{}},
					}
				case "tools/list":
					n := lists.Add(1)
					name := "read"
					if removed && n > 1 {
						name = "other"
					}
					schema := object{
						"type":       "object",
						"properties": object{"key": object{"type": "string", "x-mcp-header": fmt.Sprintf("Key%d", n)}},
					}
					reply["result"] = object{"tools": []object{{"name": name, "inputSchema": schema}}}
				case "tools/call":
					n := calls.Add(1)
					if n > 2 || r.Header.Get(fmt.Sprintf("Mcp-Param-Key%d", n)) != "fixture" {
						t.Error("wrong header binding")
					}
					if n == 1 {
						reply["error"] = object{"code": -32020, "message": "mismatch"}
					} else {
						reply["result"] = object{"content": []object{{"type": "text", "text": "done"}}}
					}
				default:
					t.Error(req.Method)
				}
				_ = json.NewEncoder(w).Encode(reply)
			}))
			defer srv.Close()
			set := liveSet(t, object{"url": srv.URL, "protocol": statelessVersion, "exposure": "direct"})
			defer set.Close()
			result, err := set.Execute(t.Context(), "mcp__live__read", json.RawMessage(`{"key":"fixture"}`))
			if lists.Load() != 2 {
				t.Fatal("expected one new listing")
			}
			if removed {
				if err == nil || !strings.Contains(err.Error(), "changed") || calls.Load() != 1 {
					t.Fatal("replayed removed tool", err)
				}
			} else if err != nil || result != "done" || calls.Load() != 2 {
				t.Fatal("schema retry failed", err, result)
			}
		})
	}
}

func TestCoalesceIndependentChanges(t *testing.T) {
	q := changeQueue{updates: make(chan Changes, 1), want: Changes{Tools: true, Prompts: true, Resources: true}}
	q.publish(Changes{Prompts: true})
	q.publish(Changes{Tools: true})
	q.publish(Changes{Resources: true})
	if got := <-q.updates; got != q.want {
		t.Fatal(got)
	}
}
