package tui

import (
	"io"
	"os"
	"path/filepath"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/config"
	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
)

type networkPicker struct {
	pickerModels
	transport string
	idle      time.Duration
}

func (m *networkPicker) SetTransport(value string)              { m.transport = value }
func (m *networkPicker) SetHTTPIdleTimeout(value time.Duration) { m.idle = value }

func TestNetworkSettings(t *testing.T) {
	dir := t.TempDir()
	log := new(session.Log)
	opts := config.Options{AgentDir: dir, HTTPIdleTimeout: 5 * time.Minute, Transport: "auto"}
	model := new(networkPicker)
	s := newScreen(t.Context(), opts, chat.New(echo{}, echo{}, log, nil), log, model)
	s.openSettings()
	for _, tc := range []struct {
		d     time.Duration
		label string
	}{
		{0, "disabled"}, {30 * time.Second, "30 sec"}, {time.Minute, "1 min"}, {2 * time.Minute, "2 min"}, {5 * time.Minute, "5 min"},
	} {
		s.updateSetting("httpIdleTimeoutMs")
		if model.idle != tc.d || httpIdleLabel(model.idle) != tc.label {
			t.Fatal(model.idle, tc)
		}
	}
	s.updateSetting("httpIdleTimeoutMs")
	for _, want := range []string{"sse", "websocket", "websocket-cached", "auto", "sse"} {
		s.updateSetting("transport")
		if model.transport != want {
			t.Fatal(model.transport)
		}
	}
	s.updateSetting("sessionShareDestination")
	if s.options.SessionShareDestination != "gist" {
		t.Fatal(s.options.SessionShareDestination)
	}
	s.updateSetting("sessionShareDestination")
	cfg, err := config.Parse([]string{"--agent-dir", dir, "--no-approve", "--provider", "ollama"}, io.Discard)
	if err != nil || cfg.SessionShareDestination != "radius" || cfg.Transport != "sse" || cfg.HTTPIdleTimeout != 0 {
		t.Fatal(err, cfg.SessionShareDestination, cfg.Transport, cfg.HTTPIdleTimeout)
	}
}

func TestSettingsRoundTrip(t *testing.T) {
	dir := t.TempDir()
	log := new(session.Log)
	c := chat.New(echo{}, echo{}, log, nil)
	c.SetCompaction(10000, true)
	s := newScreen(t.Context(), config.Options{AgentDir: dir}, c, log, new(pickerModels))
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
	cfg, err := config.Parse([]string{"--agent-dir", dir, "--no-approve", "--model", "openai/chat-latest"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	if !cfg.HideSkillCommands || !cfg.HideThinkingBlock || !cfg.HideImages || !cfg.BlockImages {
		t.Fatal("display and skill settings did not round-trip")
	}
	if cfg.AutoCompact || !cfg.NoRetry || cfg.Steering != "all" || cfg.FollowUp != "all" ||
		cfg.DoubleEscapeAction != "fork" ||
		cfg.AutocompleteMaxVisible != 7 || cfg.ImageWidthCells != 80 ||
		cfg.ImagePolicy.AutoResize() ||
		!cfg.Display.HardwareCursor || cfg.Display.EditorPadding != 1 || cfg.Display.OutputPadding != 1 ||
		cfg.Display.WheelLines != 1 || !cfg.Display.ShowLinkURLs ||
		cfg.Theme != "dark" ||
		cfg.TreeFilterMode != "no-tools" {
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
	s := newScreen(t.Context(), config.Options{AgentDir: dir}, c, log, nil)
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
	s := newScreen(t.Context(), config.Options{}, chat.New(echo{}, echo{}, log, nil), log, nil)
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
