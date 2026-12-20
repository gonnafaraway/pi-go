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

func (s *server) extensionUI(ctx context.Context, method string, fields object) any {
	var reply chan request
	switch method {
	case "select", "input", "editor", "confirm":
		reply = make(chan request, 1)
	case "notify", "setStatus", "setWidget", "setTitle", "set_editor_text":
	default:
		return nil
	}
	id := uuid.NewString()
	fields["id"] = id
	fields["method"] = method
	fields["type"] = "extension_ui_request"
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
	if timeout, ok := fields["timeout"].(float64); ok && timeout > 0 && timeout <= 86400000 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, time.Duration(timeout)*time.Millisecond)
		defer cancel()
	}
	select {
	case <-s.inputDone:
	case <-ctx.Done():
	case r := <-reply:
		if r.Cancelled {
			return nil
		}
		if method == "confirm" {
			return r.Confirmed
		}
		if r.Value != nil {
			return *r.Value
		}
	}
	return nil
}
