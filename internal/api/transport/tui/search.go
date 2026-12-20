package tui

import (
	"regexp"
	"strings"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"
)

func (s *screen) highlight() {
	text := ansi.Strip(s.transcript.String() + s.stream.preview + s.stream.writeText)
	s.view.SoftWrap = true
	s.view.SetContent(text)
	s.view.ClearHighlights()
	s.matches = 0
	if s.query == "" {
		return
	}
	re, err := regexp.Compile("(?i)" + regexp.QuoteMeta(s.query))
	if err != nil {
		return
	}
	ranges := re.FindAllStringIndex(text, 10000)
	s.matches = len(ranges)
	if s.matches > 0 {
		s.view.HighlightStyle = s.colors.style("mdHeading").Underline(true)
		s.view.SelectedHighlightStyle = s.colors.style("accent").Reverse(true)
		s.view.SetHighlights(ranges)
	}
}

func (s *screen) searchKey(v tea.KeyPressMsg) {
	switch s.keys.action(v.String(), true) {
	case "tui.altScreen.searchClose":
		s.searching = false
		s.view.ClearHighlights()
		s.refresh(false)
		return
	case "tui.altScreen.searchNext":
		if s.matches > 0 {
			s.view.HighlightNext()
		}
		return
	case "tui.altScreen.searchPrevious":
		if s.matches > 0 {
			s.view.HighlightPrevious()
		}
		return
	}
	if v.Code == tea.KeyBackspace {
		if s.query != "" {
			r := []rune(s.query)
			s.query = string(r[:len(r)-1])
		}
	} else if v.Text != "" && len(s.query) < 1024 {
		s.query += strings.ReplaceAll(safe(v.Text), "\n", "")
	}
	s.highlight()
}
