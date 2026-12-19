package tui

import (
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestConfirmImport(t *testing.T) {
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	other, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	path, err := other.ExportBranch(filepath.Join(t.TempDir(), "file name.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	s := newScreen(t.Context(), env.Options{NoSession: true}, chat.New(echo{}, echo{}, log, nil), log, nil)
	s.submit("/import "+path, false)
	s.Update(tea.PasteMsg{Content: "y"})
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.log != log || s.pendingImport != "" {
		t.Fatal("confirmation must default to no")
	}
	s.submit("/import "+path, false)
	s.Update(tea.KeyPressMsg{Code: 'y', Text: "y"})
	if s.log.ID != other.ID || s.log.Path != "" {
		t.Fatal(s.status)
	}
}
