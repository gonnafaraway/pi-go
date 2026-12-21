package durable_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type blocked struct{ start chan struct{} }

func (b blocked) Complete(ctx context.Context, _ []pi.Message, _ []pi.Tool, _ func(string)) (pi.Message, error) {
	close(b.start)
	<-ctx.Done()
	return pi.Message{}, ctx.Err()
}

func TestModelRestartLimit(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.sqlite")
	for n := range 2 {
		b := blocked{make(chan struct{})}
		h := open(t, path, durable.Options{Model: b, RestartLimit: 2})
		if n == 0 {
			if _, err := h.Root().Submit(durable.Input{Text: "test", RequestID: "fixed"}); err != nil {
				t.Fatal(err)
			}
		} else if err := h.Resume(); err != nil {
			t.Fatal(err)
		}
		select {
		case <-b.start:
		case <-time.After(5 * time.Second):
			t.Fatal("model not started")
		}
		if err := h.Close(); err != nil {
			t.Fatal(err)
		}
	}
	h := open(t, path, durable.Options{Model: new(fixture), RestartLimit: 2})
	result, err := h.Root().Submission("fixed").Wait(t.Context())
	if err != nil || result.Reason != "restart_limit" || result.Status != "unanswered" {
		t.Fatal(result, err)
	}
}

func TestReadOnlyWatchAndReset(t *testing.T) {
	for _, ext := range []string{".jsonl", ".sqlite"} {
		path := filepath.Join(t.TempDir(), "watch"+ext)
		h := open(t, path, durable.Options{Model: new(fixture)})
		reader := open(t, path, durable.Options{ReadOnly: true})
		view, err := reader.Root().View()
		if err != nil {
			t.Fatal(err)
		}
		sub, err := h.Root().Submit(durable.Input{Text: "hi"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err = sub.Wait(t.Context()); err != nil {
			t.Fatal(err)
		}
		if err = h.Root().Reset(); err != nil {
			t.Fatal(err)
		}
		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		after, err := reader.Root().Watch(ctx, view.Revision)
		cancel()
		if err != nil || after.ContextStart != 2 || len(after.Messages) != 2 {
			t.Fatal(after, err)
		}
	}
}
