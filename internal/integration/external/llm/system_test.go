package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/domain/catalog"
)

func TestQwen3ToolProtocol(t *testing.T) {
	tools := []agent.Tool{{Name: "lookup", Parameters: map[string]any{"type": "object"}}}
	for _, tt := range []struct {
		model string
		want  bool
	}{
		{"Qwen/Qwen3-8B", true},
		{"qwen3:4b", true},
		{"qwen3-1.7b-q8_0", true},
		{"qwen3-coder-30b", false},
		{"qwen3.5-9b", false},
		{"other", false},
	} {
		t.Run(tt.model, func(t *testing.T) {
			client := Client{API: "openai-completions", Model: tt.model, System: "original"}
			check := func(tools []agent.Tool, want bool) {
				t.Helper()
				_, raw, err := client.payload(nil, tools, catalog.Model{})
				if err != nil {
					t.Fatal(err)
				}
				var request struct {
					Messages     []struct{ Content string }
					Instructions string
				}
				if err := json.Unmarshal(raw, &request); err != nil {
					t.Fatal(err)
				}
				got := request.Instructions
				if len(request.Messages) > 0 {
					got = request.Messages[0].Content
				}
				expected := "original"
				if want {
					expected += "\n\n" + qwen3ToolProtocol
				}
				if got != expected || client.System != "original" {
					t.Fatalf("unexpected system prompt %q", got)
				}
			}
			check(tools, false)
			client.Instructions.Preamble = client.System
			check(nil, false)
			check(tools, tt.want)
			check(tools, tt.want)
			client.API = "openai-responses"
			check(tools, false)
		})
	}
}

func TestToolShapedTextIsNotExecutable(t *testing.T) {
	const input = `{"name":"lookup","arguments":{"path":"example"}}`
	encoded, err := json.Marshal(input)
	if err != nil {
		t.Fatal(err)
	}
	stream := `data: {"choices":[{"delta":{"content":` + string(encoded) + `}}]}` + "\n" + "data: [DONE]\n"
	client := Client{API: "openai-completions", Model: "qwen3-8b"}
	blocks, err := client.decode(strings.NewReader(stream), func(string) {}, &agent.Message{}, catalog.Model{})
	if err != nil || len(blocks) != 1 || blocks[0].Type != "text" || blocks[0].Text != input {
		t.Fatalf("got %+v, %v", blocks, err)
	}
}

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
