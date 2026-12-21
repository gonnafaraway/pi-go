package agent

import "testing"

func TestLastAssistantText(t *testing.T) {
	history := []Message{
		{
			Role: "assistant",
			Content: []Block{
				{Type: "text", Text: "  Привет"},
				{Type: "thinking", Thinking: "private"},
				{Type: "text", Text: "!\n"},
			},
		},
		{Role: "assistant", StopReason: "toolUse", Content: []Block{{Type: "toolCall"}}},
		{Role: "toolResult", Content: Text("ignored")},
		{Role: "assistant", StopReason: "aborted", Content: Text(" ")},
	}
	if got := LastAssistantText(history); got != "Привет!" {
		t.Fatal(got)
	}
	history[3].StopReason = "stop"
	if got := LastAssistantText(history); got != "" {
		t.Fatal(got)
	}
}
