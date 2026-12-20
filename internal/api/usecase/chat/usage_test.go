package chat_test

import (
	"encoding/json"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestContextUsage(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	c := chat.New(nil, nil, log, nil)
	if c.ContextUsage() != nil {
		t.Fatal("unexpected context window")
	}
	c.SetCompaction(1000, true)
	appendMessage := func(m agent.Message) {
		t.Helper()
		if err := log.Append(m); err != nil {
			t.Fatal(err)
		}
		c.Switch(log, log.History())
	}
	check := func(expected int) {
		t.Helper()
		v := c.ContextUsage()
		if v.ContextWindow != 1000 || v.Tokens == nil || *v.Tokens != expected || *v.Percent != float64(expected)/10 {
			t.Fatal(v)
		}
	}
	check(0)
	appendMessage(agent.Message{Role: "user", Content: agent.Text("old")})
	appendMessage(
		agent.Message{Role: "assistant", Usage: &agent.Usage{Input: 100, Output: 25, CacheRead: 40, CacheWrite: 10}},
	)
	check(175)
	appendMessage(
		agent.Message{
			Role:       "assistant",
			Usage:      &agent.Usage{TotalTokens: 999},
			StopReason: "aborted",
			Content:    agent.Text("test"),
		},
	)
	check(176)
	appendMessage(agent.Message{Role: "user", Content: agent.Text("next")})
	check(177)
	if _, err = log.SaveCompaction(3, agent.Compaction{Summary: "summary", TokensBefore: 177}); err != nil {
		t.Fatal(err)
	}
	log, err = session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	c.Switch(log, log.History())
	if raw, err := json.Marshal(
		c.ContextUsage(),
	); err != nil ||
		string(raw) != `{"tokens":null,"contextWindow":1000,"percent":null}` {
		t.Fatal(string(raw), err)
	}
	appendMessage(agent.Message{Role: "assistant", Usage: &agent.Usage{}})
	if c.ContextUsage().Tokens != nil {
		t.Fatal("zero usage after compaction")
	}
	appendMessage(agent.Message{Role: "assistant", Usage: &agent.Usage{TotalTokens: 72, Input: 12}})
	check(72)
}
