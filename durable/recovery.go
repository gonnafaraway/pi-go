package durable

import (
	"bytes"
	"context"
	"errors"
	"maps"
	"slices"
)

func (h *Harness) scheduledRead(id string) (*checkpoint, error) {
	if err := h.prepareScheduling(); err != nil {
		return nil, err
	}
	return h.read(id)
}

// prepareScheduling runs under h.mu, before a worker can observe old work or
// a new submission can be mistaken for work from the previous harness.
// Merely inspecting a checkpoint never changes its outcome.
func (h *Harness) prepareScheduling() error {
	if !h.recoveryPending {
		return nil
	}

	var pending []Submission
	for id, raw := range h.rows {
		// Avoid decoding every message in journals that never used this option.
		if !bytes.Contains(raw, []byte(`"AbandonOnRestart"`)) {
			continue
		}
		state, err := h.read(id)
		if err != nil {
			return err
		}
		c := h.Conversation(id)
		if state.AbandonOnRestart && len(state.Active) > 0 {
			pending = append(pending, c.Submission(state.Active[0]))
		}
		for _, req := range state.Queue {
			if req.Input.AbandonOnRestart {
				pending = append(pending, c.Submission(req.ID))
			}
		}
	}
	// A parked tool has a durable continuation, so its original children
	// are not leftovers of an interrupted call. The owner's own abandonment
	// still cascades to its foreground children in abandon.
	eligible := pending[:0]
	for _, sub := range pending {
		keep, err := h.parkedOwner(sub)
		if err != nil {
			return err
		}
		if !keep {
			eligible = append(eligible, sub)
		}
	}
	if err := h.abandon(eligible); err != nil {
		return err
	}
	h.recoveryPending = false
	return nil
}

func (h *Harness) parkedOwner(sub Submission) (bool, error) {
	child, err := h.read(sub.conversation.id)
	if err != nil || child.Parent == "" {
		return false, err
	}
	owner, err := h.read(child.Parent)
	if err != nil {
		return false, err
	}
	if owner.Phase != "tool" || owner.Sleep == nil || owner.Aborting || len(owner.Pending) == 0 ||
		h.options.ReplaySafe == nil || !h.options.ReplaySafe(owner.Pending[0].Name) {
		return false, nil
	}
	for _, link := range owner.Owned {
		if link.ID == child.ID && link.RequestID == sub.id && link.Owner == owner.Active[0] {
			return true, nil
		}
	}
	return false, nil
}

// An ownership edge applies to the child's original submission. Other work
// queued in the same conversation keeps its own restart policy.
func (h *Harness) abandon(pending []Submission) error {
	changed := make(map[string]*checkpoint)
	for i := 0; i < len(pending); i++ {
		target := pending[i]
		id := target.conversation.id
		s := changed[id]
		if s == nil {
			var err error
			s, err = h.read(id)
			if err != nil {
				return err
			}
		}
		if s.Results[target.id].Status != "pending" {
			continue
		}
		if !slices.Contains(s.Active, target.id) {
			if !s.withdrawOnRestart(target.id) {
				return errors.New("missing queued submission")
			}
			changed[id] = s
			continue
		}
		if s.Aborting {
			continue
		}
		for _, ref := range s.Owned {
			if !ref.Background && ref.Owner == s.Active[0] {
				pending = append(pending, h.Conversation(ref.ID).Submission(ref.RequestID))
			}
		}
		for len(s.Pending) > 0 {
			s.result(nil, context.Canceled)
		}
		s.settle(nil, "restart")
		changed[id] = s
	}
	if len(changed) == 0 {
		return nil
	}
	batch := make([]*checkpoint, 0, len(changed))
	for _, id := range slices.Sorted(maps.Keys(changed)) {
		batch = append(batch, changed[id])
	}
	return h.commit(batch...)
}

func (s *checkpoint) withdrawOnRestart(id string) bool {
	index := slices.IndexFunc(s.Queue, func(r request) bool { return r.ID == id })
	if index < 0 {
		return false
	}
	s.Queue = slices.Delete(s.Queue, index, index+1)
	s.Results[id] = Result{ID: id, Status: "withdrawn", Reason: "restart"}
	delete(s.Signals, id)
	return true
}
