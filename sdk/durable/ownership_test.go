package durable_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type familyModel struct {
	abandonBranch bool
	parents       atomic.Int32
	children      chan durable.Submission
	signal        durable.Signal[string]
}

func (m *familyModel) Complete(
	ctx context.Context,
	history []pi.Message,
	_ []pi.Tool,
	_ func(string),
) (pi.Message, error) {
	sub, ok := durable.CurrentSubmission(ctx)
	if !ok {
		return pi.Message{}, errors.New("missing submission")
	}
	name := history[len(history)-1].Content[0].Text
	switch name {
	case "parent", "branch":
		m.parents.Add(1)
		childName := "leaf"
		if name == "parent" {
			childName = "branch"
		}
		input := durable.Input{
			Text:             childName,
			RequestID:        childName,
			AbandonOnRestart: m.abandonBranch && childName == "branch",
		}
		child, err := sub.SpawnOwned(input, false)
		if err != nil {
			return pi.Message{}, err
		}
		second, err := sub.SpawnOwned(durable.Input{Text: childName, RequestID: childName}, false)
		if err != nil || second != child {
			return pi.Message{}, errors.New("child replay failed")
		}
		m.children <- child
		if name == "parent" {
			bg, err := sub.SpawnOwned(durable.Input{Text: "background", RequestID: "bg"}, true)
			if err != nil {
				return pi.Message{}, err
			}
			m.children <- bg
		}
	default:
		if _, err := m.signal.Wait(ctx, sub, "gate", time.Time{}); err != nil {
			return pi.Message{}, err
		}
	}
	return pi.Message{Content: []pi.Block{{Type: "text", Text: name}}}, nil
}

func startFamily(t *testing.T, ctx context.Context, h *durable.Harness, m *familyModel) map[string]durable.Submission {
	t.Helper()
	root := submit(t, h.Root(), "parent")
	subs := map[string]durable.Submission{root.ID(): root}
	for range 3 {
		select {
		case sub := <-m.children:
			subs[sub.ID()] = sub
		case <-ctx.Done():
			t.Fatal(ctx.Err())
		}
	}
	var rev uint64
	for {
		g, err := h.WatchTaskGraph(ctx, rev)
		if err != nil {
			t.Fatal(err)
		}
		rev = g.Revision
		status := map[string]string{}
		for _, node := range g.Tasks {
			status[node.ID] = node.Status
		}
		if status["parent"] == "completing" && status["branch"] == "completing" &&
			status["leaf"] == "running" && status["bg"] == "running" {
			return subs
		}
	}
}

func TestOwnedOutcomeSurvivesRestart(t *testing.T) {
	for _, ext := range []string{".sqlite", ".jsonl"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "state"+ext)
			m := &familyModel{children: make(chan durable.Submission, 10), signal: stringSignal(t, 1)}
			h := open(t, path, durable.Options{Model: m})
			subs := startFamily(t, ctx, h, m)
			if got, err := m.signal.Deliver(subs["branch"], "extra", "yes"); err != nil || got != durable.SignalClosed {
				t.Fatal(got, err)
			}
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			if ext == ".jsonl" {
				f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0)
				if err != nil {
					t.Fatal(err)
				}
				if _, err := f.WriteString(`[{"Format":1,"ID":"root"},`); err != nil {
					t.Fatal(err)
				}
				if err := f.Close(); err != nil {
					t.Fatal(err)
				}
			}
			h = open(t, path, durable.Options{Model: m})
			leaf := h.Conversation(subs["leaf"].Conversation().ID()).Submission("leaf")
			if got, err := m.signal.Deliver(leaf, "gate", "yes"); err != nil || got != durable.SignalDelivered {
				t.Fatal(got, err)
			}
			result, err := h.Root().Submission("parent").Wait(ctx)
			if err != nil || result.Status != "done" || result.Answer.Content[0].Text != "parent" {
				t.Fatal(result, err)
			}
			if m.parents.Load() != 2 {
				t.Fatal("owner replayed", m.parents.Load())
			}
			bg := h.Conversation(subs["bg"].Conversation().ID())
			view, err := bg.View()
			if err != nil || view.Results["bg"].Status != "pending" {
				t.Fatal(view, err)
			}
			if _, err := h.Root().AbortTree(ctx, true); err != nil {
				t.Fatal(err)
			}
			if out, err := bg.Submission("bg").Wait(ctx); err != nil || out.Reason != "aborted" {
				t.Fatal(out, err)
			}
		})
	}
}

func TestAbortTreePreservesBackgroundAndIndependentBranches(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	m := &familyModel{children: make(chan durable.Submission, 10), signal: stringSignal(t, 1)}
	h := open(t, filepath.Join(t.TempDir(), "state.sqlite"), durable.Options{Model: m})
	subs := startFamily(t, ctx, h, m)
	independent, err := h.Root().Spawn(durable.Input{Text: "independent", RequestID: "other"})
	if err != nil {
		t.Fatal(err)
	}
	leaf := subs["leaf"].Conversation()
	queue := submit(t, leaf, "queued")
	items, err := h.Root().AbortTree(ctx, false)
	if err != nil || len(items) != 1 || items[0].SubmissionID != queue.ID() || items[0].ConversationID != leaf.ID() {
		t.Fatal(items, err)
	}
	for _, key := range []string{"parent", "branch", "leaf"} {
		if result, err := subs[key].Wait(ctx); err != nil || result.Reason != "aborted" {
			t.Fatal(key, result, err)
		}
	}
	if _, err := h.Root().AbortTree(ctx, true); err != nil {
		t.Fatal(err)
	}
	if got, err := m.signal.Deliver(independent, "gate", "yes"); err != nil || got != durable.SignalDelivered {
		t.Fatal(got, err)
	}
	results, err := durable.WaitAll(ctx, subs["bg"], independent, queue)
	if err != nil || results[0].Reason != "aborted" || results[1].Status != "done" || results[2].Status != "withdrawn" {
		t.Fatal(results, err)
	}
}
