package agent

import (
	"encoding/json"
	"testing"
)

func TestEstimatedTokens(t *testing.T) {
	tests := []struct {
		name string
		m    Message
		want int
	}{
		{"empty assistant", Message{Role: "assistant"}, 0},
		{
			"one rounding",
			Message{Role: "user", Content: []Block{{Type: "text", Text: "ёж"}, {Type: "text", Text: "🌍"}}},
			1,
		},
		{"tool image", Message{Role: "toolResult", Content: []Block{{Type: "image"}, {Type: "text", Text: "A"}}}, 1201},
		{"assistant", Message{Role: "assistant", Content: []Block{
			{Type: "thinking", Thinking: "🔎"},
			{Type: "text", Text: "да"},
			{Type: "toolCall", Name: "edit", Arguments: json.RawMessage(`{ "path": "\u003cA\u003e" }`)},
		}}, 6},
		{"system", Message{Role: "system", Content: Text("A"), SystemFields: &SystemFields{
			Sections:   json.RawMessage(`{"first":"бу","next":null}`),
			ToolsAdded: []json.RawMessage{json.RawMessage(`{"name":"read"}`), json.RawMessage(`{"name":"edit"}`)},
		}}, 9},
		{"bash", Message{Role: "bashExecution", Command: "dir", ShellResult: &ShellResult{Output: "ёж"}}, 2},
		{
			"excluded",
			Message{
				Role:               "bashExecution",
				Command:            "dir",
				ShellResult:        &ShellResult{Output: "1"},
				ExcludeFromContext: true,
			},
			0,
		},
		{
			"summary",
			Message{Role: "user", Summary: &ContextSummary{Summary: "🌍"}, Content: Text("transcript wrapper")},
			1,
		},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if got := tc.m.EstimatedTokens(); got != tc.want {
				t.Fatalf("got %d, want %d", got, tc.want)
			}
		})
	}
}

func TestJSONChars(t *testing.T) {
	for raw, want := range map[string]string{
		`{ "path" : "a\/b" }`:        `{"path":"a/b"}`,
		`"\u0026\u003c\u2028\u003e"`: "\"&<\u2028>\"",
		`"\\u003c"`:                  `"\\u003c"`,
		`"\u000a\u0001\u0022\u005c"`: `"\n\u0001\"\\"`,
		`"\ud83c\udf0d"`:             `"🌍"`,
	} {
		if n := jsonChars(json.RawMessage(raw)); n != UTF16Len(want) {
			t.Errorf("%s got %d want %d", raw, n, UTF16Len(want))
		}
	}
}
