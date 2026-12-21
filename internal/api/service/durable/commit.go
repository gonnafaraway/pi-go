package durable

import (
	"encoding/json"
	"fmt"
	"time"

	store "github.com/gonnafaraway/pi-go/internal/api/repository/checkpoint"
)

func (h *Harness) fail(err error) {
	h.failed = err
	h.stopTimers()
	h.cancel()
	h.notify()
}

func (h *Harness) commit(states ...*checkpoint) error {
	if h.options.ReadOnly {
		return ErrReadOnly
	}
	if h.failed != nil {
		return h.failed
	}
	if h.closed {
		return ErrClosed
	}
	var err error
	states, err = h.withSettlements(states)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	batch := make([]store.Record, len(states))
	for i, state := range states {
		state.Revision++
		state.Updated = now
		data, err := json.Marshal(state)
		if err != nil {
			return err
		}
		batch[i] = store.Record{ID: state.ID, Data: data}
	}
	if err := h.storage.Save(batch); err != nil {
		h.fail(fmt.Errorf("save checkpoint: %w", err))
		return h.failed
	}
	for _, row := range batch {
		h.rows[row.ID] = row.Data
	}
	// Schedule only after the entire transaction (including settlements)
	// is visible. An unrelated commit cannot wake a parked conversation.
	for _, s := range states {
		if _, ok := h.parked[s.ID]; ok {
			h.start(s)
		}
	}
	h.notify()
	return nil
}
