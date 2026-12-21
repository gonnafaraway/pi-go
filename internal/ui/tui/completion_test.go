package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"
	"charm.land/lipgloss/v2"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/integration/local/filesearch"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

func TestCompletion(t *testing.T) {
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	s := newScreen(t.Context(), config.Options{}, chat.New(echo{}, echo{}, log, nil), log, nil)
	s.Init()
	s.commandNames = func() []string { return []string{"skill:review", "skill:remote", "skill:review"} }
	s.options.HideSkillCommands = true
	s.editor.SetValue("/skill:r")
	s.suggest()
	if s.completion != nil {
		t.Fatal("hidden skill still offered")
	}
	s.options.HideSkillCommands = false
	s.editor.SetValue("/skill:r")
	s.suggest()
	if len(s.completion.items) != 2 {
		t.Fatal(s.completion)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	s.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := s.editor.Value(); got != "/skill:remote " {
		t.Fatal(got)
	}
	for _, value := range []string{"user@example.org", "!echo @foo", "/help arg", `@"a b"`} {
		s.editor.SetValue(value)
		if got := s.completionToken(); got != "" {
			t.Errorf("%q: %q", value, got)
		}
	}
	root := t.TempDir()
	if err := os.WriteFile(filepath.Join(root, "мой тест.go"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.files, err = filesearch.OpenSearch(t.Context(), root, filesearch.SearchOptions{})
	if err != nil {
		t.Fatal(err)
	}
	defer s.files.Close()
	s.editor.SetValue("запрос @мт дальше\nещё")
	s.editor.CursorUp()
	s.editor.SetCursorColumn(10)
	for cmd := s.suggest(); cmd != nil; {
		_, cmd = s.Update(cmd())
	}
	if !strings.Contains(s.View().Content, "мой тест.go") || lipgloss.Height(s.View().Content) > 24 {
		t.Fatal(s.View().Content)
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyTab})
	if got := s.editor.Value(); got != "запрос @\"мой тест.go\" дальше\nещё" || s.editor.Line() != 0 ||
		s.editor.Column() != 21 {
		t.Fatalf("%q %d/%d", got, s.editor.Line(), s.editor.Column())
	}
	s.editor.SetValue("@")
	late := s.suggest()()
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	s.Update(late)
	if s.completion != nil || s.editor.Value() != "@" {
		t.Fatal("stale suggestion after Escape")
	}
}
