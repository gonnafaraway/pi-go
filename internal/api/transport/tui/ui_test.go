package tui

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type echo struct{}

func (echo) Complete(
	_ context.Context,
	msgs []agent.Message,
	_ []agent.Tool,
	delta func(string),
) (agent.Message, error) {
	text := session.Text(msgs[len(msgs)-1])
	delta(text)
	return agent.Message{Content: agent.Text(text)}, nil
}
func (echo) Definitions() []agent.Tool                                        { return nil }
func (echo) Execute(context.Context, string, json.RawMessage) (string, error) { return "", nil }

func TestScreen(t *testing.T) {
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	c := chat.New(echo{}, echo{}, log, nil)
	s := newScreen(t.Context(), env.Options{Model: "demo", Provider: "test"}, c, log, nil)
	s.send = func(v tea.Msg) { s.Update(v) }
	s.Init()
	for _, size := range []tea.WindowSizeMsg{{Width: 80, Height: 25}, {Width: 42, Height: 14}} {
		s.Update(size)
		view := s.View()
		if !view.AltScreen || lipgloss.Height(view.Content) > size.Height || lipgloss.Width(view.Content) > size.Width {
			t.Fatalf(
				"invalid layout %dx%d: %q",
				lipgloss.Width(view.Content),
				lipgloss.Height(view.Content),
				view.Content,
			)
		}
	}
	s.editor.SetValue("привет")
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
	s.editor.InsertString("мир")
	if !strings.Contains(s.editor.Value(), "\n") {
		t.Fatal("missing newline")
	}
	_, run := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if run == nil || s.cancel == nil {
		t.Fatal("enter did not start prompt")
	}
	s.editor.SetValue("follow")
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModAlt})
	s.Update(run())
	if len(c.History()) != 4 || !strings.Contains(s.View().Content, "follow") {
		t.Fatal(s.View().Content)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyUp})
	if s.editor.Value() != "follow" {
		t.Fatal(s.editor.Value())
	}
	s.submit("/new", false)
	if len(c.History()) != 0 || s.log.ID == log.ID {
		t.Fatal("new session did not reset history")
	}
}

func TestTerminalControls(t *testing.T) {
	output := safe("\x1b]52;c;payload\a\r\nПривет")
	if strings.ContainsAny(output, "\x1b\a\r") || !strings.Contains(output, "\nПривет") {
		t.Fatal(output)
	}
}
