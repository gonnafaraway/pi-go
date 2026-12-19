package mcp

import (
	"context"
	"encoding/json"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func (s *Set) Parallel(name string) bool {
	p, ok := s.local.(chat.ParallelTools)
	return ok && p.Parallel(name)
}

func (s *Set) ExecuteContent(ctx context.Context, name string, data json.RawMessage) ([]agent.Block, error) {
	if name == "read" {
		if local, ok := s.local.(chat.ContentTools); ok {
			return local.ExecuteContent(ctx, name, data)
		}
	}
	text, err := s.Execute(ctx, name, data)
	return agent.Text(text), err
}
