package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
)

// IDs belong to the negotiated session. A cancellation can arrive on a
// different HTTP response stream from the request it addresses.
type incomingRequests struct {
	mu    sync.Mutex
	stops map[string]context.CancelFunc
}

func (in *incomingRequests) cancel(params json.RawMessage) {
	var msg struct{ RequestID json.RawMessage }
	if json.Unmarshal(params, &msg) != nil {
		return
	}
	in.mu.Lock()
	stop := in.stops[string(msg.RequestID)]
	in.mu.Unlock()
	if stop != nil {
		stop()
	}
}

// The reader must keep accepting notifications while a handler is waiting
// for input. Its owner cancels the context before waiting for the handlers.
func (p *server) startIncoming(parent context.Context, msg response, active *sync.WaitGroup, fail func(error)) error {
	in := &p.incoming
	key := string(msg.ID)
	in.mu.Lock()
	if in.stops == nil {
		in.stops = make(map[string]context.CancelFunc)
	}
	if in.stops[key] != nil {
		in.mu.Unlock()
		return errors.New("duplicate incoming MCP request ID")
	}
	ctx, stop := context.WithCancel(parent)
	in.stops[key] = stop
	in.mu.Unlock()

	active.Go(func() {
		defer stop()
		answer := p.answer(ctx, msg)
		in.mu.Lock()
		delete(in.stops, key)
		in.mu.Unlock()
		if ctx.Err() != nil {
			return
		}
		var err error
		if p.remote != nil {
			err = p.postAnswer(ctx, answer)
		} else {
			err = p.writeMessage(answer)
		}
		if err != nil && ctx.Err() == nil {
			fail(err)
		}
	})
	return nil
}
