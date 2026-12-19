package mcp

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
)

const statelessVersion = "2026-07-28"

type rejection struct{ method, message string }

func (e *rejection) Error() string { return e.method + ": " + e.message }

type handshake struct {
	ProtocolVersion   string
	SupportedVersions []string
	Capabilities      map[string]json.RawMessage
}

func clientInfo() object { return object{"name": "pi-go", "version": "0.1.0"} }

func (p *server) handshake(ctx context.Context) (handshake, error) {
	var hello handshake
	if !p.stateless {
		err := p.request(
			ctx,
			"initialize",
			object{"protocolVersion": "2025-06-18", "capabilities": object{}, "clientInfo": clientInfo()},
			&hello,
		)
		if err == nil {
			if hello.ProtocolVersion == "" {
				return hello, errors.New("missing protocol version")
			}
			if p.remote != nil {
				p.remote.version = hello.ProtocolVersion
				err = p.remote.send(ctx, 0, "notifications/initialized", nil, nil)
			} else {
				err = json.NewEncoder(p.in).Encode(object{"jsonrpc": "2.0", "method": "notifications/initialized"})
			}
			return hello, err
		}
		var rejected *rejection
		if !errors.As(err, &rejected) {
			return hello, err
		}
		p.stateless = true
	}
	if p.remote != nil {
		p.remote.version = statelessVersion
		p.remote.session = ""
	}
	if err := p.request(ctx, "server/discover", nil, &hello); err != nil {
		return hello, err
	}
	if !slices.Contains(hello.SupportedVersions, statelessVersion) || hello.Capabilities == nil {
		return hello, fmt.Errorf("MCP server did not advertise %s capabilities", statelessVersion)
	}
	return hello, nil
}

func statelessHeaders(method string, params object) http.Header {
	headers := make(http.Header)
	headers.Set("Mcp-Method", method)
	var name string
	switch method {
	case "tools/call", "prompts/get":
		name, _ = params["name"].(string)
	case "resources/read":
		name, _ = params["uri"].(string)
	default:
		return headers
	}
	if name != strings.TrimSpace(name) || strings.ContainsFunc(name, func(r rune) bool { return r < 32 || r > 126 }) ||
		strings.HasPrefix(name, "=?base64?") && strings.HasSuffix(name, "?=") {
		name = "=?base64?" + base64.StdEncoding.EncodeToString([]byte(name)) + "?="
	}
	headers.Set("Mcp-Name", name)
	return headers
}
