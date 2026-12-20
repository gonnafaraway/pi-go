package mcp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"sync/atomic"
	"testing"
	"time"
)

func subscriptionEvent(id int64, method string, accepted bool) object {
	return object{"jsonrpc": "2.0", "method": "notifications/" + method, "params": object{
		"_meta":         object{"io.modelcontextprotocol/subscriptionId": id},
		"notifications": object{"toolsListChanged": accepted},
	}}
}

func discoveryReply() object {
	return object{
		"supportedVersions": []string{statelessVersion},
		"capabilities":      object{"tools": object{"listChanged": true}},
	}
}

func TestSubscriptionAcknowledgement(t *testing.T) {
	p := &server{changed: make(chan struct{}, 1)}
	s := toolSubscription{id: 3, peer: p}
	notify := func(event object) (bool, error) {
		t.Helper()
		raw, err := json.Marshal(event)
		if err != nil {
			t.Fatal(err)
		}
		var msg response
		if err = json.Unmarshal(raw, &msg); err != nil {
			t.Fatal(err)
		}
		return s.receive(msg)
	}
	for _, e := range []object{
		subscriptionEvent(2, "subscriptions/acknowledged", true),
		subscriptionEvent(3, "tools/list_changed", true),
		{"method": "notifications/cancelled", "params": object{"requestId": "2"}},
		{"id": 2, "result": object{}},
	} {
		if end, err := notify(e); end || err != nil || len(p.changed) > 0 || s.acknowledged {
			t.Fatal(end, err)
		}
	}
	if end, err := notify(
		subscriptionEvent(3, "subscriptions/acknowledged", false),
	); !end ||
		!errors.Is(err, errSubscriptionDeclined) {
		t.Fatal(end, err)
	}
}

func TestStatelessHTTPSubscriptionReconnect(t *testing.T) {
	var lists, listens atomic.Int32
	closed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int64
			Method string
			Params struct {
				Notifications struct{ ToolsListChanged bool }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		if r.Header.Get("Mcp-Method") != req.Method {
			t.Error("wrong method header")
		}
		respond := func(result object) {
			_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
		}
		switch req.Method {
		case "server/discover":
			respond(discoveryReply())
		case "tools/list":
			name := fmt.Sprintf("v%d", lists.Add(1))
			respond(object{"tools": []object{{"name": name, "inputSchema": object{"type": "object"}}}})
		case "subscriptions/listen":
			if !req.Params.Notifications.ToolsListChanged {
				t.Error("missing filter")
			}
			n := listens.Add(1)
			w.Header().Set("Content-Type", "text/event-stream")
			send := func(v object) {
				data, _ := json.Marshal(v)
				_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
				w.(http.Flusher).Flush()
			}
			send(subscriptionEvent(req.ID, "subscriptions/acknowledged", true))
			if n == 1 {
				send(subscriptionEvent(req.ID, "tools/list_changed", true))
				send(object{"method": "notifications/cancelled", "params": object{"requestId": fmt.Sprint(req.ID)}})
				return
			}
			// No second list_changed. A successful reopen must refresh
			// changes that occurred in the gap between the two streams.
			<-r.Context().Done()
			if n == 2 {
				close(closed)
			}
		default:
			t.Error(req.Method)
		}
	}))
	t.Cleanup(srv.Close)
	set := liveSet(t, object{"url": srv.URL, "protocol": statelessVersion, "exposure": "direct"})
	waitCatalog(t, set, "mcp__live__v3")
	set.Close()
	if lists.Load() != 3 || listens.Load() != 2 {
		t.Fatal(lists.Load(), listens.Load())
	}
	select {
	case <-closed:
	case <-time.After(3 * time.Second):
		t.Fatal("subscription leaked")
	}
}

func serveSubscriptions() {
	scan := bufio.NewScanner(os.Stdin)
	enc := json.NewEncoder(os.Stdout)
	lists := 0
	for scan.Scan() {
		var req request
		if err := json.Unmarshal(scan.Bytes(), &req); err != nil {
			os.Exit(1)
		}
		var result object
		switch req.Method {
		case "server/discover":
			result = discoveryReply()
		case "tools/list":
			lists++
			result = object{
				"tools": []object{{"name": fmt.Sprintf("v%d", lists), "inputSchema": object{"type": "object"}}},
			}
		case "subscriptions/listen":
			_ = enc.Encode(subscriptionEvent(req.ID, "subscriptions/acknowledged", true))
			_ = enc.Encode(subscriptionEvent(req.ID, "tools/list_changed", true))
			continue
		case "tools/call":
			result = object{"content": []object{{"type": "text", "text": "done"}}}
		default:
			os.Exit(2)
		}
		if err := enc.Encode(object{"id": req.ID, "result": result}); err != nil {
			os.Exit(3)
		}
	}
}

func TestStdioSubscriptionDoesNotBlockCalls(t *testing.T) {
	if os.Getenv("PI_GO_MCP_SUB") == "1" {
		serveSubscriptions()
		return
	}
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	set := liveSet(t, object{
		"command": exe, "args": []string{"-test.run=^TestStdioSubscriptionDoesNotBlockCalls$"},
		"env": object{"PI_GO_MCP_SUB": "1"}, "protocol": statelessVersion, "exposure": "direct",
	})
	waitCatalog(t, set, "mcp__live__v2")
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	if out, err := set.Execute(ctx, "mcp__live__v2", []byte("{}")); err != nil || out != "done" {
		t.Fatal(out, err)
	}
}
