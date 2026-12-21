package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestAnthropicSignedReplay(t *testing.T) {
	raw := `data: {"type":"content_block_start","content_block":{"type":"thinking","thinking":""}}
data: {"type":"content_block_delta","delta":{"thinking":"summary"}}
data: {"type":"content_block_delta","delta":{"signature":"abc"}}
data: {"type":"content_block_delta","delta":{"signature":"def"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"redacted_thinking","data":"opaque"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"text","text":"answer"}}
data: {"type":"content_block_stop"}
data: {"type":"message_stop"}`
	var visible strings.Builder
	blocks, err := readAnthropic(strings.NewReader(raw), func(v string) { visible.WriteString(v) })
	if err != nil || len(blocks) != 3 || visible.String() != "answer" {
		t.Fatal(blocks, err)
	}
	c := Client{Provider: "anthropic", Model: "claude-opus-4-7", Thinking: "xhigh"}
	history := []agent.Message{
		{Role: "assistant", Model: c.Model, Provider: c.Provider, API: "anthropic-messages", Content: blocks},
	}
	meta, _ := c.metadata()
	_, body := c.anthropic(history, meta)
	data, _ := json.Marshal(body)
	for _, want := range []string{"adaptive", "xhigh", "abcdef", "opaque", "summary"} {
		if !strings.Contains(string(data), want) {
			t.Fatal(string(data))
		}
	}
	c.Model = "claude-haiku-4-5"
	c.Thinking = "medium"
	meta, _ = c.metadata()
	_, body = c.anthropic(history, meta)
	data, _ = json.Marshal(body)
	if strings.Contains(string(data), "abcdef") || strings.Contains(string(data), "opaque") ||
		!strings.Contains(string(data), `"budget_tokens":8192`) {
		t.Fatal(string(data))
	}
}
