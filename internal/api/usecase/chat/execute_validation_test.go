package chat

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/schema"
)

type checked struct{ calls []string }

func (c *checked) Definitions() []agent.Tool {
	return []agent.Tool{{Name: "save", Parameters: schema.Object(map[string]schema.Schema{"count": schema.Int()})}}
}

func (c *checked) Execute(_ context.Context, _ string, data json.RawMessage) (string, error) {
	c.calls = append(c.calls, string(data))
	return "done", nil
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
