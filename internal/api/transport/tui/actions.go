package tui

import (
	"slices"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (s *screen) handleKey(v tea.KeyPressMsg) (tea.Cmd, bool) {
	if s.pendingShare != nil || s.shareCancel != nil {
		return s.shareKey(v), true
	}
	if s.pendingImport != "" {
		path := s.pendingImport
		s.pendingImport = ""
		s.status = "Import cancelled"
		if strings.EqualFold(v.String(), "y") {
			if err := s.navigate("/import", path); err != nil {
				s.status = safe(err.Error())
			}
		}
		return nil, true
	}
	if s.picker != nil {
		cmd := s.treeKey(v)
		if s.options.Resume && s.picker == nil {
			if s.log.Path == "" {
				return tea.Quit, true
			}
			s.options.Resume = false
			if s.options.Prompt != "" {
				return s.submit(s.options.Prompt, false), true
			}
		}
		return cmd, true
	}
	if s.searching {
		s.searchKey(v)
		return nil, true
	}

	if s.editor.HasSelection() && slices.Contains(s.keys["tui.input.copy"], normalizeKey(v.String())) {
		return s.editor.CopySelection(), true
	}
	action := s.keys.action(v.String(), false)
	if s.editAction(action, v) {
		return s.suggest(), true
	}
	if action != "app.interrupt" || s.editor.Value() != "" || s.cancel != nil {
		s.lastEscape = time.Time{}
	}
	if action == "tui.input.tab" {
		return s.acceptCompletion(), true
	}
	if c := s.completion; c != nil {
		switch action {
		case "app.interrupt":
			s.dismiss()
			return nil, true
		case "tui.editor.cursorUp", "tui.editor.cursorDown":
			if n := len(c.items); n > 0 {
				direction := 1
				if action == "tui.editor.cursorUp" {
					direction = -1
				}
				c.selected = (c.selected + n + direction) % n
			}
			return nil, true
		}
		s.dismiss()
	}

	if s.scroll(action) {
		return nil, true
	}
	return s.applyAction(action)
}

func (s *screen) scroll(action string) bool {
	switch action {
	case "tui.altScreen.previousPrompt", "tui.altScreen.nextPrompt":
		s.jumpPrompt(action == "tui.altScreen.nextPrompt")
	case "tui.altScreen.top":
		s.view.GotoTop()
	case "tui.altScreen.bottom":
		s.view.GotoBottom()
	case "tui.altScreen.lineUp":
		s.view.ScrollUp(1)
	case "tui.altScreen.lineDown":
		s.view.ScrollDown(1)
	case "tui.altScreen.halfPageUp":
		s.view.ScrollUp(max(1, s.view.Height()/2))
	case "tui.altScreen.halfPageDown":
		s.view.ScrollDown(max(1, s.view.Height()/2))
	case "tui.altScreen.pageUp":
		s.view.ScrollUp(s.view.Height())
	case "tui.altScreen.pageDown":
		s.view.ScrollDown(s.view.Height())
	default:
		return false
	}
	return true
}

func (s *screen) applyAction(action string) (tea.Cmd, bool) {
	switch action {
	case "app.suspend":
		return tea.Suspend, true
	case "app.clipboard.pasteImage":
		return s.pasteClipboard(), true
	case "tui.altScreen.search":
		s.searching = true
		s.query = ""
		s.highlight()
		return nil, true
	case "app.session.resume", "app.session.new", "app.session.tree", "app.session.fork", "app.model.select":
		if s.cancel == nil {
			cmd := map[string]string{
				"app.session.resume": "/resume",
				"app.session.new":    "/new",
				"app.session.tree":   "/tree",
				"app.session.fork":   "/fork",
				"app.model.select":   "/model",
			}[action]
			run, _ := s.command(cmd)
			return run, true
		}
		return nil, true
	case "app.thinking.cycle":
		if s.cancel == nil && s.model != nil {
			levels := s.model.Levels()
			if len(levels) > 0 {
				_, _ = s.command("/thinking " + levels[(slices.Index(levels, s.options.Thinking)+1)%len(levels)])
			}
		}
		return nil, true
	case "app.thinking.toggle":
		if s.cancel == nil {
			s.showThinking = !s.showThinking
			s.restore()
		}
		return nil, true
	case "app.clear", "app.interrupt":
		if s.cancel != nil {
			s.restoreQueued()
			s.cancel()
			s.status = "Cancelling…"
			return nil, true
		}
		s.clearPaste()
		if action == "app.interrupt" && s.editor.Value() == "" {
			s.emptyEscape(time.Now())
			return nil, true
		}
		if action == "app.clear" && s.editor.Value() == "" {
			return tea.Quit, true
		}
		s.editor.Reset()
		return nil, true
	case "app.exit":
		if s.editor.Value() == "" && s.cancel == nil {
			return tea.Quit, true
		}
	case "tui.input.submit", "app.message.followUp":
		if s.runningShell {
			s.status = "Wait for the command or press Esc"
			return nil, true
		}
		if line := strings.TrimSpace(s.editor.Value()); strings.HasPrefix(line, "!") {
			return s.startShell(line), true
		}
		return s.submit(s.editor.Value(), action == "app.message.followUp"), true
	case "app.message.dequeue":
		n := s.restoreQueued()
		if n == 0 {
			s.status = "No queued messages to restore"
		} else {
			s.status = "Queued messages restored to editor"
		}
		return nil, true
	case "tui.input.newLine":
		s.edits.push(s.snapshot())
		s.editor.InsertString("\n")
		return nil, true
	case "app.model.cycleForward", "app.model.cycleBackward":
		if s.cancel == nil && s.model != nil {
			direction := 1
			if action == "app.model.cycleBackward" {
				direction = -1
			}
			next, _ := chat.CycleTarget(s.model, s.options.Provider, s.options.Model, direction)
			if next.ID != "" {
				_, _ = s.command("/model " + next.Provider + "/" + next.ID)
				if s.options.Provider == next.Provider && s.options.Model == next.ID && next.Thinking != "" {
					_, _ = s.command("/thinking " + next.Thinking)
				}
			}
		}
		return nil, true
	case "app.editor.external":
		return s.externalEditor(), true
	case "app.message.copy":
		if s.editor.HasSelection() {
			return s.editor.CopySelection(), true
		}
		return s.copyReply(), true
	case "app.tools.expand":
		if s.cancel == nil {
			s.expanded = !s.expanded
			s.restore()
		}
		return nil, true
	case "tui.editor.cursorUp", "tui.editor.cursorDown", "tui.editor.historyNext", "tui.editor.historyPrevious":
		return nil, s.browseHistory(action)
	}
	return nil, false
}

func (s *screen) browseHistory(action string) bool {
	if (strings.HasPrefix(action, "tui.editor.history") || s.editor.LineCount() <= 1) && len(s.history) > 0 {
		if s.index == len(s.history) {
			s.draft = s.editor.Value()
		}
		if action == "tui.editor.cursorUp" || action == "tui.editor.historyPrevious" {
			s.index = max(0, s.index-1)
		} else {
			s.index = min(len(s.history), s.index+1)
		}
		value := s.draft
		if s.index < len(s.history) {
			value = s.history[s.index]
		}
		s.editor.SetValue(value)
		s.editor.CursorEnd()
		return true
	}
	return false
}
