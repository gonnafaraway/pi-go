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

func (p *server) input(method string) (object, bool) {
	switch method {
	case "ping":
		return object{}, true
	case "roots/list":
		if p.root != nil {
			return object{"roots": []*workspaceRoot{p.root}}, true
		}
	}
	return nil, false
}

func (p *server) answer(msg response) object {
	answer := object{"jsonrpc": "2.0", "id": msg.ID}
	if result, ok := p.input(msg.Method); ok {
		answer["result"] = result
	} else {
		answer["error"] = object{"code": -32601, "message": "unsupported method"}
	}
	return answer
}

// An incoming request on a stateful HTTP stream gets a separate JSON-RPC
// response POST. It is never a new invocation of the interrupted tool.
func (p *server) postAnswer(ctx context.Context, msg response) error {
	data, err := json.Marshal(p.answer(msg))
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
		switch kind {
		case "complete":
			return json.Unmarshal(raw, dst)
		case "input_required":
			if round == maxInputRounds {
				return fmt.Errorf("MCP %s still asks for input after %d rounds", method, round)
			}
			next, err := p.continuation(method, status)
			if err != nil {
				return err
			}
			current = make(object, len(params)+len(next))
			maps.Copy(current, params)
			maps.Copy(current, next)
		default:
			return fmt.Errorf("unsupported MCP %s result type %q", method, kind)
		}
	}
}

func (p *server) continuation(method string, status map[string]json.RawMessage) (object, error) {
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
	for _, key := range slices.Sorted(maps.Keys(prompts)) {
		q := prompts[key]
		if q.Method == "" || len(q.Params) > 0 && q.Params[0] != '{' {
			return nil, errors.New("invalid MCP input method or params")
		}
		result, ok := p.input(q.Method)
		if !ok {
			return nil, fmt.Errorf("unsupported MCP input method %q", q.Method)
		}
		answers[key] = result
	}
	return next, nil
}
