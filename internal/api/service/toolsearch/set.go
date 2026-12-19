package toolsearch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type journal interface {
	LoadedTools() []string
	SaveTools([]string) error
}
type Set struct {
	base     chat.Tools
	indirect map[string]string
	loaded   map[string]bool
	search   bool
	log      journal
}

func New(base chat.Tools, indirect map[string]string, enabled bool) *Set {
	return &Set{base: base, indirect: indirect, search: enabled, loaded: map[string]bool{}}
}

func (s *Set) SetJournal(j chat.Journal) {
	if h, ok := s.base.(interface{ SetJournal(chat.Journal) }); ok {
		h.SetJournal(j)
	}
	s.log, _ = j.(journal)
	s.loaded = map[string]bool{}
	if s.log != nil && s.search {
		for _, name := range s.log.LoadedTools() {
			if s.indirect[name] != "" {
				s.loaded[name] = true
			}
		}
	}
}

func (s *Set) Definitions() []agent.Tool {
	defs := slices.DeleteFunc(
		slices.Clone(s.base.Definitions()),
		func(t agent.Tool) bool { return s.indirect[t.Name] != "" && !s.loaded[t.Name] },
	)
	if s.search {
		defs = append(
			defs,
			agent.Tool{
				Name:        "tool_search",
				Description: "Search deferred tools and load matches for the next request.",
				Parameters: map[string]any{
					"type": "object",
					"properties": map[string]any{
						"query": map[string]string{"type": "string"},
						"limit": map[string]string{"type": "integer"},
					},
					"required": []string{"query"},
				},
			},
		)
	}
	return defs
}

func (s *Set) Input(ctx context.Context, text, source string) (string, bool, []string, error) {
	if h, ok := s.base.(interface {
		Input(context.Context, string, string) (string, bool, []string, error)
	}); ok {
		return h.Input(ctx, text, source)
	}
	return text, false, nil, nil
}

func (s *Set) Parallel(name string) bool {
	p, ok := s.base.(chat.ParallelTools)
	return ok && name != "tool_search" && p.Parallel(name)
}

func (s *Set) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	blocks, err := s.ExecuteCall(ctx, agent.Block{Name: name, Arguments: args})
	var text []string
	for _, b := range blocks {
		if b.Type == "text" {
			text = append(text, b.Text)
		}
	}
	return strings.Join(text, "\n"), err
}

func (s *Set) ExecuteCall(ctx context.Context, b agent.Block) ([]agent.Block, error) {
	if b.Name == "tool_search" && s.search {
		var args struct {
			Query string
			Limit int
		}
		if json.Unmarshal(b.Arguments, &args) != nil || strings.TrimSpace(args.Query) == "" || args.Limit < 0 {
			return nil, errors.New("expected a search query and optional positive limit")
		}
		var candidates []agent.Tool
		for _, t := range s.base.Definitions() {
			if s.indirect[t.Name] != "" && !s.loaded[t.Name] {
				candidates = append(candidates, t)
			}
		}
		hits := Rank(candidates, args.Query, "", args.Limit)
		next := maps.Clone(s.loaded)
		for _, t := range hits {
			next[t.Name] = true
		}
		if s.log != nil && len(hits) > 0 {
			if err := s.log.SaveTools(slices.Sorted(maps.Keys(next))); err != nil {
				return nil, err
			}
		}
		s.loaded = next
		data, err := json.Marshal(hits)
		return agent.Text(string(data)), err
	}
	if s.indirect[b.Name] != "" && !s.loaded[b.Name] {
		return nil, fmt.Errorf("tool %q must be discovered first", b.Name)
	}
	if h, ok := s.base.(interface {
		ExecuteCall(context.Context, agent.Block) ([]agent.Block, error)
	}); ok {
		return h.ExecuteCall(ctx, b)
	}
	if h, ok := s.base.(chat.ContentTools); ok {
		return h.ExecuteContent(ctx, b.Name, b.Arguments)
	}
	v, err := s.base.Execute(ctx, b.Name, b.Arguments)
	return agent.Text(v), err
}
