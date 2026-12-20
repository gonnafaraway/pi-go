package session

import (
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestUsageAcrossBranches(t *testing.T) {
	log, _, err := Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	usage := &agent.Usage{Input: 2, Output: 1, CacheRead: 3, CacheWrite: 4, Cost: &agent.Cost{Total: 0.25}}
	for _, e := range []Entry{
		{Type: "message", Message: &agent.Message{Role: "user"}},
		{Type: "message", Message: &agent.Message{Role: "assistant", Usage: usage, Content: []agent.Block{{Type: "toolCall"}}}},
		{Type: "message", Message: &agent.Message{Role: "toolResult", Usage: usage}},
		{Type: "usage", Usage: usage},
		{Type: "branch_summary", Usage: usage},
	} {
		if err = log.appendEntry(e); err != nil {
			t.Fatal(err)
		}
	}
	log.parent = nil
	if err = log.Append(agent.Message{Role: "user"}); err != nil {
		t.Fatal(err)
	}
	if _, err = log.SaveCompaction(
		1,
		agent.Compaction{Summary: "summary", TokensBefore: 100, Usage: usage},
	); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	s := loaded.Stats()
	if s.TotalMessages != 4 || s.UserMessages != 2 || s.AssistantMessages != 1 || s.ToolCalls != 1 ||
		s.ToolResults != 1 ||
		s.Cost != 1.25 ||
		s.Tokens.Total != 50 ||
		s.Tokens.CacheRead != 15 {
		t.Fatalf("%+v", s)
	}
}
