package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestResumeResponseWithoutReplayingTool(t *testing.T) {
	var calls, gets atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Mcp-Session-Id") != "sid" || r.Header.Get("Authorization") != "Bearer test" {
			t.Error("session metadata missing")
		}
		w.Header().Set("Content-Type", "text/event-stream; charset=utf-8")
		if r.Method == http.MethodPost {
			calls.Add(1)
			_, _ = fmt.Fprint(w, "retry: 0\nid: first\n\nevent: ignored\ndata: {\"id\":7,\"result\":42}\n\n")
			return
		}
		if r.Method != http.MethodGet || r.Header.Get("Accept") != "text/event-stream" {
			t.Error("invalid resume")
		}
		n := gets.Add(1)
		id := r.Header.Get("Last-Event-ID")
		if n == 1 {
			w.WriteHeader(503)
			return
		}
		if n == 2 {
			if id != "first" {
				t.Error(id)
			}
			_, _ = fmt.Fprint(w, "id: second\ndata: {\"method\":\"notifications/progress\"}\n\n")
			return
		}
		if id != "second" {
			t.Error(id)
		}
		_, _ = fmt.Fprint(w, "data: {\"id\":\"7\",\ndata: \"result\":{\"ok\":true}}\n\n")
	}))
	defer srv.Close()
	client, err := newRemote(config{URL: srv.URL, Headers: map[string]string{"Authorization": "Bearer test"}})
	if err != nil {
		t.Fatal(err)
	}
	client.version = "2025-06-18"
	client.session = "sid"
	var got struct{ OK bool }
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	err = client.send(ctx, &request{Version: "2.0", Method: "tools/call", ID: 7}, &got)
	if err != nil || !got.OK || calls.Load() != 1 || gets.Load() != 3 {
		t.Fatal(err, got, calls.Load(), gets.Load())
	}
}

func TestStreamReconnectBoundaries(t *testing.T) {
	for _, tc := range []struct {
		name, version, body string
		status, wantGET     int
	}{
		{"no cursor", "2025-06-18", "data: {}\n\n", 200, 0},
		{"stateless", statelessVersion, "id: 5\nretry: 0\n\n", 200, 0},
		{"expired", "2025-06-18", "id: 5\nretry: 0\n\n", 404, 1},
		{"denied", "2025-06-18", "id: 5\nretry: 0\n\n", 401, 1},
		{"bounded", "2025-06-18", "id: 5\nretry: 0\n\n", 503, 5},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var gets atomic.Int32
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				if r.Method == http.MethodGet {
					gets.Add(1)
					w.WriteHeader(tc.status)
					return
				}
				w.Header().Set("Content-Type", "text/event-stream")
				_, _ = io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			client, err := newRemote(config{URL: srv.URL})
			if err != nil {
				t.Fatal(err)
			}
			client.version = tc.version
			var raw json.RawMessage
			err = client.send(t.Context(), &request{ID: 1, Method: "tools/list"}, &raw)
			if err == nil || int(gets.Load()) != tc.wantGET {
				t.Fatal(err, gets.Load())
			}
		})
	}
}

func TestCancelDuringReconnectWait(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	client, err := newRemote(config{URL: "https://example.invalid"})
	if err != nil {
		t.Fatal(err)
	}
	resp := &http.Response{Body: io.NopCloser(strings.NewReader("id: 3\nretry: 60000\n\n"))}
	if err = client.readStream(ctx, resp, &request{ID: 1}, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}
