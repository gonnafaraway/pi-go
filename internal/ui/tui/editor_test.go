package tui

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"testing"

	tea "charm.land/bubbletea/v2"
)

func TestEditorActions(t *testing.T) {
	s := queuedScreen(t)
	s.cancel = nil
	s.options.ExternalEditor = "test-editor --wait"
	s.editor.SetValue("draft")
	if _, cmd := s.Update(tea.KeyPressMsg{Code: 'g', Mod: tea.ModCtrl}); cmd == nil {
		t.Fatal("missing editor action")
	}
	s.Update(editorResult{before: "draft", err: errors.New("bad editor")})
	if s.editor.Value() != "draft" {
		t.Fatal("failed edit changed draft")
	}
	s.editor.SetValue("restored\n\ndraft")
	s.Update(editorResult{before: "draft", after: "edited"})
	if s.editor.Value() != "restored\n\nedited" || len(s.history) != 0 || len(s.chat.History()) != 0 {
		t.Fatal("edit changed chat or lost queued text")
	}
}

func TestSaveDefaultThinking(t *testing.T) {
	s := queuedScreen(t)
	s.cancel = nil
	s.model = new(pickerModels)
	s.options.AgentDir = t.TempDir()
	s.options.Thinking = "off"
	s.command("/thinking HIGH")
	path := filepath.Join(s.options.AgentDir, "settings.json")
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) || s.options.Thinking != "high" {
		t.Fatal("temporary level affected preferences")
	}
	s.command("/thinking")
	s.Update(tea.KeyPressMsg{Code: 's', Mod: tea.ModCtrl})
	data, err := os.ReadFile(path)
	var settings struct{ DefaultThinkingLevel string }
	if err != nil || json.Unmarshal(data, &settings) != nil || settings.DefaultThinkingLevel != "high" ||
		s.picker != nil {
		t.Fatal("default not saved", err)
	}
}
