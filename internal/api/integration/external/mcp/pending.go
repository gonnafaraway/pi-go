package mcp

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Discovery lets the first request find servers whose listings are in flight.
// The actual listing still passes through Select before any tool is callable.
func (s *Session) Discovery() (lines []string, script, search bool) {
	if s == nil || !s.Pending() || len(s.Set.include) > 0 {
		return nil, false, false
	}
	for _, name := range slices.Sorted(maps.Keys(s.pending)) {
		cfg := s.specs[name]
		ns := invalidToolChar.ReplaceAllString(name, "_")
		if agent.MatchTool(s.Set.exclude, "mcp__"+ns+"__*") {
			continue
		}
		modes := []string{rules(nil).mode("", cfg.Exposure)}
		for _, rule := range cfg.ToolExposure {
			modes = append(modes, rule.exposure)
		}
		for _, mode := range modes {
			switch mode {
			case "deferred":
				search = true
			case "codemode", "codemode-deferred":
				script = true
			}
		}
		if slices.ContainsFunc(modes, func(mode string) bool { return mode != "hidden" }) {
			lines = append(lines, ns+" (connecting)")
		}
	}
	return lines, script && (s.Set.auto == nil || *s.Set.auto), search
}

// WaitForCalls runs before a tool group starts. A full search or resource
// listing needs all pending servers, a named MCP call only needs its owner.
func (s *Session) WaitForCalls(ctx context.Context, message *agent.Message) bool {
	if message == nil || message.Role != "assistant" || !s.Pending() {
		return false
	}
	return s.waitForServers(ctx, func(ns string) bool {
		return slices.ContainsFunc(message.Content, func(b agent.Block) bool {
			if b.Type != "toolCall" {
				return false
			}
			return b.Name == "tool_search" || resourceTool(b.Name) ||
				strings.HasPrefix(b.Name, "mcp__"+ns+"__")
		})
	})
}

// ResolveScript waits at a serial script lookup, after JavaScript has evaluated
// the tool name. Empty names request the whole catalog. The next observer
// boundary refreshes the model prompt without swapping the active script.
func (s *Session) ResolveScript(ctx context.Context, name string) bool {
	if s == nil || !s.Pending() {
		return false
	}
	name = strings.ReplaceAll(name, "-", "_")
	changed := s.waitForServers(ctx, func(ns string) bool {
		return name == "" || name == ns || name == "mcp__"+ns || strings.HasPrefix(name, "mcp__"+ns+"__")
	})
	s.scriptPublished = s.scriptPublished || changed
	return changed
}

func (s *Session) waitForServers(ctx context.Context, match func(string) bool) bool {
	for name, p := range s.pending {
		if !match(invalidToolChar.ReplaceAllString(name, "_")) {
			continue
		}
		select {
		case <-ctx.Done():
			return false
		case <-s.ctx.Done():
			return false
		case <-p.ready:
		}
	}
	return s.publishReady()
}
