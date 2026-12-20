package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/schema"
)

// ToolRunner validates tool calls and caches schemas for one conversation.
// A zero value is ready to use. It must not be copied after first use.
type ToolRunner struct {
	mu    sync.Mutex
	items map[string]*schema.Validator
}

func (c *ToolRunner) compile(parameters map[string]any) (*schema.Validator, error) {
	data, err := json.Marshal(parameters)
	if err != nil {
		return nil, err
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.items == nil {
		c.items = map[string]*schema.Validator{}
	}
	if v := c.items[string(data)]; v != nil {
		return v, nil
	}
	v, err := schema.Compile(parameters)
	if err != nil {
		return nil, err
	}
	if len(c.items) >= 128 {
		clear(c.items)
	}
	c.items[string(data)] = v
	return v, nil
}

func (c *ToolRunner) validate(defs []agent.Tool, b agent.Block) (agent.Block, error) {
	for _, d := range defs {
		if d.Name != b.Name {
			continue
		}
		if d.Parameters == nil {
			return b, nil
		}
		v, err := c.compile(d.Parameters)
		if err != nil {
			return b, fmt.Errorf("invalid schema for tool %q: %w", b.Name, err)
		}
		if b.Name == "codemode" {
			var code string
			if len(b.Arguments) > 0 && b.Arguments[0] == '"' && json.Unmarshal(b.Arguments, &code) == nil {
				b.Arguments, _ = json.Marshal(map[string]string{"code": code})
			}
		}
		args, err := v.Parse(b.Arguments)
		if err != nil {
			return b, fmt.Errorf("validation failed for tool %q:\n%w", b.Name, err)
		}
		b.Arguments = args
		return b, nil
	}
	return b, fmt.Errorf("tool %q unavailable", b.Name)
}

// Call checks the current tool set before dispatch. Registrations can change
// between turns, so read the definitions once for each call.
func (c *ToolRunner) Call(ctx context.Context, tools Tools, call agent.Block) ([]agent.Block, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if tools == nil {
		return nil, fmt.Errorf("tool %q unavailable", call.Name)
	}
	checked, err := c.validate(tools.Definitions(), call)
	if err != nil {
		return nil, err
	}
	return Dispatch(ctx, tools, checked)
}

// Dispatch forwards an already validated call through a tool wrapper.
func Dispatch(ctx context.Context, tools Tools, call agent.Block) ([]agent.Block, error) {
	switch t := tools.(type) {
	case interface {
		ExecuteCall(context.Context, agent.Block) ([]agent.Block, error)
	}:
		return t.ExecuteCall(ctx, call)
	case ContentTools:
		return t.ExecuteContent(ctx, call.Name, call.Arguments)
	default:
		text, err := tools.Execute(ctx, call.Name, call.Arguments)
		return agent.Text(text), err
	}
}
