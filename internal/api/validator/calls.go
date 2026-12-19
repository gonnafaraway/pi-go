// Package validator checks tool arguments before dispatch.
package validator

import (
	"encoding/json"
	"fmt"
	"sync"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/schema"
)

// Calls caches compiled schemas for one conversation or harness.
type Calls struct {
	mu    sync.Mutex
	items map[string]*schema.Validator
}

func (c *Calls) compile(parameters map[string]any) (*schema.Validator, error) {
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

func (c *Calls) Validate(defs []agent.Tool, b agent.Block) (agent.Block, error) {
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
