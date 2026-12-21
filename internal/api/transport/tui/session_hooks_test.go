package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestSessionHookDialogs(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 8*time.Second)
	defer cancel()
	dir := t.TempDir()
	path := filepath.Join(dir, "navigate.ts")
	code := `export default pi=>{
  pi.on("session_start",async(e,ctx)=>{
    if(!ctx.hasUI)throw Error("missing user interface");
    const name=await ctx.ui.input("Name "+e.reason,"");
    if(name)pi.setSessionName(name);
  });
  pi.on("session_before_fork",async(e,ctx)=>({cancel:!await ctx.ui.confirm("Fork "+e.position,"Proceed?")}));
  pi.on("session_before_switch",async(e,ctx)=>({cancel:!await ctx.ui.confirm("Switch "+e.reason,"Proceed?")}));
  pi.on("session_shutdown",async(e,ctx)=>{await ctx.ui.select("Leaving "+e.reason,["ok"])});
  pi.on("session_before_tree",async(e,ctx)=>({cancel:!await ctx.ui.confirm("Move","Switch branch?")}));
  pi.on("session_tree",async(_,ctx)=>{await ctx.ui.confirm("Moved","OK")});
 }`
	if err := os.WriteFile(path, []byte(code), 0o600); err != nil {
		t.Fatal(err)
	}
	hooks, err := extensions.New(ctx, echo{}, []string{path}, false, "")
	if err != nil {
		t.Fatal(err)
	}
	log, _, err := session.Open(dir, "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range []string{"base", "draft", "response"} {
		role := "assistant"
		if text == "draft" {
			role = "user"
		}
		if err := log.Append(agent.Message{Role: role, Content: agent.Text(text)}); err != nil {
			t.Fatal(err)
		}
	}
	entries, _ := log.Entries("")
	target := entries[1].ID
	c := chat.New(echo{}, hooks, log, log.History())
	c.SetSessionHandler(func(ctx context.Context, e chat.SessionEvent) chat.SessionDecision {
		value, notes := hooks.SessionEvent(ctx, e)
		if len(notes) > 0 {
			t.Error(notes)
		}
		return value
	})
	s := newScreen(ctx, env.Options{AgentDir: dir}, c, log, nil)
	messages := make(chan tea.Msg, 16)
	s.send = func(v tea.Msg) {
		select {
		case messages <- v:
		case <-ctx.Done():
		}
	}
	submit := func(cmd tea.Cmd) {
		if cmd != nil {
			go func() { s.send(cmd()) }()
		}
	}
	run := func(cmd tea.Cmd, accept bool, want string) {
		t.Helper()
		submit(cmd)
		var titles []string
		for s.hookCancel != nil {
			select {
			case <-ctx.Done():
				t.Fatal("blocked session hook", titles, want)
			case msg := <-messages:
				if batch, ok := msg.(tea.BatchMsg); ok {
					for _, child := range batch {
						submit(child)
					}
					continue
				}
				switch msg.(type) {
				case *extensionRequest, hookReply:
				default:
					continue
				}
				_, next := s.Update(msg)
				if req, ok := msg.(*extensionRequest); ok {
					title := req.text("title")
					titles = append(titles, title)
					s.Update(tea.WindowSizeMsg{Width: 76, Height: 23})
					if !strings.Contains(s.View().Content, title) {
						t.Fatal(s.View().Content)
					}
					if req.method == "input" {
						s.Update(tea.PasteMsg{Content: "новый"})
					}
					if accept {
						s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
					} else {
						s.Update(tea.KeyPressMsg{Code: tea.KeyEscape})
					}
				} else {
					submit(next)
				}
			}
		}
		if got := strings.Join(titles, "/"); got != want {
			t.Fatalf("dialogs %q, want %q (%s)", got, want, s.status)
		}
	}
	run(s.Init(), true, "Name startup")
	if s.log.Name != "новый" {
		t.Fatal(s.log.Name)
	}
	c.SetReload(func(ctx context.Context) error {
		c.SessionEvent(ctx, chat.SessionEvent{Type: "session_shutdown", Reason: "reload"})
		c.StartSession(ctx, "reload", "")
		return nil
	})
	s.editor.SetValue("draft before reload")
	reload, ok := s.command("/reload")
	if !ok {
		t.Fatal("missing reload command")
	}
	run(reload, true, "Leaving reload/Name reload")
	if s.log != log || s.editor.Value() != "draft before reload" || s.status != "Reloaded resources" {
		t.Fatal("reload changed draft or journal", s.status, s.editor.Value())
	}
	leafBefore := *log.Leaf()
	s.editor.SetValue("keep")
	run(s.navigate("/fork", target), false, "Fork before")
	run(s.navigate("/new", ""), false, "Switch new")
	run(s.navigateTree(target), false, "Move")
	if s.log != log || s.editor.Value() != "keep" || *log.Leaf() != leafBefore {
		t.Fatal("cancel lost draft or changed journal", s.log == log, s.editor.Value(), *log.Leaf(), leafBefore)
	}
	run(s.navigateTree(target), true, "Move/Moved")
	if s.editor.Value() != "draft" {
		t.Fatal(s.editor.Value())
	}
	run(s.navigate("/clone", ""), true, "Fork at/Leaving fork/Name fork")
	if s.log == log || s.log.Name != "новый" {
		t.Fatal("clone not bound", s.status)
	}
	run(s.navigate("/new", ""), true, "Switch new/Leaving new/Name new")
	if len(c.History()) != 0 || s.log.Name != "новый" {
		t.Fatal("new journal not bound", s.status)
	}
}
