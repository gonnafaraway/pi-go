package durable_test

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/sdk/durable"
)

func TestSettlementBeforeWaitAndAfterRestart(t *testing.T) {
	for _, ext := range []string{".sqlite", ".jsonl"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 10*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "notify"+ext)
			model := &blockedModel{
				started: make(chan string, 8),
				gates:   map[string]chan struct{}{"work": make(chan struct{})},
			}
			opts := durable.Options{Model: model}
			h := open(t, path, opts)
			receiver := submit(t, h.Root(), "inbox")
			waitForStart(t, ctx, model)
			source, err := h.Root().
				Spawn(durable.Input{Text: "work", RequestID: "source", Notify: receiver.Notify("result")})
			if err != nil {
				t.Fatal(err)
			}
			waitForStart(t, ctx, model)
			// Both calls are in flight. The notification address must survive.
			if err = h.Close(); err != nil {
				t.Fatal(err)
			}
			h = open(t, path, opts)
			close(model.gates["work"])
			source = h.Conversation(source.Conversation().ID()).Submission(source.ID())
			result, err := source.Wait(ctx)
			if err != nil || result.Status != "done" {
				t.Fatal(result, err)
			}
			if err = h.Close(); err != nil {
				t.Fatal(err)
			}
			if ext == ".jsonl" {
				raw, err := os.ReadFile(path)
				if err != nil {
					t.Fatal(err)
				}
				lines := bytes.Split(bytes.TrimSpace(raw), []byte("\n"))
				last := lines[len(lines)-1]
				if last[0] != '[' || !bytes.Contains(last, []byte("pi.signal.pi.submission-settled/result")) ||
					!bytes.Contains(last, []byte(`"Status":"done"`)) {
					t.Fatal(string(last))
				}
			}
			// Waiting after a second restart reads the committed value, even
			// when the caller provides a deadline in the past.
			h = open(t, path, opts)
			receiver = h.Root().Submission("inbox")
			token := durable.SubmissionSettled()
			got, err := token.Wait(ctx, receiver, "result", time.Unix(1, 0))
			if err != nil || got.Status != "done" || got.ID != "source" || got.Answer == nil ||
				got.Answer.Content[0].Text != "work" || got.ConversationID != source.Conversation().ID() {
				t.Fatal(got, err)
			}
			if status, err := token.Deliver(receiver, "result", got); err != nil || status != durable.SignalDuplicate {
				t.Fatal(status, err)
			}
		})
	}
}

func TestSettlementRefusedOrExpired(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	model := &blockedModel{started: make(chan string, 6), gates: map[string]chan struct{}{"work": make(chan struct{})}}
	close(model.gates["work"])
	h := open(t, "", durable.Options{Model: model})
	receiver := submit(t, h.Root(), "inbox")
	waitForStart(t, ctx, model)
	if _, err := durable.SubmissionSettled().
		Wait(ctx, receiver, "late", time.Now()); !errors.Is(
		err,
		durable.ErrSignalExpired,
	) {
		t.Fatal(err)
	}
	if _, err := h.Root().
		Submit(durable.Input{Text: "bad", Notify: receiver.Notify("")}); !errors.Is(
		err,
		durable.ErrSignalInvalid,
	) {
		t.Fatal(err)
	}
	targets := []*durable.SubmissionNotify{receiver.Notify("late"), h.Root().Submission("missing").Notify("k")}
	for i := 0; i < len(targets); i++ {
		source, err := h.Root().Spawn(durable.Input{Text: "work", Notify: targets[i]})
		if err != nil {
			t.Fatal(err)
		}
		if got, err := source.Wait(ctx); err != nil || got.Status != "done" {
			t.Fatal(got, err)
		}
		if i == 0 {
			targets = append(targets, source.Notify("already-closed"))
		}
	}
	if _, err := durable.SubmissionSettled().
		Wait(ctx, receiver, "late", time.Time{}); !errors.Is(
		err,
		durable.ErrSignalExpired,
	) {
		t.Fatal(err)
	}
}

func TestAbortedSubmissionNotifiesOwner(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	model := &blockedModel{started: make(chan string, 3)}
	h := open(t, "", durable.Options{Model: model})
	receiver := submit(t, h.Root(), "inbox")
	waitForStart(t, ctx, model)
	source, err := receiver.SpawnOwned(durable.Input{Text: "work", Notify: receiver.Notify("aborted")}, true)
	if err != nil {
		t.Fatal(err)
	}
	waitForStart(t, ctx, model)
	if _, err := source.Conversation().AbortAndWait(ctx); err != nil {
		t.Fatal(err)
	}
	got, err := durable.SubmissionSettled().Wait(ctx, receiver, "aborted", time.Time{})
	if err != nil || got.Status != "unanswered" || got.Reason != "aborted" || got.Answer != nil {
		t.Fatal(got, err)
	}
}
