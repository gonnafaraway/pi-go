package tui

import (
	"strings"

	"github.com/charmbracelet/x/ansi"
)

// Mark prompts by transcript offsets, not by their displayed text. A reply
// containing a quoted "You" label must not become a navigation target.
func (s *screen) jumpPrompt(forward bool) {
	current := s.view.YOffset()
	line, offset, target := 0, 0, 0
	text := s.transcript.String()
	for _, end := range s.prompts {
		if end > len(text) {
			break
		}
		line += strings.Count(ansi.Hardwrap(text[offset:end], s.width, true), "\n")
		offset = end
		if forward && line > current {
			s.view.SetYOffset(line)
			return
		}
		if !forward && line >= current {
			break
		}
		target = line
	}
	if forward {
		s.view.GotoBottom()
		return
	}
	s.view.SetYOffset(target)
}
