package toolsearch

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

type catalog []agent.Tool

func (c catalog) Definitions() []agent.Tool                                        { return c }
func (c catalog) Execute(context.Context, string, json.RawMessage) (string, error) { return "ok", nil }

func TestDiscoveryAndResume(t *testing.T) {
	const name = "mcp__dev_radius__get_issue"
	tools := catalog{{Name: name, Description: "retrieve ticket"}, {Name: "mcp__b__get_issue"}}
	hits := Rank(tools, "ticket issue", "dev-radius", 1)
	if len(hits) != 1 || hits[0].Name != name {
		t.Fatal(hits)
	}
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	set := New(tools, map[string]string{name: "deferred"}, true)
	set.SetJournal(log)
	if _, err = set.Execute(t.Context(), name, nil); err == nil {
		t.Fatal("undeclared call succeeded")
	}
	if _, err = set.Execute(t.Context(), "tool_search", json.RawMessage(`{"query":"ticket"}`)); err != nil {
		t.Fatal(err)
	}
	if got, err := set.Execute(t.Context(), name, nil); err != nil || got != "ok" {
		t.Fatal(got, err)
	}
	set.SetJournal(new(session.Log))
	if len(set.Definitions()) != 2 {
		t.Fatal("state leaked")
	}
	restored, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	set.SetJournal(restored)
	if len(set.Definitions()) != 3 {
		t.Fatal("missing declaration")
	}
}
