package tui

import (
	"context"
	"os"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	pienv "github.com/gonnafaraway/pi-go/env"
)

type suggestion struct {
	text string
	dir  bool
}

type completion struct {
	token    string
	items    []suggestion
	selected int
	cancel   context.CancelFunc
}

type completionResult struct {
	target  *completion
	results pienv.SearchResults
	err     error
}

func (s *screen) dismiss() {
	if c := s.completion; c != nil && c.cancel != nil {
		c.cancel()
	}
	s.completion = nil
}

func (s *screen) completionToken() string {
	if s.editor.HasSelection() {
		return ""
	}
	line := []rune(strings.Split(s.editor.Value(), "\n")[s.editor.Line()])
	prefix := string(line[:min(len(line), s.editor.Column())])
	if strings.HasPrefix(prefix, "/") && !strings.ContainsAny(prefix, " \t") && !strings.Contains(prefix[1:], "/") &&
		s.editor.Line() == 0 {
		return prefix
	}
	if strings.HasPrefix(strings.TrimSpace(s.editor.Value()), "!") {
		return ""
	}
	start := 0
	quoted := false
	for i, r := range prefix {
		if r == '"' {
			quoted = !quoted
		}
		if !quoted && (unicode.IsSpace(r) || strings.ContainsRune("([{", r)) {
			start = i + utf8.RuneLen(r)
		}
	}
	token := prefix[start:]
	if strings.HasPrefix(token, "@") && (!strings.Contains(token, `"`) || quoted && strings.HasPrefix(token, `@"`)) {
		return token
	}
	return ""
}

func (s *screen) suggest() tea.Cmd {
	s.dismiss()
	token := s.completionToken()
	if token == "" {
		return nil
	}
	c := &completion{token: token}
	s.completion = c
	if token[0] == '/' {
		names := strings.Fields(
			"help share login logout settings scoped-models model thinking session resume new fork clone tree name label copy export import retry compact history theme trust reload hotkeys quit exit",
		)
		if s.commandNames != nil {
			names = append(names, s.commandNames()...)
		}
		seen := map[string]bool{}
		for _, name := range names {
			if !seen[name] && strings.HasPrefix(strings.ToLower(name), strings.ToLower(token[1:])) &&
				!strings.ContainsFunc(name, unicode.IsControl) {
				c.items = append(c.items, suggestion{text: "/" + name})
				seen[name] = true
			}
		}
		if len(c.items) == 0 {
			s.dismiss()
		}
		return nil
	}
	if s.files == nil {
		root, err := os.Getwd()
		if err == nil {
			s.files, err = pienv.OpenSearch(s.ctx, root, pienv.SearchOptions{Defer: []string{"node_modules", "*.app"}})
		}
		if err != nil {
			s.dismiss()
			s.status = safe(err.Error())
			return nil
		}
	}
	return s.queryFiles(0)
}

func (s *screen) queryFiles(delay time.Duration) tea.Cmd {
	c, files := s.completion, s.files
	ctx, cancel := context.WithCancel(s.ctx)
	c.cancel = cancel
	query := strings.TrimPrefix(c.token[1:], `"`)
	return func() tea.Msg {
		defer cancel()
		if delay > 0 {
			select {
			case <-ctx.Done():
				return nil
			case <-time.After(delay):
			}
		}
		results, err := files.Query(ctx, query, 40)
		return completionResult{target: c, results: results, err: err}
	}
}

func (s *screen) receiveFiles(msg completionResult) tea.Cmd {
	c := s.completion
	if c != msg.target || c == nil {
		return nil
	}
	if msg.err != nil {
		s.dismiss()
		s.status = safe(msg.err.Error())
		return nil
	}
	var previous string
	if len(c.items) > 0 {
		previous = c.items[c.selected].text
	}
	c.items = nil
	c.selected = 0
	for _, m := range msg.results.Matches {
		if strings.ContainsRune(m.Path, '"') || strings.ContainsFunc(m.Path, unicode.IsControl) {
			continue
		}
		path := m.Path
		if m.Dir {
			path += "/"
		}
		if strings.ContainsFunc(path, unicode.IsSpace) || strings.HasPrefix(c.token, `@"`) {
			path = `"` + path
			if !m.Dir {
				path += `"`
			}
		}
		if "@"+path == previous {
			c.selected = len(c.items)
		}
		c.items = append(c.items, suggestion{text: "@" + path, dir: m.Dir})
	}
	if !msg.results.Complete {
		return s.queryFiles(75 * time.Millisecond)
	}
	if len(c.items) == 0 {
		s.dismiss()
	}
	return nil
}

func (s *screen) acceptCompletion() tea.Cmd {
	c := s.completion
	if c == nil {
		return s.suggest()
	}
	if c.token != s.completionToken() {
		s.dismiss()
		return nil
	}
	if len(c.items) == 0 {
		return nil
	}
	item := c.items[c.selected]
	s.dismiss()
	row, col := s.editor.Line(), s.editor.Column()
	lines := strings.Split(s.editor.Value(), "\n")
	line := []rune(lines[row])
	start := col - utf8.RuneCountInString(c.token)
	if !item.dir && (col == len(line) || !unicode.IsSpace(line[col])) {
		item.text += " "
	}
	lines[row] = string(line[:start]) + item.text + string(line[col:])
	s.editor.SetValue(strings.Join(lines, "\n"))
	for s.editor.Line() > row {
		r, x := s.editor.Line(), s.editor.Column()
		s.editor.CursorUp()
		if r == s.editor.Line() && x == s.editor.Column() {
			break
		}
	}
	s.editor.SetCursorColumn(start + utf8.RuneCountInString(item.text))
	if item.dir {
		return s.suggest()
	}
	return nil
}

func (s *screen) transcriptView() string {
	view := s.view.View()
	c := s.completion
	if c == nil || len(c.items) == 0 {
		return view
	}
	lines := strings.Split(view, "\n")
	n := min(len(lines), s.completionRows(), len(c.items))
	offset := max(0, c.selected-n+1)
	for i, item := range c.items[offset : offset+n] {
		style := s.colors.style("muted")
		label := "  "
		if i+offset == c.selected {
			style = s.colors.style("accent").Bold(true)
			label = "› "
		}
		lines[len(lines)-n+i] = style.MaxWidth(s.width).MaxHeight(1).Render(label + item.text)
	}
	return strings.Join(lines, "\n")
}
