package llm

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestAnthropicStream(t *testing.T) {
	raw := `data: {"type":"content_block_start","content_block":{"type":"text","text":""}}
data: {"type":"content_block_delta","delta":{"text":"hello"}}
data: {"type":"content_block_stop"}
data: {"type":"content_block_start","content_block":{"type":"tool_use","id":"a","name":"read"}}
data: {"type":"content_block_delta","delta":{"partial_json":"{\"path\":\"x\"}"}}
data: {"type":"content_block_stop"}
data: {"type":"message_stop"}`
	var text strings.Builder
	blocks, err := readAnthropic(strings.NewReader(raw), func(s string) { text.WriteString(s) })
	if err != nil || len(blocks) != 2 || text.String() != "hello" || string(blocks[1].Arguments) != `{"path":"x"}` {
		t.Fatalf("%v %v", blocks, err)
	}
}

func TestIncompleteStream(t *testing.T) {
	_, err := readOpenAI(strings.NewReader(`data: {"choices":[{"delta":{"content":"a"}}]}`), func(string) {})
	if !errors.Is(err, io.ErrUnexpectedEOF) {
		t.Fatal(err)
	}
}
