package chat

import (
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// SetBlockImages applies to future provider requests including replayed turns.
// The local journal and tool output remain available to the user.
func (c *Chat) SetBlockImages(block bool) { c.blockImages = block }

func (c *Chat) requestHistory() []agent.Message {
	history := modelHistory(c.history)
	if !c.blockImages {
		return history
	}
	var filtered []agent.Message
	for i, m := range history {
		if !slices.ContainsFunc(m.Content, func(b agent.Block) bool { return b.Type == "image" }) {
			continue
		}
		if filtered == nil {
			filtered = slices.Clone(history)
		}
		filtered[i].Content = withoutImages(m.Content)
	}
	if filtered != nil {
		return filtered
	}
	return history
}

func withoutImages(blocks []agent.Block) []agent.Block {
	const disabled = "Image reading is disabled."
	out := make([]agent.Block, 0, len(blocks))
	lastDisabled := false
	for _, b := range blocks {
		if b.Type == "image" {
			b = agent.Block{Type: "text", Text: disabled}
		}
		isDisabled := b.Type == "text" && b.Text == disabled
		if !isDisabled || !lastDisabled {
			out = append(out, b)
		}
		lastDisabled = isDisabled
	}
	return out
}
