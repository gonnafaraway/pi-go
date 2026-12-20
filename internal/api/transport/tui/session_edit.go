package tui

import (
	"strings"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

type sessionEdit struct {
	target session.Info
	rename bool
	text   string
}

func (p *treePicker) beginEdit(path string, rename bool, active *session.Log) {
	for _, item := range p.sessions.items {
		if item.info.Path != path {
			continue
		}
		if !rename && (item.info.ID == active.ID || sessionPathKey(path) == sessionPathKey(active.Path)) {
			p.hint = "Cannot delete the active session"
			return
		}
		p.sessions.edit = &sessionEdit{target: item.info, rename: rename, text: item.info.Name}
		if rename {
			p.hint = "Enter save   Ctrl+U clear   Esc cancel"
		} else {
			p.hint = "Enter permanently deletes the selected log   Esc cancel"
		}
		return
	}
}

func (e *sessionEdit) title() string {
	if e.rename {
		return "Rename · " + safe(e.text) + "▏"
	}
	return "Delete session " + safe(e.target.ID) + "?"
}

func (e *sessionEdit) insert(text string) {
	if e.rename {
		e.text += strings.NewReplacer("\r", " ", "\n", " ", "\t", " ").Replace(safe(text))
	}
}

func (s *screen) editSession(key tea.KeyPressMsg) tea.Cmd {
	p := s.picker
	edit := p.sessions.edit
	switch s.keys.selection(key.String()) {
	case "esc", "ctrl+c":
		p.sessions.edit = nil
		p.filter()
	case "enter":
		var err error
		if edit.rename {
			if strings.TrimSpace(edit.text) == "" {
				p.hint = "Enter a session name"
				return nil
			}
			err = edit.target.Rename(s.log, edit.text)
		} else {
			err = edit.target.Remove(s.log)
		}
		p.sessions.edit = nil
		if err != nil {
			p.hint = safe(err.Error())
			return nil
		}
		return s.loadSessions(p.allProjects)
	case "ctrl+u":
		if edit.rename {
			edit.text = ""
		}
	case "backspace":
		if edit.rename {
			_, n := utf8.DecodeLastRuneInString(edit.text)
			edit.text = edit.text[:len(edit.text)-n]
		}
	default:
		edit.insert(key.Text)
	}
	return nil
}
