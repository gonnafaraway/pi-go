package mcp

import (
	"bytes"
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
	for name, p := range s.pending {
		ns := invalidToolChar.ReplaceAllString(name, "_")
		if !slices.ContainsFunc(message.Content, func(b agent.Block) bool {
			if b.Type != "toolCall" {
				return false
			}
			return b.Name == "tool_search" || resourceTool(b.Name) ||
				strings.HasPrefix(b.Name, "mcp__"+ns+"__") ||
				b.Name == "codemode" && bytes.Contains(b.Arguments, []byte(ns))
		}) {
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
	return s.PollStartup()
}
