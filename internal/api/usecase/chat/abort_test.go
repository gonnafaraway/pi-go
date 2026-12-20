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

type interruptedModel struct {
	cancel context.CancelFunc
}

func (*interruptedModel) Definitions() []agent.Tool { return []agent.Tool{{Name: "read"}} }

func (*interruptedModel) Execute(context.Context, string, json.RawMessage) (string, error) {
	panic("attempted an unfinished tool call")
}

func (m *interruptedModel) Complete(
	ctx context.Context,
	h []agent.Message,
	_ []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	if len(h) != 1 || h[0].Role != "user" || session.Text(h[0]) != "continue here" {
		return agent.Message{}, errors.New("replayed an interrupted message or lost the prompt")
	}
	if m.cancel != nil {
		m.cancel()
		return agent.Message{Content: []agent.Block{
			{Type: "text", Text: "unfinished"},
			{Type: "toolCall", ID: "partial", Name: "read", Arguments: json.RawMessage(`{"invalid":`)},
		}}, ctx.Err()
	}
	return agent.Message{Content: agent.Text("complete")}, nil
}

func TestAbortAndContinueAfterRestart(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	model := &interruptedModel{cancel: cancel}
	c := chat.New(model, model, log, nil)
	var events []agent.Event
	err = c.Prompt(ctx, "continue here", func(e agent.Event) { events = append(events, e) })
	if !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if len(events) < 4 {
		t.Fatal("missing terminal events")
	}
	end := events[len(events)-4:]
	if end[0].Type != "message_end" || end[0].Message.StopReason != "aborted" || end[1].Type != "turn_end" ||
		end[1].Message.Timestamp != end[0].Message.Timestamp || end[2].Type != "agent_end" || len(end[2].Messages) != 2 ||
		end[3].Type != "agent_settled" || !end[3].Aborted {
		t.Fatal("inconsistent cancellation events", end)
	}
	saved, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	history := saved.History()
	if len(history) != 2 || history[1].StopReason != "aborted" || session.Text(history[1]) != "unfinished" ||
		history[1].ErrorMessage != "Request aborted" || len(history[1].Content) != 1 {
		t.Fatal("wrong interrupted message", history)
	}
	model.cancel = nil
	resumed := chat.New(model, model, saved, history)
	if err := resumed.Continue(t.Context(), nil, nil); err != nil {
		t.Fatal(err)
	}
	if got := resumed.History(); len(got) != 3 || got[1].StopReason != "aborted" || session.Text(got[2]) != "complete" {
		t.Fatal("lost history", got)
	}
}
