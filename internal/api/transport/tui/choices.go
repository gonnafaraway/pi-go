package tui

import (
	"context"
	"fmt"
	"path/filepath"
	"regexp"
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

func (s *screen) openSessions() tea.Cmd {
	dir := s.options.Dir
	if s.log.Path != "" {
		dir = filepath.Dir(s.log.Path)
	}
	ctx, cancel := context.WithCancel(s.ctx)
	p := &treePicker{command: "/resume", loading: true, cancel: cancel}
	s.picker = p
	return func() tea.Msg {
		items, err := session.List(ctx, dir)
		return sessionsLoaded{p, items, err}
	}
}

func (s *screen) showSessions(items []session.Info) {
	p := s.picker
	p.loading = false
	p.sessions = make(map[string]session.Info, len(items))
	for _, item := range items {
		name := item.Name
		if name == "" {
			name = item.First
		}
		mark := " "
		if item.ID == s.log.ID {
			mark = "●"
		}
		text := fmt.Sprintf(
			"%s %s  %d  %s  %s",
			mark,
			item.Modified.Local().Format("2006-01-02 15:04"),
			item.Count,
			strings.Join(strings.Fields(safe(name)), " "),
			item.ID,
		)
		p.rows = append(p.rows, treeRow{item.Path, text})
		item.Messages = strings.ToLower(item.Messages)
		p.sessions[item.Path] = item
	}
	p.filter()
}

func subsequence(query, field string) bool {
	for _, r := range query {
		_, rest, ok := strings.Cut(field, string(r))
		if !ok {
			return false
		}
		field = rest
	}
	return true
}

func sessionMatcher(query string) func(session.Info) bool {
	query = strings.TrimSpace(query)
	if pattern, ok := strings.CutPrefix(query, "re:"); ok {
		pattern = strings.TrimSpace(pattern)
		re, err := regexp.Compile("(?i)" + pattern)
		return func(i session.Info) bool {
			return pattern != "" && err == nil &&
				(re.MatchString(i.Name) || re.MatchString(i.ID) || re.MatchString(i.Messages))
		}
	}
	query = strings.ToLower(query)
	var words, phrases []string
	if strings.Count(query, "\"")%2 != 0 {
		words = strings.Fields(query)
	} else {
		for n, part := range strings.Split(query, "\"") {
			if n%2 == 0 {
				words = append(words, strings.Fields(part)...)
			} else if phrase := strings.Join(strings.Fields(part), " "); phrase != "" {
				phrases = append(phrases, phrase)
			}
		}
	}
	return func(i session.Info) bool {
		name, id := strings.ToLower(i.Name), strings.ToLower(i.ID)
		for _, word := range words {
			if !strings.Contains(i.Messages, word) && !strings.Contains(id, word) && !subsequence(word, name) {
				return false
			}
		}
		if len(phrases) > 0 {
			normalized := strings.Join(strings.Fields(i.Messages), " ")
			name = strings.Join(strings.Fields(name), " ")
			for _, phrase := range phrases {
				if !strings.Contains(normalized, phrase) && !strings.Contains(name, phrase) &&
					!strings.Contains(id, phrase) {
					return false
				}
			}
		}
		return true
	}
}

func (p *treePicker) filterSessions() {
	matches := sessionMatcher(p.query)
	for _, row := range p.rows {
		if matches(p.sessions[row.id]) {
			p.visible = append(p.visible, row)
		}
	}
}
