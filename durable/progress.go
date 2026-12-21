package durable

import (
	"context"

	pi "github.com/gonnafaraway/pi-go"
	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Progress is transient. A listener receives either a model delta or a tool
// update on the invoking worker. Different conversations may run concurrently.
type Progress struct {
	ConversationID string
	SubmissionID   string
	Delta          string
	ToolName       string
	ToolCallID     string
	Update         *pi.ToolUpdate
}

func (h *Harness) progress(ctx context.Context, p Progress) {
	if h.options.OnProgress == nil || ctx.Err() != nil {
		return
	}
	sub, ok := CurrentSubmission(ctx)
	if !ok {
		return
	}
	p.ConversationID, p.SubmissionID = sub.conversation.id, sub.id
	defer func() {
		if recover() != nil {
			report(ctx, "listener_error")
		}
	}()
	h.options.OnProgress(p)
}

func (h *Harness) toolProgress(ctx context.Context, b pi.Block) context.Context {
	if h.options.OnProgress == nil {
		return ctx
	}
	return agent.WithProgress(ctx, func(update agent.ToolUpdate) {
		h.progress(ctx, Progress{ToolName: b.Name, ToolCallID: b.ID, Update: &update})
	})
}
