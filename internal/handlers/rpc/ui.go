package rpc

import (
	"context"
	"time"

	"github.com/google/uuid"
)

func (s *server) uiResponse(req request) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if ch := s.dialogs[req.ID]; ch != nil {
		delete(s.dialogs, req.ID)
		ch <- req
	}
}

func prepareUI(method string, fields object) (id string, blocking bool) {
	switch method {
	case "select", "input", "editor", "confirm":
		blocking = true
	case "notify", "setStatus", "setWidget", "setTitle", "set_editor_text":
	default:
		return "", false
	}
	id = uuid.NewString()
	fields["id"] = id
	fields["method"] = method
	fields["type"] = "extension_ui_request"
	return id, blocking
}

func dialogContext(ctx context.Context, fields object) (context.Context, context.CancelFunc) {
	if timeout, ok := fields["timeout"].(float64); ok && timeout > 0 && timeout <= 86400000 {
		return context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
	}
	return ctx, func() {}
}

func dialogResult(method string, r request) any {
	if r.Cancelled {
		return nil
	}
	if method == "confirm" {
		return r.Confirmed
	}
	if r.Value != nil {
		return *r.Value
	}
	return nil
}

// Session operations already run on the command reader while the agent is
// idle. Read replies here, without waiting on the worker's dialog channel.
func (s *server) sessionUI(ctx context.Context, method string, fields object) any {
	id, blocking := prepareUI(method, fields)
	if id == "" || ctx.Err() != nil {
		return nil
	}
	s.send(fields)
	if !blocking || s.err != nil {
		return nil
	}
	ctx, cancel := dialogContext(ctx, fields)
	defer cancel()
	return s.input.dialog(ctx, id, method)
}

func (s *server) extensionUI(ctx context.Context, method string, fields object) any {
	id, blocking := prepareUI(method, fields)
	if id == "" {
		return nil
	}
	var reply chan request
	if blocking {
		reply = make(chan request, 1)
	}
	s.mu.Lock()
	// A terminal event is a barrier for the reader. A new blocking dialog
	// at that point would wait for a response the reader cannot consume.
	if ctx.Err() != nil || s.finishing && reply != nil {
		s.mu.Unlock()
		return nil
	}
	if reply != nil {
		s.dialogs[id] = reply
	}
	s.send(fields)
	s.mu.Unlock()
	if reply == nil {
		return nil
	}
	defer func() {
		s.mu.Lock()
		delete(s.dialogs, id)
		s.mu.Unlock()
	}()
	ctx, cancel := dialogContext(ctx, fields)
	defer cancel()
	select {
	case <-s.inputDone:
	case <-ctx.Done():
	case r := <-reply:
		return dialogResult(method, r)
	}
	return nil
}
