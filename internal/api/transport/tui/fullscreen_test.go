package tui

import (
	"bytes"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"
	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func TestFullscreenPreferences(t *testing.T) {
	s := queuedScreen(t)
	dir := t.TempDir()
	parse := func() env.DisplayOptions {
		t.Helper()
		o, err := env.Parse([]string{"--agent-dir", dir, "--no-approve", "--provider", "ollama"}, io.Discard)
		if err != nil {
			t.Fatal(err)
		}
		return o.Display
	}
	s.options.AgentDir, s.options.Display = dir, parse()
	s.openSettings()
	for _, key := range []string{"fullscreenScrollbar", "fullscreenExitOutput", "fullscreenCopyOnSelect", "terminal.showTerminalProgress"} {
		s.updateSetting(key)
	}
	d := parse()
	if d.Scrollbar != "always" || d.ExitOutput != "resume-hint" || d.CopyOnSelect || !d.TerminalProgress {
		t.Fatal(d)
	}
	if bar := s.View().ProgressBar; bar == nil || bar.State != tea.ProgressBarIndeterminate {
		t.Fatal("missing progress")
	}
	s.cancel = nil
	if s.View().ProgressBar != nil {
		t.Fatal("idle progress")
	}
}

func TestFullscreenOutput(t *testing.T) {
	s := queuedScreen(t)
	s.transcript.WriteString("\x1b[32manswer\x1b[0m\n")
	s.editor.SetValue("draft")
	var out bytes.Buffer
	if err := s.exitOutput(&out); err != nil || out.String() != "answer\n" {
		t.Fatal(err, out.String())
	}
	s.options.Display.ExitOutput = "resume-hint"
	out.Reset()
	if err := s.exitOutput(&out); err != nil || out.Len() != 0 {
		t.Fatal(err, out.String())
	}
	dir := t.TempDir()
	log, _, err := session.Open(dir, filepath.Join(dir, "my chat.jsonl"), false, false)
	if err != nil {
		t.Fatal(err)
	}
	s.log = log
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("private")}); err != nil {
		t.Fatal(err)
	}
	if err := s.exitOutput(&out); err != nil || out.String() != "Resume with pi --session '"+log.Path+"'\n" {
		t.Fatal(err, out.String())
	}
}

func TestScrollbarDragAndTimeout(t *testing.T) {
	s := queuedScreen(t)
	s.options.Display.Scrollbar = "always"
	s.resize(40, 18)
	s.transcript.WriteString(strings.Repeat("many lines\n", 75))
	s.refresh(false)
	s.view.GotoTop()
	if s.view.Width() != 39 {
		t.Fatal(s.view.Width())
	}
	lines := strings.Split(ansi.Strip(s.viewportText()), "\n")
	if !strings.HasSuffix(lines[0], "┃") || !strings.HasSuffix(lines[len(lines)-1], "│") {
		t.Fatal(lines)
	}
	for _, line := range lines {
		if ansi.StringWidth(line) != 40 {
			t.Fatal(line)
		}
	}
	s.Update(tea.MouseClickMsg{X: 39, Y: 1, Button: tea.MouseLeft})
	s.Update(tea.MouseMotionMsg{X: 39, Y: s.view.Height(), Button: tea.MouseLeft})
	s.Update(tea.MouseReleaseMsg{X: 39, Y: s.view.Height(), Button: tea.MouseLeft})
	if !s.view.AtBottom() || s.scrollbar.dragging {
		t.Fatal("did not scroll to bottom")
	}
	s.options.Display.Scrollbar = "auto"
	s.resize(40, 18)
	if s.barVisible() || s.view.Width() != 40 {
		t.Fatal("auto mode reserved space")
	}
	s.Update(tea.MouseWheelMsg{Button: tea.MouseWheelUp})
	if !s.barVisible() {
		t.Fatal("wheel did not reveal scrollbar")
	}
	s.Update(hideScrollbar(s.scrollbar.hideAt.Add(-time.Millisecond)))
	if !s.barVisible() {
		t.Fatal("stale timer hid scrollbar")
	}
	s.Update(hideScrollbar(s.scrollbar.hideAt))
	if s.barVisible() {
		t.Fatal("scrollbar did not fade")
	}
	s.options.Display.Scrollbar = "hidden"
	if s.revealScrollbar() != nil || s.barVisible() {
		t.Fatal("hidden scrollbar")
	}
}

func TestSelectTranscriptText(t *testing.T) {
	t.Setenv("PI_CLIPBOARD_OSC52", "1")
	s := queuedScreen(t)
	s.options.Display.OutputPadding = 1
	s.transcript.WriteString("aa\x1b[31m界b\x1b[0m\nlast")
	s.refresh(false)
	s.Update(tea.MouseClickMsg{X: 2, Y: 2, Button: tea.MouseLeft})
	s.Update(tea.MouseMotionMsg{X: 3, Y: 1, Button: tea.MouseLeft})
	if got := s.selectedText(); got != "界b\nla" {
		t.Fatalf("selection: %q", got)
	}
	if !strings.Contains(ansi.Strip(s.viewportText()), "aa界b") {
		t.Fatal("highlight broke wide text")
	}
	if _, cmd := s.Update(tea.MouseReleaseMsg{X: 3, Y: 1, Button: tea.MouseLeft}); cmd != nil || !s.selection.active() {
		t.Fatal("copied with setting off")
	}
	if _, cmd := s.Update(tea.KeyPressMsg{Code: 'c', Mod: tea.ModCtrl}); cmd == nil || s.selection.active() {
		t.Fatal("manual copy")
	}
	s.options.Display.CopyOnSelect = true
	s.Update(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft})
	if _, cmd := s.Update(tea.MouseReleaseMsg{X: 2, Y: 1, Button: tea.MouseLeft}); cmd == nil || s.selection.active() {
		t.Fatal("automatic copy")
	}
	s.Update(tea.MouseClickMsg{X: 1, Y: 1, Button: tea.MouseLeft})
	if _, cmd := s.Update(tea.MouseReleaseMsg{X: 1, Y: 1, Button: tea.MouseLeft}); cmd != nil {
		t.Fatal("single click copied text")
	}
}
