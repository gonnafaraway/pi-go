package durable

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

type pauseModel struct {
	signal Signal[string]
	calls  atomic.Int32
}

func (m *pauseModel) Complete(ctx context.Context, _ []pi.Message, _ []pi.Tool, _ func(string)) (pi.Message, error) {
	m.calls.Add(1)
	sub, _ := CurrentSubmission(ctx)
	var until time.Time
	if sub.ID() == "timer" {
		until = time.Now().Add(time.Hour)
	}
	wake, err := Suspend(ctx, "pause", until, m.signal.Key("go"))
	if err != nil {
		return pi.Message{}, fmt.Errorf("waiting: %w", err)
	}
	return pi.Message{Content: []pi.Block{{Type: "text", Text: wake.Reason}}}, nil
}

func checkParked(t *testing.T, h *Harness, want int) {
	t.Helper()
	synctest.Wait()
	h.mu.Lock()
	defer h.mu.Unlock()
	if len(h.running) != 0 || len(h.parked) != want {
		t.Fatalf("workers=%d parked=%d, want 0 and %d", len(h.running), len(h.parked), want)
	}
}

func TestSuspensionReleasesWorkers(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sig, err := DefineSignal[string]("resume", 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		model := &pauseModel{signal: sig}
		h, err := Open("", Options{Model: model, RestartLimit: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer func() {
			if err := h.Close(); err != nil {
				t.Error(err)
			}
		}()
		const count = 1000
		var first Submission
		for i := range count {
			sub, err := h.Root().Spawn(Input{Text: "wait"})
			if err != nil {
				t.Fatal(err)
			}
			if i == 0 {
				first = sub
			}
		}
		checkParked(t, h, count)
		if _, err := sig.Deliver(first, "other", "ignored"); err != nil {
			t.Fatal(err)
		}
		checkParked(t, h, count)
		if model.calls.Load() != count {
			t.Fatal("unrelated signal restarted a worker")
		}
		if _, err := sig.Deliver(first, "go", "yes"); err != nil {
			t.Fatal(err)
		}
		checkParked(t, h, count-1)
		result, err := first.Wait(t.Context())
		if err != nil || result.Status != "done" || result.Answer.Content[0].Text != "signal" ||
			model.calls.Load() != count+1 {
			t.Fatal(result, err)
		}
	})
}

func TestSuspensionTimeoutAndAbort(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		sig, err := DefineSignal[string]("resume", 1, nil)
		if err != nil {
			t.Fatal(err)
		}
		model := &pauseModel{signal: sig}
		h, err := Open("", Options{Model: model, RestartLimit: 1})
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = h.Close() }()
		sub, err := h.Root().Submit(Input{Text: "timer", RequestID: "timer"})
		if err != nil {
			t.Fatal(err)
		}
		checkParked(t, h, 1)
		time.Sleep(time.Hour)
		checkParked(t, h, 0)
		result, err := sub.Wait(t.Context())
		if err != nil || result.Status != "done" || result.Answer.Content[0].Text != "expired" {
			t.Fatal(result, err)
		}
		sub, err = h.Root().Submit(Input{Text: "abort"})
		if err != nil {
			t.Fatal(err)
		}
		checkParked(t, h, 1)
		if err := h.Root().Abort(); err != nil {
			t.Fatal(err)
		}
		checkParked(t, h, 0)
		result, err = sub.Wait(t.Context())
		if err != nil || result.Reason != "aborted" || model.calls.Load() != 3 {
			t.Fatal(result, err, model.calls.Load())
		}
	})
}

type pauseTool struct {
	calls atomic.Int32
}

func (*pauseTool) Definitions() []pi.Tool { return []pi.Tool{{Name: "step"}} }

func (p *pauseTool) Execute(ctx context.Context, _ string, _ json.RawMessage) (string, error) {
	p.calls.Add(1)
	wake, err := Suspend(ctx, "timer", time.Now().Add(time.Hour))
	if errors.Is(err, ErrReplayUnsafe) {
		return "unsafe", nil
	}
	return wake.Reason, err
}

func (*pauseTool) Complete(_ context.Context, m []pi.Message, _ []pi.Tool, _ func(string)) (pi.Message, error) {
	if last := m[len(m)-1]; last.Role == "toolResult" {
		return pi.Message{Content: last.Content}, nil
	}
	return pi.Message{
		Content: []pi.Block{{Type: "toolCall", ID: "one", Name: "step", Arguments: json.RawMessage("{}")}},
	}, nil
}

func TestSuspendToolRequiresReplayPolicy(t *testing.T) {
	for _, safe := range []bool{false, true} {
		synctest.Test(t, func(t *testing.T) {
			fixture := new(pauseTool)
			h, err := Open(
				"",
				Options{Tools: fixture, Model: fixture, RestartLimit: 1, ReplaySafe: func(string) bool { return safe }},
			)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = h.Close() }()
			sub, err := h.Root().Submit(Input{Text: "tool"})
			if err != nil {
				t.Fatal(err)
			}
			want, calls := "unsafe", int32(1)
			if safe {
				checkParked(t, h, 1)
				time.Sleep(time.Hour)
				want, calls = "time", 2
			}
			checkParked(t, h, 0)
			result, err := sub.Wait(t.Context())
			if err != nil || result.Status != "done" || result.Answer.Content[0].Text != want ||
				fixture.calls.Load() != calls {
				t.Fatal(result, err, fixture.calls.Load())
			}
		})
	}
}
