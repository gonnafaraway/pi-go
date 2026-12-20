package tui

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	log := new(session.Log)
	c := chat.New(echo{}, echo{}, log, nil)
	c.SetCompaction(10000, true)
	s := newScreen(t.Context(), env.Options{AgentDir: dir}, c, log, new(pickerModels))
	s.command("/settings")
	for i := range s.picker.rows {
		s.picker.cursor = i
		s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	}
	s.Update(tea.KeyPressMsg{Code: tea.KeyEsc})
	steer, follow, _ := s.queue.State()
	if c.AutoCompact() || s.showThinking || !s.options.NoRetry || steer != "all" || follow != "all" || s.picker != nil {
		t.Fatal("settings not applied")
	}
	cfg, err := env.Parse([]string{"--agent-dir", dir, "--no-approve", "--model", "openai/chat-latest"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if cfg.AutoCompact || !cfg.HideThinkingBlock || !cfg.NoRetry || cfg.Steering != "all" || cfg.FollowUp != "all" ||
		cfg.DoubleEscapeAction != "fork" ||
		cfg.AutocompleteMaxVisible != 7 || !cfg.HideImages || cfg.ImageWidthCells != 80 ||
		!cfg.BlockImages || cfg.ImagePolicy.AutoResize() ||
		!cfg.Display.HardwareCursor || cfg.Display.EditorPadding != 1 || cfg.Display.OutputPadding != 1 ||
		cfg.Display.WheelLines != 1 || !cfg.Display.ShowLinkURLs ||
		cfg.Theme != "dark" || cfg.TreeFilterMode != "no-tools" {
		t.Error("profile did not round-trip")
	}
}

func TestSettingsErrorLeavesRuntimeAlone(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	log := new(session.Log)
	c := chat.New(echo{}, echo{}, log, nil)
	s := newScreen(t.Context(), env.Options{AgentDir: dir}, c, log, nil)
	s.openSettings()
	s.updateSetting("compaction.enabled")
	if c.AutoCompact() || s.picker.hint == settingsHelp {
		t.Fatal("failed write changed runtime")
	}
}

func TestEmptyEscape(t *testing.T) {
	log := new(session.Log)
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("draft")}); err != nil {
		t.Fatal(err)
	}
	s := newScreen(t.Context(), env.Options{}, chat.New(echo{}, echo{}, log, nil), log, nil)
	start := time.Now()
	s.emptyEscape(start)
	s.emptyEscape(start.Add(600 * time.Millisecond))
	if s.picker != nil {
		t.Fatal("slow presses opened tree")
	}
	s.emptyEscape(start.Add(650 * time.Millisecond))
	if s.picker == nil || s.picker.command != "/tree" {
		t.Fatal("missing tree")
	}
	s.picker = nil
	s.options.DoubleEscapeAction = "none"
	s.emptyEscape(start)
	s.emptyEscape(start)
	if s.picker != nil {
		t.Fatal("disabled action")
	}
}
