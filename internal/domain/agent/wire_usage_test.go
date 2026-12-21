package agent

import (
	"encoding/json"
	"testing"
)

func TestAssistantWireDefaultsMissingCost(t *testing.T) {
	for _, usage := range []*Usage{nil, {Input: 7, TotalTokens: 7}} {
		msg := Message{Role: "assistant", Content: Text("ok"), Usage: usage}
		data, err := json.Marshal(msg.Wire())
		if err != nil {
			t.Fatal(err)
		}
		var decoded Message
		if err := json.Unmarshal(data, &decoded); err != nil {
			t.Fatal(err)
		}
		if decoded.Usage == nil || decoded.Usage.Cost == nil ||
			usage != nil && decoded.Usage.Input != usage.Input {
			t.Fatalf("invalid wire usage: %s", data)
		}
		if msg.Usage != usage || usage != nil && usage.Cost != nil {
			t.Fatal("wire encoding changed internal usage")
		}
	}
}
