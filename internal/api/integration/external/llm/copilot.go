package llm

import (
	"net/http"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func copilotHeaders(req *http.Request, history []agent.Message, key string) {
	req.Header.Set("User-Agent", "pi-go")
	req.Header.Set("Openai-Intent", "conversation-edits")
	req.Header.Set("X-Initiator", "user")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if n := len(history); n > 0 && history[n-1].Role != "user" {
		req.Header.Set("X-Initiator", "agent")
	}
	for _, m := range history {
		if m.Role != "user" && m.Role != "toolResult" {
			continue
		}
		for _, b := range m.Content {
			if b.Type == "image" {
				req.Header.Set("Copilot-Vision-Request", "true")
				return
			}
		}
	}
}
