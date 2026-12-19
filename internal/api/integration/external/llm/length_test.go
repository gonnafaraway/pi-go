package llm

import (
	"io"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestProviderLengthSignals(t *testing.T) {
	type reader func(io.Reader, func(string), *agent.Message, ...*updates) ([]agent.Block, error)
	for _, tc := range []struct {
		name string
		read reader
		data string
	}{
		{"chat", completionStream, `data: {"choices":[{"delta":{"tool_calls":[{"index":0,"id":"c","function":{"name":"step","arguments":"{"}}]},"finish_reason":"length"}]}
data: [DONE]`},
		{"responses", responsesStream, `data: {"type":"response.output_item.added","output_index":0,"item":{"type":"function_call","name":"step","call_id":"c"}}
data: {"type":"response.incomplete","response":{"status":"incomplete","incomplete_details":{"reason":"max_output_tokens"}}}`},
		{"google", googleStream, `data: {"candidates":[{"content":{"parts":[{"text":"part"}]},"finishReason":"MAX_TOKENS"}]}`},
		{"anthropic", anthropicStream, `data: {"type":"content_block_start","content_block":{"type":"tool_use","id":"c","name":"step"}}
data: {"type":"content_block_delta","delta":{"partial_json":"{"}}
data: {"type":"content_block_stop"}
data: {"type":"message_delta","delta":{"stop_reason":"max_tokens"}}
data: {"type":"message_stop"}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var m agent.Message
			blocks, err := tc.read(strings.NewReader(tc.data), func(string) {}, &m)
			if err != nil || len(blocks) != 1 || m.StopReason != "length" {
				t.Fatal(m, blocks, err)
			}
		})
	}
}
