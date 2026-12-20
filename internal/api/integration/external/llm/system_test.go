package llm

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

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
