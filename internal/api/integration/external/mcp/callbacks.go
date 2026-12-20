package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
)

// RequestHandler answers an incoming method or stateless input request.
// Params is nil when omitted. A nil or JSON null reply means an empty object.
// Handlers may run concurrently and must return on context cancellation.
type RequestHandler func(ctx context.Context, params json.RawMessage) (json.RawMessage, error)

// ExtensionResultHandler handles one registered resultType. Its return value
// becomes requestState in the next round of the original request.
type ExtensionResultHandler func(ctx context.Context, method string, result json.RawMessage) (string, error)

type callbacks struct {
	requests map[string]RequestHandler
	results  map[string]ExtensionResultHandler
}

var errUnsupportedInput = errors.New("unsupported MCP input method")

func (p *server) input(ctx context.Context, method string, params json.RawMessage) (any, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if handle := p.callbacks.requests[method]; handle != nil {
		result, err := handle(ctx, params)
		if err != nil {
			return nil, err
		}
		if result == nil || bytes.Equal(bytes.TrimSpace(result), []byte("null")) {
			return object{}, nil
		}
		if !json.Valid(result) {
			return nil, errors.New("invalid JSON from MCP input handler")
		}
		return result, nil
	}
	switch method {
	case "ping":
		return object{}, nil
	case "roots/list":
		if p.root != nil {
			return object{"roots": []*workspaceRoot{p.root}}, nil
		}
	}
	return nil, errUnsupportedInput
}
