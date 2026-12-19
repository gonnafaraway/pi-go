package tui

import (
	"slices"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func TestSessionOrdering(t *testing.T) {
	s := queuedScreen(t)
	s.picker = &treePicker{command: "/resume"}
	s.showSessions([]session.Info{
		{Path: "child", ID: "1", Messages: "deploy service", ParentSession: "old", Modified: time.Unix(3, 0)},
		{Path: "middle", ID: "2", Name: "deploy", Modified: time.Unix(2, 0)},
		{Path: "old", ID: "3", Name: "a", CWD: "/work/deployment", Modified: time.Unix(1, 0)},
	})
	p := s.picker
	check := func(want ...string) {
		t.Helper()
		var got []string
		for _, row := range p.visible {
			got = append(got, row.id)
		}
		if !slices.Equal(got, want) {
			t.Fatalf("sort %s query %s got %v, want %v", p.sessions.sort, p.query, got, want)
		}
	}
	key := func(r rune) { s.Update(tea.KeyPressMsg{Code: r, Mod: tea.ModCtrl}) }
	check("old", "child", "middle")
	key('s')
	check("child", "middle", "old")
	p.query = "deploy"
	p.filter()
	check("child", "middle", "old")
	key('s')
	check("middle", "child", "old")
	key('n')
	check("middle", "old")
	key('p')
	if !strings.Contains(p.visible[0].text, "middle") {
		t.Error("missing session path")
	}
	p.query = "re:/WORK"
	p.filter()
	check("old")
	p.query = "dplymt"
	p.filter()
	check("old")
	p.query = "re:["
	p.filter()
	check()
}

func TestSessionThreadCycles(t *testing.T) {
	var items []*sessionChoice
	for _, pair := range [][2]string{{"a", "b"}, {"b", "a"}, {"c", "c"}, {"d", "missing"}} {
		items = append(
			items,
			&sessionChoice{info: session.Info{Path: pair[0], ParentSession: pair[1]}, row: treeRow{id: pair[0]}},
		)
	}
	rows := threadRows(items)
	if len(rows) != 4 {
		t.Fatalf("lost imported sessions: %v", rows)
	}
}
