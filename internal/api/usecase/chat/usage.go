package chat

import "github.com/gonnafaraway/pi-go/internal/api/domain/agent"

// ContextUsage distinguishes a pending measurement from a truly empty context.
type ContextUsage struct {
	Tokens        *int     `json:"tokens"`
	ContextWindow int      `json:"contextWindow"`
	Percent       *float64 `json:"percent"`
}

func (c *Chat) resetUsage() {
	c.usageStart = 0
	c.awaitingUsage = false
	if log, ok := c.log.(interface{ UsageBoundary() (int, bool) }); ok {
		if n, pending := log.UsageBoundary(); n >= 0 {
			c.usageStart = max(0, len(c.history)-n)
			c.awaitingUsage = pending
		}
	}
}

func usageTokens(m agent.Message) int {
	u := m.Usage
	if m.Role != "assistant" || m.StopReason == "error" || m.StopReason == "aborted" || u == nil {
		return 0
	}
	if u.TotalTokens > 0 {
		return u.TotalTokens
	}
	return max(0, u.Input+u.Output+u.CacheRead+u.CacheWrite)
}

func (c *Chat) measuredTokens() (int, bool) {
	for i := len(c.history) - 1; i >= c.usageStart; i-- {
		if n := usageTokens(c.history[i]); n > 0 {
			return n + estimate(c.history[i+1:]), true
		}
	}
	return 0, false
}

func estimate(messages []agent.Message) int {
	var total int
	for i := range messages {
		total += messages[i].EstimatedTokens()
	}
	return total
}

// A transcript can contain several patches to the system prompt. Only the
// live sections and tools count towards a fresh context estimate.
func estimateContext(messages []agent.Message) int {
	var total int
	var state agent.SystemState
	for i := range messages {
		m := &messages[i]
		if m.Role == "system" {
			state.Apply(m)
		} else {
			total += m.EstimatedTokens()
		}
	}
	if current := state.Checkpoint(); current != nil {
		total += current.EstimatedTokens()
	}
	return total
}

func (c *Chat) contextTokens() int {
	if n, ok := c.measuredTokens(); ok {
		return n
	}
	return estimateContext(c.history)
}

// ContextUsage reports the latest trustworthy provider count plus an estimate
// for trailing messages. Compaction invalidates all preceding measurements.
func (c *Chat) ContextUsage() *ContextUsage {
	window := c.window()
	if window <= 0 {
		return nil
	}
	result := &ContextUsage{ContextWindow: window}
	tokens, known := c.measuredTokens()
	if !known {
		if c.awaitingUsage {
			return result
		}
		tokens = estimateContext(c.history)
	}
	percent := 100 * float64(tokens) / float64(window)
	result.Tokens = &tokens
	result.Percent = &percent
	return result
}
