package tui

import (
	"context"
	"fmt"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

// The worker borrows the idle conversation. Its reply applies any editor and
// navigation changes back on the event loop.
type hookReply func() tea.Cmd

func (s *screen) runHook(run func(context.Context) hookReply) tea.Cmd {
	if s.send == nil {
		return run(s.ctx)()
	}
	ctx, cancel := context.WithCancel(agent.WithExtensionUI(s.ctx, s.extensionUI))
	s.hookCancel = cancel
	return func() tea.Msg {
		defer cancel()
		s.hookMu.Lock()
		defer s.hookMu.Unlock()
		return run(ctx)
	}
}

func (s *screen) sessionHook(event chat.SessionEvent, apply func(chat.SessionDecision) tea.Cmd) tea.Cmd {
	if !s.chat.HasSessionHandler() {
		return apply(chat.SessionDecision{})
	}
	conversation := s.chat
	return s.runHook(func(ctx context.Context) hookReply {
		var choice chat.SessionDecision
		if ctx.Err() == nil {
			choice = conversation.SessionEvent(ctx, event)
		}
		if ctx.Err() != nil {
			choice.Cancel = true
		}
		return func() tea.Cmd { return apply(choice) }
	})
}

func (s *screen) reload() tea.Cmd {
	keys, err := loadKeys(s.options.AgentDir)
	if err != nil {
		s.status = safe(err.Error())
		return nil
	}
	conversation := s.chat
	s.status = "Reloading resources…"
	return s.runHook(func(ctx context.Context) hookReply {
		err := ctx.Err()
		if err == nil {
			err = conversation.Reload(ctx)
		}
		return func() tea.Cmd {
			if err != nil {
				s.status = safe(err.Error())
				return nil
			}
			if s.files != nil {
				s.files.Close()
				s.files = nil
			}
			s.setKeys(keys)
			s.status = "Reloaded resources"
			s.changeTheme(s.options.Theme)
			return s.watchMCP()
		}
	})
}

func (s *screen) navigate(cmd, arg string) tea.Cmd {
	if cmd == "/tree" {
		return s.navigateTree(arg)
	}
	e := chat.SessionEvent{Type: "session_before_switch"}
	switch cmd {
	case "/resume", "/import":
		e.Reason = "resume"
		e.TargetSessionFile = arg
	case "/new":
		e.Reason = "new"
	case "/fork", "/clone":
		e = chat.ForkEvent(arg, cmd == "/clone", s.log.Leaf())
	default:
		s.status = "Unknown session command"
		return nil
	}
	return s.sessionHook(e, func(d chat.SessionDecision) tea.Cmd {
		if d.Cancel {
			s.status = "Session switch cancelled"
			if e.Type == "session_before_fork" {
				s.status = "Session fork cancelled"
			}
			if s.options.Resume {
				return s.openSessions()
			}
			return nil
		}
		return s.openJournal(cmd, arg)
	})
}

func (s *screen) openJournal(cmd, arg string) tea.Cmd {
	previous := s.log.Path
	var log *session.Log
	var err error
	var reason, draft string
	switch cmd {
	case "/import":
		reason = "resume"
		log, err = session.Import(s.ctx, s.options.Dir, arg, s.options.NoSession)
	case "/resume":
		reason = "resume"
		log, err = session.Load(arg)
	case "/new":
		reason = "new"
		log, err = s.log.New("")
	case "/fork", "/clone":
		reason = "fork"
		log, draft, err = s.log.Fork(arg, cmd == "/clone")
	default:
		err = fmt.Errorf("unknown session command %q", cmd)
	}
	if err != nil {
		s.status = safe(err.Error())
		if s.options.Resume {
			s.startupErr = err
			return tea.Quit
		}
		return nil
	}
	shutdown := chat.SessionEvent{Type: "session_shutdown", Reason: reason, TargetSessionFile: log.Path}
	return s.sessionHook(shutdown, func(chat.SessionDecision) tea.Cmd {
		s.selectLog(log)
		if reason == "fork" {
			s.editor.SetValue(draft)
		}
		start := chat.SessionEvent{Type: "session_start", Reason: reason, PreviousSessionFile: previous}
		return s.sessionHook(start, func(chat.SessionDecision) tea.Cmd { return s.afterResume() })
	})
}

func (s *screen) afterResume() tea.Cmd {
	if !s.options.Resume {
		return nil
	}
	s.options.Resume = false
	if s.options.Prompt != "" {
		return s.submit(s.options.Prompt, false)
	}
	return nil
}
