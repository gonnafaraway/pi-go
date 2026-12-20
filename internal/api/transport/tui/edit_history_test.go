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

func editScreen(t *testing.T, overrides string) *screen {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "keybindings.json"), []byte(overrides), 0o600); err != nil {
		t.Fatal(err)
	}
	log := new(session.Log)
	s := newScreen(t.Context(), env.Options{AgentDir: dir}, chat.New(echo{}, echo{}, log, nil), log, nil)
	_ = s.editor.Focus()
	return s
}

func TestEditorKeysAndUndo(t *testing.T) {
	s := editScreen(t, `{"tui.editor.cursorLeft":"f2","tui.editor.deleteToLineEnd":"f3","tui.editor.undo":"f4"}`)
	s.editor.SetValue("абв")
	s.Update(tea.KeyPressMsg{Code: tea.KeyLeft})
	if s.editor.Column() != 3 {
		t.Fatal("old left binding remained active")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	s.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	if s.editor.Value() != "аб" {
		t.Fatal(s.editor.Value())
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyF4})
	if s.editor.Value() != "абв" || s.editor.Column() != 2 {
		t.Fatal(s.editor.Value(), s.editor.Column())
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	s.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	if s.editor.Value() != "абв" {
		t.Fatal(s.editor.Value())
	}
}

func TestJumpAndRotateCuts(t *testing.T) {
	s := editScreen(t, `{}`)
	s.editor.SetValue("привет\nмир")
	s.jumpTo("п", -1)
	if s.editor.Line() != 0 || s.editor.Column() != 0 {
		t.Fatal(s.editor.Line(), s.editor.Column())
	}
	s.jumpTo("р", 1)
	if s.editor.Line() != 0 || s.editor.Column() != 1 {
		t.Fatal(s.editor.Line(), s.editor.Column())
	}
	s.jumpTo("м", 1)
	if s.editor.Line() != 1 || s.editor.Column() != 0 {
		t.Fatal(s.editor.Line(), s.editor.Column())
	}
	s.editor.Reset()
	s.edits.cuts = []string{"новый", "первый"}
	s.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModCtrl})
	s.Update(tea.KeyPressMsg{Code: 'y', Mod: tea.ModAlt})
	if s.editor.Value() != "первый" {
		t.Fatal(s.editor.Value())
	}
	s.Update(tea.KeyPressMsg{Code: '-', Mod: tea.ModCtrl})
	if s.editor.Value() != "" {
		t.Fatal(s.editor.Value())
	}
}

func TestPickerOverridesAreLocal(t *testing.T) {
	s := editScreen(t, `{"tui.select.down":"f2","tui.select.cancel":"f3","tui.select.confirm":"f4"}`)
	s.openSettings()
	s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	if s.picker.cursor != 0 {
		t.Fatal("old binding remained active")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyF2})
	if s.picker.cursor != 1 {
		t.Fatal("new binding ignored")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	if s.picker == nil {
		t.Fatal("unexpected escape")
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyF3})
	if s.picker != nil || s.keys.action("f2", false) != "" {
		t.Fatal("picker shortcut leaked into editor")
	}
}
