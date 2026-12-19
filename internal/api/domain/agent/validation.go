package agent

import (
	"encoding/json"
	"fmt"
	"github.com/gonnafaraway/pi-go/schema"
	"sync"
)

var validators = struct {
	sync.Mutex
	items map[string]*schema.Validator
}{items: map[string]*schema.Validator{}}

func validator(parameters map[string]any) (*schema.Validator, error) {
	data, err := json.Marshal(parameters)
	if err != nil {
		return nil, err
	}
	validators.Lock()
	defer validators.Unlock()
	if v := validators.items[string(data)]; v != nil {
		return v, nil
	}
	v, err := schema.Compile(parameters)
	if err != nil {
		return nil, err
	}
	if len(validators.items) >= 128 {
		clear(validators.items)
	}
	validators.items[string(data)] = v
	return v, nil
}
func ValidateCall(defs []Tool, b Block) (Block, error) {
	for _, d := range defs {
		if d.Name != b.Name {
			continue
		}
		if d.Parameters == nil {
			return b, nil
		}
		v, err := validator(d.Parameters)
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
