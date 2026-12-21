package chat

import (
	"context"
	"encoding/json"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
)

type concurrentTools struct {
	entered chan string
	unblock chan struct{}
	results []string
}

func (t *concurrentTools) Definitions() []agent.Tool { return []agent.Tool{{Name: "read"}} }
func (t *concurrentTools) Parallel(name string) bool { return name == "read" }
func (t *concurrentTools) Execute(ctx context.Context, _ string, data json.RawMessage) (string, error) {
	agent.ReportProgress(ctx, string(data), nil)
	t.entered <- string(data)
	if string(data) == "1" {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-t.unblock:
		}
	}
	return string(data), nil
}

func (t *concurrentTools) Append(m agent.Message) error {
	t.results = append(t.results, m.ToolCallID)
	return nil
}

func TestOrderedParallelResults(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	tc := &concurrentTools{entered: make(chan string, 2), unblock: make(chan struct{})}
	c := New(nil, tc, tc, nil)
	calls := []agent.Block{
		{Type: "toolCall", ID: "one", Name: "read", Arguments: json.RawMessage("1")},
		{Type: "toolCall", ID: "two", Name: "read", Arguments: json.RawMessage("2")},
	}
	go func() { <-tc.entered; <-tc.entered; close(tc.unblock) }()
	var events []agent.Event
	results, err := c.execute(ctx, calls, false, func(e agent.Event) { events = append(events, e) })
	pending := map[string]bool{}
	updates := map[string]string{}
	for _, event := range events {
		switch event.Type {
		case "tool_execution_start":
			pending[event.ToolCallID] = true
		case "tool_execution_update":
			if !pending[event.ToolCallID] || event.ToolName != "read" || event.PartialResult == nil ||
				len(event.PartialResult.Content) != 1 || event.PartialResult.Content[0].Text != string(event.Args) {
				t.Fatal(event)
			}
			updates[event.ToolCallID] = event.PartialResult.Content[0].Text
		case "tool_execution_end":
			delete(pending, event.ToolCallID)
		}
	}
	if updates["one"] != "1" || updates["two"] != "2" || len(tc.results) != 2 {
		t.Fatal(updates, tc.results)
	}
	if err != nil || ctx.Err() != nil || len(results) != 2 || results[0].IsError || results[1].IsError ||
		tc.results[0] != "one" ||
		tc.results[1] != "two" {
		t.Fatalf("results %v err %v", results, err)
	}
}

type mixedTools struct{ *concurrentTools }

func (t mixedTools) Definitions() []agent.Tool { return []agent.Tool{{Name: "read"}, {Name: "write"}} }

func TestMixedToolsRespectWriteBarrier(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 2*time.Second)
	defer cancel()
	tc := &concurrentTools{entered: make(chan string, 4), unblock: make(chan struct{})}
	c := New(nil, mixedTools{tc}, tc, nil)
	var calls []agent.Block
	for i, name := range []string{"read", "read", "write", "read"} {
		id := strconv.Itoa(i + 1)
		calls = append(calls, agent.Block{Type: "toolCall", ID: id, Name: name, Arguments: json.RawMessage(id)})
	}
	go func() { <-tc.entered; <-tc.entered; close(tc.unblock) }()
	var order []string
	_, err := c.execute(ctx, calls, false, func(e agent.Event) {
		if e.Type == "tool_execution_start" || e.Type == "tool_execution_end" {
			order = append(order, e.ToolCallID)
		}
	})
	if err != nil || ctx.Err() != nil || strings.Join(order, "") != "12123344" ||
		strings.Join(tc.results, "") != "1234" {
		t.Fatal(order, tc.results, err)
	}
}
