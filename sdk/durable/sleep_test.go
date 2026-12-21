package durable_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type sleepModel func(context.Context, durable.Submission) (string, error)

func (f sleepModel) Complete(ctx context.Context, _ []pi.Message, _ []pi.Tool, _ func(string)) (pi.Message, error) {
	sub, _ := durable.CurrentSubmission(ctx)
	value, err := f(ctx, sub)
	return pi.Message{Content: []pi.Block{{Type: "text", Text: value}}}, err
}

func sleepingTask(t *testing.T, ctx context.Context, h *durable.Harness) durable.TaskNode {
	t.Helper()
	var revision uint64
	for {
		graph, err := h.WatchTaskGraph(ctx, revision)
		if err != nil {
			t.Fatal(err)
		}
		for _, node := range graph.Tasks {
			if node.Status == "sleeping" {
				return node
			}
		}
		revision = graph.Revision
	}
}

func TestSleepOrderConsumptionAndExpiry(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	sig := stringSignal(t, 1)
	model := sleepModel(func(ctx context.Context, sub durable.Submission) (string, error) {
		a, b := sig.Key("first"), sig.Key("second")
		for _, k := range []string{"second", "first"} {
			if status, err := sig.Deliver(sub, k, "yes"); err != nil || status != durable.SignalDelivered {
				return "", fmt.Errorf("delivery %s: %w", status, err)
			}
		}
		for range 2 {
			wake, err := durable.Sleep(ctx, "choose", time.Unix(1, 0), a, b)
			if err != nil || wake.Reason != "signal" || wake.Key != "first" || wake.Signal != "decision" {
				return "", fmt.Errorf("choice %+v: %w", wake, err)
			}
		}
		if _, err := durable.Sleep(ctx, "again", time.Time{}, a); !errors.Is(err, durable.ErrSignalConsumed) {
			return "", fmt.Errorf("consumed: %w", err)
		}
		if wake, err := durable.Sleep(ctx, "unused", time.Time{}, b); err != nil || wake.Key != "second" {
			return "", fmt.Errorf("unused %+v: %w", wake, err)
		}
		if _, err := durable.Sleep(ctx, "empty", time.Time{}); !errors.Is(err, durable.ErrSignalInvalid) {
			return "", errors.New("empty wait accepted")
		}
		if wake, err := durable.Sleep(
			ctx,
			"timer",
			time.Now().Add(time.Millisecond),
		); err != nil ||
			wake.Reason != "time" {
			return "", fmt.Errorf("timer %+v: %w", wake, err)
		}
		if wake, err := durable.Sleep(
			ctx,
			"timeout",
			time.Unix(1, 0),
			sig.Key("late"),
			sig.Key("late2"),
		); err != nil ||
			wake.Reason != "expired" {
			return "", fmt.Errorf("timeout %+v: %w", wake, err)
		}
		for _, k := range []string{"late", "late2"} {
			if status, err := sig.Deliver(sub, k, "yes"); err != nil || status != durable.SignalClosed {
				return "", fmt.Errorf("late %s: %w", status, err)
			}
			if _, err := durable.Sleep(
				ctx,
				"closed",
				time.Time{},
				sig.Key(k),
			); !errors.Is(
				err,
				durable.ErrSignalExpired,
			) {
				return "", fmt.Errorf("expired: %w", err)
			}
		}
		return sig.Wait(ctx, sub, "first", time.Time{})
	})
	h := open(t, "", durable.Options{Model: model})
	got, err := submit(t, h.Root(), "test").Wait(ctx)
	if err != nil || got.Status != "done" || got.Answer.Content[0].Text != "yes" {
		t.Fatal(got, err)
	}
}

func TestSleepingModelRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "state.sqlite")
	sig := stringSignal(t, 1)
	var calls atomic.Int32
	model := sleepModel(func(ctx context.Context, sub durable.Submission) (string, error) {
		calls.Add(1)
		wake, err := durable.Sleep(ctx, "choice", time.Time{}, sig.Key("a"), sig.Key("b"))
		if err != nil {
			return "", err
		}
		return sig.Wait(ctx, sub, wake.Key, time.Time{})
	})
	opts := durable.Options{Model: model, RestartLimit: 1}
	h := open(t, path, opts)
	submit(t, h.Root(), "approval")
	node := sleepingTask(t, ctx, h)
	if node.Phase != "model" || len(node.Signals) != 2 || node.Signals[1] != sig.Key("b") {
		t.Fatal(node)
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h = open(t, path, opts)
	if err := h.Resume(); err != nil {
		t.Fatal(err)
	}
	s := h.Root().Submission("approval")
	if status, err := sig.Deliver(s, "b", "no"); err != nil || status != durable.SignalDelivered {
		t.Fatal(status, err)
	}
	got, err := s.Wait(ctx)
	if err != nil || got.Status != "done" || got.Answer.Content[0].Text != "no" || calls.Load() != 2 {
		t.Fatal(got, err, calls.Load())
	}
}

type parkedTool struct {
	fixture
	child chan durable.Submission
}

func (p *parkedTool) Execute(ctx context.Context, _ string, _ json.RawMessage) (string, error) {
	owner, _ := durable.CurrentSubmission(ctx)
	child, err := owner.SpawnOwned(
		durable.Input{Text: "child", RequestID: "build", AbandonOnRestart: true, Notify: owner.Notify("done")},
		false,
	)
	if err != nil {
		return "", err
	}
	select {
	case p.child <- child:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	token := durable.SubmissionSettled()
	wake, err := durable.Sleep(ctx, "build", time.Time{}, token.Key("done"))
	if err != nil {
		return "", err
	}
	got, err := token.Wait(ctx, owner, wake.Key, time.Time{})
	return got.Status, err
}

func TestSleepingOwnerKeepsChildAcrossRestart(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "tasks.jsonl")
	tools := &parkedTool{child: make(chan durable.Submission, 3)}
	sig := stringSignal(t, 1)
	model := &familySleepModel{signal: sig}
	opts := durable.Options{Model: model, Tools: tools, ReplaySafe: func(name string) bool { return name == "write" }}
	h := open(t, path, opts)
	submit(t, h.Root(), "run")
	node := sleepingTask(t, ctx, h)
	if node.Phase != "tool" {
		t.Fatal(node)
	}
	var id string
	select {
	case child := <-tools.child:
		id = child.Conversation().ID()
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if err := h.Close(); err != nil {
		t.Fatal(err)
	}
	h = open(t, path, opts)
	if err := h.Resume(); err != nil {
		t.Fatal(err)
	}
	child := h.Conversation(id).Submission("build")
	if status, err := sig.Deliver(child, "approval", "yes"); err != nil || status != durable.SignalDelivered {
		t.Fatal(status, err)
	}
	if got, err := child.Wait(ctx); err != nil || got.Status != "done" {
		t.Fatal(got, err)
	}
	got, err := h.Root().Submission("run").Wait(ctx)
	if err != nil || got.Status != "done" {
		t.Fatal(got, err)
	}
	view, err := h.Root().View()
	if err != nil || len(view.Messages) < 3 || view.Messages[2].Content[0].Text != "done" {
		t.Fatal(view, err)
	}
}

type familySleepModel struct {
	fixture
	signal durable.Signal[string]
}

func (m *familySleepModel) Complete(
	ctx context.Context,
	history []pi.Message,
	tools []pi.Tool,
	emit func(string),
) (pi.Message, error) {
	sub, _ := durable.CurrentSubmission(ctx)
	if sub.ID() == "build" {
		if _, err := m.signal.Wait(ctx, sub, "approval", time.Time{}); err != nil {
			return pi.Message{}, err
		}
	}
	return m.fixture.Complete(ctx, history, tools, emit)
}

func TestSuspendedSettlementAfterRecovery(t *testing.T) {
	for _, ext := range []string{".jsonl", ".sqlite"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "suspended"+ext)
			var starts atomic.Int32
			model := sleepModel(func(ctx context.Context, sub durable.Submission) (string, error) {
				if sub.ID() == "child" {
					return "built", nil
				}
				starts.Add(1)
				sig := durable.SubmissionSettled()
				wake, err := durable.Suspend(ctx, "child-done", time.Time{}, sig.Key("child"))
				if err != nil {
					return "", err
				}
				result, err := sig.Wait(ctx, sub, wake.Key, time.Time{})
				return result.Status, err
			})
			opts := durable.Options{Model: model, RestartLimit: 1}
			h := open(t, path, opts)
			submit(t, h.Root(), "inbox")
			sleepingTask(t, ctx, h)
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			h = open(t, path, opts)
			if err := h.Resume(); err != nil {
				t.Fatal(err)
			}
			receiver := h.Root().Submission("inbox")
			_, err := h.Root().Spawn(durable.Input{Text: "run", RequestID: "child", Notify: receiver.Notify("child")})
			if err != nil {
				t.Fatal(err)
			}
			result, err := receiver.Wait(ctx)
			if err != nil || result.Status != "done" || result.Answer.Content[0].Text != "done" || starts.Load() != 2 {
				t.Fatal(result, err, starts.Load())
			}
		})
	}
}
