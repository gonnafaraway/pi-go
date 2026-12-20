package chat

import (
	"context"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// modelHistory leaves the journal intact for clients and never replays
// unfinished answers or tool calls. The common path shares the input slice.
func modelHistory(history []agent.Message) []agent.Message {
	failed := func(m agent.Message) bool {
		return m.Role == "assistant" && (m.StopReason == "aborted" || m.StopReason == "error")
	}
	if !slices.ContainsFunc(history, failed) {
		return history
	}
	return slices.DeleteFunc(slices.Clone(history), failed)
}

func (c *Chat) recordAborted(m agent.Message, emit func(agent.Event)) error {
	m.Role = "assistant"
	m.StopReason = "aborted"
	m.ErrorMessage = "Request aborted"
	if source, ok := c.model.(interface {
		ModelIdentity() (string, string, string)
	}); ok && m.Provider == "" {
		m.Provider, m.Model, _ = source.ModelIdentity()
	}
	if m.Usage == nil {
		m.Usage = &agent.Usage{Cost: &agent.Cost{}}
	}
	// A partial tool call has no matching result and must never be executed.
	blocks := make([]agent.Block, 0, len(m.Content))
	for _, b := range m.Content {
		if b.Type == "text" || b.Type == "thinking" {
			blocks = append(blocks, b)
		}
	}
	m.Content = blocks
	if err := c.record(m, emit); err != nil {
		return err
	}
	last := c.history[len(c.history)-1]
	emit(agent.Event{Type: "turn_end", Message: &last})
	return context.Canceled
}
