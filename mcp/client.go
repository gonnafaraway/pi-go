// Package mcp provides a Go client for MCP servers over stdio and Streamable HTTP.
package mcp

import (
	"context"

	transport "github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
)

type (
	AuthProvider           = transport.AuthProvider
	UnauthorizedContext    = transport.UnauthorizedContext
	RequestHandler         = transport.RequestHandler
	ExtensionResultHandler = transport.ExtensionResultHandler
	Client                 = transport.Client
	Options                = transport.Options
	Changes                = transport.Changes
	Tool                   = transport.ToolDescription
	Prompt                 = transport.Prompt
	PromptArgument         = transport.PromptArgument
	Resource               = transport.Resource
	ResourceTemplate       = transport.ResourceTemplate
)

// Dial opens one connection. Call Close when finished. ShareRoots is off by
// default. Set Watch for catalog changes or ResourceSubscriptions for
// content changes to specific URIs on servers that support subscriptions.
func Dial(ctx context.Context, options Options) (*Client, error) { return transport.Dial(ctx, options) }
