package chat

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

type schemaTools struct{ Tools }

func (schemaTools) Definitions() []agent.Tool {
	return []agent.Tool{{Name: "read", Description: "Read files", Parameters: map[string]any{"type": "object"}}}
}

func TestInitialSystemOncePerSession(t *testing.T) {
	log := new(session.Log)
	c := New(nil, schemaTools{}, log, nil)
	prompt := "first instruction"
	c.SetInitialSystem(func() agent.PromptSections { return agent.PromptSections{Preamble: prompt} })
	if log.EntryCount() != 0 {
		t.Fatal("created a transcript before user input")
	}
	for _, want := range []string{"first instruction", "next instruction"} {
		var events []string
		emit := func(e agent.Event) { events = append(events, e.Type) }
		if err := c.recordInitialSystem(emit); err != nil {
			t.Fatal(err)
		}
		c.Switch(log, log.History())
		if err := c.recordInitialSystem(emit); err != nil {
			t.Fatal(err)
		}
		h := log.History()
		if len(h) != 1 || len(events) != 2 || events[0] != "message_start" || events[1] != "message_end" {
			t.Fatal("duplicate initial system", len(h), events)
		}
		var state agent.SystemState
		state.Apply(&h[0])
		if state.Prompt() != want || len(h[0].ToolsAdded) != 1 {
			t.Fatal("wrong instructions or tools")
		}
		var tool agent.Tool
		if err := json.Unmarshal(h[0].ToolsAdded[0], &tool); err != nil || tool.Name != "read" {
			t.Fatal("invalid tool definition", err)
		}
		log = new(session.Log)
		c.Switch(log, nil)
		prompt = "next instruction"
	}
}
