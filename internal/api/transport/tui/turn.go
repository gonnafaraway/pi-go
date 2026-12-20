package tui

import (
	"context"
	"errors"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func (s *screen) submit(text string, follow bool) tea.Cmd {
	s.dismiss()
	s.edits.clearDraft()
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if s.cancel != nil && s.hasPastedImage(text) {
		s.status = "Wait for this turn to finish before sending an image"
		return nil
	}
	if s.cancel != nil {
		name, _, _ := strings.Cut(text, " ")
		if isAccountCommand(text) || name == "/share" || name == "/bug" {
			s.editor.Reset()
			s.status = "Wait for the current turn before using this command"
			return nil
		}
		if s.compacting && s.afterCompaction == "" {
			// The first submission starts the new turn even if it is a follow-up.
			s.afterCompaction = text
			s.firstFollow = follow
		} else if err := s.queue.Add(text, follow); err != nil {
			s.status = err.Error()
			return nil
		}
		s.editor.Reset()
		s.history = append(s.history, text)
		s.index = len(s.history)
		return nil
	}
	s.editor.Reset()
	if isAccountCommand(text) {
		name, _, _ := strings.Cut(text, " ")
		if name != "/login" && name != "/logout" && name != "/mcp" {
			s.status = "Use /login, /logout or /mcp with a space before the argument"
			return nil
		}
	}
	if cmd, handled := s.command(text); handled {
		s.clearPaste()
		return cmd
	}
	s.history = append(s.history, text)
	s.index = len(s.history)
	return s.startPrompt(text)
}

// Queued text is always model input. Never reinterpret it as a slash command.
func (s *screen) startPrompt(text string) tea.Cmd {
	ctx, cancel := context.WithCancel(agent.WithExtensionUI(s.ctx, s.extensionUI))
	s.cancel = cancel
	s.status = "Working…"
	s.view.GotoBottom()
	text, images := s.promptImages(text)
	s.options.Images = nil
	return func() tea.Msg {
		stream := terminalStream{send: s.send}
		defer stream.flush()
		err := s.chat.PromptWithImages(ctx, text, images, stream.emit, s.queue.Next)
		return finished{err: err}
	}
}

func (s *screen) restoreQueued() int {
	pending := s.queue.Clear()
	if first := s.afterCompaction; first != "" {
		if s.firstFollow {
			pending.FollowUp = append([]string{first}, pending.FollowUp...)
		} else {
			pending.Steering = append([]string{first}, pending.Steering...)
		}
		s.afterCompaction = ""
	}
	texts := append(pending.Steering, pending.FollowUp...)
	count := len(texts)
	if count == 0 {
		return 0
	}
	if draft := s.editor.Value(); strings.TrimSpace(draft) != "" {
		texts = append(texts, draft)
	}
	s.dismiss()
	s.editor.SetValue(strings.Join(texts, "\n\n"))
	s.editor.CursorEnd()
	return count
}

func (s *screen) finishTurn(v finished) tea.Cmd {
	if s.stream.preview != "" || s.stream.writeText != "" {
		if s.stream.source.Len() != 0 {
			s.transcript.WriteString(s.stream.preview + "\n")
		}
		s.stream = replyStream{}
		s.refresh(true)
	}
	s.cancel()
	s.cancel = nil
	s.compacting = false
	if s.paletteChanged {
		s.paletteChanged = false
		s.restore()
	}
	s.status = ""
	if v.err != nil {
		s.restoreQueued()
		s.status = safe(v.err.Error())
		if errors.Is(v.err, context.Canceled) {
			s.status = "Cancelled"
		}
		return nil
	}
	if v.compaction != nil {
		s.redrawCompaction(v.compaction)
		s.status = "Context compacted"
	}
	if first := s.afterCompaction; first != "" {
		s.afterCompaction = ""
		return s.startPrompt(first)
	}
	if batch := s.queue.Next(true); len(batch) > 0 {
		return s.startPrompt(strings.Join(batch, "\n"))
	}
	return nil
}
