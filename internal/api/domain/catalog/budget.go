package catalog

// ThinkingBudgets holds token budgets for the four numeric reasoning levels.
// Extended levels share the high budget. Adaptive models use effort instead.
type ThinkingBudgets map[string]int

func (b ThinkingBudgets) Lookup(level string) (int, bool) {
	if level == "max" || level == "xhigh" {
		level = "high"
	}
	value, ok := b[level]
	return value, ok
}

// Budget reserves room for an answer when reasoning and output share a cap.
// A zero ceiling means that the provider did not declare a limit.
func (b ThinkingBudgets) Budget(level string, ceiling int) int {
	n, custom := b.Lookup(level)
	if !custom {
		switch level {
		case "minimal":
			n = 1024
		case "low":
			n = 2048
		case "medium":
			n = 8192
		case "high", "xhigh", "max":
			n = 16384
		default:
			return 0
		}
	}
	if ceiling > 0 {
		n = min(n, ceiling-1024)
	}
	return max(n, 0)
}

// OutputLimit follows Pi AI's context safety margin. On a nearly full window
// reduce the margin to 4096 tokens and keep at most 32768 tokens for output.
func (m Model) OutputLimit(input int) int {
	if m.ContextWindow <= 0 || m.MaxTokens <= 0 {
		return m.MaxTokens
	}
	margin := max(4096, (input*15+99)/100)
	room := m.ContextWindow - input - margin
	if room < 32768 {
		room = min(32768, m.ContextWindow-input-4096)
	}
	return min(m.MaxTokens, max(1, room))
}
