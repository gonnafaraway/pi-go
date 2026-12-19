package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"testing"
	"testing/synctest"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Make progress across an entire HTTP response while the test clock advances
// deterministically. No sockets or wall-clock sleeps are involved.
type progressTransport struct {
	update string
}

func (p progressTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	defer func() { _ = req.Body.Close() }()
	var call request
	if err := json.NewDecoder(req.Body).Decode(&call); err != nil {
		return nil, err
	}
	reader, writer := io.Pipe()
	stop := context.AfterFunc(req.Context(), func() { _ = writer.CloseWithError(req.Context().Err()) })
	go func() {
		defer stop()
		defer func() { _ = writer.Close() }()
		for range 2 {
			select {
			case <-time.After(600 * time.Millisecond):
			case <-req.Context().Done():
				return
			}
			if _, err := fmt.Fprintf(writer, "data: %s\n\n", p.update); err != nil {
				return
			}
		}
		_, _ = fmt.Fprintf(writer, `data: {"jsonrpc":"2.0","id":"%d","result":{"ok":true}}`+"\n\n", call.ID)
	}()
	return &http.Response{
		StatusCode: 200,
		Header:     http.Header{"Content-Type": {"text/event-stream"}},
		Body:       reader,
	}, nil
}

func TestMCPProgress(t *testing.T) {
	for _, tc := range []struct {
		name, update string
		parent       time.Duration
		want         error
	}{
		{"matching token", `{"progressToken":1,"progress":0}`, 2 * time.Second, nil},
		{"string token", `{"progressToken":"1","progress":2.5}`, 2 * time.Second, nil},
		{"wrong token", `{"progressToken":2,"progress":1}`, 2 * time.Second, context.DeadlineExceeded},
		{"padded token", `{"progressToken":"01","progress":1}`, 2 * time.Second, context.DeadlineExceeded},
		{"missing value", `{"progressToken":1}`, 2 * time.Second, context.DeadlineExceeded},
		{"invalid value", `{"progressToken":1,"progress":"done"}`, 2 * time.Second, context.DeadlineExceeded},
		{"caller deadline", `{"progressToken":1,"progress":1}`, 900 * time.Millisecond, context.DeadlineExceeded},
	} {
		t.Run(tc.name, func(t *testing.T) {
			synctest.Test(t, func(t *testing.T) {
				ctx, cancel := context.WithTimeout(t.Context(), tc.parent)
				defer cancel()
				remote, err := newRemote(config{URL: "https://example.invalid/mcp"})
				if err != nil {
					t.Fatal(err)
				}
				remote.client.Transport = progressTransport{
					`{"jsonrpc":"2.0","method":"notifications/progress","params":` + tc.update + "}",
				}
				var updates []string
				ctx = agent.WithProgress(
					ctx,
					func(update agent.ToolUpdate) { updates = append(updates, update.Content[0].Text) },
				)
				srv := server{remote: remote, timeout: time.Second}
				var result struct{ OK bool }
				err = srv.request(ctx, "tools/call", object{"name": "work"}, &result)
				if tc.want == nil && len(updates) != 2 ||
					tc.want != nil && tc.parent > time.Second && len(updates) > 0 {
					t.Fatal(updates)
				}
				if !errors.Is(err, tc.want) || result.OK != (tc.want == nil) {
					t.Fatal(result, err)
				}
			})
		})
	}
}

func TestProgressLabel(t *testing.T) {
	var labels []string
	ctx := agent.WithProgress(
		t.Context(),
		func(update agent.ToolUpdate) { labels = append(labels, update.Content[0].Text) },
	)
	call := request{ID: 5}
	call.progress(ctx, json.RawMessage(`{"progressToken":5,"progress":2,"total":3}`))
	call.progress(ctx, json.RawMessage(`{"progressToken":"5","progress":3,"total":3,"message":"Ready"}`))
	if len(labels) != 2 || labels[0] != "Progress 2/3" || labels[1] != "Ready" {
		t.Fatal(labels)
	}
}

func TestStdioQueuedCancellation(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		srv := server{stdioSlot: make(chan struct{}, 1)}
		srv.stdioSlot <- struct{}{}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		err := srv.request(ctx, "tools/call", nil, nil)
		if !errors.Is(err, context.DeadlineExceeded) || len(srv.stdioSlot) != 1 {
			t.Fatal(err)
		}
	})
}
