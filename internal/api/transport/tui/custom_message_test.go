package tui

import (
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestCustomMessageVisibility(t *testing.T) {
	log := new(session.Log)
	history := []agent.Message{
		{Role: "user", Content: agent.Text("hidden context"), Custom: &agent.CustomMessage{Kind: "secret"}},
		{
			Role:    "user",
			Content: agent.Text("visible context"),
			Custom:  &agent.CustomMessage{Kind: "banner", Display: true},
		},
		{Role: "user", Content: agent.Text("user prompt")},
	}
	s := newScreen(t.Context(), env.Options{AgentDir: t.TempDir()}, chat.New(echo{}, echo{}, log, history), log, nil)
	text := s.transcript.String()
	if strings.Contains(text, "hidden context") || !strings.Contains(text, "visible context") ||
		!strings.Contains(text, "banner") ||
		len(s.history) != 1 ||
		s.history[0] != "user prompt" {
		t.Fatal(text, s.history)
	}
}
