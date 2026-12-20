// Package mcp provides a Go client for MCP servers over stdio and Streamable HTTP.
package mcp

import (
	"context"

	transport "github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
)

type (
	Client           = transport.Client
	Options          = transport.Options
	Changes          = transport.Changes
	Tool             = transport.ToolDescription
	Prompt           = transport.Prompt
	PromptArgument   = transport.PromptArgument
	Resource         = transport.Resource
	ResourceTemplate = transport.ResourceTemplate
)

// Dial opens one connection. Call Close when finished. ShareRoots is off by
// default. Set Watch to receive change notifications for selected catalogs.
func Dial(ctx context.Context, options Options) (*Client, error) { return transport.Dial(ctx, options) }
