package chat

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/schema"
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

// ToolResult keeps the script payload separate from the model-facing preview.
// A tool can report an application error while still returning valid data.
type ToolResult struct {
	Content           []agent.Block
	StructuredContent any
	IsError           bool
}

func (r ToolResult) ModelContent(name string) ([]agent.Block, error) {
	if !r.IsError {
		return r.Content, nil
	}
	var text []string
	for _, block := range r.Content {
		if block.Type == "text" {
			text = append(text, block.Text)
		}
	}
	return nil, fmt.Errorf("%s: %s", name, strings.Join(text, "\n"))
}

func (c *ToolRunner) Call(ctx context.Context, tools Tools, call agent.Block) ([]agent.Block, error) {
	result, err := c.CallResult(ctx, tools, call)
	if err != nil {
		return nil, err
	}
	return result.ModelContent(call.Name)
}

// CallResult validates exactly once, including calls from a script. Tool
// registrations can change between calls, so consult the current definitions.
func (c *ToolRunner) CallResult(ctx context.Context, tools Tools, call agent.Block) (ToolResult, error) {
	if err := ctx.Err(); err != nil {
		return ToolResult{}, err
	}
	if tools == nil {
		return ToolResult{}, fmt.Errorf("tool %q unavailable", call.Name)
	}
	checked, err := c.validate(tools.Definitions(), call)
	if err != nil {
		return ToolResult{}, err
	}
	return DispatchResult(ctx, tools, checked)
}

// Dispatch forwards an already validated call through a tool wrapper.
func Dispatch(ctx context.Context, tools Tools, call agent.Block) ([]agent.Block, error) {
	result, err := DispatchResult(ctx, tools, call)
	if err != nil {
		return nil, err
	}
	return result.ModelContent(call.Name)
}

// DispatchResult preserves structured output when an adapter provides it.
func DispatchResult(ctx context.Context, tools Tools, call agent.Block) (ToolResult, error) {
	switch t := tools.(type) {
	case interface {
		ExecuteResult(context.Context, agent.Block) (ToolResult, error)
	}:
		return t.ExecuteResult(ctx, call)
	case interface {
		ExecuteCall(context.Context, agent.Block) ([]agent.Block, error)
	}:
		blocks, err := t.ExecuteCall(ctx, call)
		return ToolResult{Content: blocks}, err
	case ContentTools:
		blocks, err := t.ExecuteContent(ctx, call.Name, call.Arguments)
		return ToolResult{Content: blocks}, err
	default:
		text, err := tools.Execute(ctx, call.Name, call.Arguments)
		return ToolResult{Content: agent.Text(text)}, err
	}
}
