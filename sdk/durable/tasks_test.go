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

	"github.com/gonnafaraway/pi-go/sdk/durable"
)

func TestTaskCheckpointAndMigration(t *testing.T) {
	for _, ext := range []string{".sqlite", ".jsonl"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "state"+ext)
			signal := stringSignal(t, 1)
			var starts, migrations atomic.Int32
			def := durable.TaskDefinition{
				Name:    "review",
				Version: 1,
				Initial: "start",
				Phases: map[string]durable.TaskHandler{
					"start": func(context.Context, durable.TaskState) (durable.TaskStep, error) {
						starts.Add(1)
						return durable.TaskStep{Next: "wait", State: json.RawMessage("42")}, nil
					},
					"wait": func(ctx context.Context, _ durable.TaskState) (durable.TaskStep, error) {
						_, err := durable.Suspend(ctx, "approval", time.Time{}, signal.Key("review"))
						return durable.TaskStep{}, err
					},
				},
			}
			h := open(t, path, durable.Options{Tasks: []durable.TaskDefinition{def}})
			sub, err := h.Root().
				Submit(durable.Input{Task: &durable.TaskInput{Kind: "review", Data: json.RawMessage(`"source"`)}, RequestID: "fixed"})
			if err != nil {
				t.Fatal(err)
			}
			node := sleepingTask(t, ctx, h)
			if node.Kind != "review" || node.Phase != "wait" {
				t.Fatal(node)
			}
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			def.Version = 2
			def.Initial = "resume"
			def.Migrate = func(s durable.TaskState) (durable.TaskState, error) {
				migrations.Add(1)
				if s.Version != 1 || s.Phase != "wait" || string(s.Input) != `"source"` || string(s.State) != "42" {
					return s, errors.New("lost state")
				}
				s.Version, s.Phase = 2, "resume"
				s.Input = json.RawMessage(`"migrated"`)
				return s, nil
			}
			def.Phases = map[string]durable.TaskHandler{
				"resume": func(ctx context.Context, state durable.TaskState) (durable.TaskStep, error) {
					if string(state.Input) != `"migrated"` {
						return durable.TaskStep{}, errors.New("migration lost")
					}
					wake, err := durable.Suspend(ctx, "approval", time.Time{}, signal.Key("review"))
					if err != nil || wake.Reason != "signal" {
						return durable.TaskStep{}, fmt.Errorf("wake: %+v %w", wake, err)
					}
					return durable.TaskStep{Output: state.State}, nil
				},
			}
			restored := open(t, path, durable.Options{Tasks: []durable.TaskDefinition{def}})
			sub = restored.Root().Submission(sub.ID())
			if _, err := signal.Deliver(sub, "review", "yes"); err != nil {
				t.Fatal(err)
			}
			res, err := sub.Wait(ctx)
			if err != nil || res.Status != "done" || string(res.Output) != "42" || res.Answer != nil {
				t.Fatal(res, err)
			}
			view, err := restored.Root().View()
			if err != nil || len(view.Messages) > 0 || starts.Load() != 1 || migrations.Load() != 1 {
				t.Fatal(err, len(view.Messages), starts.Load(), migrations.Load())
			}
		})
	}
}

func TestAbortRegisteredTask(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var cleaned atomic.Int32
	entered := make(chan struct{})
	def := durable.TaskDefinition{
		Name:    "job",
		Version: 1,
		Initial: "reserve",
		Phases: map[string]durable.TaskHandler{
			"reserve": func(ctx context.Context, _ durable.TaskState) (durable.TaskStep, error) {
				close(entered)
				<-ctx.Done()
				return durable.TaskStep{}, ctx.Err()
			},
		},
		Abort: func(ctx context.Context, s durable.TaskState) error {
			if s.Phase != "reserve" || ctx.Err() != nil {
				return errors.New("bad cancellation context")
			}
			cleaned.Add(1)
			return nil
		},
	}
	h := open(t, filepath.Join(t.TempDir(), "jobs.sqlite"), durable.Options{Tasks: []durable.TaskDefinition{def}})
	sub, err := h.Root().Submit(durable.Input{Task: &durable.TaskInput{Kind: "job"}})
	if err != nil {
		t.Fatal(err)
	}
	select {
	case <-entered:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	if _, err := h.Root().AbortAndWait(ctx); err != nil {
		t.Fatal(err)
	}
	result, err := sub.Wait(ctx)
	if err != nil || result.Reason != "aborted" || cleaned.Load() != 1 {
		t.Fatal(result, err, cleaned.Load())
	}
}

func TestTaskValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "jobs.jsonl")
	def := durable.TaskDefinition{Name: "job", Version: 1, Initial: "first", Phases: map[string]durable.TaskHandler{
		"first": func(context.Context, durable.TaskState) (durable.TaskStep, error) {
			return durable.TaskStep{Next: "missing"}, nil
		},
	}}
	if _, err := durable.Open(path, durable.Options{Tasks: []durable.TaskDefinition{def, def}}); err == nil {
		t.Fatal("duplicate registry")
	}
	h := open(t, path, durable.Options{Tasks: []durable.TaskDefinition{def}})
	delete(def.Phases, "first")
	task := &durable.TaskInput{Kind: "job"}
	for _, in := range []durable.Input{
		{Task: &durable.TaskInput{Kind: "unknown"}},
		{Task: &durable.TaskInput{Kind: "job", Data: json.RawMessage("{")}},
		{Task: task, Text: "also chat"},
		{Task: task, WhenBusy: "steer"},
	} {
		if _, err := h.Root().Submit(in); err == nil {
			t.Fatal("invalid input accepted")
		}
	}
	sub, err := h.Root().Submit(durable.Input{Task: task})
	if err != nil {
		t.Fatal(err)
	}
	res, err := sub.Wait(t.Context())
	if err != nil || res.Status != "unanswered" || res.Reason != "invalid task transition" {
		t.Fatal(res, err)
	}
}
