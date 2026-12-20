package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

type incomingRequests struct {
	mu     sync.Mutex
	active sync.WaitGroup
	stops  map[string]context.CancelFunc
}

func (in *incomingRequests) cancel(params json.RawMessage) {
	var msg struct{ RequestID json.RawMessage }
	if json.Unmarshal(params, &msg) != nil {
		return
	}
	in.mu.Lock()
	defer in.mu.Unlock()
	if stop := in.stops[string(msg.RequestID)]; stop != nil {
		stop()
	}
}

// Leave the stdio scanner free to receive cancellation, progress, and other
// replies while an application handler waits for input.
func (p *server) startIncoming(parent context.Context, msg response) error {
	in := &p.stream.incoming
	key := string(msg.ID)
	in.mu.Lock()
	defer in.mu.Unlock()
	if in.stops == nil {
		in.stops = make(map[string]context.CancelFunc)
	}
	if in.stops[key] != nil {
		return errors.New("duplicate incoming MCP request ID")
	}
	ctx, stop := context.WithCancel(parent)
	in.stops[key] = stop
	in.active.Go(func() {
		defer stop()
		answer := p.answer(ctx, msg)
		in.mu.Lock()
		delete(in.stops, key)
		in.mu.Unlock()
		if ctx.Err() == nil {
			if err := p.writeMessage(answer); err != nil {
				_ = p.cmd.Process.Kill()
			}
		}
	})
	return nil
}
