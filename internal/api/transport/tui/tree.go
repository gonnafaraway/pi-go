package tui

import (
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

type (
	treeRow    struct{ id, text string }
	treePicker struct {
		command, query string
		hint           string
		browser        *treeBrowser
		branch         *branchPicker
		previous       *treePicker
		selectRow      func(string) tea.Cmd
		scope          *modelScope
		sessions       *sessionPicker
		loading        bool
		allProjects    bool
		cancel         func()
		rows, visible  []treeRow
		cursor         int
	}
)

func (s *screen) openTree(command string) {
	p := &treePicker{command: command}
	if command == "/tree" {
		p.browser = &treeBrowser{mode: treeMode(s.options.TreeFilterMode)}
	}
	s.buildTree(p)
	if len(p.rows) == 0 && (p.browser == nil || s.log.EntryCount() == 0) {
		s.status = "No matching session entries"
		return
	}
	if command == "/fork" {
		p.cursor = len(p.rows) - 1
	}
	s.picker = p
}

func (s *screen) buildTree(p *treePicker) {
	command := p.command
	b := p.browser
	labels := s.log.Labels()
	var times map[string]string
	if b != nil && b.timestamps {
		times = labelTimes(s.log)
	}
	var hidden map[string]bool
	if b != nil && len(b.folded) > 0 {
		hidden = make(map[string]bool)
	}
	p.cursor = 0
	leaf := s.log.Leaf()
	p.rows = make([]treeRow, 0, s.log.EntryCount())
	s.log.WalkTree(func(e *session.Entry, depth int) {
		if hidden != nil && e.Parent != nil && (hidden[*e.Parent] || b.folded[*e.Parent]) {
			hidden[e.ID] = true
			return
		}
		head, description := e.Type, e.Summary
		if e.Message != nil {
			head = e.Message.Role
			description = session.Text(*e.Message)
		}
		if b != nil && !b.include(e, labels[e.ID]) || command == "/fork" && head != "user" {
			return
		}
		mark := " "
		if leaf != nil && *leaf == e.ID {
			mark = "●"
			p.cursor = len(p.rows)
		}
		label := labels[e.ID]
		if label != "" {
			label = "[" + label + "] " + times[e.ID]
		}
		if b != nil && b.folded[e.ID] {
			mark = "▸"
		}
		text := treeLine(mark, depth, label, head, description, e.ID)
		p.rows = append(p.rows, treeRow{e.ID, text})
	})
	p.visible = p.rows
	if p.query != "" {
		p.filter()
	}
	if len(p.visible) > 0 && p.cursor == 0 && leaf != nil && *leaf != p.visible[0].id {
		p.cursor = len(p.visible) - 1
	}
}

func treeLine(mark string, depth int, label, head, description, id string) string {
	var text strings.Builder
	indent := min(8, depth) * 2
	text.Grow(len(mark) + indent + len(label) + len(head) + len(description) + len(id) + 5)
	text.WriteString(mark)
	text.WriteString(strings.Repeat(" ", indent+1))
	text.WriteString(label)
	text.WriteString(head)
	text.WriteString("  ")
	space := false
	for field := range strings.FieldsSeq(description) {
		if space {
			text.WriteByte(' ')
		}
		text.WriteString(field)
		space = true
	}
	text.WriteString("  ")
	text.WriteString(id)
	return strings.Map(func(r rune) rune {
		if r == '\n' || r == '\t' {
			return ' '
		}
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, text.String())
}

func (s *screen) treeKey(key tea.KeyPressMsg) tea.Cmd {
	p := s.picker
	if p.browser != nil && s.browserKey(key) {
		return nil
	}
	if p.branch != nil {
		return s.branchKey(key)
	}
	if p.loading && s.keys.selection(key.String()) != "esc" {
		return nil
	}
	if p.sessions != nil && p.sessions.edit != nil {
		return s.editSession(key)
	}
	if p.sessions != nil && slices.Contains(s.keys["tui.input.tab"], normalizeKey(key.String())) {
		if s.options.Dir != "" {
			p.hint = "Using a custom session directory"
			return nil
		}
		return s.loadSessions(!p.allProjects)
	}
	if p.sessions != nil && s.sessionKey(key) {
		return nil
	}
	if p.command == "/thinking" && slices.Contains(s.keys["app.thinking.save"], normalizeKey(key.String())) {
		if len(p.visible) > 0 {
			if err := s.selectThinking(p.visible[p.cursor].id, true); err != nil {
				p.hint = safe(err.Error())
			} else {
				s.picker = nil
			}
		}
		return nil
	}
	if p.scope != nil && s.scopeKey(key) {
		return nil
	}
	action := s.keys.selection(key.String())
	switch action {
	case "esc", "ctrl+c":
		if p.cancel != nil {
			p.cancel()
		}
		s.picker = nil
		if action == "esc" {
			s.picker = p.previous
		}
		return nil
	case "enter":
		if len(p.visible) == 0 {
			return nil
		}
		id := p.visible[p.cursor].id
		if p.selectRow != nil {
			return p.selectRow(id)
		}
		if p.command == "/tree" && !s.options.BranchSummary.SkipPrompt {
			s.chooseSummary(p, id)
			return nil
		}
		if p.command == "/settings" {
			s.updateSetting(id)
			return nil
		}
		s.picker = nil
		if p.command == "/model" || p.command == "/thinking" || isAccountCommand(p.command) {
			cmd, _ := s.command(p.command + " " + id)
			return cmd
		}
		if err := s.navigate(p.command, id); err != nil {
			s.status = safe(err.Error())
			if s.options.Resume {
				s.startupErr = err
			}
		}
		return nil
	case "up", "down", "pgup", "pgdown", "home", "end":
		step := map[string]int{
			"up":     -1,
			"down":   1,
			"pgup":   -s.view.Height(),
			"pgdown": s.view.Height(),
			"home":   -len(p.visible),
			"end":    len(p.visible),
		}
		if p.browser != nil && len(p.visible) > 0 && (action == "up" || action == "down") {
			p.cursor = (p.cursor + step[action] + len(p.visible)) % len(p.visible)
		} else {
			p.cursor = max(0, min(len(p.visible)-1, p.cursor+step[action]))
		}
		return nil
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(p.query)
		p.query = p.query[:len(p.query)-size]
	default:
		if key.Text == "" {
			return nil
		}
		p.query += safe(key.Text)
	}
	p.filter()
	return nil
}

func (p *treePicker) filter() {
	p.cursor = 0
	p.visible = nil
	if p.sessions != nil {
		p.filterSessions()
		return
	}
	terms := strings.Fields(strings.ToLower(p.query))
	for _, row := range p.rows {
		label := strings.ToLower(row.text)
		if !slices.ContainsFunc(terms, func(term string) bool { return !strings.Contains(label, term) }) {
			p.visible = append(p.visible, row)
		}
	}
}

func (s *screen) treeView() tea.View {
	p := s.picker
	height := s.view.Height() + 4
	first := max(0, min(len(p.visible)-height, p.cursor-height/2))
	title := fmt.Sprintf("%s  ·  %d matches  ·  %s", p.command, len(p.visible), p.query)
	if b := p.browser; b != nil {
		if b.mode != "default" {
			title += "  [" + b.mode + "]"
		}
		if b.editID != "" {
			title = "Edit label · " + b.label + "▏"
		}
	}
	if p.allProjects {
		title = "All projects   " + title
	}
	if p.sessions != nil && p.sessions.edit != nil {
		title = p.sessions.edit.title()
	}
	if p.branch != nil {
		title = p.command
	}
	if p.loading && p.branch == nil {
		title = "Loading sessions…"
	}
	lines := []string{s.colors.style("accent").Bold(true).MaxWidth(s.width).MaxHeight(1).Render(title)}
	for i := range height {
		row := ""
		if first+i < len(p.visible) {
			row = p.visible[first+i].text
			if first+i == p.cursor {
				row = s.colors.style("accent").Bold(true).Render("› " + row)
			} else {
				row = "  " + row
			}
		}
		lines = append(lines, s.colors.style("text").MaxWidth(s.width).MaxHeight(1).Render(row))
	}
	hint := p.hint
	if hint == "" {
		hint = "↑↓ select   Type to filter   Enter open   Esc back"
	}
	lines = append(
		lines,
		s.colors.style("muted").
			MaxWidth(s.width).
			MaxHeight(1).
			Render(hint),
	)
	v := tea.NewView(strings.Join(lines, "\n"))
	v.AltScreen = true
	return v
}
