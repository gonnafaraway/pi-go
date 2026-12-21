package roam

import (
	"context"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

type blockedChat struct{ started, stopped chan struct{} }

func (*blockedChat) Models(context.Context) ([]string, error) { return nil, nil }
func (*blockedChat) Sessions(context.Context) (string, []agent.SessionSummary, error) {
	return "", nil, nil
}
func (*blockedChat) Resume(context.Context, string) error { return nil }
func (*blockedChat) History() []agent.Message             { return nil }
func (*blockedChat) Reset() error                         { return nil }
func (c *blockedChat) Prompt(ctx context.Context, _, _ string, _ bool, _ func(agent.Event)) error {
	close(c.started)
	<-ctx.Done()
	close(c.stopped)
	return ctx.Err()
}

func TestCancelActiveRequest(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	chat := &blockedChat{started: make(chan struct{}), stopped: make(chan struct{})}
	s, err := Start(ctx, chat, "", http.NotFoundHandler(), false)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := s.Close(); err != nil {
			t.Error(err)
		}
	}()
	s.ownerMu.Lock()
	s.token = "test"
	s.ownerMu.Unlock()
	send := func(ctx context.Context, path string) *http.Response {
		req, err := http.NewRequestWithContext(ctx, "POST", s.origin+path, strings.NewReader(`{"prompt":"wait"}`))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer test")
		req.Header.Set("Origin", s.origin)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}
	turn, stop := context.WithCancel(ctx)
	defer stop()
	resp := send(turn, "/api/prompt")
	defer func() { _ = resp.Body.Close() }()
	select {
	case <-chat.started:
	case <-ctx.Done():
		t.Fatal("prompt did not start")
	}
	for _, path := range []string{"/api/new", "/api/resume"} {
		busy := send(ctx, path)
		_ = busy.Body.Close()
		if busy.StatusCode != 409 {
			t.Fatalf("concurrent %s returned %d", path, busy.StatusCode)
		}
	}
	stop()
	_, _ = io.Copy(io.Discard, resp.Body)
	select {
	case <-chat.stopped:
	case <-ctx.Done():
		t.Fatal("request cancellation did not reach the model")
	}
}
