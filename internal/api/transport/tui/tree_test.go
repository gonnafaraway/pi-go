package tui

import (
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestFilterAndSelectBranch(t *testing.T) {
	log := new(session.Log)
	for _, m := range []agent.Message{{Role: "user", Content: agent.Text("первый")}, {Role: "assistant", Content: agent.Text("test")}, {Role: "user", Content: agent.Text("новый")}} {
		if err := log.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	c := chat.New(echo{}, echo{}, log, log.History())
	s := newScreen(t.Context(), env.Options{AgentDir: t.TempDir()}, c, log, nil)
	s.resize(40, 14)
	s.command("/tree")
	s.Update(tea.KeyPressMsg{Code: 'п', Text: "п"})
	v := s.View()
	if !strings.Contains(v.Content, "первый") || len(s.picker.visible) != 1 || lipgloss.Width(v.Content) > 40 ||
		lipgloss.Height(v.Content) > 14 {
		t.Fatal(v.Content)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.picker == nil || s.picker.branch == nil || len(c.History()) != 3 {
		t.Fatal("moved before confirmation")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.picker != nil || s.editor.Value() != "первый" || len(c.History()) != 0 {
		t.Fatal(s.editor.Value(), c.History())
	}
	s.command("/fork")
	if len(s.picker.visible) != 2 {
		t.Fatal("fork showed assistant response")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.picker != nil || s.editor.Value() != "первый" {
		t.Fatal("draft lost on cancel")
	}
}
