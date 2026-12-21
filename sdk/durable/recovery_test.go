package durable_test

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/sdk/durable"
)

func TestAbandonOnRestartBeforeDescendantWait(t *testing.T) {
	for _, ext := range []string{".sqlite", ".jsonl"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "tasks"+ext)
			m := &familyModel{
				abandonBranch: true,
				children:      make(chan durable.Submission, 10),
				signal:        stringSignal(t, 1),
			}
			h := open(t, path, durable.Options{Model: m})
			subs := startFamily(t, ctx, h, m)
			leafID := subs["leaf"].Conversation().ID()
			branchID := subs["branch"].Conversation().ID()
			bgID := subs["bg"].Conversation().ID()
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}

			reader := open(t, path, durable.Options{ReadOnly: true})
			f := new(fixture)
			h = open(t, path, durable.Options{Model: f})
			for _, observer := range []*durable.Harness{reader, h} {
				view, err := observer.Conversation(leafID).View()
				if err != nil || view.Results["leaf"].Status != "pending" {
					t.Fatal(view, err)
				}
			}
			// The first wait addresses a grandchild that has no restart flag itself.
			results, err := durable.WaitAll(
				ctx,
				h.Conversation(leafID).Submission("leaf"),
				h.Conversation(branchID).Submission("branch"),
				h.Root().Submission("parent"),
			)
			if err != nil {
				t.Fatal(err)
			}
			for _, r := range results[:2] {
				if r.Status != "unanswered" || r.Reason != "restart" || r.Answer != nil {
					t.Fatal(r)
				}
			}
			if results[2].Status != "done" || results[2].Answer.Content[0].Text != "parent" || f.requests.Load() != 0 {
				t.Fatal(results, f.requests.Load())
			}
			before, err := reader.Conversation(bgID).View()
			if err != nil || before.Results["bg"].Status != "pending" {
				t.Fatal(before, err)
			}
			if err := h.Resume(); err != nil {
				t.Fatal(err)
			}
			if r, err := h.Conversation(bgID).
				Submission("bg").
				Wait(ctx); err != nil || r.Status != "done" ||
				f.requests.Load() != 1 {
				t.Fatal(r, err)
			}
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			h = open(t, path, durable.Options{Model: f})
			if r, err := h.Conversation(leafID).
				Submission("leaf").
				Wait(ctx); err != nil || r.Reason != "restart" ||
				f.requests.Load() != 1 {
				t.Fatal(r, err)
			}
		})
	}
}

func TestRestartClosesPendingToolAndPreservesOrdinaryQueue(t *testing.T) {
	for _, ext := range []string{".sqlite", ".jsonl"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "state"+ext)
			f := &fixture{started: make(chan struct{})}
			opts := durable.Options{Model: f, Tools: f, ReplaySafe: func(string) bool { return true }}
			h := open(t, path, opts)
			if _, err := h.Root().
				Submit(durable.Input{Text: "run", RequestID: "active", AbandonOnRestart: true}); err != nil {
				t.Fatal(err)
			}
			select {
			case <-f.started:
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			if _, err := h.Root().
				Submit(durable.Input{Text: "later", RequestID: "queued", AbandonOnRestart: true}); err != nil {
				t.Fatal(err)
			}
			submit(t, h.Root(), "keep")
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}

			h = open(t, path, opts)
			if err := h.Resume(); err != nil {
				t.Fatal(err)
			}
			if r, err := h.Root().Submission("keep").Wait(ctx); err != nil || r.Status != "done" {
				t.Fatal(r, err)
			}
			v, err := h.Root().View()
			if err != nil {
				t.Fatal(err)
			}
			a, q := v.Results["active"], v.Results["queued"]
			if a.Status != "unanswered" || q.Status != "withdrawn" || a.Reason != "restart" || q.Reason != "restart" {
				t.Fatal(a, q)
			}
			if len(v.Messages) != 5 || v.Messages[3].Content[0].Text != "keep" {
				t.Fatal(v.Messages)
			}
			tool := v.Messages[2]
			if tool.Role != "toolResult" || !tool.IsError || tool.ToolCallID != "one" {
				t.Fatal(tool)
			}
			if f.calls.Load() != 1 || f.requests.Load() != 2 {
				t.Fatal(f.calls.Load(), f.requests.Load())
			}
			// A policy applies only to a single turn, not the next one.
			if r, err := submit(t, h.Root(), "fresh").Wait(ctx); err != nil || r.Status != "done" {
				t.Fatal(r, err)
			}
		})
	}
}
