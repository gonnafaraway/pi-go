package agent_test

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"slices"
	"strings"
	"testing"

	pi "github.com/gonnafaraway/pi-go/sdk/agent"
)

type reviewModel struct{}

func (reviewModel) Complete(
	_ context.Context,
	messages []pi.Message,
	tools []pi.Tool,
	_ func(string),
) (pi.Message, error) {
	var names []string
	for _, tool := range tools {
		names = append(names, tool.Name)
	}
	if !slices.Equal(names, []string{"read", "grep", "find", "ls"}) {
		return pi.Message{}, errors.New("unexpected review tools")
	}
	reply := pi.Message{Role: "assistant", Provider: "fixture", Model: "review", API: "openai-completions"}
	switch len(messages) {
	case 1:
		reply.StopReason = "toolUse"
		reply.Content = []pi.Block{{
			Type: "toolCall", ID: "first", Name: "read", Arguments: json.RawMessage(`{"path":"main.go"}`),
		}}
	case 3:
		result := messages[2]
		if result.Role != "toolResult" || result.ToolCallID != "first" || result.IsError ||
			len(result.Content) != 1 || !strings.Contains(result.Content[0].Text, "func main()") {
			return pi.Message{}, errors.New("expected the contents of main.go")
		}
		reply.StopReason = "stop"
		reply.Content = []pi.Block{{Type: "text", Text: "main.go"}}
	default:
		return pi.Message{}, errors.New("unexpected turn")
	}
	return reply, nil
}

type reviewTools struct{ pi.Tools }

func (tools reviewTools) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	pi.ReportToolProgress(ctx, "Reading file")
	return tools.Tools.Execute(ctx, name, args)
}

func TestReviewSession(t *testing.T) {
	t.Chdir(t.TempDir())
	if err := os.WriteFile("main.go", []byte("package main\nfunc main() {}\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tools, err := pi.LocalTools("read,grep,find,ls")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := tools.Execute(t.Context(), "write", json.RawMessage(`{"path":"main.go","content":""}`)); err == nil {
		t.Fatal("review tools allowed a write")
	}
	for _, path := range []string{"", "review.jsonl"} {
		log, history, err := pi.OpenSession(path)
		if err != nil {
			t.Fatal(err)
		}
		agent := pi.New(reviewModel{}, reviewTools{tools}, log, history)
		var progress []string
		err = agent.Prompt(t.Context(), "Find the entry point.", func(event pi.Event) {
			if event.Type == "tool_execution_update" && event.PartialResult != nil {
				for _, block := range event.PartialResult.Content {
					progress = append(progress, block.Text)
				}
			}
		})
		if err != nil {
			t.Fatal(err)
		}
		if !slices.Equal(progress, []string{"Reading file"}) {
			t.Fatalf("unexpected progress %q", progress)
		}
		_, saved, err := pi.OpenSession(path)
		if err != nil {
			t.Fatal(err)
		}
		if path == "" {
			if len(saved) != 0 {
				t.Fatal("separate in-memory sessions shared history")
			}
			continue
		}
		if len(saved) != 4 || len(saved[3].Content) != 1 || saved[3].Content[0].Text != "main.go" {
			t.Fatalf("unexpected persisted history %+v", saved)
		}
	}
}

func TestModelDiscovery(t *testing.T) {
	const id = "gpt-4o-mini"
	model, ok := pi.LookupModel("chat", "openai", id)
	if !ok {
		t.Fatal("missing OpenAI model")
	}
	found, err := pi.SearchModels("chat", id)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.ContainsFunc(found, func(m pi.ModelInfo) bool {
		return m.Provider == model.Provider && m.ID == id
	}) {
		t.Fatal("exact lookup and search disagree")
	}
}
