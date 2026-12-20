package session

import (
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestBranchSummarySwitch(t *testing.T) {
	log, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	appendEntry := func(e Entry) string {
		t.Helper()
		if err := log.appendEntry(e); err != nil {
			t.Fatal(err)
		}
		return *log.Leaf()
	}
	user := func(text string) string {
		return appendEntry(Entry{Type: "message", Message: &agent.Message{Role: "user", Content: agent.Text(text)}})
	}
	root := user("shared root")
	target := appendEntry(
		Entry{Type: "message", Message: &agent.Message{Role: "assistant", Content: agent.Text("target")}},
	)
	if _, err = log.Navigate(root); err != nil {
		t.Fatal(err)
	}
	user("shared root")
	hidden := user("hidden")
	replaced := user("private original")
	appendEntry(Entry{Type: "context_edit", TargetID: hidden, Replacement: json.RawMessage("null")})
	appendEntry(Entry{Type: "context_edit", TargetID: replaced, Replacement: json.RawMessage(`"replacement"`)})
	appendEntry(Entry{Type: "branch_summary", Summary: "prior", Details: json.RawMessage(`{"readFiles":["x","y"]}`)})
	appendEntry(Entry{Type: "compaction", Summary: "boundary"})
	appendEntry(Entry{Type: "message", Message: &agent.Message{Role: "assistant", Content: []agent.Block{
		{Type: "toolCall", Name: "edit", Arguments: json.RawMessage(`{"path":"x"}`)},
	}}})
	from := appendEntry(
		Entry{Type: "message", Message: &agent.Message{Role: "toolResult", Content: agent.Text("private output")}},
	)
	move, err := log.PlanMove(target)
	if err != nil || len(move.Messages()) != 5 || Text(move.Messages()[1]) != "replacement" ||
		Text(move.Messages()[2]) != "prior" ||
		Text(move.Messages()[3]) != "boundary" ||
		*log.Leaf() != from {
		t.Fatal(move, err)
	}
	if err = move.Commit("summary", &agent.Usage{Input: 7}); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	entry := loaded.entries[len(loaded.entries)-1]
	if entry.FromID != from || entry.Parent == nil || *entry.Parent != target ||
		string(entry.Details) != `{"readFiles":["y"],"modifiedFiles":["x"]}` ||
		loaded.Stats().Tokens.Input != 7 ||
		len(loaded.History()) != 3 ||
		Text(loaded.History()[2]) != "summary" {
		t.Fatal(entry, loaded.History())
	}
	if err = move.Commit("stale", nil); err == nil {
		t.Fatal("stale move succeeded")
	}
}

func TestBranchSummaryRollback(t *testing.T) {
	log := new(Log)
	if err := log.Append(agent.Message{Role: "user", Content: agent.Text("restore")}); err != nil {
		t.Fatal(err)
	}
	current := *log.Leaf()
	move, err := log.PlanMove(current)
	if err != nil || move.Draft != "restore" || len(move.Messages()) != 1 {
		t.Fatal(move, err)
	}
	log.Path = filepath.Join(t.TempDir(), "missing", "target")
	if err = move.Commit("not saved", nil); err == nil || *log.Leaf() != current {
		t.Fatal(err)
	}
	log.Path = ""
	if err = move.Commit("saved", nil); err != nil || log.entries[1].Parent != nil || len(log.History()) != 1 {
		t.Fatal(err)
	}
}
