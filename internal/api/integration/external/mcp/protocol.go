package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/gonnafaraway/pi-go/internal/version"
)

const statelessVersion = "2026-07-28"

type rejection struct {
	method, message string
	code            int
}

func (e *rejection) Error() string { return e.method + ": " + e.message }

type handshake struct {
	ProtocolVersion   string
	SupportedVersions []string
	Capabilities      map[string]json.RawMessage
}

func clientInfo() object { return object{"name": "pi-go", "version": version.Current()} }

func (p *server) handshake(ctx context.Context) (handshake, error) {
	var hello handshake
	if !p.stateless {
		err := p.request(
			ctx,
			"initialize",
			object{"protocolVersion": "2025-06-18", "capabilities": p.capabilities(), "clientInfo": clientInfo()},
			&hello,
		)
		if err == nil {
			if hello.ProtocolVersion == "" {
				return hello, errors.New("missing protocol version")
			}
			if p.remote != nil {
				p.remote.version = hello.ProtocolVersion
				err = p.remote.send(ctx, &request{Version: "2.0", Method: "notifications/initialized"}, nil)
			} else {
				err = p.writeMessage(object{"jsonrpc": "2.0", "method": "notifications/initialized"})
			}
			return hello, err
		}
		var rejected *rejection
		if !errors.As(err, &rejected) {
			return hello, err
		}
		p.stateless = true
		if p.stream != nil {
			p.stream.stateless.Store(true)
		}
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
	headers.Set("Mcp-Name", encodeHeader(name))
	return headers
}
