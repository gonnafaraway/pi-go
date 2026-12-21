package durable_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type fixture struct {
	started  chan struct{}
	proceed  chan struct{}
	calls    atomic.Int32
	requests atomic.Int32
}

func (f *fixture) Definitions() []pi.Tool { return []pi.Tool{{Name: "write"}} }
func (f *fixture) Execute(ctx context.Context, _ string, _ json.RawMessage) (string, error) {
	if f.calls.Add(1) == 1 && f.started != nil {
		close(f.started)
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-f.proceed:
		}
	}
	return "written", nil
}

func (f *fixture) Complete(_ context.Context, m []pi.Message, _ []pi.Tool, _ func(string)) (pi.Message, error) {
	f.requests.Add(1)
	last := m[len(m)-1]
	if last.Role == "user" && last.Content[0].Text == "run" {
		return pi.Message{
			Content: []pi.Block{{Type: "toolCall", ID: "one", Name: "write", Arguments: json.RawMessage("{}")}},
		}, nil
	}
	return pi.Message{
		Content: []pi.Block{{Type: "text", Text: "answer"}},
		Usage:   &pi.Usage{Input: 2, Output: 1, TotalTokens: 3},
	}, nil
}

func open(t *testing.T, path string, opts durable.Options) *durable.Harness {
	t.Helper()
	h, err := durable.Open(path, opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := h.Close(); err != nil {
			t.Error(err)
		}
	})
	return h
}

func TestInterruptedTool(t *testing.T) {
	for _, ext := range []string{".jsonl", ".sqlite"} {
		for _, safe := range []bool{false, true} {
			path := filepath.Join(t.TempDir(), "state"+ext)
			f := &fixture{started: make(chan struct{})}
			opts := durable.Options{
				Model:      f,
				Tools:      f,
				ReplaySafe: func(name string) bool { return safe && name == "write" },
			}
			h := open(t, path, opts)
			if _, err := durable.Open(path, opts); !errors.Is(err, durable.ErrBusy) {
				t.Fatal("second writer", err)
			}
			sub, err := h.Root().Submit(durable.Input{Text: "run", RequestID: "fixed"})
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-f.started:
			case <-time.After(5 * time.Second):
				t.Fatal("tool not started")
			}
			reader := open(t, path, durable.Options{ReadOnly: true})
			view, err := reader.Root().View()
			if err != nil || len(view.Messages) != 2 || view.Results[sub.ID()].Status != "pending" {
				t.Fatal(view, err)
			}
			if err = reader.Resume(); !errors.Is(err, durable.ErrReadOnly) {
				t.Fatal(err)
			}
			if err = reader.Close(); err != nil {
				t.Fatal(err)
			}
			if err = h.Close(); err != nil {
				t.Fatal(err)
			}
			if ext == ".jsonl" {
				file, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o600)
				if err != nil {
					t.Fatal(err)
				}
				if _, err = file.WriteString("{\"partial"); err != nil {
					t.Fatal(err)
				}
				_ = file.Close()
			}
			next := open(t, path, opts)
			if err = next.Resume(); err != nil {
				t.Fatal(err)
			}
			duplicate, err := next.Root().Submit(durable.Input{Text: "run", RequestID: "fixed"})
			if err != nil {
				t.Fatal(err)
			}
			result, err := duplicate.Wait(t.Context())
			if err != nil || result.Status != "done" {
				t.Fatal(result, err)
			}
			resumed, err := next.Root().View()
			if err != nil || len(resumed.Messages) != 4 || resumed.ProviderSession != view.ProviderSession {
				t.Fatal(resumed, err)
			}
			if resumed.Messages[2].IsError == safe || f.calls.Load() != map[bool]int32{true: 2, false: 1}[safe] {
				t.Fatal("incorrect replay", resumed.Messages, f.calls.Load())
			}
			if !safe && resumed.Messages[2].Content[0].Text != "interrupted" {
				t.Fatal("missing failure")
			}
		}
	}
}

func TestQueueForkAndTransaction(t *testing.T) {
	f := &fixture{started: make(chan struct{}), proceed: make(chan struct{})}
	h := open(t, "", durable.Options{Model: f, Tools: f})
	root := h.Root()
	first, err := root.Submit(durable.Input{Text: "run"})
	if err != nil {
		t.Fatal(err)
	}
	<-f.started
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err = first.Wait(ctx); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err = root.Submit(durable.Input{Text: "reject", WhenBusy: "reject"}); !errors.Is(err, durable.ErrBusy) {
		t.Fatal(err)
	}
	later, err := root.Submit(durable.Input{Text: "later"})
	if err != nil {
		t.Fatal(err)
	}
	steer, err := root.Submit(durable.Input{Text: "first", WhenBusy: "steer"})
	if err != nil {
		t.Fatal(err)
	}
	if err = root.Commit(
		func(d map[string]json.RawMessage) error { d["cursor"] = json.RawMessage("1"); return nil },
	); err != nil {
		t.Fatal(err)
	}
	rollback := errors.New("rollback")
	if err = root.Commit(
		func(d map[string]json.RawMessage) error { delete(d, "cursor"); return rollback },
	); !errors.Is(
		err,
		rollback,
	) {
		t.Fatal(err)
	}
	close(f.proceed)
	for _, s := range []durable.Submission{first, steer, later} {
		if r, err := s.Wait(t.Context()); err != nil || r.Status != "done" {
			t.Fatal(r, err)
		}
	}
	v, err := root.View()
	if err != nil || string(v.Documents["cursor"]) != "1" || v.Usage.TotalTokens != 6 || len(v.Messages) != 7 ||
		v.Messages[3].Content[0].Text != "first" ||
		v.Messages[5].Content[0].Text != "later" {
		t.Fatal(v, err)
	}
	if _, err = root.Fork(2); err == nil {
		t.Fatal("split a tool group")
	}
	fork, err := root.Fork(5)
	if err != nil {
		t.Fatal(err)
	}
	child, err := fork.View()
	if err != nil || len(child.Messages) != 5 || child.ProviderSession == v.ProviderSession {
		t.Fatal(child, err)
	}
}
