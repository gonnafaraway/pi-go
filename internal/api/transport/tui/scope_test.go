package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type scopedModels struct {
	pickerModels
	scope []catalog.Selection
}

func (m *scopedModels) Available() []catalog.Model {
	return append(m.pickerModels.Available(), catalog.Model{Provider: "other", ID: "test/c"})
}
func (m *scopedModels) CycleChoices() []catalog.Selection         { return m.scope }
func (m *scopedModels) SetCycleChoices(items []catalog.Selection) { m.scope = items }

func TestModelScope(t *testing.T) {
	dir := t.TempDir()
	models := &scopedModels{scope: []catalog.Selection{{Provider: "local", ID: "test/a", Thinking: "high"}}}
	log := new(session.Log)
	s := newScreen(t.Context(), env.Options{AgentDir: dir}, chat.New(echo{}, echo{}, log, nil), log, models)
	s.command("/scoped-models")
	key := func(code rune, mod tea.KeyMod) { s.Update(tea.KeyPressMsg{Code: code, Mod: mod}) }
	key(tea.KeyDown, 0)
	key(tea.KeyEnter, 0)
	key(tea.KeyUp, tea.ModAlt)
	if len(models.scope) != 2 || models.scope[0].ID != "test/b" {
		t.Fatal(models.scope)
	}
	target, scoped := chat.CycleTarget(models, "local", "test/b", 1)
	if !scoped || target.Thinking != "high" || target.ID != "test/a" {
		t.Fatal(target)
	}
	path := filepath.Join(dir, "settings.json")
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatal("session-only change was saved")
	}
	key('s', tea.ModCtrl)
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var cfg struct{ EnabledModels []string }
	if json.Unmarshal(data, &cfg) != nil ||
		!slices.Equal(cfg.EnabledModels, []string{"local/test/b", "local/test/a:high"}) {
		t.Fatal(string(data))
	}
	s.Update(tea.PasteMsg{Content: "local"})
	key('x', tea.ModCtrl)
	if len(models.scope) != 0 {
		t.Fatal(models.scope)
	}
	key('p', tea.ModCtrl)
	if len(models.scope) != 2 {
		t.Fatal(models.scope)
	}
	key('c', tea.ModCtrl)
	if s.picker == nil || s.picker.query != "" {
		t.Fatal("ctrl+c should clear filter")
	}
	key('a', tea.ModCtrl)
	if models.scope != nil {
		t.Fatal("all should clear scope")
	}
	key('s', tea.ModCtrl)
	data, err = os.ReadFile(path)
	if err != nil || string(data) != "{}\n" {
		t.Fatal(string(data), err)
	}
	key(tea.KeyEsc, 0)
	if s.picker != nil || s.keys.action("ctrl+p", false) != "app.model.cycleForward" ||
		s.keys.action("ctrl+x", false) != "app.message.copy" {
		t.Fatal("scoped key leaked into editor")
	}
}
