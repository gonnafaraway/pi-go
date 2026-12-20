package extensions

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/service/resources"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type object = map[string]any

type Set struct {
	commands map[string]*runtime
	base     chat.Tools
	defs     []agent.Tool
	modules  []*runtime
	custom   map[string]*runtime
}

func New(ctx context.Context, base chat.Tools, paths []string, disabled bool, exclude string) (*Set, error) {
	return NewSelected(ctx, base, paths, disabled, exclude, nil)
}

func NewSelected(
	ctx context.Context,
	base chat.Tools,
	paths []string,
	disabled bool,
	exclude string,
	allow []string,
) (*Set, error) {
	return NewLoader().Bind(ctx, base, paths, disabled, exclude, allow)
}

func (l Loader) Bind(
	ctx context.Context,
	base chat.Tools,
	paths []string,
	disabled bool,
	exclude string,
	allow []string,
) (*Set, error) {
	initial := base.Definitions()
	set := &Set{
		commands: map[string]*runtime{},
		base:     base,
		custom:   map[string]*runtime{},
	}
	for _, file := range paths {
		rt, defs, err := l.module(ctx, file)
		if err != nil {
			return nil, fmt.Errorf("load %s: %w", file, err)
		}
		set.modules = append(set.modules, rt)
		for _, cmd := range rt.commands {
			if set.commands[cmd.Name] != nil {
				return nil, fmt.Errorf("duplicate extension command %q", cmd.Name)
			}
			set.commands[cmd.Name] = rt
		}
		for _, def := range defs {
			if disabled || agent.MatchTool(strings.Split(exclude, ","), def.Name) ||
				allow != nil && !agent.MatchTool(allow, def.Name) {
				continue
			}
			if set.custom[def.Name] != nil ||
				slices.ContainsFunc(initial, func(t agent.Tool) bool { return t.Name == def.Name }) {
				return nil, fmt.Errorf("duplicate extension tool %q", def.Name)
			}
			set.defs = append(set.defs, def)
			set.custom[def.Name] = rt
		}
	}
	set.bindMCPEvents()
	return set, nil
}

func (s *Set) Definitions() []agent.Tool {
	base := s.base.Definitions()
	if len(s.defs) == 0 {
		return base
	}
	defs := make([]agent.Tool, 0, len(base)+len(s.defs))
	for _, def := range base {
		if s.custom[def.Name] == nil {
			defs = append(defs, def)
		}
	}
	return append(defs, s.defs...)
}

func (s *Set) Commands() []resources.Command {
	var commands []resources.Command
	for _, rt := range s.modules {
		commands = append(commands, rt.commands...)
	}
	return commands
}

func (s *Set) Observe(ctx context.Context, event agent.Event) []string {
	var notes []string
	var data object
	for _, rt := range s.modules {
		if !slices.Contains(rt.events, event.Type) {
			continue
		}
		if data == nil {
			raw, err := json.Marshal(event)
			if err != nil {
				return []string{err.Error()}
			}
			if err = json.Unmarshal(raw, &data); err != nil {
				return []string{err.Error()}
			}
			if event.Type == "agent_settled" {
				data["aborted"] = event.Aborted
			}
		}
		lines, err := rt.call(ctx, data, new(any))
		if err != nil {
			notes = append(notes, err.Error())
			continue
		}
		notes = append(notes, lines...)
	}
	return notes
}

func (s *Set) Input(ctx context.Context, text, source string) (string, bool, []string, error) {
	if strings.HasPrefix(text, "/") {
		name, args, _ := strings.Cut(strings.ReplaceAll(text[1:], "\t", " "), " ")
		if rt := s.commands[name]; rt != nil {
			notes, err := rt.call(
				ctx,
				object{"type": "command", "name": name, "args": strings.TrimSpace(args)},
				new(any),
			)
			return "", true, notes, err
		}
	}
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
	result, err := s.ExecuteResult(ctx, b)
	if err != nil {
		return nil, err
	}
	return result.ModelContent(b.Name)
}

func (s *Set) ExecuteResult(ctx context.Context, b agent.Block) (chat.ToolResult, error) {
	event := object{"type": "tool_call", "toolName": b.Name, "toolCallId": b.ID, "input": b.Arguments}
	for _, rt := range s.modules {
		var decision struct {
			Block  bool
			Reason string
		}
		if _, err := rt.call(ctx, event, &decision); err != nil {
			return chat.ToolResult{}, err
		}
		if decision.Block {
			if decision.Reason == "" {
				decision.Reason = "tool blocked by extension"
			}
			return chat.ToolResult{}, errors.New(decision.Reason)
		}
	}
	var result chat.ToolResult
	if custom := s.custom[b.Name]; custom != nil {
		event["type"] = "execute"
		if _, err := custom.call(ctx, event, &result); err != nil {
			return chat.ToolResult{}, err
		}
		if len(result.Content) == 0 && result.StructuredContent == nil {
			return chat.ToolResult{}, errors.New("extension returned no content")
		}
	} else {
		var err error
		result, err = chat.DispatchResult(ctx, s.base, b)
		if err != nil {
			return chat.ToolResult{}, err
		}
	}
	event["type"] = "tool_result"
	for _, rt := range s.modules {
		if !slices.Contains(rt.events, "tool_result") {
			continue
		}
		event["content"], event["isError"] = result.Content, result.IsError
		delete(event, "structuredContent")
		if result.StructuredContent != nil {
			event["structuredContent"] = result.StructuredContent
		}
		var update struct {
			Content           []agent.Block
			IsError           *bool
			StructuredContent json.RawMessage
		}
		if _, err := rt.call(ctx, event, &update); err != nil {
			return chat.ToolResult{}, err
		}
		if update.Content != nil {
			result.Content = update.Content
			// A replacement may redact private data. Do not retain the old
			// script payload unless the hook provides a new one.
			result.StructuredContent = nil
		}
		if update.StructuredContent != nil {
			result.StructuredContent = update.StructuredContent
		}
		if update.IsError != nil {
			result.IsError = *update.IsError
		}
	}
	return result, nil
}
