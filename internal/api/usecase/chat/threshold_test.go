package chat

import (
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func TestThresholdCutKeepsGroups(t *testing.T) {
	history := []agent.Message{
		{Role: "system"},
		{Role: "user"},
		{Role: "assistant"},
		{Role: "toolResult"},
		{Role: "assistant"},
		{Role: "toolResult"},
		{Role: "toolResult"},
	}
	for i := 1; i < len(history); i++ {
		history[i].Content = agent.Text("abcdefghijklmnop")
	}
	for _, tc := range []struct{ keep, want int }{{0, 4}, {8, 4}, {12, 4}, {14, 4}, {20, 2}, {24, 0}, {500, 0}} {
		if got := thresholdCut(history, tc.keep); got != tc.want {
			t.Errorf("keep %d: got index %d, want %d", tc.keep, got, tc.want)
		}
	}
	history[1] = agent.Message{
		Role:    "user",
		Summary: &agent.ContextSummary{Role: "compactionSummary", Summary: strings.Repeat("x", 100)},
	}
	if got := thresholdCut(history, 20); got != 0 {
		t.Fatal("summarized only a prior summary")
	}
}

func TestThresholdPreservesShortToolHistory(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	history := []agent.Message{{Role: "user", Content: agent.Text("repair sum")}}
	for _, id := range []string{"test", "read", "edit", "retest"} {
		history = append(history,
			agent.Message{Role: "assistant", Content: []agent.Block{{Type: "toolCall", ID: id, Name: id}}},
			agent.Message{Role: "toolResult", ToolCallID: id, Content: agent.Text("result")})
	}
	c := New(nil, nil, log, history)
	c.ConfigureCompaction(16384, 16384, 20000, true)
	c.SetTokenLimits(func() (int, int) { return 16384, 20000 })
	err = c.compactIfNeeded(t.Context(), func(e agent.Event) { t.Fatal("unexpected automatic compaction", e.Type) })
	if err != nil || len(c.history) != len(history) {
		t.Fatal("lost recent history", err)
	}
}
