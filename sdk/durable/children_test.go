package durable_test

import (
	"context"
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type blockedModel struct {
	started chan string
	gates   map[string]chan struct{}
	calls   atomic.Int32
}

func (m *blockedModel) Complete(
	ctx context.Context,
	history []pi.Message,
	_ []pi.Tool,
	_ func(string),
) (pi.Message, error) {
	m.calls.Add(1)
	if len(history) != 1 {
		return pi.Message{}, errors.New("unexpected inherited history")
	}
	name := history[0].Content[0].Text
	select {
	case m.started <- name:
	case <-ctx.Done():
		return pi.Message{}, ctx.Err()
	}
	select {
	case <-m.gates[name]:
		return pi.Message{Content: []pi.Block{{Type: "text", Text: name}}}, nil
	case <-ctx.Done():
		return pi.Message{}, ctx.Err()
	}
}

func waitForStart(t *testing.T, ctx context.Context, m *blockedModel) {
	t.Helper()
	select {
	case <-m.started:
	case <-ctx.Done():
		t.Fatal("child did not start", ctx.Err())
	}
}

func TestIndependentChildrenAndJoins(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
	defer cancel()
	path := filepath.Join(t.TempDir(), "jobs.sqlite")
	model := &blockedModel{
		started: make(chan string, 4),
		gates:   map[string]chan struct{}{"alpha": make(chan struct{}), "beta": make(chan struct{})},
	}
	h := open(t, path, durable.Options{Model: model})
	a, err := h.Root().Spawn(durable.Input{Text: "alpha", RequestID: "first"})
	if err != nil {
		t.Fatal(err)
	}
	b, err := h.Root().Spawn(durable.Input{Text: "beta", RequestID: "second"})
	if err != nil {
		t.Fatal(err)
	}
	// Both calls must start before either is allowed to return.
	waitForStart(t, ctx, model)
	waitForStart(t, ctx, model)
	same, err := h.Root().Spawn(durable.Input{Text: "different", RequestID: "first"})
	if err != nil || same.Conversation().ID() != a.Conversation().ID() {
		t.Fatal("duplicate child", err)
	}
	reader := open(t, path, durable.Options{ReadOnly: true})
	graph, err := reader.TaskGraph()
	if err != nil || len(graph.Tasks) != 2 {
		t.Fatal(graph, err)
	}
	for _, task := range graph.Tasks {
		if task.Parent != "root" || task.Status != "running" || task.Phase != "model" {
			t.Fatal(task)
		}
	}
	raw, err := json.Marshal(graph)
	if err != nil || strings.Contains(string(raw), "alpha") {
		t.Fatal("graph exposed a prompt", err)
	}
	detach, stop := context.WithCancel(ctx)
	stop()
	if _, err := durable.WaitAll(detach, a, b); !errors.Is(err, context.Canceled) {
		t.Error("canceled join", err)
	}
	close(model.gates["beta"])
	index, result, err := durable.WaitAny(ctx, a, b)
	if err != nil || index != 1 || result.ID != "second" || result.Status != "done" {
		t.Fatal(index, result, err)
	}
	next, err := reader.WatchTaskGraph(ctx, graph.Revision)
	if err != nil || len(next.Tasks) != 1 || next.Tasks[0].ID != "first" {
		t.Fatal(next, err)
	}
	close(model.gates["alpha"])
	results, err := durable.WaitAll(ctx, a, b)
	if err != nil || len(results) != 2 || results[0].ID != "first" || results[1].ID != "second" ||
		model.calls.Load() != 2 {
		t.Fatal(results, err)
	}
	if g, err := h.WatchTaskGraph(ctx, next.Revision); err != nil || len(g.Tasks) != 0 {
		t.Fatal(g, err)
	}
	if root, err := h.Root().View(); err != nil || len(root.Messages) != 0 {
		t.Fatal("child polluted parent history", err)
	}
	if _, err := reader.Root().Spawn(durable.Input{Text: "denied"}); !errors.Is(err, durable.ErrReadOnly) {
		t.Error(err)
	}
}

func TestChildResumesAfterRestart(t *testing.T) {
	for _, ext := range []string{".jsonl", ".sqlite"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "jobs"+ext)
			model := &blockedModel{started: make(chan string, 2)}
			h := open(t, path, durable.Options{Model: model})
			input := durable.Input{RequestID: "stable", Text: "private"}
			sub, err := h.Root().Spawn(input)
			if err != nil {
				t.Fatal(err)
			}
			waitForStart(t, ctx, model)
			if err = h.Close(); err != nil {
				t.Fatal(err)
			}
			f := new(fixture)
			h = open(t, path, durable.Options{Model: f})
			next, err := h.Root().Spawn(input)
			if err != nil || next.Conversation().ID() != sub.Conversation().ID() {
				t.Fatal("child not recovered", err)
			}
			if results, err := durable.WaitAll(ctx, next); err != nil || results[0].Status != "done" {
				t.Fatal(results, err)
			}
			again, err := h.Root().Spawn(input)
			if err != nil {
				t.Fatal(err)
			}
			if _, err = again.Wait(ctx); err != nil || f.requests.Load() != 1 {
				t.Fatal("completed work repeated", err)
			}
			if _, err = durable.WaitAll(ctx, sub, again); err == nil {
				t.Error("cross-harness join accepted")
			}
		})
	}
}
