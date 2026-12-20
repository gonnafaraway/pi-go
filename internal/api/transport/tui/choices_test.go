package tui

import (
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type pickerModels struct {
	selected, level string
}

func (*pickerModels) CycleChoices() []catalog.Selection   { return nil }
func (*pickerModels) SetCycleChoices([]catalog.Selection) {}
func (m *pickerModels) Available() []catalog.Model {
	return []catalog.Model{{Provider: "local", ID: "test/a"}, {Provider: "local", ID: "test/b"}}
}

func (m *pickerModels) Select(p, id string) (catalog.Model, error) {
	m.selected = p + "/" + id
	return catalog.Model{Provider: p, ID: id}, nil
}
func (m *pickerModels) Levels() []string      { return []string{"off", "high"} }
func (m *pickerModels) SetLevel(value string) { m.level = value }
func (m *pickerModels) SetRetry(bool)         {}

func TestModelAndThinkingSelection(t *testing.T) {
	log := new(session.Log)
	models := new(pickerModels)
	s := newScreen(
		t.Context(),
		env.Options{AgentDir: t.TempDir(), Provider: "local", Model: "test/b", Thinking: "off"},
		chat.New(echo{}, echo{}, log, nil),
		log,
		models,
	)
	s.editor.SetValue("draft")
	s.command("/model")
	if s.picker.cursor != 1 {
		t.Fatal(s.picker)
	}
	s.Update(tea.PasteMsg{Content: "TEST/A"})
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if models.selected != "local/test/a" || s.options.Model != "test/a" {
		t.Fatal(models.selected)
	}
	s.command("/thinking")
	s.Update(tea.KeyPressMsg{Code: tea.KeyDown})
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if models.level != "high" || s.editor.Value() != "draft" {
		t.Fatal(models.level, s.editor.Value())
	}
}

func TestResumeSearchAndCancel(t *testing.T) {
	dir := t.TempDir()
	saved, _, err := session.Open(dir, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = saved.Rename("Важная задача"); err != nil {
		t.Fatal(err)
	}
	for _, m := range []agent.Message{{Role: "user", Content: agent.Text("исправить")}, {Role: "assistant", Content: agent.Text("ошибка\n   сборки")}} {
		if err = saved.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	if err = os.WriteFile(filepath.Join(dir, "bad.jsonl"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	blank := new(session.Log)
	c := chat.New(echo{}, echo{}, blank, nil)
	s := newScreen(t.Context(), env.Options{Dir: dir, AgentDir: t.TempDir(), Resume: true}, c, blank, nil)
	pending := s.openSessions()
	_, quit := s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
	s.Update(pending())
	if quit == nil || s.picker != nil || s.log != blank {
		t.Fatal("cancel failed")
	}
	files, err := os.ReadDir(dir)
	if err != nil || len(files) != 2 {
		t.Fatal(files, err)
	}
	s.Update(s.openSessions()())
	for q, n := range map[string]int{"вжн \"Ошибка сборки\"": 1, "re:СБОРК[И]": 1, "re:[": 0, "missing": 0, saved.ID: 1} {
		s.picker.query = q
		s.picker.filter()
		if len(s.picker.visible) != n {
			t.Errorf("%s matched %d", q, len(s.picker.visible))
		}
	}
	s.picker.query = ""
	s.picker.filter()
	s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if s.log.ID != saved.ID || len(c.History()) != 2 || s.options.Resume {
		t.Fatal(s.status)
	}
	if err = s.log.Append(agent.Message{Role: "user", Content: agent.Text("continue")}); err != nil {
		t.Fatal(err)
	}
	restored, err := session.Load(saved.Path)
	if err != nil || len(restored.History()) != 3 {
		t.Fatal(err)
	}
}
