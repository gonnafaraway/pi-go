package tui

import (
	"fmt"
	"io"
	"runtime"
	"strings"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

// Leave only the requested output on the normal screen. Drafts, prompts
// inside dialogs and settings overlays do not belong to the conversation.
func (s *screen) exitOutput(out io.Writer) error {
	if s.options.Display.ExitOutput == "resume-hint" {
		if s.log == nil || s.log.Path == "" || s.log.Leaf() == nil {
			return nil
		}
		path := safe(s.log.Path)
		if strings.ContainsAny(path, "\r\n\t") || path != s.log.Path {
			return nil
		}
		quote := "'\\''"
		if runtime.GOOS == "windows" {
			quote = "''"
		}
		_, err := fmt.Fprintf(out, "Resume with pi --session '%s'\n", strings.ReplaceAll(path, "'", quote))
		return err
	}
	text := strings.TrimSpace(ansi.Strip(s.transcript.String()))
	if text == "" {
		return nil
	}
	_, err := fmt.Fprintln(out, text)
	return err
}

type scrollbar struct {
	dragging bool
	grab     int
	hideAt   time.Time
}

type hideScrollbar time.Time

func (s *screen) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	if deadline, ok := msg.(hideScrollbar); ok {
		if s.scrollbar.hideAt.Equal(time.Time(deadline)) {
			s.scrollbar.hideAt = time.Time{}
		}
		return s, nil
	}
	before := s.view.YOffset()
	if s.picker == nil && s.extensions.dialog == nil && s.hookCancel == nil {
		switch v := msg.(type) {
		case tea.MouseClickMsg, tea.MouseMotionMsg, tea.MouseReleaseMsg:
			return s, s.pointer(v.(tea.MouseMsg))
		case tea.KeyPressMsg:
			if s.selection.active() && (v.String() == "ctrl+c" || v.String() == "ctrl+shift+c") {
				return s, s.copySelection()
			}
			s.selection = textSelection{}
		}
	}
	model, cmd := s.update(msg)
	switch msg.(type) {
	case tea.KeyPressMsg, tea.MouseWheelMsg:
		if before != s.view.YOffset() {
			cmd = tea.Batch(cmd, s.revealScrollbar())
		}
	}
	return model, cmd
}

func (s *screen) revealScrollbar() tea.Cmd {
	if s.options.Display.Scrollbar != "auto" || s.view.TotalLineCount() <= s.view.Height() {
		return nil
	}
	deadline := time.Now().Add(time.Second)
	s.scrollbar.hideAt = deadline
	return tea.Tick(time.Second, func(time.Time) tea.Msg { return hideScrollbar(deadline) })
}

func (s *screen) barVisible() bool {
	switch s.options.Display.Scrollbar {
	case "always":
		return true
	case "auto":
		return s.view.TotalLineCount() > s.view.Height() && (s.scrollbar.dragging || !s.scrollbar.hideAt.IsZero())
	default:
		return false
	}
}

func (s *screen) thumb() (int, int) {
	height, total := s.view.Height(), s.view.TotalLineCount()
	if total <= height || height <= 1 {
		return 0, height
	}
	size := max(1, height*height/total)
	return s.view.YOffset() * (height - size) / (total - height), size
}

func (s *screen) viewportText() string {
	view := s.transcriptView()
	bar := s.barVisible()
	padding := s.options.Display.OutputPadding
	if !bar && !s.selection.active() {
		return padLines(view, padding)
	}
	lines := strings.Split(view, "\n")
	start, size := s.thumb()
	left := strings.Repeat(" ", padding)
	thumb := s.colors.style("accent").Render("┃")
	track := s.colors.style("borderMuted").Render("│")
	for row, line := range lines {
		line = left + s.selection.paint(line, row+s.view.YOffset())
		if bar {
			mark := track
			if row >= start && row < start+size {
				mark = thumb
			}
			line = ansi.Truncate(line, s.width-1, "")
			line += strings.Repeat(" ", max(0, s.width-1-ansi.StringWidth(line))) + mark
		}
		lines[row] = line
	}
	return strings.Join(lines, "\n")
}

func (s *screen) dragScrollbar(row int) {
	height := s.view.Height()
	_, size := s.thumb()
	if height <= size {
		return
	}
	maxOffset := s.view.TotalLineCount() - height
	top := max(0, min(height-size, row-s.scrollbar.grab))
	s.view.SetYOffset((top*maxOffset + (height-size)/2) / (height - size))
}
