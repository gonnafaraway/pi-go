package chat_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type manyTurns struct{ calls, executions int }

func (m *manyTurns) Definitions() []agent.Tool { return []agent.Tool{{Name: "step"}} }
func (m *manyTurns) Execute(context.Context, string, json.RawMessage) (string, error) {
	m.executions++
	return "done", nil
}

func (m *manyTurns) Complete(
	ctx context.Context,
	h []agent.Message,
	_ []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	m.calls++
	if m.calls > 1 && h[len(h)-1].Role != "toolResult" {
		return agent.Message{}, errors.New("duplicate user input")
	}
	if m.calls == 68 {
		return agent.Message{Content: agent.Text("finished")}, nil
	}
	return agent.Message{
		Content: []agent.Block{{Type: "toolCall", Name: "step", Arguments: json.RawMessage("{}")}},
	}, ctx.Err()
}

func TestContinueBeyond64Turns(t *testing.T) {
	m := new(manyTurns)
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	c := chat.New(m, m, log, nil)
	if c.Continue(t.Context(), nil, nil) == nil {
		t.Fatal("empty history accepted")
	}
	if err = c.SetTurnLimit(2); err != nil {
		t.Fatal(err)
	}
	if err = c.Prompt(t.Context(), "start", nil); err == nil || m.executions != 2 {
		t.Fatal(err, m.executions)
	}
	restored, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	c = chat.New(m, m, restored, restored.History())
	if err = c.Continue(
		t.Context(),
		nil,
		nil,
	); err != nil || m.executions != 67 || m.calls != 68 ||
		len(c.History()) != 136 {
		t.Fatal(err, m.executions, m.calls, len(c.History()))
	}
	if c.Continue(t.Context(), nil, nil) == nil {
		t.Fatal("completed turn repeated")
	}
}

func TestCancelLongRun(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	m := new(manyTurns)
	c := chat.New(m, m, new(session.Log), nil)
	err := c.Prompt(ctx, "start", func(e agent.Event) {
		if e.Type == "turn_end" && m.calls == 3 {
			cancel()
		}
	})
	if !errors.Is(err, context.Canceled) || m.executions != 3 {
		t.Fatal(err, m.executions)
	}
}
