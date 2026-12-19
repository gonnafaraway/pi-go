package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestInterleavedResponses(t *testing.T) {
	raw := `data: {"type":"response.output_item.added","output_index":1,"item":{"id":"fc_B","type":"function_call","name":"read","call_id":"B"}}
data: {"type":"response.output_item.added","output_index":0,"item":{"id":"fc_A","type":"function_call","name":"ls","call_id":"A"}}
data: {"type":"response.function_call_arguments.delta","output_index":1,"delta":"{\"path\":"}
data: {"type":"response.function_call_arguments.delta","output_index":0,"delta":"{}"}
data: {"type":"response.function_call_arguments.done","output_index":1,"arguments":"{\"path\":\"file\"}"}
data: {"type":"response.completed","response":{"status":"completed"}}`
	var deltas strings.Builder
	u := &updates{indices: map[streamKey]int{}, closed: map[int]bool{}, emit: func(e agent.Update) {
		if e.Type == "toolcall_delta" && e.ContentIndex == 0 {
			deltas.WriteString(e.Delta)
		}
	}}
	result, err := responsesStream(strings.NewReader(raw), func(string) {}, &agent.Message{}, u)
	if err != nil || len(result) != 2 || result[0].ID != "A" || result[1].ID != "B" ||
		string(result[0].Arguments) != "{}" ||
		string(result[1].Arguments) != `{"path":"file"}` ||
		deltas.String() != string(result[1].Arguments) {
		t.Fatal(result, deltas.String(), err)
	}
	for _, bad := range []string{strings.Replace(raw, "response.completed", "response.incomplete", 1), strings.Replace(raw, `"delta":"{}"`, `"delta":"{"`, 1), strings.Replace(raw, `"status":"completed"`, `"output":[{"type":"function_call","call_id":"changed"}]`, 1)} {
		if b, err := responsesStream(
			strings.NewReader(bad),
			func(string) {},
			&agent.Message{},
		); err == nil ||
			len(b) != 0 {
			t.Fatal("unsafe partial calls", b)
		}
	}
}

func TestResponsesReasoningReplay(t *testing.T) {
	raw := `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"reasoning","id":"rs_1"}}
data: {"type":"response.reasoning_summary_text.delta","output_index":0,"delta":"summary"}
data: {"type":"response.reasoning_summary_part.done","output_index":0}
data: {"type":"response.output_item.done","output_index":0,"item":{"type":"reasoning","id":"rs_1","summary":[{"type":"summary_text","text":"summary"}]}}
data: {"type":"response.output_text.delta","output_index":1,"delta":"answer"}
data: {"type":"response.completed","response":{"output":[{"type":"reasoning","id":"rs_1","encrypted_content":"opaque"}]}}`
	var visible strings.Builder
	m := agent.Message{Role: "assistant", Provider: "test", Model: "m", API: "openai-responses"}
	blocks, err := responsesStream(strings.NewReader(raw), func(text string) { visible.WriteString(text) }, &m)
	if err != nil || len(blocks) != 2 || blocks[0].Thinking != "summary" || visible.String() != "answer" {
		t.Fatal(blocks, err)
	}
	m.Content = blocks
	for _, model := range []string{"m", "other"} {
		c := Client{Provider: "test", Model: model, API: m.API, Thinking: "high"}
		_, body := c.responses([]agent.Message{m}, nil)
		input, err := json.Marshal(body["input"])
		if err != nil || strings.Contains(string(input), "opaque") != (model == "m") {
			t.Fatal(string(input), err)
		}
	}
}
