package codemode

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/usecase/chat"
	"github.com/gonnafaraway/pi-go/internal/usecase/plan"
)

func (s *Set) Parallel(name string) bool {
	p, ok := s.base.(chat.ParallelTools)
	return ok && name != "codemode" && p.Parallel(name)
}

func (s *Set) batch(ctx context.Context, data string) ([]any, error) {
	var steps []struct {
		plan.Node
		Name string
		Args json.RawMessage
	}
	if json.Unmarshal([]byte(data), &steps) != nil || len(steps) == 0 || len(steps) > 64 {
		return nil, errors.New("expected 1 to 64 batch steps")
	}
	nodes := make([]plan.Node, len(steps))
	for i, step := range steps {
		if !s.Parallel(step.Name) {
			return nil, fmt.Errorf("batch requires read-only tool, got %q", step.Name)
		}
		nodes[i] = step.Node
	}
	return plan.Run(ctx, nodes, 8, func(ctx context.Context, i int) (any, error) {
		step := steps[i]
		if len(step.Args) == 0 {
			step.Args = json.RawMessage("{}")
		}
		return s.call(ctx, step.Name, step.Args)
	})
}
