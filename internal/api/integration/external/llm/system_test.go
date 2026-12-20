package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

func TestReplayedPromptIsNotDuplicated(t *testing.T) {
	c := Client{System: "current"}
	system := agent.Message{Role: "system", SystemFields: &agent.SystemFields{
		Sections:   json.RawMessage(`{"preamble":"current"}`),
		ToolsAdded: []json.RawMessage{json.RawMessage(`{"name":"unregistered"}`)},
	}}
	history := []agent.Message{system, {Role: "user", Content: agent.Text("go")}}
	for range 2 {
		filtered := c.replaySystem(history)
		if c.System != "current" || len(filtered) != 1 || filtered[0].Role != "user" ||
			len(history[0].ToolsAdded) != 1 {
			t.Fatal("duplicated prompt or mutated history")
		}
	}
}

func TestRuntimePromptKeepsExtensionSections(t *testing.T) {
	c := Client{System: "current", Instructions: agent.PromptSections{Preamble: "current"}}
	m := agent.Message{Role: "system", SystemFields: &agent.SystemFields{
		Sections: json.RawMessage(`{"preamble":"old","model":"old model","cwd":"old cwd","extension":"keep"}`),
	}}
	c.replaySystem([]agent.Message{m})
	if c.System != "current\n\nkeep" {
		t.Fatal(c.System)
	}
}

func TestCollapseTranscriptSystem(t *testing.T) {
	var history []agent.Message
	raw := `[{"role":"system","content":"start","sections":{"z":"old","a":"keep","b":"delete"},"toolsAdded":[{"name":"unregistered"}]},
 {"role":"user","content":"question"},
 {"role":"system","content":[{"type":"text","text":"update"}],"sections":{"z":"new","b":null}},
 {"role":"assistant","content":"answer"}]`
	if err := json.Unmarshal([]byte(raw), &history); err != nil {
		t.Fatal(err)
	}
	c := Client{System: "profile", API: "openai-responses", Model: "demo"}
	_, data, err := c.payload(history, nil, catalog.Model{})
	if err != nil {
		t.Fatal(err)
	}
	var result struct {
		Instructions string
		Input        []struct{ Role string }
	}
	if err = json.Unmarshal(data, &result); err != nil {
		t.Fatal(err)
	}
	if result.Instructions != "profile\n\nstart\n\nupdate\n\nnew\n\nkeep" ||
		len(result.Input) != 2 || result.Input[0].Role != "user" || result.Input[1].Role != "assistant" ||
		strings.Contains(string(data), "unregistered") {
		t.Fatal(string(data))
	}
	if c.System != "profile" || history[0].Role != "system" || history[2].Role != "system" {
		t.Fatal("mutated caller state")
	}
}
