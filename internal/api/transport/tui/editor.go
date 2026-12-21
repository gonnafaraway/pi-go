package tui

import (
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/editor"
)

type editorResult struct {
	before, after string
	err           error
}

func (s *screen) externalEditor() tea.Cmd {
	draft := s.editor.Value()
	cmd, err := editor.New(s.ctx, s.options.ExternalEditor, draft)
	if err != nil {
		s.status = safe(err.Error())
		return nil
	}
	s.dismiss()
	return terminalExec(cmd, func(err error) tea.Msg { return editorResult{draft, cmd.Text(), err} })
}

func (s *screen) editorDone(result editorResult) {
	if result.err != nil {
		s.status = safe(result.err.Error()) + ". Draft unchanged"
		return
	}
	text := result.after
	// A cancelled or failed turn can restore queued input before the editor exits.
	if current := s.editor.Value(); current != result.before {
		prefix := strings.TrimSuffix(current, result.before)
		if strings.TrimSpace(prefix) != "" {
			text = strings.TrimRight(prefix, "\n") + "\n\n" + text
		}
	}
	s.editor.SetValue(text)
	s.editor.CursorEnd()
	s.status = ""
}
