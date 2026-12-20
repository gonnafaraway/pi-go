package session

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestUpstreamContextReplacementAndCustomMetadata(t *testing.T) {
	l, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	if err = l.Append(agent.Message{Role: "user", Content: agent.Text("original")}); err != nil {
		t.Fatal(err)
	}
	first := *l.Leaf()
	if err = l.AppendCustom("counter", json.RawMessage(`{"count":2}`)); err != nil {
		t.Fatal(err)
	}
	for _, entry := range []Entry{
		{Type: "context_edit", TargetID: first, Replacement: json.RawMessage(`{"content":[{"type":"text","text":"edited"}]}`)},
		{Type: "custom_message", CustomType: "note", Content: json.RawMessage(`"private context"`), Display: new(false)},
		{Type: "custom_message", CustomType: "banner", Content: json.RawMessage(`"visible note"`), Display: new(true)},
	} {
		if err = l.appendEntry(entry); err != nil {
			t.Fatal(err)
		}
	}
	restored, err := Load(l.Path)
	if err != nil {
		t.Fatal(err)
	}
	h := restored.History()
	if len(h) != 3 || Text(h[0]) != "edited" || h[1].Custom == nil || h[1].Custom.Display || !h[2].Custom.Display ||
		h[2].Custom.Kind != "banner" {
		t.Fatal(h)
	}
	if Text(*restored.FindEntry(first).Message) != "original" {
		t.Fatal("the source entry was rewritten")
	}
	if len(restored.Branch(first)) != 1 || len(restored.Branch("")) != 5 {
		t.Fatal("unexpected branch")
	}
}
