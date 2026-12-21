package tui

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/extensions"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestTreeNavigationExtension(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "tree.ts")
	source := `export default pi=>{
  let seen=0;
  pi.on("session_before_tree",async (e,ctx)=>{
    const p=e.preparation;
    const entries=p.entriesToSummarize;
    if(e.signal.aborted||entries.length!==2||entries[0].id!==p.targetId||
      entries[1].id!==p.oldLeafId||ctx.sessionManager.getLeafId()!==p.oldLeafId||
      entries[0].parentId!==p.commonAncestorId)throw Error("wrong departure");
    entries[0].message.content[0].text="mutated";
    if(++seen===1)return {cancel:true};
    return {summary:{summary:"custom",details:{number:4},usage:{input:37}},label:"project"};
  });
  pi.on("session_tree",(e,ctx)=>{
    const m=ctx.sessionManager;
    if(m.getLeafId()!==e.newLeafId||e.newLeafId===e.oldLeafId)throw Error("early event");
    if(e.summaryEntry) {
      if(!e.fromExtension||!e.summaryEntry.fromHook||e.summaryEntry.details.number!==4||
        m.getLabel(e.summaryEntry.id)!=="project")throw Error("missing summary");
      ctx.ui.notify("with summary");
    } else {
      if(e.fromExtension!==undefined)throw Error("unexpected summary");
      ctx.ui.notify("without summary");
    }
  });
}`
	if err := os.WriteFile(path, []byte(source), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, summarize := range []bool{false, true} {
		hooks, err := extensions.New(t.Context(), echo{}, []string{path}, false, "")
		if err != nil {
			t.Fatal(err)
		}
		log := new(session.Log)
		for _, text := range []string{"base", "draft", "reply"} {
			role := "assistant"
			if text == "draft" {
				role = "user"
			}
			if err := log.Append(agent.Message{Role: role, Content: agent.Text(text)}); err != nil {
				t.Fatal(err)
			}
		}
		entries, _ := log.Entries("")
		id := entries[1].ID
		model := new(branchModel)
		c := chat.New(model, hooks, log, log.History())
		var notes []string
		c.SetSessionHandler(func(ctx context.Context, e chat.SessionEvent) chat.SessionDecision {
			decision, lines := hooks.SessionEvent(ctx, e)
			notes = append(notes, lines...)
			return decision
		})
		s := newScreen(t.Context(), env.Options{AgentDir: dir}, c, log, nil)
		s.editor.SetValue("pending")
		if cmd := s.navigateTree(id); cmd != nil || *log.Leaf() != entries[2].ID || s.editor.Value() != "pending" ||
			len(notes) != 0 {
			t.Fatal("cancellation", s.status, notes)
		}
		want := "without summary"
		if summarize {
			want = "with summary"
			s.chooseSummary(&treePicker{}, id)
			if cmd := s.startBranchSummary(s.picker); cmd != nil {
				t.Fatal("unnecessary model call")
			}
			if log.Stats().Tokens.Input != 37 || len(c.History()) != 2 || session.Text(c.History()[1]) != "custom" {
				t.Fatal(log.Stats(), c.History(), notes)
			}
		} else if cmd := s.navigateTree(id); cmd != nil || len(c.History()) != 1 || log.Labels()[id] != "project" {
			t.Fatal(s.status, log.Labels(), c.History(), notes)
		}
		if strings.Join(notes, "/") != want || s.editor.Value() != "draft" ||
			session.Text(*log.FindEntry(id).Message) != "draft" ||
			model.prompt != "" {
			t.Fatal(notes, s.editor.Value(), model.prompt)
		}
	}
}

func TestExtensionOverridesBranchInstructions(t *testing.T) {
	log := new(session.Log)
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("draft")}); err != nil {
		t.Fatal(err)
	}
	model := new(branchModel)
	c := chat.New(model, echo{}, log, log.History())
	c.SetSessionHandler(func(_ context.Context, e chat.SessionEvent) chat.SessionDecision {
		if e.Preparation == nil {
			return chat.SessionDecision{}
		}
		if !e.Preparation.UserWantsSummary || e.Preparation.CustomInstructions != "old instruction" {
			t.Fatal(e.Preparation)
		}
		instructions := "focus on logs"
		return chat.SessionDecision{CustomInstructions: &instructions, ReplaceInstructions: true}
	})
	s := newScreen(t.Context(), env.Options{AgentDir: t.TempDir()}, c, log, nil)
	s.chooseSummary(&treePicker{}, *log.Leaf())
	s.picker.branch.instructions = "old instruction"
	cmd := s.startBranchSummary(s.picker)
	s.Update(cmd())
	if !strings.HasPrefix(model.prompt, "focus on logs") || strings.Contains(model.prompt, "old instruction") {
		t.Fatal(model.prompt)
	}
}
