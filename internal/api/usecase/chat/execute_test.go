package chat

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type concurrentTools struct {
	entered chan string
	unblock chan struct{}
	results []string
}

func (t *concurrentTools) Definitions() []agent.Tool { return []agent.Tool{{Name: "read"}} }
func (t *concurrentTools) Parallel(name string) bool { return name == "read" }
func (t *concurrentTools) Execute(ctx context.Context, _ string, data json.RawMessage) (string, error) {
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
	results, err := c.execute(ctx, calls, false, func(agent.Event) {})
	if err != nil || ctx.Err() != nil || len(results) != 2 || results[0].IsError || results[1].IsError ||
		tc.results[0] != "one" ||
		tc.results[1] != "two" {
		t.Fatalf("results %v err %v", results, err)
	}
}
