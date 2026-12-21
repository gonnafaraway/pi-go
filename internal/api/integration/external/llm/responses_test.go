package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestResponsesStream(t *testing.T) {
	raw := `data: {"type":"response.output_text.delta","output_index":0,"delta":"hi"}
data: {"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","call_id":"c","name":"read","arguments":"{\"path\":\"a\"}"}}
data: {"type":"response.completed","response":{"status":"completed","usage":{"input_tokens":100,"output_tokens":4,"input_tokens_details":{"cached_tokens":30,"cache_write_tokens":5}}}}`
	var m agent.Message
	var text strings.Builder
	blocks, err := responsesStream(strings.NewReader(raw), func(s string) { text.WriteString(s) }, &m)
	if err != nil || len(blocks) != 2 || blocks[1].ID != "c" || blocks[0].Text != "hi" || text.String() != "hi" {
		t.Fatalf("stream: %v %v", blocks, err)
	}
	if m.Usage == nil || m.Usage.TotalTokens != 104 || m.Usage.Input != 65 || m.Usage.CacheRead != 30 ||
		m.Usage.CacheWrite != 5 {
		t.Fatal(m.Usage)
	}
}

func TestResponsesRejectTruncation(t *testing.T) {
	for _, end := range []string{"[DONE]", `{"type":"response.incomplete"}`, `{"type":"response.failed"}`} {
		raw := `data: {"type":"response.output_item.done","output_index":1,"item":{"type":"function_call","call_id":"c","name":"bash","arguments":"{}"}}` + "\ndata: " + end
		blocks, err := responsesStream(strings.NewReader(raw), func(string) {}, &agent.Message{})
		if err == nil || len(blocks) != 0 {
			t.Fatal("accepted incomplete response")
		}
	}
}

func TestImageEncoding(t *testing.T) {
	history := []agent.Message{
		{Role: "user", Content: []agent.Block{{Type: "image", Data: "abcd", MIMEType: "image/png"}}},
	}
	c := Client{}
	for _, fn := range []func([]agent.Message) (string, object){c.openAI, func(h []agent.Message) (string, object) { m, _ := c.metadata(); return c.anthropic(h, m) }, c.responses} {
		path, body := fn(history)
		b, err := json.Marshal(body)
		if err != nil || !strings.Contains(string(b), "image/png") || !strings.Contains(string(b), "abcd") {
			t.Fatal(path, string(b), err)
		}
	}
}

func TestProviderUsage(t *testing.T) {
	var m agent.Message
	_, err := completionStream(
		strings.NewReader(
			`data: {"choices":[],"usage":{"prompt_tokens":12,"completion_tokens":4,"prompt_tokens_details":{"cached_tokens":2}}}
data: [DONE]`,
		),
		func(string) {},
		&m,
	)
	if err != nil || m.Usage.Input != 10 || m.Usage.TotalTokens != 16 {
		t.Fatal(m.Usage, err)
	}
	_, err = anthropicStream(
		strings.NewReader(
			`data: {"type":"message_start","message":{"usage":{"input_tokens":10,"cache_read_input_tokens":5,"cache_creation_input_tokens":4}}}
data: {"type":"message_delta","usage":{"output_tokens":6}}
data: {"type":"message_stop"}`,
		),
		func(string) {},
		&m,
	)
	if err != nil || m.Usage.TotalTokens != 25 || m.Usage.CacheRead != 5 {
		t.Fatal(m.Usage, err)
	}
}
