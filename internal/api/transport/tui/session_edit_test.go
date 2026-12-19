package tui

import (
	"errors"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func TestSessionMutationKeys(t *testing.T) {
	dir := t.TempDir()
	log, _, err := session.Open(dir, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = log.Append(agent.Message{Role: "user", Content: agent.Text("draft")}); err != nil {
		t.Fatal(err)
	}
	s := queuedScreen(t)
	s.cancel = nil
	s.options.Dir = dir
	s.Update(s.openSessions()())
	ctrl := func(code rune) { s.Update(tea.KeyPressMsg{Code: code, Mod: tea.ModCtrl}) }
	enter := func() {
		_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
		if cmd == nil {
			t.Fatal("missing reload")
		}
		s.Update(cmd())
	}
	ctrl('r')
	s.Update(tea.PasteMsg{Content: "новое имя"})
	enter()
	if len(s.picker.visible) != 1 || s.picker.sessions.items[0].info.Name != "новое имя" {
		t.Fatal("rename failed")
	}
	ctrl('d')
	s.Update(tea.PasteMsg{Content: "ignored"})
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	if _, err = os.Stat(log.Path); err != nil || s.picker.query != "" {
		t.Fatal("cancel should leave both selection and log intact", err)
	}
	ctrl('d')
	enter()
	if _, err = os.Stat(log.Path); !errors.Is(err, os.ErrNotExist) || len(s.picker.visible) != 0 {
		t.Fatal("selected fixture was not deleted", err)
	}
}

func TestAllProjectPicker(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("USERPROFILE", dir)
	t.Setenv("HOME", dir)
	t.Setenv("home", dir)
	for _, name := range []string{"--first--", "--second--"} {
		log, _, err := session.Open(filepath.Join(dir, ".pi-go", "sessions", name), "", false, false)
		if err != nil {
			t.Fatal(err)
		}
		if err = log.Append(agent.Message{Role: "user", Content: agent.Text("test")}); err != nil {
			t.Fatal(err)
		}
	}
	s := queuedScreen(t)
	s.cancel = nil
	s.Update(s.openSessions()())
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if cmd == nil {
		t.Fatal("no all-project load")
	}
	s.Update(cmd())
	if !s.picker.allProjects || len(s.picker.visible) != 2 {
		t.Fatal("incorrect all-project list")
	}
}
