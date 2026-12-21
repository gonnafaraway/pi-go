package durable_test

import (
	"context"
	"encoding/json"
	"errors"
	"math"
	"path/filepath"
	"sync"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
	"github.com/gonnafaraway/pi-go/sdk/durable"
)

type approvalModel struct {
	signal  durable.Signal[string]
	started chan string
}

func (m approvalModel) Complete(
	ctx context.Context,
	_ []pi.Message,
	_ []pi.Tool,
	_ func(string),
) (pi.Message, error) {
	sub, ok := durable.CurrentSubmission(ctx)
	if !ok {
		return pi.Message{}, errors.New("missing submission")
	}
	select {
	case m.started <- sub.ID():
	case <-ctx.Done():
		return pi.Message{}, ctx.Err()
	}
	value, err := m.signal.Wait(ctx, sub, "approval", time.Time{})
	if err != nil {
		return pi.Message{}, err
	}
	return pi.Message{Content: []pi.Block{{Type: "text", Text: value}}}, nil
}

func stringSignal(t *testing.T, version int) durable.Signal[string] {
	t.Helper()
	s, err := durable.DefineSignal("decision", version, func(v string) error {
		if v != "yes" && v != "no" {
			return errors.New("invalid choice")
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return s
}

func submit(t *testing.T, c durable.Conversation, id string) durable.Submission {
	t.Helper()
	sub, err := c.Submit(durable.Input{Text: id, RequestID: id})
	if err != nil {
		t.Fatal(err)
	}
	return sub
}

func TestSignalRestartAndMigration(t *testing.T) {
	for _, ext := range []string{".sqlite", ".jsonl"} {
		t.Run(ext, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			path := filepath.Join(t.TempDir(), "state"+ext)
			s := stringSignal(t, 1)
			m := approvalModel{signal: s, started: make(chan string, 2)}
			h := open(t, path, durable.Options{Model: m})
			first := submit(t, h.Root(), "a")
			select {
			case id := <-m.started:
				if id != first.ID() {
					t.Fatal(id)
				}
			case <-ctx.Done():
				t.Fatal(ctx.Err())
			}
			second := submit(t, h.Root(), "b")
			if got, err := s.Deliver(second, "approval", "yes"); err != nil || got != durable.SignalDelivered {
				t.Fatal(got, err)
			}
			if _, err := s.Wait(
				ctx,
				second,
				"unused",
				time.Now().Add(10*time.Millisecond),
			); !errors.Is(
				err,
				durable.ErrSignalExpired,
			) {
				t.Fatal(err)
			}
			if err := h.Close(); err != nil {
				t.Fatal(err)
			}
			m.signal = stringSignal(t, 2).WithMigration(func(raw json.RawMessage, from int) (string, error) {
				if from != 1 || string(raw) != `"yes"` {
					return "", errors.New("bad memo")
				}
				return "no", nil
			})
			h = open(t, path, durable.Options{Model: m})
			first = h.Root().Submission("a")
			second = h.Root().Submission("b")
			if got, err := s.Deliver(second, "unused", "yes"); err != nil || got != durable.SignalClosed {
				t.Fatal(got, err)
			}
			if got, err := s.Deliver(second, "approval", "no"); err != nil || got != durable.SignalDuplicate {
				t.Fatal(got, err)
			}
			if _, err := stringSignal(
				t,
				2,
			).Wait(ctx, second, "approval", time.Time{}); !errors.Is(
				err,
				durable.ErrSignalInvalid,
			) {
				t.Fatal(err)
			}
			if got, err := m.signal.Deliver(first, "approval", "yes"); err != nil || got != durable.SignalDelivered {
				t.Fatal(got, err)
			}
			results, err := durable.WaitAll(ctx, first, second)
			if err != nil {
				t.Fatal(err)
			}
			for i, want := range []string{"yes", "no"} {
				if results[i].Status != "done" || results[i].Answer.Content[0].Text != want {
					t.Fatal(results)
				}
			}
			if got, err := s.Deliver(first, "approval", "no"); err != nil || got != durable.SignalClosed {
				t.Fatal(got, err)
			}
		})
	}
}

func TestConcurrentSignals(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	m := &blockedModel{started: make(chan string, 1)}
	h := open(t, "", durable.Options{Model: m})
	sub := submit(t, h.Root(), "a")
	waitForStart(t, ctx, m)
	for _, name := range []string{"", "has/slash"} {
		if _, err := durable.DefineSignal[int](name, 1, nil); !errors.Is(err, durable.ErrSignalInvalid) {
			t.Fatal(err)
		}
	}
	s := stringSignal(t, 1)
	if got, err := s.Deliver(sub, "k", "other"); err != nil || got != durable.SignalInvalid {
		t.Fatal(got, err)
	}
	if got, err := s.Deliver(sub, "", "yes"); err != nil || got != durable.SignalInvalid {
		t.Fatal(got, err)
	}
	if got, err := s.Deliver(h.Root().Submission("bad"), "k", "yes"); err != nil || got != durable.SignalNotFound {
		t.Fatal(got, err)
	}
	number, err := durable.DefineSignal[float64]("score", 1, nil)
	if err != nil {
		t.Fatal(err)
	}
	if got, err := number.Deliver(sub, "k", math.NaN()); err != nil || got != durable.SignalInvalid {
		t.Fatal(got, err)
	}
	detach, stop := context.WithCancel(ctx)
	stop()
	if _, err := s.Wait(detach, sub, "k", time.Time{}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	const writers = 16
	results := make(chan durable.SignalResult, writers)
	var group sync.WaitGroup
	for range writers {
		group.Go(func() {
			got, err := s.Deliver(sub, "k", "yes")
			if err != nil {
				t.Error(err)
			}
			results <- got
		})
	}
	for range 2 {
		value, err := s.Wait(ctx, sub, "k", time.Time{})
		if err != nil || value != "yes" {
			t.Fatal(value, err)
		}
	}
	group.Wait()
	close(results)
	counts := map[durable.SignalResult]int{}
	for result := range results {
		counts[result]++
	}
	if counts[durable.SignalDelivered] != 1 || counts[durable.SignalDuplicate] != writers-1 {
		t.Fatal(counts)
	}
}

func TestAbortWithdrawsQueueAndKeepsLaterWork(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	s := stringSignal(t, 1)
	m := approvalModel{signal: s, started: make(chan string, 4)}
	h := open(t, "", durable.Options{Model: m})
	c := h.Root()
	a := submit(t, c, "first")
	select {
	case <-m.started:
	case <-ctx.Done():
		t.Fatal(ctx.Err())
	}
	b := submit(t, c, "second")
	d, err := c.Submit(durable.Input{Text: "third", WhenBusy: "steer"})
	if err != nil {
		t.Fatal(err)
	}
	withdrawn, err := c.AbortAndWait(ctx)
	if err != nil || len(withdrawn) != 2 || withdrawn[0].Text != "second" || withdrawn[1].Text != "third" {
		t.Fatal(withdrawn, err)
	}
	out, err := durable.WaitAll(ctx, a, b, d)
	if err != nil || out[0].Reason != "aborted" || out[1].Status != "withdrawn" || out[2].Status != "withdrawn" {
		t.Fatal(out, err)
	}
	if err := c.Abort(); !errors.Is(err, durable.ErrIdle) {
		t.Fatal(err)
	}
	next := submit(t, c, "new")
	if got, err := s.Deliver(next, "approval", "yes"); err != nil || got != durable.SignalDelivered {
		t.Fatal(got, err)
	}
	if result, err := next.Wait(ctx); err != nil || result.Status != "done" {
		t.Fatal(result, err)
	}
	if id := <-m.started; id != "new" {
		t.Fatal(id)
	}
}
