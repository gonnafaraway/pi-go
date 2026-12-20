package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/preferences"
)

type scopeController interface {
	CycleChoices() []env.Selection
	SetCycleChoices([]env.Selection)
}

type modelScope struct {
	control scopeController
	all     []string
	choices map[string]env.Selection
	enabled []string
}

func (s *screen) openScope() {
	control, ok := s.model.(scopeController)
	if !ok {
		s.status = "Model cycling unavailable"
		return
	}
	scope := &modelScope{control: control, choices: make(map[string]env.Selection)}
	for _, m := range s.model.Available() {
		id := m.Provider + "/" + m.ID
		if _, seen := scope.choices[id]; seen {
			continue
		}
		scope.all = append(scope.all, id)
		scope.choices[id] = env.Selection{Provider: m.Provider, ID: m.ID}
	}
	for _, item := range control.CycleChoices() {
		id := item.Provider + "/" + item.ID
		if _, ok := scope.choices[id]; ok {
			scope.choices[id] = item
			scope.enabled = append(scope.enabled, id)
		}
	}
	if len(scope.enabled) == 0 {
		scope.enabled = slices.Clone(scope.all)
	}
	s.picker = &treePicker{command: "/scoped-models", scope: scope}
	s.refreshScope("", "")
}

func (s *screen) refreshScope(selected, status string) {
	p := s.picker
	scope := p.scope
	p.rows = nil
	enabled := make(map[string]bool, len(scope.enabled))
	for i, id := range scope.enabled {
		enabled[id] = true
		p.rows = append(p.rows, treeRow{id, fmt.Sprintf("✓ %d  %s", i+1, safe(id))})
	}
	for _, id := range scope.all {
		if !enabled[id] {
			p.rows = append(p.rows, treeRow{id, "     " + safe(id)})
		}
	}
	p.filter()
	for i, row := range p.visible {
		if row.id == selected {
			p.cursor = i
			break
		}
	}
	save := strings.Join(s.keys["app.models.save"], "/")
	p.hint = fmt.Sprintf("%s %d/%d  Enter toggle  %s save  Esc back", status, len(scope.enabled), len(scope.all), save)
}

func (m *modelScope) set(ids []string, enable bool) {
	targets := make(map[string]bool, len(ids))
	for _, id := range ids {
		targets[id] = true
	}
	if !enable {
		m.enabled = slices.DeleteFunc(m.enabled, func(id string) bool { return targets[id] })
		return
	}
	for _, id := range m.enabled {
		delete(targets, id)
	}
	for _, id := range ids {
		if targets[id] {
			m.enabled = append(m.enabled, id)
		}
	}
	if len(m.enabled) == len(m.all) {
		m.enabled = slices.Clone(m.all)
	}
}

func (m *modelScope) selection() []env.Selection {
	if len(m.enabled) == len(m.all) {
		return nil
	}
	entries := make([]env.Selection, 0, len(m.enabled))
	for _, id := range m.enabled {
		entries = append(entries, m.choices[id])
	}
	return entries
}

func (s *screen) scopeKey(key tea.KeyPressMsg) bool {
	p := s.picker
	m := p.scope
	name := normalizeKey(key.String())
	matches := func(action string) bool { return slices.Contains(s.keys["app.models."+action], name) }
	selected := ""
	if len(p.visible) > 0 {
		selected = p.visible[p.cursor].id
	}
	switch {
	case name == "ctrl+c" && p.query != "":
		p.query = ""
		p.filter()
		return true
	case matches("save"):
		var value any
		if entries := m.selection(); entries != nil {
			ids := make([]string, 0, len(entries))
			for _, item := range entries {
				id := item.Provider + "/" + item.ID
				if item.Thinking != "" {
					id += ":" + item.Thinking
				}
				ids = append(ids, id)
			}
			value = ids
		}
		if err := preferences.Set(s.ctx, s.options.AgentDir, "enabledModels", value); err != nil {
			p.hint = safe(err.Error())
		} else {
			s.refreshScope(selected, "Saved")
		}
		return true
	case matches("enableAll") || matches("clearAll"):
		ids := make([]string, 0, len(p.visible))
		for _, row := range p.visible {
			ids = append(ids, row.id)
		}
		m.set(ids, matches("enableAll"))
	case selected == "":
		return false
	case s.keys.selection(name) == "enter":
		m.set([]string{selected}, !slices.Contains(m.enabled, selected))
	case matches("toggleProvider"):
		provider := m.choices[selected].Provider
		var ids []string
		for _, id := range m.all {
			if m.choices[id].Provider == provider {
				ids = append(ids, id)
			}
		}
		count := 0
		for _, id := range m.enabled {
			if m.choices[id].Provider == provider {
				count++
			}
		}
		m.set(ids, count != len(ids))
	case matches("reorderUp") || matches("reorderDown"):
		i := slices.Index(m.enabled, selected)
		j := i + 1
		if matches("reorderUp") {
			j = i - 1
		}
		if i < 0 || j < 0 || j >= len(m.enabled) || len(m.enabled) == len(m.all) {
			return true
		}
		m.enabled[i], m.enabled[j] = m.enabled[j], m.enabled[i]
	default:
		return false
	}
	s.options.Scope = m.selection()
	m.control.SetCycleChoices(s.options.Scope)
	s.refreshScope(selected, "Session")
	return true
}
