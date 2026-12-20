package chat_test

import (
	"context"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type earlyStop struct {
	sequence
	output     int
	repeated   bool
	wrongModel bool
}

func (*earlyStop) MaxOutputTokens() int                    { return 200 }
func (*earlyStop) ModelIdentity() (string, string, string) { return "local", "primary", "" }

func (m *earlyStop) Complete(
	_ context.Context,
	h []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	if len(tools) == 0 {
		m.summaries++
		return agent.Message{Content: agent.Text("previous work")}, nil
	}
	m.calls++
	if m.calls == 1 || m.repeated {
		answer := agent.Message{
			Model:      "primary",
			StopReason: "length",
			Usage:      &agent.Usage{Input: 100, Output: m.output},
		}
		if m.wrongModel {
			answer.Model = "other"
		}
		if m.output > 0 {
			answer.Content = agent.Text("unfinished")
		}
		return answer, nil
	}
	return agent.Message{Content: agent.Text("done " + session.Text(h[len(h)-1]))}, nil
}

func TestEarlyLengthRecovery(t *testing.T) {
	for _, tc := range []struct {
		name                   string
		output                 int
		repeat, wrong, disable bool
		attempts               int
		wantErr                string
	}{
		{"empty", 0, false, false, false, 2, ""},
		{"partial", 35, false, false, false, 2, ""},
		{"twice", 20, true, false, false, 2, "after one"},
		{"full", 200, false, false, false, 1, "token limit"},
		{"mismatch", 0, false, true, false, 1, "token limit"},
		{"disabled", 0, false, false, true, 1, "token limit"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			log, _, err := session.Open(t.TempDir(), "", false, false)
			if err != nil {
				t.Fatal(err)
			}
			for _, role := range []string{"user", "assistant"} {
				if err = log.Append(agent.Message{Role: role, Content: agent.Text("earlier")}); err != nil {
					t.Fatal(err)
				}
			}
			m := &earlyStop{output: tc.output, repeated: tc.repeat, wrongModel: tc.wrong}
			c := chat.New(m, m, log, log.History())
			c.ConfigureCompaction(100000, 16384, 2, !tc.disable)
			err = c.Prompt(t.Context(), "current", func(agent.Event) {})
			if (err == nil) != (tc.wantErr == "") || err != nil && !strings.Contains(err.Error(), tc.wantErr) ||
				m.calls != tc.attempts ||
				m.summaries != tc.attempts-1 {
				t.Fatal(err, m.calls, m.summaries)
			}
			reopened, err := session.Load(log.Path)
			if err != nil {
				t.Fatal(err)
			}
			if tc.attempts == 2 {
				want := 100 + tc.output
				if tc.repeat {
					want *= 2
				}
				if reopened.Stats().Tokens.Total != want {
					t.Fatal(reopened.Stats())
				}
				for _, message := range reopened.History() {
					if message.StopReason == "length" {
						t.Fatal("truncated reply leaked into context")
					}
				}
				if !tc.repeat && agent.LastAssistantText(reopened.History()) != "done current" {
					t.Fatal(reopened.History())
				}
			}
		})
	}
}
