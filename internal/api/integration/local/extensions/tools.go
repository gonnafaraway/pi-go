package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type object = map[string]any

type Set struct {
	base    chat.Tools
	defs    []agent.Tool
	modules []*runtime
	custom  map[string]*runtime
}

func New(ctx context.Context, base chat.Tools, paths []string, disabled bool, exclude string) (*Set, error) {
	set := &Set{base: base, defs: slices.Clone(base.Definitions()), custom: map[string]*runtime{}}
	for _, file := range paths {
		rt, defs, err := load(ctx, file)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", file, err)
		}
		set.modules = append(set.modules, rt)
		for _, def := range defs {
			if disabled || slices.Contains(strings.Split(exclude, ","), def.Name) {
				continue
			}
			if slices.ContainsFunc(set.defs, func(t agent.Tool) bool { return t.Name == def.Name }) {
				return nil, fmt.Errorf("duplicate extension tool %q", def.Name)
			}
			set.defs = append(set.defs, def)
			set.custom[def.Name] = rt
		}
	}
	return set, nil
}

func (s *Set) Definitions() []agent.Tool { return s.defs }

func (s *Set) Input(ctx context.Context, text, source string) (string, bool, []string, error) {
	var notes []string
	for _, rt := range s.modules {
		var result struct{ Action, Text string }
		lines, err := rt.call(ctx, object{"type": "input", "text": text, "source": source}, &result)
		if err != nil {
			return "", false, nil, err
		}
		notes = append(notes, lines...)
		switch result.Action {
		case "handled":
			return "", true, notes, nil
		case "transform":
			text = result.Text
		}
	}
	return text, false, notes, nil
}

func (s *Set) Execute(ctx context.Context, name string, args json.RawMessage) (string, error) {
	content, err := s.ExecuteCall(ctx, agent.Block{Name: name, Arguments: args})
	if err != nil {
		return "", err
	}
	var text []string
	for _, b := range content {
		if b.Type == "text" {
			text = append(text, b.Text)
		}
	}
	return strings.Join(text, "\n"), nil
}

func (s *Set) ExecuteCall(ctx context.Context, b agent.Block) ([]agent.Block, error) {
	event := object{"type": "tool_call", "toolName": b.Name, "toolCallId": b.ID, "input": b.Arguments}
	for _, rt := range s.modules {
		var decision struct {
			Block  bool
			Reason string
		}
		if _, err := rt.call(ctx, event, &decision); err != nil {
			return nil, err
		}
		if decision.Block {
			if decision.Reason == "" {
				decision.Reason = "tool blocked by extension"
			}
			return nil, errors.New(decision.Reason)
		}
	}
	var content []agent.Block
	if custom := s.custom[b.Name]; custom != nil {
		event["type"] = "execute"
		var result struct {
			Content []agent.Block
			IsError bool
		}
		if _, err := custom.call(ctx, event, &result); err != nil {
			return nil, err
		}
		if len(result.Content) == 0 {
			return nil, errors.New("extension returned no content")
		}
		if result.IsError {
			return nil, errors.New(result.Content[0].Text)
		}
		content = result.Content
	} else if rich, ok := s.base.(chat.ContentTools); ok {
		var err error
		content, err = rich.ExecuteContent(ctx, b.Name, b.Arguments)
		if err != nil {
			return nil, err
		}
	} else {
		text, err := s.base.Execute(ctx, b.Name, b.Arguments)
		if err != nil {
			return nil, err
		}
		content = agent.Text(text)
	}
	event["type"] = "tool_result"
	for _, rt := range s.modules {
		event["content"] = content
		var result struct{ Content []agent.Block }
		if _, err := rt.call(ctx, event, &result); err != nil {
			return nil, err
		}
		if result.Content != nil {
			content = result.Content
		}
	}
	return content, nil
}
