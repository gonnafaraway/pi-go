package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"
	"github.com/charmbracelet/x/ansi"
)

type cell struct{ row, col int }

type textSelection struct {
	anchor, end cell
	dragging    bool
}

func (t textSelection) active() bool { return t.anchor != t.end }

func (t textSelection) columns(row, width int) (int, int) {
	a, b := t.anchor, t.end
	if a.row > b.row || a.row == b.row && a.col > b.col {
		a, b = b, a
	}
	if row < a.row || row > b.row || !t.active() {
		return 0, 0
	}
	left, right := 0, width
	if row == a.row {
		left = min(width, a.col)
	}
	if row == b.row {
		right = min(width, b.col+1)
	}
	return left, right
}

func (t textSelection) paint(line string, row int) string {
	if !t.active() {
		return line
	}
	width := ansi.StringWidth(line)
	left, right := t.columns(row, width)
	if right <= left {
		return line
	}
	middle := ansi.Strip(ansi.Cut(line, left, right))
	return ansi.Cut(line, 0, left) + lipgloss.NewStyle().Reverse(true).Render(middle) + ansi.Cut(line, right, width)
}

func (s *screen) selectedText() string {
	t := s.selection
	if !t.active() {
		return ""
	}
	start, end := min(t.anchor.row, t.end.row), max(t.anchor.row, t.end.row)
	var lines []string
	for i, line := range strings.Split(s.view.GetContent(), "\n") {
		if i < start {
			continue
		}
		if i > end {
			break
		}
		line = ansi.Strip(line)
		left, right := t.columns(i, ansi.StringWidth(line))
		lines = append(lines, strings.TrimRight(ansi.Cut(line, left, right), " "))
	}
	return strings.Join(lines, "\n")
}

func (s *screen) copySelection() tea.Cmd {
	text := s.selectedText()
	s.selection = textSelection{}
	if text == "" {
		return nil
	}
	return s.copyText(text)
}

func (s *screen) pointer(msg tea.MouseMsg) tea.Cmd {
	mouse := msg.Mouse()
	row := mouse.Y - 1
	_, click := msg.(tea.MouseClickMsg)
	_, release := msg.(tea.MouseReleaseMsg)
	if click {
		s.selection = textSelection{}
		if mouse.Button != tea.MouseLeft || row < 0 || row >= s.view.Height() || s.completion != nil {
			return nil
		}
		if s.barVisible() && mouse.X == s.width-1 {
			top, size := s.thumb()
			grab := row - top
			if grab < 0 || grab >= size {
				grab = size / 2
			}
			s.scrollbar.dragging, s.scrollbar.grab = true, grab
		}
	}
	if s.scrollbar.dragging {
		s.dragScrollbar(row)
		if release {
			s.scrollbar.dragging = false
			return s.revealScrollbar()
		}
		return nil
	}
	if !click && !s.selection.dragging {
		return nil
	}
	if row < 0 {
		s.view.ScrollUp(1)
	} else if row >= s.view.Height() {
		s.view.ScrollDown(1)
	}
	point := cell{
		row: s.view.YOffset() + max(0, min(s.view.Height()-1, row)),
		col: max(0, min(s.view.Width()-1, mouse.X-s.options.Display.OutputPadding)),
	}
	if click {
		s.selection = textSelection{anchor: point, dragging: true}
	}
	s.selection.end = point
	if release {
		s.selection.dragging = false
		if s.options.Display.CopyOnSelect {
			return s.copySelection()
		}
	}
	return nil
}
