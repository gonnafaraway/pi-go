package tui

import (
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

var treeModes = [...]string{"default", "no-tools", "user-only", "labeled-only", "all"}

type treeBrowser struct {
	mode          string
	folded        map[string]bool
	timestamps    bool
	editID, label string
}

func treeMode(mode string) string {
	if slices.Contains(treeModes[:], mode) {
		return mode
	}
	return "default"
}

func (b *treeBrowser) include(e *session.Entry, label string) bool {
	switch b.mode {
	case "all":
		return true
	case "labeled-only":
		return label != ""
	case "user-only":
		return e.Type == "message" && e.Message != nil && e.Message.Role == "user"
	case "no-tools":
		if e.Type == "message" && e.Message != nil && e.Message.Role == "toolResult" {
			return false
		}
	}
	switch e.Type {
	case "label", "context_edit", "custom", "model_change", "thinking_level_change", "session_info":
		return false
	}
	return true
}

func labelTimes(log *session.Log) map[string]string {
	result := make(map[string]string)
	today := time.Now().Format(time.DateOnly)
	log.WalkFrom(0, func(e *session.Entry) {
		if e.Type != "label" {
			return
		}
		value, err := time.Parse(time.RFC3339Nano, e.Timestamp)
		if err != nil || e.Label == "" {
			delete(result, e.TargetID)
			return
		}
		local := value.Local()
		layout := "15:04 "
		if local.Format(time.DateOnly) != today {
			layout = "2006-01-02 15:04 "
		}
		result[e.TargetID] = local.Format(layout)
	})
	return result
}

func (s *screen) redrawTree(id string) {
	p := s.picker
	s.buildTree(p)
	p.hint = ""
	for i, row := range p.visible {
		if row.id == id {
			p.cursor = i
			break
		}
	}
}

func (s *screen) browserKey(key tea.KeyPressMsg) bool {
	p := s.picker
	b := p.browser
	if b.editID != "" {
		s.editTreeLabel(key)
		return true
	}
	pressed := normalizeKey(key.String())
	if key.Mod == tea.ModShift && key.Code >= 'a' && key.Code <= 'z' {
		pressed = "shift+" + string(key.Code)
	}
	if key.Mod == 0 && (key.Text == "T" || key.Text == "L") {
		pressed = "shift+" + strings.ToLower(key.Text)
	}
	matches := func(action string) bool { return slices.Contains(s.keys["app.tree."+action], pressed) }
	id := ""
	if len(p.visible) > 0 {
		id = p.visible[p.cursor].id
	}
	switch {
	case matches("editLabel"):
		if id != "" {
			b.editID, b.label = id, s.log.Labels()[id]
			p.hint = "Enter save   Esc cancel   Ctrl+U clear"
		}
		return true
	case matches("toggleLabelTimestamp"):
		b.timestamps = !b.timestamps
		s.redrawTree(id)
		return true
	case matches("foldOrUp"), matches("unfoldOrDown"):
		if id != "" {
			s.jumpBranch(id, matches("foldOrUp"))
		}
		return true
	}
	mode := ""
	for i, action := range []string{"default", "noTools", "userOnly", "labeledOnly", "all"} {
		if matches("filter." + action) {
			mode = treeModes[i]
			break
		}
	}
	index := slices.Index(treeModes[:], b.mode)
	switch {
	case matches("filter.cycleForward"):
		mode = treeModes[(index+1)%len(treeModes)]
	case matches("filter.cycleBackward"):
		mode = treeModes[(index+len(treeModes)-1)%len(treeModes)]
	case mode == "":
		return false
	case mode == b.mode:
		mode = "default"
	}
	b.mode = mode
	b.folded = nil
	s.redrawTree(id)
	return true
}

func (s *screen) editTreeLabel(key tea.KeyPressMsg) {
	p := s.picker
	b := p.browser
	switch s.keys.selection(key.String()) {
	case "esc":
		b.editID, b.label, p.hint = "", "", ""
	case "enter":
		if err := s.log.LabelEntry(b.editID, b.label); err != nil {
			p.hint = safe(err.Error())
			return
		}
		id := b.editID
		b.editID, b.label = "", ""
		s.redrawTree(id)
	case "ctrl+u":
		b.label = ""
	case "backspace":
		_, size := utf8.DecodeLastRuneInString(b.label)
		b.label = b.label[:len(b.label)-size]
	default:
		b.label += safe(key.Text)
	}
}

// Rebuild visible ancestry only on a branch jump. Hidden settings entries
// and filtered messages pass their nearest visible ancestor to their children.
func (s *screen) jumpBranch(id string, up bool) {
	p := s.picker
	b := p.browser
	if !up && b.folded[id] {
		delete(b.folded, id)
		s.redrawTree(id)
		return
	}
	rows := make(map[string]int, len(p.visible))
	for i, r := range p.visible {
		rows[r.id] = i
	}
	parents := make(map[string]string, s.log.EntryCount())
	children := make(map[string][]string)
	s.log.WalkTree(func(e *session.Entry, _ int) {
		parent := ""
		if e.Parent != nil {
			parent = *e.Parent
			if _, ok := rows[parent]; !ok {
				parent = parents[parent]
			}
		}
		parents[e.ID] = parent
		if _, ok := rows[e.ID]; ok {
			children[parent] = append(children[parent], e.ID)
		}
	})
	if up && len(children[id]) > 0 && (parents[id] == "" || len(children[parents[id]]) > 1) && !b.folded[id] {
		if b.folded == nil {
			b.folded = make(map[string]bool)
		}
		b.folded[id] = true
		s.redrawTree(id)
		return
	}
	current := id
	if up {
		for parents[current] != "" {
			if current != id && len(children[parents[current]]) > 1 {
				break
			}
			current = parents[current]
		}
	} else {
		for len(children[current]) > 0 {
			next := children[current]
			current = next[0]
			if len(next) > 1 {
				break
			}
		}
	}
	p.cursor = rows[current]
}
