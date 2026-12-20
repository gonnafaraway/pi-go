package chat_test

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type summarizer struct{ fail bool }

func (m *summarizer) Complete(
	_ context.Context,
	messages []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	if m.fail {
		return agent.Message{}, errors.New("model unavailable")
	}
	if len(tools) != 0 || len(messages) != 1 || strings.Contains(messages[0].Content[0].Text, "recent input") {
		return agent.Message{}, errors.New("invalid transcript")
	}
	return agent.Message{Content: agent.Text("previous work")}, nil
}

func TestCompactAndResume(t *testing.T) {
	log, _, err := session.Open(t.TempDir(), "", false, false)
	if err != nil {
		t.Fatal(err)
	}
	for _, m := range []agent.Message{
		{Role: "user", Content: agent.Text(strings.Repeat("old", 100))},
		{Role: "assistant", Content: agent.Text("done")},
		{Role: "user", Content: agent.Text("recent input")},
		{Role: "assistant", Content: []agent.Block{{Type: "toolCall", ID: "request", Name: "read"}}},
		{Role: "toolResult", ToolCallID: "request", Content: agent.Text("result")},
		{Role: "assistant", Content: agent.Text("complete")},
	} {
		if err = log.Append(m); err != nil {
			t.Fatal(err)
		}
	}
	model := &summarizer{fail: true}
	c := chat.New(model, nil, log, log.History())
	c.ConfigureCompaction(1000, 100, 8, true)
	if _, err = c.Compact(t.Context(), ""); err == nil || len(c.History()) != 6 {
		t.Fatal("failed compaction changed context")
	}
	model.fail = false
	result, err := c.Compact(t.Context(), "")
	if err != nil || result.FirstKeptEntryID == "" {
		t.Fatal(result, err)
	}
	reopened, err := session.Load(log.Path)
	if err != nil {
		t.Fatal(err)
	}
	h := reopened.History()
	entries, _ := reopened.Entries("")
	if len(entries) != 7 || len(h) != 5 || session.Text(h[1]) != "recent input" ||
		h[2].Content[0].ID != h[3].ToolCallID {
		t.Fatal(h)
	}
}
