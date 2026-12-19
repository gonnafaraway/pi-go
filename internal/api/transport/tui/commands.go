package tui

import (
	"context"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/transport/rpc"
)

func (s *screen) command(text string) (tea.Cmd, bool) {
	cmd, arg, _ := strings.Cut(text, " ")
	arg = strings.TrimSpace(arg)
	var err error
	s.status = ""
	switch cmd {
	case "/quit", "/exit":
		return tea.Quit, true
	case "/trust":
		var result string
		result, err = env.TrustCommand(s.ctx, s.options.AgentDir, arg)
		if err == nil {
			s.note(result)
		}
	case "/login", "/logout":
		return s.account(cmd, arg), true
	case "/share":
		err = s.prepareShare(arg)
	case "/copy":
		return s.copyReply(), true
	case "/scoped-models":
		s.openScope()
	case "/settings":
		s.openSettings()
	case "/hotkeys":
		s.note(s.keys.help())
	case "/reload":
		var keys bindings
		keys, err = loadKeys(s.options.AgentDir)
		if err == nil {
			var themes []string
			themes, err = s.chat.Reload()
			if err == nil {
				if themes != nil {
					s.options.ThemeFiles = themes
				}
				if s.files != nil {
					s.files.Close()
					s.files = nil
				}
				s.keys = keys
				s.changeTheme(s.options.Theme)
				if s.status == "" {
					s.status = "Reloaded resources"
				}
			}
		}
	case "/theme":
		if arg == "" {
			s.note("Theme " + s.options.Theme + "  ·  system, light, dark, light/dark or a custom name")
		} else {
			s.changeTheme(arg)
		}
	case "/help":
		s.note(
			"/share [gist|radius]   /login [provider]   /logout [provider]   /settings   /scoped-models   /copy   /trust   /hotkeys   /reload   /theme [name]   /model [provider/model]   /thinking [level]   /session   /name <title>\n/new   /resume [file]   /clone   /fork [entry]   /tree [entry]   /label <entry> [text]   /export [file.html|file.jsonl]   /import <file.jsonl>\n/retry   /compact [instructions]   /history   /quit\nType @ to find files or / for commands. Use arrows, Tab to insert, Esc to dismiss.\nEnter during a turn steers. Alt+Enter queues a follow-up. Esc cancels. PgUp/PgDown scroll.\n!command runs in the enabled shell. !!command keeps output out of model context.",
		)
	case "/history":
		s.restore()
		s.view.GotoTop()
	case "/session":
		stats := s.log.Stats()
		tokens := stats.Tokens
		s.note(
			fmt.Sprintf(
				"Session %s  %s\n%d messages · %d user · %d assistant · %d tool calls · %d results\n%d tokens · %d input · %d output · %d cache read · %d cache write\nReported cost $%.6f",
				s.log.ID,
				s.log.Path,
				stats.TotalMessages,
				stats.UserMessages,
				stats.AssistantMessages,
				stats.ToolCalls,
				stats.ToolResults,
				tokens.Total,
				tokens.Input,
				tokens.Output,
				tokens.CacheRead,
				tokens.CacheWrite,
				stats.Cost,
			),
		)
		if usage := s.chat.ContextUsage(); usage != nil {
			if usage.Tokens == nil {
				s.note(fmt.Sprintf("Context pending next response · %d token window", usage.ContextWindow))
			} else {
				s.note(
					fmt.Sprintf("Context %d / %d tokens (%.1f%%)", *usage.Tokens, usage.ContextWindow, *usage.Percent),
				)
			}
		}
	case "/name":
		switch {
		case arg != "":
			err = s.log.Rename(arg)
		case s.log.Name != "":
			s.note("Session name: " + s.log.Name)
		default:
			s.status = "Usage: /name <name>"
		}
	case "/label":
		id, label, _ := strings.Cut(arg, " ")
		err = s.log.LabelEntry(id, strings.TrimSpace(label))
		if err == nil {
			s.status = "Label updated"
		}
	case "/tree", "/fork", "/clone", "/resume", "/new":
		if cmd == "/resume" && arg == "" {
			return s.openSessions(), true
		}
		if arg == "" && (cmd == "/tree" || cmd == "/fork") {
			s.openTree(cmd)
			break
		}
		err = s.navigate(cmd, arg)
	case "/export":
		s.status, err = s.log.ExportBranch(strings.Trim(arg, `"`))
	case "/import":
		arg = strings.Trim(arg, `"`)
		if arg == "" {
			s.status = "Usage: /import <file.jsonl>"
			break
		}
		s.pendingImport = arg
		s.status = "Import " + safe(arg) + "? [y/N]"
	case "/model":
		if s.model == nil {
			s.status = "Model selection unavailable"
			break
		}
		if arg == "" {
			s.openChoices(cmd)
			break
		}
		provider, id, ok := strings.Cut(arg, "/")
		if !ok {
			provider, id = s.options.Provider, arg
		}
		if _, err = s.model.Select(provider, id); err == nil {
			s.options.Provider, s.options.Model = provider, id
			if !slices.Contains(s.model.Levels(), s.options.Thinking) {
				s.options.Thinking = catalog.ClampLevel(s.model.Levels(), s.options.Thinking)
				s.model.SetLevel(s.options.Thinking)
			}
			err = s.log.SaveModel(provider, id, s.options.Thinking)
		}
	case "/thinking":
		if s.model == nil {
			s.status = "Thinking selection unavailable"
			break
		}
		if arg == "" {
			s.openChoices(cmd)
			break
		}
		err = s.selectThinking(strings.ToLower(arg), false)
	case "/retry":
		ctx, cancel := context.WithCancel(s.ctx)
		s.cancel = cancel
		s.status = "Retrying…"
		return func() tea.Msg {
			stream := terminalStream{send: s.send}
			defer stream.flush()
			return finished{err: s.chat.Continue(ctx, stream.emit, s.queue.NextInputs)}
		}, true
	case "/compact":
		ctx, cancel := context.WithCancel(s.ctx)
		s.cancel = cancel
		s.compacting = true
		s.status = "Summarizing…"
		return func() tea.Msg {
			result, err := s.chat.Compact(ctx, arg)
			return finished{summary: result.Summary, err: err}
		}, true
	default:
		return nil, false
	}
	if err != nil {
		s.status = safe(err.Error())
	}
	return nil, true
}

func (s *screen) note(text string) {
	s.transcript.WriteString("\n" + safe(text) + "\n")
	s.refresh(true)
}

func (s *screen) navigate(cmd, arg string) error {
	var log *session.Log
	var err error
	switch cmd {
	case "/import":
		log, err = session.Import(s.ctx, s.options.Dir, arg, s.options.NoSession)
	case "/new":
		log, err = s.log.New("")
	case "/resume":
		log, err = session.Load(arg)
	case "/tree":
		draft, moveErr := s.log.Navigate(arg)
		if moveErr != nil {
			return moveErr
		}
		s.editor.SetValue(draft)
		log = s.log
	case "/fork", "/clone":
		var draft string
		log, draft, err = s.log.Fork(arg, cmd == "/clone")
		if err == nil {
			s.editor.SetValue(draft)
		}
	}
	if err != nil {
		return err
	}
	o := &s.options
	choice := rpc.RestoreSelection(
		s.model,
		log,
		env.Selection{Provider: o.Provider, ID: o.Model, Thinking: o.Thinking},
		o.Resume && o.ExplicitModel,
		o.Resume && o.ExplicitThinking,
	)
	o.Provider, o.Model, o.Thinking = choice.Provider, choice.ID, choice.Thinking
	s.log = log
	s.chat.Switch(log, log.History())
	s.queue.Clear()
	s.restore()
	s.status = "Session " + log.ID
	return nil
}
