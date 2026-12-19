package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestRebindAndSearch(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(
		filepath.Join(dir, "keybindings.json"),
		[]byte(`{"tui.input.submit":"ctrl+shift+s","app.tools.expand":[],"tui.altScreen.search":["ctrl+f","f3"]}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	b, err := loadKeys(dir)
	if err != nil || b.action("enter", false) != "" || b.action("ctrl+o", false) != "" ||
		b.action("shift+ctrl+s", false) != "tui.input.submit" {
		t.Fatal(b, err)
	}
	log := new(session.Log)
	c := chat.New(echo{}, echo{}, log, nil)
	s := newScreen(t.Context(), env.Options{AgentDir: dir}, c, log, nil)
	s.editor.SetValue("draft")
	s.note("Привет и привет")
	s.Update(tea.KeyPressMsg{Code: 'f', Mod: tea.ModCtrl})
	s.Update(tea.KeyPressMsg{Code: 'п', Text: "п"})
	if !s.searching || s.matches != 2 {
		t.Fatal(s.searching, s.matches)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.searching || s.editor.Value() != "draft" {
		t.Fatal("search changed draft")
	}
}
