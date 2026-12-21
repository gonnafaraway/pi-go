package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestHTTPCancelOneHandlerKeepsStreamRunning(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	released := make(chan struct{})
	delivered := make(chan struct{}, 2)
	var posts atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg response
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
			return
		}
		switch msg.Method {
		case "tools/call":
			w.Header().Set("Content-Type", "text/event-stream")
			_, _ = fmt.Fprint(w, `data: {"id":"ask","method":"prompt","params":{"wait":true}}

data: {"id":4,"method":"prompt","params":{}}

`)
			w.(http.Flusher).Flush()
			select {
			case <-started:
			case <-ctx.Done():
				return
			}
			_, _ = fmt.Fprint(w, `data: {"method":"notifications/cancelled","params":{"requestId":"ask"}}

`)
			w.(http.Flusher).Flush()
			select {
			case <-delivered:
			case <-ctx.Done():
				return
			}
			_, _ = fmt.Fprintf(w, "data: {\"id\":%s,\"result\":{\"done\":true}}\n\n", msg.ID)
		default:
			posts.Add(1)
			if string(msg.ID) != "4" || string(msg.Result) != `{"ok":true}` {
				t.Error("unexpected answer", string(msg.ID), string(msg.Result))
			}
			w.WriteHeader(http.StatusAccepted)
			delivered <- struct{}{}
		}
	}))
	defer srv.Close()

	handler := func(ctx context.Context, params json.RawMessage) (json.RawMessage, error) {
		if string(params) == `{"wait":true}` {
			close(started)
			<-ctx.Done()
			close(released)
			return nil, ctx.Err()
		}
		select {
		case <-released:
			return json.RawMessage(`{"ok":true}`), nil
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	p, err := openServer(
		ctx,
		"test",
		config{URL: srv.URL, callbacks: callbacks{requests: map[string]RequestHandler{"prompt": handler}}},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	var result struct{ Done bool }
	if err = p.request(
		ctx,
		"tools/call",
		object{"name": "test"},
		&result,
	); err != nil || !result.Done ||
		posts.Load() != 1 {
		t.Fatal(result, posts.Load(), err)
	}
}

func TestHTTPAnswerFailureStopsWaitingCall(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var msg response
		if err := json.NewDecoder(r.Body).Decode(&msg); err != nil {
			t.Error(err)
			return
		}
		if msg.Method == "" {
			w.WriteHeader(http.StatusForbidden)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		_, _ = fmt.Fprint(w, `data: {"id":4,"method":"prompt"}

`)
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}))
	defer srv.Close()
	handler := func(context.Context, json.RawMessage) (json.RawMessage, error) { return nil, nil }
	p, err := openServer(
		t.Context(),
		"test",
		config{URL: srv.URL, Timeout: 3, callbacks: callbacks{requests: map[string]RequestHandler{"prompt": handler}}},
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	defer p.close()
	var result json.RawMessage
	if err = p.request(
		t.Context(),
		"tools/call",
		nil,
		&result,
	); err == nil ||
		err.Error() != "MCP reply: HTTP 403 Forbidden" {
		t.Fatal(err)
	}
}
