package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"path/filepath"
	"slices"
	"strings"
)

const maxInputRounds = 16

type workspaceRoot struct {
	URI  string `json:"uri"`
	Name string `json:"name"`
}

func localRoot(dir string) *workspaceRoot {
	path := filepath.ToSlash(dir)
	u := url.URL{Scheme: "file", Path: path}
	if strings.HasPrefix(path, "//") {
		server, rest, _ := strings.Cut(path[2:], "/")
		u.Host = server
		u.Path = "/" + rest
	} else if !strings.HasPrefix(path, "/") {
		u.Path = "/" + path
	}
	return &workspaceRoot{URI: u.String(), Name: filepath.Base(dir)}
}

func (p *server) capabilities() object {
	caps := object{}
	if p.root != nil {
		caps["roots"] = object{}
	}
	return caps
}

func (p *server) answer(ctx context.Context, msg response) object {
	answer := object{"jsonrpc": "2.0", "id": msg.ID}
	result, err := p.input(ctx, msg.Method, msg.Params)
	switch {
	case errors.Is(err, errUnsupportedInput):
		answer["error"] = object{"code": -32601, "message": "unsupported method"}
	case err != nil:
		// Local handler errors may contain secrets or private file names.
		answer["error"] = object{"code": -32603, "message": "input handler failed"}
	default:
		answer["result"] = result
	}
	return answer
}

// An incoming request on a stateful HTTP stream gets a separate JSON-RPC
// response POST. It is never a new invocation of the interrupted tool.
func (p *server) postAnswer(ctx context.Context, msg response) error {
	data, err := json.Marshal(p.answer(ctx, msg))
	if err != nil {
		return err
	}
	resp, err := p.remote.do(ctx, http.MethodPost, bytes.NewReader(data), nil)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("MCP reply: HTTP %s", resp.Status)
	}
	return nil
}

func (p *server) rounds(ctx context.Context, method string, params object, dst any) error {
	current := params
	for round := 1; ; round++ {
		var raw json.RawMessage
		if err := p.exchange(ctx, p.newRequest(method, current), &raw); err != nil {
			return err
		}
		var status map[string]json.RawMessage
		if json.Unmarshal(raw, &status) != nil || status == nil {
			return fmt.Errorf("invalid MCP %s result", method)
		}
		kind := "complete"
		if value, ok := status["resultType"]; ok {
			if json.Unmarshal(value, &kind) != nil || string(value) == "null" {
				return fmt.Errorf("invalid MCP %s result type", method)
			}
		}
		if kind == "complete" {
			return json.Unmarshal(raw, dst)
		}
		if round == maxInputRounds {
			return fmt.Errorf("MCP %s still asks for input after %d rounds", method, round)
		}
		var next object
		if kind == "input_required" {
			var err error
			next, err = p.continuation(ctx, method, status)
			if err != nil {
				return err
			}
		} else {
			handle := p.callbacks.results[kind]
			if handle == nil {
				return fmt.Errorf("unsupported MCP %s result type %q", method, kind)
			}
			state, err := handle(ctx, method, raw)
			if err != nil {
				return fmt.Errorf("MCP %s result %q: %w", method, kind, err)
			}
			next = object{"requestState": state}
		}
		current = make(object, len(params)+len(next))
		maps.Copy(current, params)
		maps.Copy(current, next)
	}
}

func (p *server) continuation(ctx context.Context, method string, status map[string]json.RawMessage) (object, error) {
	switch method {
	case "tools/call", "resources/read", "prompts/get":
	default:
		return nil, fmt.Errorf("MCP %s cannot ask for input", method)
	}
	requests, hasRequests := status["inputRequests"]
	state, hasState := status["requestState"]
	if !hasRequests && !hasState {
		return nil, errors.New("missing MCP input requests and request state")
	}
	answers := object{}
	next := object{"inputResponses": answers}
	if hasState {
		var token *string
		if json.Unmarshal(state, &token) != nil || token == nil {
			return nil, errors.New("invalid MCP request state")
		}
		next["requestState"] = *token
	}
	if !hasRequests {
		return next, nil
	}
	var prompts map[string]struct {
		Method string
		Params json.RawMessage
	}
	if json.Unmarshal(requests, &prompts) != nil || prompts == nil {
		return nil, errors.New("invalid MCP input requests")
	}
	for _, q := range prompts {
		if q.Method == "" || len(q.Params) > 0 && q.Params[0] != '{' {
			return nil, errors.New("invalid MCP input method or params")
		}
	}
	for _, key := range slices.Sorted(maps.Keys(prompts)) {
		q := prompts[key]
		result, err := p.input(ctx, q.Method, q.Params)
		if err != nil {
			return nil, fmt.Errorf("MCP input %q: %w", q.Method, err)
		}
		answers[key] = result
	}
	return next, nil
}
