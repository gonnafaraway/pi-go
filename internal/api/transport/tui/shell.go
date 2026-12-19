package tui

import (
	"context"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type (
	shellRunner   func(context.Context, string) (agent.ShellResult, error)
	shellFinished struct {
		command string
		exclude bool
		result  agent.ShellResult
		err     error
	}
)

// Only the editor submit action can run a shell. Queued and startup prompts
// always remain model input even when their first character is '!'.
func (s *screen) startShell(line string) tea.Cmd {
	if s.cancel != nil {
		s.status = "Wait for the active turn or press Esc"
		return nil
	}
	if s.shell == nil {
		s.status = "Shell unavailable"
		return nil
	}
	command, exclude := strings.CutPrefix(line[1:], "!")
	command = strings.TrimSpace(command)
	if command == "" {
		s.status = "Enter a command"
		return nil
	}
	ctx, cancel := context.WithCancel(s.ctx)
	s.cancel = cancel
	s.runningShell = true
	s.editor.Reset()
	s.status = "Running command…"
	run := s.shell
	return func() tea.Msg {
		result, err := run(ctx, command)
		return shellFinished{command, exclude, result, err}
	}
}

func (s *screen) finishShell(v shellFinished) {
	s.cancel()
	s.cancel = nil
	s.runningShell = false
	s.status = ""
	if v.err != nil {
		s.status = safe(v.err.Error())
		return
	}
	s.note(v.result.Transcript(v.command))
	if v.exclude {
		s.status = "Excluded from context"
		return
	}
	m := agent.Message{
		Role:        "bashExecution",
		ShellResult: &v.result,
		Command:     v.command,
		Timestamp:   time.Now().UnixMilli(),
	}
	if err := s.log.Append(m); err != nil {
		s.status = safe(err.Error())
		return
	}
	s.chat.Switch(s.log, s.log.History())
}
