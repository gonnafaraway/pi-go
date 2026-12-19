package session

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestBranchNavigation(t *testing.T) {
	log, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	add := func(role, text string) string {
		t.Helper()
		if err := log.Append(agent.Message{Role: role, Content: agent.Text(text)}); err != nil {
			t.Fatal(err)
		}
		return *log.Leaf()
	}
	start := add("user", "first")
	answer := add("assistant", "original")
	question := add("user", "demo")
	old := add("assistant", "old branch")
	draft, err := log.Navigate(question)
	if err != nil || draft != "demo" || *log.Leaf() != answer {
		t.Fatal(draft, err)
	}
	add("user", "another")
	newLeaf := add("assistant", "new branch")
	if err = log.LabelEntry(newLeaf, "keep"); err != nil {
		t.Fatal(err)
	}
	if err = log.appendEntry(
		Entry{Type: "context_edit", TargetID: start, Replacement: json.RawMessage(`"changed"`)},
	); err != nil {
		t.Fatal(err)
	}
	if err = log.appendEntry(
		Entry{Type: "context_edit", TargetID: answer, Replacement: json.RawMessage(`null`)},
	); err != nil {
		t.Fatal(err)
	}
	restored, err := Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	if h := restored.History(); len(h) != 3 || Text(h[0]) != "changed" || Text(h[2]) != "new branch" {
		t.Fatal(h)
	}
	if restored.Labels()[newLeaf] != "keep" || len(restored.Tree()[0].Children[0].Children) != 2 {
		t.Fatal(restored.Labels())
	}
	if _, err = restored.Navigate(old); err != nil {
		t.Fatal(err)
	}
	if h := restored.History(); len(h) != 4 || Text(h[0]) != "first" || Text(h[3]) != "old branch" {
		t.Fatal(h)
	}
	if _, err = restored.Navigate("missing"); err == nil || *restored.Leaf() != old {
		t.Fatal(err)
	}
	if err = restored.LabelEntry(newLeaf, ""); err != nil || len(restored.Labels()) != 0 {
		t.Fatal(err)
	}
	if _, err = restored.Navigate(start); err != nil || restored.Leaf() != nil {
		t.Fatal(err)
	}
}
