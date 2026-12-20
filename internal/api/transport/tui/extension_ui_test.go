package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

const terminalPlugin = `export default pi=>{
 pi.registerCommand("choose",{handler:async(_,ctx)=>{
  if (!ctx.hasUI)throw Error("no UI");
  const {ui}=ctx;
  ui.setStatus("stage","approval");
  if (!await ui.confirm("Run?", "Check details")) return ui.notify("declined");
  const name=await ui.select("Branch",["one","два"]);
  const text=await ui.input("Subject","Type here");
  const body=await ui.editor("Commit",text);
  ui.setWidget("path",["Selected "+name],{placement:"belowEditor"});
  ui.setTitle("Pi review");
  ui.setEditorText(body);
  ui.notify("Review complete");
 }});
}`

func TestPromptExtensionDialogs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "ui.ts")
	if err := os.WriteFile(path, []byte(terminalPlugin), 0o600); err != nil {
		t.Fatal(err)
	}
	set, err := extensions.New(ctx, echo{}, []string{path}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	log, _, err := session.Open("", "", false, true)
	if err != nil {
		t.Fatal(err)
	}
	s := newScreen(ctx, env.Options{AgentDir: dir}, chat.New(echo{}, set, log, nil), log, nil)
	messages := make(chan tea.Msg, 16)
	s.send = func(v tea.Msg) {
		select {
		case messages <- v:
		case <-ctx.Done():
		}
	}
	cmd := s.startPrompt("/choose")
	s.editor.SetValue("draft")
	go func() { s.send(cmd()) }()
	for {
		select {
		case <-ctx.Done():
			t.Fatal("blocked extension")
		case msg := <-messages:
			s.Update(msg)
			switch v := msg.(type) {
			case *extensionRequest:
				if v.reply == nil {
					continue
				}
				if !strings.Contains(s.View().Content, v.text("title")) || s.editor.Value() != "draft" {
					t.Fatal(s.View().Content)
				}
				switch v.method {
				case "confirm":
					if !strings.Contains(s.View().Content, "Check details") {
						t.Fatal(s.View().Content)
					}
				case "select":
					s.keys["tui.select.down"] = []string{"j"}
					s.Update(tea.KeyPressMsg{Code: 'j', Text: "j"})
				case "input":
					s.Update(tea.PasteMsg{Content: "новый\nтекст"})
				case "editor":
					s.Update(tea.WindowSizeMsg{Width: 60, Height: 16})
					s.Update(tea.KeyPressMsg{Code: tea.KeyEnter, Mod: tea.ModShift})
					s.Update(tea.PasteMsg{Content: "line 2"})
				}
				s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
			case finished:
				if v.err != nil {
					t.Fatal(v.err)
				}
				view := s.View()
				if view.WindowTitle != "Pi review" || !strings.Contains(view.Content, "Selected два") ||
					!strings.Contains(view.Content, "approval") || !strings.Contains(view.Content, "Review complete") ||
					s.editor.Value() != "новый текст\nline 2" {
					t.Fatalf("title=%q editor=%q screen=%s", view.WindowTitle, s.editor.Value(), view.Content)
				}
				return
			}
		}
	}
}

func TestExtensionDismissAndExpire(t *testing.T) {
	s := queuedScreen(t)
	s.editor.SetValue("draft")
	for _, action := range []string{"timeout", "escape", "cancel"} {
		ctx, cancel := context.WithCancel(t.Context())
		fields := map[string]any{"title": "Test"}
		if action == "timeout" {
			fields["timeout"] = float64(20)
		}
		result := make(chan any, 1)
		messages := make(chan tea.Msg, 2)
		s.send = func(v tea.Msg) { messages <- v }
		go func() { result <- s.extensionUI(ctx, "input", fields) }()
		first := <-messages
		s.Update(first)
		if action == "escape" {
			s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
		}
		if action == "cancel" {
			cancel()
		}
		select {
		case v := <-result:
			if v != nil {
				t.Fatal(v)
			}
		case <-time.After(time.Second):
			cancel()
			t.Fatal("dialog blocked")
		}
		cancel()
		if action != "escape" {
			s.Update(<-messages)
		}
		if s.editor.Value() != "draft" || s.extensions.dialog != nil {
			t.Fatal(action)
		}
	}
}

func TestExtensionDecorationCleanup(t *testing.T) {
	s := queuedScreen(t)
	before := s.view.Height()
	s.extensionUI(t.Context(), "setWidget", map[string]any{"widgetKey": "file", "widgetLines": []any{"file"}})
	s.extensionUI(t.Context(), "setStatus", map[string]any{"statusKey": "foo", "statusText": "bar"})
	if s.view.Height() != before-1 || len(s.extensions.above) != 1 || s.extensions.status["foo"] != "bar" {
		t.Fatal(s.View().Content)
	}
	s.extensionUI(t.Context(), "setWidget", map[string]any{"widgetKey": "file"})
	s.extensionUI(t.Context(), "setStatus", map[string]any{"statusKey": "foo"})
	if s.view.Height() != before || len(s.extensions.status) != 0 {
		t.Fatal(s.View().Content)
	}
}
