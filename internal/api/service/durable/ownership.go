package durable

import (
	"context"
	"errors"
	"slices"
)

type childLink struct {
	ID         string
	Owner      string
	Background bool
	RequestID  string `json:",omitempty"`
}

func (s *checkpoint) owns(link childLink) bool {
	return slices.ContainsFunc(s.Owned, func(ref childLink) bool {
		// Checkpoints written before restart policies did not store the child request ID.
		return ref.ID == link.ID && ref.Owner == link.Owner && ref.Background == link.Background &&
			(ref.RequestID == "" || ref.RequestID == link.RequestID)
	})
}

// The owner holds its result while its foreground children drain. Reopening
// a harness in this phase resumes the children without rerunning the owner.
func (h *Harness) childrenReady(owner *checkpoint) (bool, error) {
	ready := true
	for _, ref := range owner.Owned {
		if ref.Background || ref.Owner != owner.Active[0] {
			continue
		}
		child, err := h.read(ref.ID)
		if err != nil {
			return false, err
		}
		if child.Parent != owner.ID {
			return false, errors.New("mismatched child checkpoint")
		}
		if len(child.Active)+len(child.Queue) > 0 {
			h.start(child)
			ready = false
		}
	}
	return ready, nil
}

// WithdrawnInput identifies an input removed before a worker admitted it.
type WithdrawnInput struct {
	ConversationID string
	SubmissionID   string
	Input          Input
}

// Abort withdraws queued messages and requests cancellation of active work
// throughout the foreground ownership tree.
func (c Conversation) Abort() error {
	_, _, err := c.abort(false)
	return err
}

// AbortAndWait waits for the foreground scope and returns its withdrawn inputs.
func (c Conversation) AbortAndWait(ctx context.Context) ([]Input, error) {
	withdrawn, err := c.AbortTree(ctx, false)
	inputs := make([]Input, len(withdrawn))
	for i, w := range withdrawn {
		inputs[i] = w.Input
	}
	return inputs, err
}

// AbortTree records the whole cancellation in one commit, optionally crossing
// background boundaries. Cancelling ctx detaches the waiter without undoing
// the cancellation. Later submissions and independent branches are unaffected.
func (c Conversation) AbortTree(ctx context.Context, includeBackground bool) ([]WithdrawnInput, error) {
	inputs, active, err := c.abort(includeBackground)
	if err != nil {
		return nil, err
	}
	for _, sub := range active {
		if _, err := sub.Wait(ctx); err != nil {
			return inputs, err
		}
	}
	return inputs, nil
}

// scope walks only ownership edges. Forks and independent children also have
// Parent pointers but do not participate in this cancellation.
func (c Conversation) scope(background bool) ([]*checkpoint, error) {
	root, err := c.h.read(c.id)
	if err != nil {
		return nil, err
	}
	nodes := []*checkpoint{root}
	seen := map[string]bool{c.id: true}
	for i := 0; i < len(nodes); i++ {
		parent := nodes[i]
		for _, ref := range parent.Owned {
			if ref.Background && !background {
				continue
			}
			if seen[ref.ID] {
				return nil, errors.New("cyclic or duplicate ownership")
			}
			child, err := c.h.read(ref.ID)
			if err != nil {
				return nil, err
			}
			if child.Parent != parent.ID {
				return nil, errors.New("mismatched child checkpoint")
			}
			seen[ref.ID] = true
			nodes = append(nodes, child)
		}
	}
	return nodes, nil
}

func (c Conversation) abort(background bool) ([]WithdrawnInput, []Submission, error) {
	h := c.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.options.ReadOnly {
		return nil, nil, ErrReadOnly
	}
	if err := h.prepareScheduling(); err != nil {
		return nil, nil, err
	}
	nodes, err := c.scope(background)
	if err != nil {
		return nil, nil, err
	}
	var inputs []WithdrawnInput
	var active []Submission
	var batch []*checkpoint
	for _, s := range nodes {
		if len(s.Active)+len(s.Queue) == 0 {
			continue
		}
		for _, req := range s.Queue {
			inputs = append(inputs, WithdrawnInput{ConversationID: s.ID, SubmissionID: req.ID, Input: req.Input})
			s.Results[req.ID] = Result{ID: req.ID, Status: "withdrawn", Reason: "aborted"}
			delete(s.Signals, req.ID)
		}
		for _, id := range s.Active {
			active = append(active, h.Conversation(s.ID).Submission(id))
		}
		s.Queue = nil
		s.Aborting = len(s.Active) > 0
		batch = append(batch, s)
	}
	if len(batch) == 0 {
		return nil, nil, ErrIdle
	}
	if err := h.commit(batch...); err != nil {
		return nil, nil, err
	}
	for _, s := range batch {
		if !s.Aborting {
			continue
		}
		if cancel := h.running[s.ID]; cancel != nil {
			cancel()
		} else {
			h.start(s)
		}
	}
	return inputs, active, nil
}
