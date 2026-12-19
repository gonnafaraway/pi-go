package tui

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

type sessionPicker struct {
	edit         *sessionEdit
	items        []*sessionChoice
	shortcuts    string
	sort         string
	named, paths bool
}

func (s *screen) showSessions(items []session.Info) {
	p := s.picker
	p.loading = false
	if p.sessions == nil {
		p.sessions = &sessionPicker{sort: "threaded"}
	}
	p.sessions.shortcuts = ""
	for _, shortcut := range []struct{ action, label string }{
		{"rename", "rename"}, {"delete", "delete"}, {"toggleSort", "sort"}, {"toggleNamedFilter", "named"}, {"togglePath", "paths"},
	} {
		if keys := s.keys["app.session."+shortcut.action]; len(keys) > 0 {
			p.sessions.shortcuts += "   " + strings.Join(keys, "/") + " " + shortcut.label
		}
	}
	for _, item := range items {
		name := item.Name
		if strings.TrimSpace(name) == "" {
			name = item.First
		}
		if p.allProjects {
			name = item.CWD + "  " + name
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
			safe(item.ID),
		)
		choice := &sessionChoice{
			info: item, row: treeRow{id: item.Path, text: text},
			name: strings.ToLower(item.Name), id: strings.ToLower(item.ID),
			dir: strings.ToLower(item.CWD), messages: strings.ToLower(item.Messages),
		}
		p.sessions.items = append(p.sessions.items, choice)
	}
	p.filter()
}

func (p *treePicker) filterSessions() {
	list := p.sessions
	query := parseSessionQuery(p.query)
	var choices []*sessionChoice
	scores := make(map[*sessionChoice]int)
	for _, c := range list.items {
		if list.named && strings.TrimSpace(c.info.Name) == "" {
			continue
		}
		if score, ok := query.score(c); ok {
			choices = append(choices, c)
			scores[c] = score
		}
	}
	if strings.TrimSpace(p.query) == "" && list.sort == "threaded" {
		p.visible = threadRows(choices)
	} else {
		if list.sort != "recent" && strings.TrimSpace(p.query) != "" {
			slices.SortStableFunc(choices, func(a, b *sessionChoice) int { return cmp.Compare(scores[a], scores[b]) })
		}
		for _, c := range choices {
			p.visible = append(p.visible, c.row)
		}
	}
	if list.paths {
		for i := range p.visible {
			row := &p.visible[i]
			row.text = safe(row.id) + "  " + row.text
		}
	}
	p.hint = list.sort
	if len(list.items) == 0 {
		p.hint = "No saved sessions · Tab projects · Esc back"
		return
	}
	if list.named {
		p.hint += " · named only"
	}
	p.hint += list.shortcuts + "   Enter open   Esc back"
	if query.invalid {
		p.hint = "Invalid or empty regular expression"
	}
}

func (s *screen) sessionKey(key tea.KeyPressMsg) bool {
	p := s.picker
	selection := ""
	if len(p.visible) > 0 {
		selection = p.visible[p.cursor].id
	}
	name := normalizeKey(key.String())
	matches := func(action string) bool { return slices.Contains(s.keys["app.session."+action], name) }
	switch {
	case matches("rename"):
		p.beginEdit(selection, true, s.log)
		return true
	case matches("delete"):
		p.beginEdit(selection, false, s.log)
		return true
	case matches("deleteNoninvasive"):
		if p.query == "" {
			p.beginEdit(selection, false, s.log)
		} else {
			words := strings.Fields(p.query)
			if len(words) > 0 {
				words = words[:len(words)-1]
			}
			p.query = strings.Join(words, " ")
			p.filter()
		}
		return true
	case matches("toggleNamedFilter"):
		p.sessions.named = !p.sessions.named
	case matches("togglePath"):
		p.sessions.paths = !p.sessions.paths
	case matches("toggleSort"):
		p.sessions.sort = cycle(p.sessions.sort, "threaded", "recent", "relevance")
	default:
		return false
	}
	p.filter()
	for i, row := range p.visible {
		if row.id == selection {
			p.cursor = i
			break
		}
	}
	return true
}
