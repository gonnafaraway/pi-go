package agent_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

type scriptedModel struct{ delay time.Duration }

func (m scriptedModel) Complete(context.Context, []pi.Message, []pi.Tool, func(string)) (pi.Message, error) {
	if m.delay > 0 {
		time.Sleep(m.delay)
	}
	return pi.Message{
		Role:       "assistant",
		Provider:   "local",
		Model:      "local",
		API:        "openai-completions",
		StopReason: "stop",
		Content:    []pi.Block{{Type: "text", Text: "pong"}},
	}, nil
}

type memoryTurn struct{ last pi.Message }

func (*memoryTurn) Definitions() []pi.Tool { return nil }
func (*memoryTurn) Execute(context.Context, string, json.RawMessage) (string, error) {
	panic("unexpected tool")
}
func (j *memoryTurn) Append(m pi.Message) error { j.last = m; return nil }

func BenchmarkAgentTurn(b *testing.B) {
	for _, tc := range []struct {
		name  string
		delay time.Duration
	}{{"local", 0}, {"wait5ms", 5 * time.Millisecond}} {
		b.Run(tc.name, func(b *testing.B) {
			ctx := b.Context()
			model := scriptedModel{tc.delay}
			for b.Loop() {
				journal := new(memoryTurn)
				c := pi.New(model, journal, journal, nil)
				if err := c.Prompt(ctx, "ping", nil); err != nil || journal.last.Content[0].Text != "pong" {
					b.Fatal(err)
				}
			}
		})
	}
}
