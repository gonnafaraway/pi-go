package durable

import (
	"context"
	"encoding/json"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// ToolRecovery reconciles an interrupted call from an external receipt.
// It may run again if the process exits before the result is committed.
type ToolRecovery func(context.Context, agent.Block, json.RawMessage) ([]agent.Block, error)

type toolCallKey struct{}

// SaveToolState attaches a JSON receipt to the active call. Store a stable
// operation ID before submitting an external effect when the service allows it.
func SaveToolState(ctx context.Context, data json.RawMessage) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	sub, ok := CurrentSubmission(ctx)
	id, bound := ctx.Value(toolCallKey{}).(string)
	if !ok || !bound {
		return ErrIdle
	}
	if !json.Valid(data) {
		return errors.New("invalid tool state")
	}
	h := sub.conversation.h
	h.mu.Lock()
	defer h.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	s, err := h.read(sub.conversation.id)
	if err != nil {
		return err
	}
	if s.Aborting || s.Phase != "tool" || len(s.Active) == 0 || s.Active[0] != sub.id ||
		len(s.Pending) == 0 || s.Pending[0].ID != id {
		return ErrIdle
	}
	s.ToolState = data
	if err := h.commit(s); err != nil {
		return err
	}
	checkpointEvent(ctx, s.Phase)
	return nil
}

func (h *Harness) invoke(ctx context.Context, b agent.Block, saved json.RawMessage) (blocks []agent.Block, err error) {
	defer func() {
		if recover() != nil {
			err = errors.New("tool panicked")
		}
	}()
	ctx, cancel := context.WithCancel(context.WithValue(ctx, toolCallKey{}, b.ID))
	defer cancel()
	ctx = h.toolProgress(ctx, b)
	if restore := h.options.RecoverTools[b.Name]; restore != nil && len(saved) > 0 {
		return restore(ctx, b, saved)
	}
	return h.runner.Call(ctx, h.options.Tools, b)
}
