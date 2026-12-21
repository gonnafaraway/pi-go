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

func TestResourceUpdatesAcrossReconnect(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	var streams atomic.Int32
	resume := make(chan struct{})
	const first, second, declined, extra = "test://first", "test://second", "test://declined", "test://extra"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			ID     int64
			Method string
			Params struct {
				Notifications struct{ ResourceSubscriptions []string }
			}
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			t.Error(err)
			return
		}
		switch req.Method {
		case "server/discover":
			result := object{
				"supportedVersions": []string{revision},
				"capabilities":      object{"resources": object{"subscribe": true}},
			}
			_ = json.NewEncoder(w).Encode(object{"jsonrpc": "2.0", "id": req.ID, "result": result})
		case "subscriptions/listen":
			if !slices.Equal(req.Params.Notifications.ResourceSubscriptions, []string{first, second, declined}) {
				t.Error(req.Params)
			}
			w.Header().Set("Content-Type", "text/event-stream")
			n := streams.Add(1)
			send := func(id int64, method, uri string) {
				params := object{"_meta": object{"io.modelcontextprotocol/subscriptionId": id}}
				if uri != "" {
					params["uri"] = uri
				} else {
					params["notifications"] = object{"resourceSubscriptions": []string{second, extra, first}}
				}
				data, _ := json.Marshal(object{"jsonrpc": "2.0", "method": "notifications/" + method, "params": params})
				_, _ = fmt.Fprintf(w, "data: %s\n\n", data)
				w.(http.Flusher).Flush()
			}
			send(req.ID, "resources/updated", first)
			send(req.ID, "subscriptions/acknowledged", "")
			if n == 1 {
				send(req.ID, "resources/updated", declined)
				send(req.ID, "resources/updated", extra)
				send(req.ID+1, "resources/updated", first)
				send(req.ID, "resources/updated", second)
				select {
				case <-resume:
				case <-r.Context().Done():
				}
				return
			}
			<-r.Context().Done()
		default:
			t.Error(req.Method)
		}
	}))
	defer srv.Close()
	uris := []string{first, second, declined, first}
	client, err := mcp.Dial(ctx, mcp.Options{URL: srv.URL, Protocol: revision, ResourceSubscriptions: uris})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()
	uris[0] = "changed by caller"
	for i, want := range [][]string{{second}, {first, second}} {
		select {
		case got := <-client.ResourceUpdates():
			if !slices.Equal(got, want) {
				t.Fatalf("batch %d: %v", i, got)
			}
			got[0] = "changed by receiver"
			if i == 0 {
				close(resume)
			}
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	client.Close()
	if _, ok := <-client.ResourceUpdates(); ok || streams.Load() != 2 {
		t.Fatal("subscription leaked", streams.Load())
	}
}
