package mcp_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/sdk/mcp"
)

func TestStatefulResourceStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	const uri = "file:///one"
	var gets, posts atomic.Int32
	reconnect := make(chan struct{})
	closed := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodDelete:
			close(closed)
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodGet:
			if r.Header.Get("Mcp-Session-Id") != "legacy" || r.Header.Get("Accept") != "text/event-stream" {
				t.Error("wrong stream headers")
			}
			w.Header().Set("Content-Type", "text/event-stream")
			if gets.Add(1) == 1 {
				_, _ = fmt.Fprint(w, `id: first
retry: 1
data: {"method":"notifications/resources/updated","params":{"uri":"file:///ignore"}}

data: {"method":"notifications/resources/updated","params":{"uri":"file:///one"}}

`)
				w.(http.Flusher).Flush()
				select {
				case <-reconnect:
				case <-r.Context().Done():
				}
				return
			}
			if r.Header.Get("Last-Event-ID") != "first" {
				t.Error("lost last event ID")
			}
			w.(http.Flusher).Flush()
			<-r.Context().Done()
			return
		}
		var q request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			return
		}
		switch q.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "legacy")
			_, _ = fmt.Fprintf(
				w,
				`{"id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"resources":{"subscribe":true}}}}`,
				q.ID,
			)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "resources/subscribe":
			posts.Add(1)
			if q.Params.URI != uri {
				t.Error("unexpected subscription")
			}
			_, _ = fmt.Fprintf(w, `{"id":%d,"result":{}}`, q.ID)
		default:
			t.Error(q.Method)
		}
	}))
	defer srv.Close()
	client, err := mcp.Dial(
		ctx,
		mcp.Options{URL: srv.URL, ResourceSubscriptions: []string{uri, uri}, Watch: mcp.Changes{Resources: true}},
	)
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	check := func() {
		t.Helper()
		select {
		case batch := <-client.ResourceUpdates():
			if !slices.Equal(batch, []string{uri}) {
				t.Fatal(batch)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	check()
	close(reconnect)
	check()
	select {
	case dirty := <-client.Changes():
		if dirty != (mcp.Changes{Resources: true}) {
			t.Fatal(dirty)
		}
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	client.Close()
	if posts.Load() != 1 || gets.Load() != 2 {
		t.Fatal("unexpected replay", posts.Load(), gets.Load())
	}
	select {
	case <-closed:
	default:
		t.Fatal("session leak")
	}
}

func TestStatefulSubscriptionDeclined(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var q request
		if err := json.NewDecoder(r.Body).Decode(&q); err != nil {
			t.Error(err)
			return
		}
		if q.Method == "initialize" {
			_, _ = fmt.Fprintf(
				w,
				`{"id":%d,"result":{"protocolVersion":"2025-06-18","capabilities":{"resources":{}}}}`,
				q.ID,
			)
			return
		}
		if q.Method != "notifications/initialized" {
			t.Error(q.Method)
		}
		w.WriteHeader(http.StatusAccepted)
	}))
	defer srv.Close()
	if c, err := mcp.Dial(
		t.Context(),
		mcp.Options{URL: srv.URL, ResourceSubscriptions: []string{"test://one"}},
	); err == nil {
		c.Close()
		t.Fatal("missing server capability was ignored")
	}
}
