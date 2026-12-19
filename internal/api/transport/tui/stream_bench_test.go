package tui

import (
	"context"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

const terminalFragments = 1024

type burstModel struct{ fragment string }

func (m burstModel) Complete(
	_ context.Context,
	_ []agent.Message,
	_ []agent.Tool,
	delta func(string),
) (agent.Message, error) {
	for range terminalFragments {
		delta(m.fragment)
	}
	return agent.Message{Content: agent.Text(strings.Repeat(m.fragment, terminalFragments))}, nil
}

// Exercise the same prompt and event path as a full-screen turn, without
// network latency, input pacing or the terminal emulator's own rendering.
func BenchmarkTerminalStream(b *testing.B) {
	for _, tc := range []struct{ name, fragment string }{
		{"lines", "0123456789abcde\n"},
		{"unbroken", "0123456789abcdef"},
	} {
		b.Run(tc.name, func(b *testing.B) {
			want := strings.Repeat(tc.fragment, terminalFragments)
			b.ReportAllocs()
			for b.Loop() {
				log := new(session.Log)
				c := chat.New(burstModel{tc.fragment}, echo{}, log, nil)
				s := newScreen(b.Context(), env.Options{}, c, log, nil)
				s.send = func(v tea.Msg) { s.Update(v) }
				s.resize(100, 30)
				result := s.startPrompt("read")().(finished)
				if result.err != nil {
					b.Fatal(result.err)
				}
				s.Update(result)
				if !strings.Contains(s.transcript.String(), want) || !strings.Contains(s.View().Content, "0123456789") {
					b.Fatal("missing or incomplete output")
				}
			}
		})
	}
}
