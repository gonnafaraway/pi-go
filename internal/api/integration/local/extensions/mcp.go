package extensions

import (
	"context"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

// Run notifications after the current JS call settles. Handlers may in turn
// register a server, so drain snapshots in order without reentering the VM.
type mcpEvents struct {
	listeners   []*runtime
	pending     [][]agent.MCPRegistration
	dispatching bool
	overflow    bool
}

func (s *Set) bindMCPEvents() {
	var events mcpEvents
	for _, rt := range s.modules {
		if slices.Contains(rt.events, "mcp_servers_change") {
			events.listeners = append(events.listeners, rt)
		}
	}
	if len(events.listeners) == 0 {
		return
	}
	for _, rt := range s.modules {
		rt.mcpEvents = &events
	}
}

func (r *runtime) recordMCPChange() {
	e := r.mcpEvents
	if e == nil {
		return
	}
	// Bound both the retained snapshots and chains of recursive changes.
	if len(e.pending) >= 64 {
		e.overflow = true
		return
	}
	e.pending = append(e.pending, r.servers.List())
}

func (e *mcpEvents) drain(ctx context.Context) []string {
	if e == nil || e.dispatching || len(e.pending) == 0 {
		return nil
	}
	e.dispatching = true
	defer func() { e.pending = nil; e.dispatching = false; e.overflow = false }()
	var notes []string
	for i := 0; i < len(e.pending) && ctx.Err() == nil; i++ {
		for _, listener := range e.listeners {
			event := object{"type": "mcp_servers_change", "servers": e.pending[i]}
			lines, err := listener.invoke(ctx, event, new(any))
			if err != nil {
				notes = append(notes, err.Error())
				continue
			}
			notes = append(notes, lines...)
		}
	}
	if e.overflow {
		notes = append(notes, "extension MCP notification limit reached")
	}
	return notes
}
