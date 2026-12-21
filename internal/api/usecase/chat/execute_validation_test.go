package chat

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/schema"
)

type checked struct{ calls []string }

func (c *checked) Definitions() []agent.Tool {
	return []agent.Tool{{Name: "save", Parameters: schema.Object(map[string]schema.Schema{"count": schema.Int()})}}
}

func (c *checked) Execute(_ context.Context, _ string, data json.RawMessage) (string, error) {
	c.calls = append(c.calls, string(data))
	return "done", nil
}

type changingTools struct {
	checked
	reads int
}

func (c *changingTools) Definitions() []agent.Tool {
	c.reads++
	if c.reads > 1 {
		return nil
	}
	return c.checked.Definitions()
}

func TestRunnerChecksLiveDefinitionsOnce(t *testing.T) {
	var runner ToolRunner
	tools := new(changingTools)
	call := agent.Block{Name: "save", Arguments: json.RawMessage(`{"count":1}`)}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := runner.Call(ctx, tools, call); !errors.Is(err, context.Canceled) || tools.reads != 0 {
		t.Fatalf("cancelled call read definitions %d times: %v", tools.reads, err)
	}
	if _, err := runner.Call(t.Context(), tools, call); err != nil || tools.reads != 1 {
		t.Fatal(tools.reads, err)
	}
	if _, err := runner.Call(t.Context(), tools, call); err == nil || len(tools.calls) != 1 {
		t.Fatal("ran a removed tool", err)
	}
}

func TestValidateBeforeExecution(t *testing.T) {
	tools := new(checked)
	c := New(nil, tools, nil, nil)
	b := agent.Block{Name: "save", Arguments: json.RawMessage(`{"count":"bad"}`)}
	m := c.invoke(t.Context(), b)
	if !m.IsError || !strings.Contains(m.Content[0].Text, "count") || len(tools.calls) != 0 {
		t.Fatal(m)
	}
	b.Arguments = json.RawMessage(`{"count":"2"}`)
	m = c.invoke(t.Context(), b)
	if m.IsError || len(tools.calls) != 1 || tools.calls[0] != `{"count":2}` || string(b.Arguments) != `{"count":"2"}` {
		t.Fatal(m, tools.calls)
	}
}
