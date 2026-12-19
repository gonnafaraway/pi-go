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

type branchModel struct{ prompt string }

func (m *branchModel) Complete(
	ctx context.Context,
	messages []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	m.prompt = session.Text(messages[0])
	return agent.Message{
		Role:    "assistant",
		Content: agent.Text("work completed"),
		Usage:   &agent.Usage{Input: 12},
	}, ctx.Err()
}

func TestBranchSummaryChoice(t *testing.T) {
	for _, test := range []string{"skip", "back", "cancel", "custom", "default"} {
		t.Run(test, func(t *testing.T) {
			log := new(session.Log)
			for _, msg := range []agent.Message{
				{Role: "user", Content: agent.Text("draft")},
				{Role: "assistant", Content: []agent.Block{{Type: "text", Text: "work"}, {Type: "thinking", Thinking: "private"}}},
			} {
				if err := log.Append(msg); err != nil {
					t.Fatal(err)
				}
			}
			source := *log.Leaf()
			model := new(branchModel)
			c := chat.New(model, echo{}, log, log.History())
			opts := env.Options{AgentDir: t.TempDir()}
			opts.BranchSummary.SkipPrompt = test == "skip"
			s := newScreen(t.Context(), opts, c, log, nil)
			s.openTree("/tree")
			previous := s.picker
			s.picker.cursor = 0
			key := func(code rune) tea.Cmd {
				_, cmd := s.Update(tea.KeyPressMsg{Code: code})
				return cmd
			}
			key(tea.KeyEnter)
			if test == "skip" {
				if s.picker != nil || log.Leaf() != nil || model.prompt != "" {
					t.Fatal("unexpected summary")
				}
				return
			}
			if test == "back" {
				key(tea.KeyEsc)
				if s.picker != previous || *log.Leaf() != source {
					t.Fatal("selection lost")
				}
				return
			}
			key(tea.KeyDown)
			if test == "custom" {
				key(tea.KeyDown)
				key(tea.KeyEnter)
				s.Update(tea.PasteMsg{Content: "focus on tests!"})
				key(tea.KeyBackspace)
			}
			cmd := key(tea.KeyEnter)
			if cmd == nil || *log.Leaf() != source {
				t.Fatal("early move")
			}
			if test == "cancel" {
				key(tea.KeyEsc)
				s.Update(cmd())
				if *log.Leaf() != source || s.picker != previous || model.prompt != "" {
					t.Fatal("cancelled summary changed history")
				}
				return
			}
			s.Update(cmd())
			if s.picker != nil || s.editor.Value() != "draft" || len(c.History()) != 1 ||
				session.Text(c.History()[0]) != "work completed" ||
				log.Stats().Tokens.Input != 12 {
				t.Fatal(s.status, s.editor.Value(), c.History())
			}
			if strings.Contains(model.prompt, "private") || !strings.Contains(model.prompt, "draft") ||
				strings.Contains(model.prompt, "focus on tests") != (test == "custom") {
				t.Fatal(model.prompt)
			}
		})
	}
}
