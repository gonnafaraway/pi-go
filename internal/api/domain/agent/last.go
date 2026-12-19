package agent

import "strings"

// LastAssistantText ignores empty aborted turns and tool-only calls.
func LastAssistantText(history []Message) string {
	for i := len(history) - 1; i >= 0; i-- {
		m := history[i]
		if m.Role != "assistant" {
			continue
		}
		var text strings.Builder
		for _, b := range m.Content {
			if b.Type == "text" {
				text.WriteString(b.Text)
			}
		}
		reply := strings.TrimSpace(text.String())
		if reply != "" || m.StopReason == "stop" {
			return reply
		}
	}
	return ""
}
