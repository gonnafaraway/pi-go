package chat

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

type splitModel struct {
	prompts []string
	failAt  int
}

func (m *splitModel) Complete(
	_ context.Context,
	messages []agent.Message,
	tools []agent.Tool,
	_ func(string),
) (agent.Message, error) {
	if len(tools) != 0 || len(messages) != 1 {
		return agent.Message{}, errors.New("expected text-only summary request")
	}
	m.prompts = append(m.prompts, messages[0].Content[0].Text)
	if len(m.prompts) == m.failAt {
		return agent.Message{}, errors.New("failed prefix")
	}
	label := "history"
	if strings.Contains(m.prompts[len(m.prompts)-1], "## Original Request") {
		label = "prefix"
	}
	return agent.Message{Content: agent.Text(label), Usage: &agent.Usage{
		Input:        10,
		Output:       4,
		Reasoning:    2,
		ImageOutput:  new(1),
		CacheRead:    3,
		CacheWrite:   2,
		CacheWrite1h: 1,
		TotalTokens:  19,
		Cost:         &agent.Cost{Input: 0.25, Output: 0.25, Total: 0.5, TotalFromProvider: label == "history"},
	}}, nil
}

func TestSplitSummaryCheckpoint(t *testing.T) {
	for _, fail := range []bool{false, true} {
		log := new(session.Log)
		for _, m := range []agent.Message{
			{Role: "user", Content: agent.Text("previous input")},
			{Role: "assistant", Content: agent.Text("previous answer")},
			{Role: "user", Content: agent.Text("ongoing input")},
			{Role: "assistant", Content: []agent.Block{{Type: "toolCall", ID: "one", Name: "inspect"}}},
			{Role: "toolResult", ToolCallID: "one", Content: agent.Text("inspected")},
			{Role: "assistant", Content: agent.Text("retained text")},
		} {
			if err := log.Append(m); err != nil {
				t.Fatal(err)
			}
		}
		model := new(splitModel)
		if fail {
			model.failAt = 2
		}
		c := New(model, nil, log, log.History())
		result, err := c.compactAt(t.Context(), "keep paths", 5, 1024)
		if fail {
			if err == nil || log.EntryCount() != 6 || len(c.history) != 6 {
				t.Fatal("failed compaction changed history", err)
			}
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		if len(model.prompts) != 2 || strings.Contains(model.prompts[0], "ongoing input") ||
			strings.Contains(model.prompts[1], "previous input") ||
			!strings.Contains(model.prompts[1], "inspected") {
			t.Fatal("overlapping inputs", model.prompts)
		}
		for _, prompt := range model.prompts {
			if !strings.Contains(prompt, "keep paths") || strings.Contains(prompt, "retained text") {
				t.Fatal(prompt)
			}
		}
		const want = "history\n\n---\n\n**Turn Context (split turn):**\n\nprefix"
		if result.Summary != want || len(result.Kept) != 1 || session.Text(result.Kept[0]) != "retained text" {
			t.Fatal(result)
		}
		u := result.Usage
		if u == nil || u.TotalTokens != 38 || u.Reasoning != 4 || u.CacheWrite1h != 2 || u.ImageOutput == nil ||
			*u.ImageOutput != 2 ||
			u.Cost == nil ||
			u.Cost.Total != 1 ||
			u.Cost.TotalFromProvider {
			t.Fatal(u)
		}
		if stats := log.Stats(); stats.Cost != 1 || stats.Tokens.Total != 38 {
			t.Fatal(stats)
		}
	}
}

func TestSplitReusesPriorSummary(t *testing.T) {
	for _, previous := range []string{"", "saved checkpoint"} {
		history := []agent.Message{{Role: "system", Content: agent.Text("policy")}}
		want := "No prior history."
		if previous != "" {
			history = append(
				history,
				agent.Message{
					Role:    "user",
					Summary: &agent.ContextSummary{Role: "compactionSummary", Summary: previous},
				},
			)
			want = previous
		}
		history = append(
			history,
			agent.Message{Role: "user", Content: agent.Text("task")},
			agent.Message{Role: "assistant", Content: agent.Text("kept")},
		)
		model := new(splitModel)
		c := New(model, nil, new(session.Log), history)
		result, err := c.summarizeCompaction(t.Context(), len(history)-1, "")
		if err != nil || len(model.prompts) != 1 || !strings.HasPrefix(result.Text, want+"\n\n---") ||
			result.Usage.TotalTokens != 19 {
			t.Fatal(err, result)
		}
	}
}
