package chat_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type sequence struct{ calls, summaries int }

func (*sequence) Definitions() []agent.Tool { return []agent.Tool{{Name: "read"}} }
func (*sequence) Execute(context.Context, string, json.RawMessage) (string, error) {
	return strings.Repeat("x", 280), nil
}
func (*sequence) ContextSize() int { return 180 }

func (m *sequence) Complete(
	_ context.Context,
	h []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	if len(tools) == 0 {
		m.summaries++
		return agent.Message{Content: agent.Text("goal and first result")}, nil
	}
	m.calls++
	if m.calls == 3 {
		if len(h) != 3 || h[1].Content[0].ID != "call2" || h[2].ToolCallID != "call2" ||
			!strings.Contains(session.Text(h[0]), "first result") {
			return agent.Message{}, fmt.Errorf("invalid split: %v", h)
		}
		return agent.Message{Content: agent.Text("complete")}, nil
	}
	return agent.Message{
		Content: []agent.Block{
			{Type: "toolCall", Name: "read", ID: fmt.Sprintf("call%d", m.calls), Arguments: json.RawMessage(`{}`)},
		},
	}, nil
}

func TestCompactInsideTurn(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	model := new(sequence)
	c := chat.New(model, model, log, nil)
	c.ConfigureCompaction(0, 40, 80, true)
	var all []agent.Message
	err = c.Prompt(t.Context(), "goal", func(e agent.Event) {
		if e.Type == "agent_end" {
			all = e.Messages
		}
	})
	if err != nil || len(all) != 6 || model.summaries != 1 || model.calls != 3 {
		t.Fatal(err, len(all), model)
	}
	reloaded, err := session.Load(log.Path)
	if err != nil || len(reloaded.History()) != 4 {
		t.Fatal(err)
	}
}
