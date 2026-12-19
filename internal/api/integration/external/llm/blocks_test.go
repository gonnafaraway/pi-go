package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestTextBlockBoundaries(t *testing.T) {
	c := Client{}
	h := []agent.Message{{Role: "toolResult", ToolCallID: "c1", ToolName: "codemode", Content: []agent.Block{
		{Type: "text", Text: "Script completed"}, {Type: "text", Text: "42"},
	}}}
	for _, encode := range []func([]agent.Message, []agent.Tool) (string, object){c.openAI, c.responses, c.google} {
		path, body := encode(h, nil)
		raw, err := json.Marshal(body)
		if err != nil || !strings.Contains(string(raw), `Script completed\n42`) {
			t.Fatal(path, string(raw), err)
		}
	}
}
