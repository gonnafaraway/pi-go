package durable

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"

	"github.com/google/uuid"
)

// Spawn schedules an independent child with an empty message history. Within
// one parent, the same nonempty RequestID always identifies the same child.
// The child and its first submission are persisted in a single checkpoint.
func (c Conversation) Spawn(input Input) (Submission, error) {
	return c.traceSubmission(input, c.spawn)
}

func (s Submission) Conversation() Conversation { return s.conversation }

func (c Conversation) spawn(input Input) (Submission, error) {
	if err := validateInput(input); err != nil {
		return Submission{}, err
	}
	if input.RejectIdle {
		return Submission{}, ErrIdle
	}
	if input.RequestID == "" {
		input.RequestID = uuid.NewString()
	}
	id := fmt.Sprintf("child-%x", sha256.Sum256([]byte(c.id+"\x00"+input.RequestID)))
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.options.ReadOnly {
		return Submission{}, ErrReadOnly
	}
	if _, err := h.read(c.id); err != nil {
		return Submission{}, err
	}
	sub := h.Conversation(id).Submission(input.RequestID)
	state, err := h.read(id)
	switch {
	case errors.Is(err, ErrNotFound):
		state, err = newCheckpoint(id, c.id, nil, 0)
		if err != nil {
			return Submission{}, err
		}
		state.Results[sub.id] = Result{ID: sub.id, Status: "pending"}
		state.Queue = []request{{ID: sub.id, Input: input}}
		if err = h.commit(state); err != nil {
			return Submission{}, err
		}
	case err != nil:
		return Submission{}, err
	default:
		if _, ok := state.Results[sub.id]; !ok || state.Parent != c.id {
			return Submission{}, errors.New("mismatched child checkpoint")
		}
	}
	h.start(state)
	return sub, nil
}

// WaitAll returns results in argument order. Cancelling the wait leaves every
// submission running. It is safe to wait again after reopening the harness.
func WaitAll(ctx context.Context, subs ...Submission) ([]Result, error) {
	if len(subs) == 0 {
		return []Result{}, nil
	}
	results, _, err := waitGroup(ctx, subs, false)
	return results, err
}

// WaitAny returns the first settled submission in argument order at the time
// of observation. It never cancels the other submissions.
func WaitAny(ctx context.Context, subs ...Submission) (int, Result, error) {
	results, index, err := waitGroup(ctx, subs, true)
	if err != nil {
		return -1, Result{}, err
	}
	return index, results[index], nil
}

func waitGroup(ctx context.Context, subs []Submission, anyReady bool) ([]Result, int, error) {
	if len(subs) == 0 || subs[0].conversation.h == nil {
		return nil, -1, errors.New("expected at least one submission")
	}
	h := subs[0].conversation.h
	if h.options.ReadOnly {
		return nil, -1, ErrReadOnly
	}
	for _, s := range subs {
		if s.conversation.h != h {
			return nil, -1, errors.New("submissions must share a harness")
		}
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, -1, err
		}
		h.mu.Lock()
		results, first, count, err := h.groupResults(subs)
		changed := h.changed
		h.mu.Unlock()
		if err != nil {
			return nil, -1, err
		}
		if count == len(subs) || anyReady && count > 0 {
			return results, first, nil
		}
		select {
		case <-ctx.Done():
			return nil, -1, ctx.Err()
		case <-changed:
		}
	}
}

// groupResults runs under h.mu. Validate the entire group before resuming
// any of its pending conversations.
func (h *Harness) groupResults(subs []Submission) ([]Result, int, int, error) {
	states := make(map[string]*checkpoint)
	results := make([]Result, len(subs))
	first, count := -1, 0
	for i, sub := range subs {
		id := sub.conversation.id
		if states[id] == nil {
			s, err := h.read(id)
			if err != nil {
				return nil, -1, 0, err
			}
			states[id] = s
		}
		result, ok := states[id].Results[sub.id]
		if !ok {
			return nil, -1, 0, ErrNotFound
		}
		results[i] = result
		if result.Status != "pending" {
			if first < 0 {
				first = i
			}
			count++
		}
	}
	for _, s := range states {
		h.start(s)
	}
	return results, first, count, nil
}
