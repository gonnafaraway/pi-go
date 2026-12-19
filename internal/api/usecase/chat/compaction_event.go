package chat

import (
	"context"
	"errors"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func compactionEnd(result Compaction, reason string, retry bool, err error) agent.Event {
	end := agent.Event{Type: "compaction_end", Reason: reason, WillRetry: retry && err == nil}
	switch {
	case err == nil:
		end.Compaction = &result
	case errors.Is(err, context.Canceled):
		end.Aborted = true
	default:
		end.ErrorMessage = err.Error()
	}
	return end
}

// CompactWithEvents reports manual compaction through the same stream as
// automatic compaction. The callback executes on the calling goroutine.
func (c *Chat) CompactWithEvents(ctx context.Context, instructions string, emit func(agent.Event)) (Compaction, error) {
	if emit == nil {
		return c.Compact(ctx, instructions)
	}
	emit(agent.Event{Type: "compaction_start", Reason: "manual"})
	result, err := c.Compact(ctx, instructions)
	emit(compactionEnd(result, "manual", false, err))
	return result, err
}
