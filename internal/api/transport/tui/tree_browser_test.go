package tui

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestUpstreamBindingNames(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to the original checkout")
	}
	keys, err := loadKeys("")
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]bool{}
	re := regexp.MustCompile(`"((?:app|tui)\.[\w.]+)"\s*:`)
	for _, file := range []string{"coding-agent/src/core/keybindings.ts", "tui/src/keybindings.ts"} {
		raw, err := os.ReadFile(filepath.Join(root, "packages", file))
		if err != nil {
			t.Fatal(err)
		}
		for _, match := range re.FindAllSubmatch(raw, -1) {
			name := string(match[1])
			if _, ok := keys[name]; !ok {
				t.Errorf("missing binding %q", name)
			}
			names[name] = true
		}
	}
	if len(names) != 90 {
		t.Fatalf("expected 90 current upstream key IDs, got %d", len(names))
	}
}

func TestSessionTreeKeyboard(t *testing.T) {
	log := new(session.Log)
	add := func(role, text string) string {
		t.Helper()
		if err := log.Append(agent.Message{Role: role, Content: agent.Text(text)}); err != nil {
			t.Fatal(err)
		}
		return *log.Leaf()
	}
	root := add("user", "first")
	add("assistant", "response")
	add("toolResult", "read")
	last := add("user", "Привет мир")
	if err := log.SaveThinking("high"); err != nil {
		t.Fatal(err)
	}
	s := newScreen(
		t.Context(),
		env.Options{AgentDir: t.TempDir()},
		chat.New(echo{}, echo{}, log, log.History()),
		log,
		nil,
	)
	s.openTree("/tree")
	p := s.picker
	key := func(code rune, mod tea.KeyMod) { s.Update(tea.KeyPressMsg{Code: code, Mod: mod}) }
	if len(p.visible) != 4 || p.visible[p.cursor].id != last {
		t.Fatal(p.visible)
	}
	key('l', tea.ModShift)
	s.Update(tea.PasteMsg{Content: "точка"})
	key(tea.KeyEnter, 0)
	if log.Labels()[last] != "точка" {
		t.Fatal(log.Labels())
	}
	key('t', tea.ModShift)
	if !strings.Contains(p.visible[p.cursor].text, ":") {
		t.Fatal("missing timestamp")
	}
	for _, check := range []struct {
		code  rune
		count int
	}{
		{'t', 3}, {'u', 2}, {'l', 1}, {'a', 6}, {'d', 4}, {'o', 3},
	} {
		key(check.code, tea.ModCtrl)
		if len(p.visible) != check.count {
			t.Fatalf("%c: expected %d, got %d", check.code, check.count, len(p.visible))
		}
	}
	key('o', tea.ModCtrl|tea.ModShift)
	if p.browser.mode != "default" {
		t.Fatal(p.browser.mode)
	}
	key(tea.KeyLeft, tea.ModCtrl)
	if p.visible[p.cursor].id != root {
		t.Fatal("did not jump to branch root")
	}
	key(tea.KeyLeft, tea.ModCtrl)
	if len(p.visible) != 1 || !strings.Contains(p.visible[0].text, "▸") {
		t.Fatal(p.visible)
	}
	key(tea.KeyRight, tea.ModAlt)
	if len(p.visible) != 4 {
		t.Fatal(p.visible)
	}
	key(tea.KeyRight, tea.ModCtrl)
	if p.visible[p.cursor].id != last {
		t.Fatal(p.cursor)
	}
	key('l', tea.ModShift)
	key('u', tea.ModCtrl)
	key(tea.KeyEnter, 0)
	if len(log.Labels()) != 0 {
		t.Fatal("label not removed")
	}
	s.Update(tea.PasteMsg{Content: "мир Привет"})
	if len(p.visible) != 1 || p.visible[0].id != last {
		t.Fatal(p.visible)
	}
}

func TestJumpBetweenPrompts(t *testing.T) {
	s := queuedScreen(t)
	s.resize(26, 12)
	for _, content := range []string{"first", "second", "third"} {
		s.message(agent.Message{Role: "user", Content: agent.Text(content)})
		s.message(agent.Message{Role: "assistant", Content: agent.Text(strings.Repeat("You  quoted message\n", 8))})
	}
	s.refresh(true)
	bottom := s.view.YOffset()
	if !s.scroll("tui.altScreen.previousPrompt") {
		t.Fatal("key not handled")
	}
	last := s.view.YOffset()
	if last >= bottom || !strings.Contains(s.view.View(), "third") {
		t.Fatal(s.view.View())
	}
	s.scroll("tui.altScreen.previousPrompt")
	if s.view.YOffset() >= last || !strings.Contains(s.view.View(), "second") {
		t.Fatal(s.view.View())
	}
	s.scroll("tui.altScreen.nextPrompt")
	if s.view.YOffset() != last {
		t.Fatal(s.view.YOffset(), last)
	}
}

func TestPastedImageFollowsItsMarker(t *testing.T) {
	s := queuedScreen(t)
	s.cancel = nil
	image := pastedImage{block: agent.Block{Type: "image", MIMEType: "image/png", Data: "fixture"}}
	s.acceptPaste(pasteResult{image: image})
	if s.editor.Value() != "[Image #1]" {
		t.Fatal(s.editor.Value())
	}
	text, images := s.promptImages("comment only")
	if len(images) != 0 || text != "comment only" {
		t.Fatal("image survived marker removal")
	}
	s.editor.Reset()
	s.acceptPaste(pasteResult{id: s.pasteID, image: image})
	text, images = s.promptImages(s.editor.Value())
	if text != "Describe the attached image(s)." || len(images) != 1 || images[0].Data != "fixture" {
		t.Fatal(text, images)
	}
	s.acceptPaste(pasteResult{id: s.pasteID - 1, image: image})
	if len(s.pasted) != 0 {
		t.Fatal("accepted a late clipboard result")
	}
}
