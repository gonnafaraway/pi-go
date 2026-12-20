package tui

import (
	"slices"
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"
)

type editSnapshot struct {
	text      string
	line, col int
}

type editHistory struct {
	undo       []editSnapshot
	cuts       []string
	last       string
	jump       int
	yankIndex  int
	beforeYank editSnapshot
}

func (h *editHistory) clearDraft() {
	*h = editHistory{cuts: h.cuts}
}

func (s *screen) snapshot() editSnapshot {
	return editSnapshot{s.editor.Value(), s.editor.Line(), s.editor.Column()}
}

func (h *editHistory) push(snapshot editSnapshot) {
	if len(h.undo) >= 64 {
		h.undo = slices.Delete(h.undo, 0, 1)
	}
	h.undo = append(h.undo, snapshot)
}

func (s *screen) moveCursor(line, col int) {
	for s.editor.Line() > line {
		before := s.editor.Line()
		s.editor.CursorStart()
		s.editor.CursorUp()
		if s.editor.Line() == before {
			break
		}
	}
	for s.editor.Line() < line {
		before := s.editor.Line()
		s.editor.CursorEnd()
		s.editor.CursorDown()
		if s.editor.Line() == before {
			break
		}
	}
	s.editor.SetCursorColumn(col)
}

func (s *screen) applySnapshot(snap editSnapshot) {
	s.editor.SetValue(snap.text)
	s.moveCursor(snap.line, snap.col)
}

func (s *screen) jumpTo(text string, step int) {
	lines := strings.Split(s.editor.Value(), "\n")
	row, col := s.editor.Line(), s.editor.Column()
	for i := row; i >= 0 && i < len(lines); i += step {
		line := lines[i]
		offset := 0
		if i == row {
			chars := []rune(line)
			if step > 0 {
				offset = min(len(chars), col+1)
				line = string(chars[offset:])
			} else {
				line = string(chars[:min(col, len(chars))])
			}
		}
		pos := strings.Index(line, text)
		if step < 0 {
			pos = strings.LastIndex(line, text)
		}
		if pos >= 0 {
			s.moveCursor(i, offset+utf8.RuneCountInString(line[:pos]))
			return
		}
	}
}

func (s *screen) editAction(action string, v tea.KeyPressMsg) bool {
	h := &s.edits
	if h.jump != 0 {
		step := h.jump
		h.jump = 0
		if action == "tui.editor.jumpForward" || action == "tui.editor.jumpBackward" {
			return true
		}
		if v.Text != "" {
			s.jumpTo(v.Text, step)
			return true
		}
	}
	switch action {
	case "tui.editor.jumpForward", "tui.editor.jumpBackward":
		h.last = ""
		h.jump = 1
		if action == "tui.editor.jumpBackward" {
			h.jump = -1
		}
	case "tui.editor.undo":
		h.last = ""
		if n := len(h.undo); n > 0 {
			s.applySnapshot(h.undo[n-1])
			h.undo = slices.Delete(h.undo, n-1, n)
		}
	case "tui.editor.yank", "tui.editor.yankPop":
		if len(h.cuts) == 0 {
			return true
		}
		if action == "tui.editor.yank" {
			h.beforeYank = s.snapshot()
			h.push(h.beforeYank)
			h.yankIndex = 0
		} else {
			if h.last != "yank" {
				return true
			}
			h.yankIndex = (h.yankIndex + 1) % len(h.cuts)
			s.applySnapshot(h.beforeYank)
		}
		s.editor.InsertString(h.cuts[h.yankIndex])
		h.last = "yank"
	default:
		if action != "" && !strings.HasPrefix(action, "tui.editor.delete") && action != "app.exit" {
			h.last = ""
		}
		return false
	}
	s.dismiss()
	return true
}

func (s *screen) editInput(msg tea.Msg) tea.Cmd {
	var cmd tea.Cmd
	var action string
	var before editSnapshot
	switch v := msg.(type) {
	case tea.KeyPressMsg:
		action = s.keys.action(v.String(), false)
		if v.Text != "" && action == "" {
			action = "type"
			if s.edits.last == "type" {
				s.editor, cmd = s.editor.Update(msg)
				return cmd
			}
		}
		before = s.snapshot()
	case tea.PasteMsg:
		before = s.snapshot()
		action = "paste"
	default:
		s.editor, cmd = s.editor.Update(msg)
		return cmd
	}
	s.editor, cmd = s.editor.Update(msg)
	after := s.editor.Value()
	h := &s.edits
	if before.text == after {
		h.last = ""
		return cmd
	}
	if action != "type" || h.last != "type" {
		h.push(before)
	}
	if strings.HasPrefix(action, "tui.editor.deleteWord") || strings.HasPrefix(action, "tui.editor.deleteToLine") {
		h.cut(before, after, strings.HasSuffix(action, "Backward") || strings.HasSuffix(action, "Start"))
	} else {
		h.last = action
	}
	return cmd
}

func (h *editHistory) cut(before editSnapshot, after string, backward bool) {
	old := []rune(before.text)
	n := len(old) - utf8.RuneCountInString(after)
	if n <= 0 {
		return
	}
	start := before.col
	for _, line := range strings.Split(before.text, "\n")[:before.line] {
		start += utf8.RuneCountInString(line) + 1
	}
	if backward {
		start -= n
	}
	start = max(0, min(start, len(old)-n))
	removed := string(old[start : start+n])
	if h.last == "cut" && len(h.cuts) > 0 {
		if backward {
			h.cuts[0] = removed + h.cuts[0]
		} else {
			h.cuts[0] += removed
		}
	} else {
		h.cuts = slices.Insert(h.cuts, 0, removed)
		if len(h.cuts) > 32 {
			h.cuts = slices.Delete(h.cuts, 32, len(h.cuts))
		}
	}
	h.last = "cut"
}
