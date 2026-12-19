package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/preferences"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func (s *screen) openChoices(command string) {
	p := &treePicker{command: command}
	add := func(id, label string, active bool) {
		mark := " "
		if active {
			mark = "●"
			p.cursor = len(p.rows)
		}
		p.rows = append(p.rows, treeRow{id, mark + " " + strings.Join(strings.Fields(safe(label)), " ")})
	}
	if command == "/thinking" {
		p.hint = "Enter select   " + strings.Join(s.keys["app.thinking.save"], "/") + " set default   Esc back"
		for _, level := range s.model.Levels() {
			add(level, level, level == s.options.Thinking)
		}
	} else {
		for _, m := range s.model.Available() {
			key := m.Provider + "/" + m.ID
			add(key, key+"  "+m.Name, m.Provider == s.options.Provider && m.ID == s.options.Model)
		}
	}
	if len(p.rows) == 0 {
		s.status = "No available choices"
		return
	}
	p.visible = p.rows
	s.picker = p
}

func (s *screen) selectThinking(level string, persist bool) error {
	if !slices.Contains(s.model.Levels(), level) {
		return fmt.Errorf("unsupported thinking level %q", level)
	}
	if s.options.Thinking != level {
		if err := s.log.SaveThinking(level); err != nil {
			return err
		}
		s.model.SetLevel(level)
		s.options.Thinking = level
	}
	s.status = "Thinking: " + level
	if persist {
		if err := preferences.Set(s.ctx, s.options.AgentDir, "defaultThinkingLevel", level); err != nil {
			return err
		}
		s.status = "Default thinking level: " + level
	}
	return nil
}

type sessionsLoaded struct {
	picker *treePicker
	items  []session.Info
	err    error
}

func (s *screen) openSessions() tea.Cmd { return s.loadSessions(false) }

func (s *screen) loadSessions(all bool) tea.Cmd {
	dir := s.options.Dir
	if s.log.Path != "" {
		dir = filepath.Dir(s.log.Path)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	p := &treePicker{command: "/resume", loading: true, cancel: cancel, allProjects: all}
	if current := s.picker; current != nil && current.sessions != nil {
		p.query = current.query
		p.sessions = current.sessions
		p.sessions.items = nil
	}
	s.picker = p
	return func() tea.Msg {
		if all {
			items, err := session.ListAll(ctx)
			return sessionsLoaded{p, items, err}
		}
		items, err := session.List(ctx, dir)
		return sessionsLoaded{p, items, err}
	}
}
