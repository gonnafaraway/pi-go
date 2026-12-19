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

func TestEditorShellContext(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	c := chat.New(echo{}, echo{}, log, nil)
	s := newScreen(t.Context(), env.Options{AgentDir: t.TempDir()}, c, log, nil)
	calls := 0
	s.shell = func(ctx context.Context, command string) (agent.ShellResult, error) {
		calls++
		code := 3
		return agent.ShellResult{Output: command, ExitCode: &code, Cancelled: ctx.Err() != nil}, nil
	}
	enter := tea.KeyPressMsg{Code: tea.KeyEnter}
	for _, line := range []string{"!visible", "!!secret"} {
		s.editor.SetValue(line)
		_, run := s.Update(enter)
		if run == nil || !s.runningShell {
			t.Fatal("shell did not start")
		}
		s.Update(run())
	}
	if len(c.History()) != 1 || !strings.Contains(s.transcript.String(), "secret") {
		t.Fatal(c.History())
	}
	restored, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	entries, _ := restored.Entries("")
	if len(entries) != 1 || entries[0].Message.Role != "bashExecution" ||
		!strings.Contains(session.Text(restored.History()[0]), "exited with code 3") {
		t.Fatal(entries)
	}
	s.send = func(v tea.Msg) { s.Update(v) }
	s.Update(s.submit("!startup", false)())
	if calls != 2 || session.Text(c.History()[2]) != "!startup" {
		t.Fatal(calls, c.History())
	}
	s.editor.SetValue("!cancel")
	_, run := s.Update(enter)
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	s.Update(run())
	if s.runningShell || !strings.Contains(session.Text(c.History()[3]), "cancelled") {
		t.Fatal(c.History())
	}
}
