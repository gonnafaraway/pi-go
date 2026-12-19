package agent

import (
	"encoding/json"
	"strings"
	"testing"
)

func TestWirePreservesDeltaAndHidesSnapshots(t *testing.T) {
	message := &Message{Role: "assistant", Content: Text("previous text"), Usage: &Usage{Input: 12, Output: 4}}
	message.Content = append(message.Content, Block{Type: "toolCall", ID: "abc", Name: "read"})
	for _, tc := range []struct {
		update Update
		want   string
	}{
		{Update{Type: "text_delta", Delta: "new"}, `"delta":"new"`},
		{Update{Type: "toolcall_start", ContentIndex: 1}, `"id":"abc","toolName":"read"`},
		{Update{Type: "toolcall_end", ContentIndex: 1, ToolCall: &message.Content[1]}, `"toolCall":{"type":"toolCall"`},
		{Update{Type: "thinking_end", Content: "done"}, `"content":"done"`},
	} {
		tc.update.Partial = message
		event := Event{Type: "message_update", Message: message, Delta: "duplicate", AssistantMessageEvent: &tc.update}
		data, err := json.Marshal(event.Wire())
		if err != nil {
			t.Fatal(err)
		}
		raw := string(data)
		if !strings.Contains(raw, tc.want) || !strings.Contains(raw, `"cost":{"input":0`) ||
			!strings.Contains(raw, `"input":12,"output":4`) {
			t.Fatal(raw)
		}
		for _, unwanted := range []string{"previous text", "duplicate", `"partial"`, `"message"`} {
			if strings.Contains(raw, unwanted) {
				t.Fatal(raw)
			}
		}
		if tc.update.Partial != message || message.Usage.Cost != nil {
			t.Fatal("modified original snapshot")
		}
	}
}

func TestWireMissingPartial(t *testing.T) {
	event := Event{Type: "message_update", Delta: "hi"}
	data, err := json.Marshal(event.Wire())
	if err != nil || !strings.Contains(string(data), `"type":"text_delta","delta":"hi","contentIndex":0`) {
		t.Fatal(string(data), err)
	}
}
