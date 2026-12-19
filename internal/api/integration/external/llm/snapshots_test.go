package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestImmutableStreamPrefixes(t *testing.T) {
	var snapshots []*agent.Message
	u := updates{indices: map[streamKey]int{}, closed: map[int]bool{}, emit: func(e agent.Update) {
		if strings.HasSuffix(e.Type, "_delta") {
			snapshots = append(snapshots, e.Partial)
		}
	}}
	for range 256 {
		u.push(0, "thinking", "🌍", "", "")
		u.push(0, "text", "a", "", "")
	}
	for i, m := range snapshots {
		if m.Content[0].Thinking != strings.Repeat("🌍", 1+i/2) ||
			i > 0 && m.Content[1].Text != strings.Repeat("a", (i+1)/2) {
			t.Fatal("snapshot changed", i)
		}
	}
}

func TestGoogleThinking(t *testing.T) {
	input := `data: {"candidates":[{"content":{"parts":[{"thought":true,"text":"plan","thoughtSignature":"YWJj"}]}}]}
data: {"candidates":[{"content":{"parts":[{"thought":true,"text":" more"},{"text":"yes","thoughtSignature":"ZGVm"},{"text":"!"}]},"finishReason":"STOP"}],"usageMetadata":{"thoughtsTokenCount":3,"candidatesTokenCount":1}}`
	c := Client{Provider: "google", Model: "demo", Thinking: "medium"}
	m := agent.Message{Role: "assistant", Provider: c.Provider, Model: c.Model}
	var visible strings.Builder
	var err error
	m.Content, err = googleStream(strings.NewReader(input), func(s string) { visible.WriteString(s) }, &m)
	if err != nil || len(m.Content) != 2 || visible.String() != "yes!" || m.Content[0].Thinking != "plan more" ||
		m.Usage.Reasoning != 3 {
		t.Fatal(m, err)
	}
	for _, same := range []bool{true, false} {
		if !same {
			c.Model = "other"
		}
		_, body := c.google([]agent.Message{m}, nil)
		raw, err := json.Marshal(body)
		if err != nil || !strings.Contains(string(raw), "includeThoughts") ||
			strings.Contains(string(raw), "YWJj") != same ||
			strings.Contains(string(raw), "ZGVm") != same {
			t.Fatal(string(raw), err)
		}
	}
}
