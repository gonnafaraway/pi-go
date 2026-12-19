package chat_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type limited struct {
	manyTurns
	received []agent.Message
}

func (m *limited) Complete(
	_ context.Context,
	h []agent.Message,
	_ []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	m.calls++
	if m.calls == 1 {
		return agent.Message{StopReason: "length", Content: []agent.Block{
			{Type: "toolCall", Name: "step", ID: "one", Arguments: json.RawMessage("{}")},
			{Type: "toolCall", Name: "step", ID: "two", Arguments: json.RawMessage("{}")},
		}}, nil
	}
	m.received = h
	return agent.Message{Content: agent.Text("corrected")}, nil
}

func TestTruncatedBatchSkipsAllTools(t *testing.T) {
	m := new(limited)
	c := chat.New(m, m, new(session.Log), nil)
	failures := 0
	err := c.Prompt(t.Context(), "start", func(e agent.Event) {
		if e.Type == "tool_execution_end" && e.IsError {
			failures++
		}
	})
	if err != nil || m.executions != 0 || m.calls != 2 || failures != 2 || len(m.received) != 4 {
		t.Fatal(err, m, failures)
	}
	if m.received[1].StopReason != "length" || !m.received[2].IsError || !m.received[3].IsError ||
		m.received[2].ToolCallID != "one" ||
		m.received[3].ToolCallID != "two" {
		t.Fatal(m.received)
	}
}
