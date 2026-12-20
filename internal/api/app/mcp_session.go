package app

import (
	"context"
	"errors"
	"fmt"
	"io"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/api/transport/tui"
)

type mcpControl struct {
	session *mcp.Session
	refresh func()
}

func (c mcpControl) MCPServers() []tui.MCPServer {
	if c.session == nil {
		return nil
	}
	var rows []tui.MCPServer
	for _, server := range c.session.Servers() {
		rows = append(rows, tui.MCPServer{
			Name: server.Name, State: server.State, Tools: server.Tools, OAuth: server.OAuth,
		})
	}
	return rows
}

func (c mcpControl) ManageMCP(ctx context.Context, action, name string, out io.Writer) error {
	if c.session == nil {
		return errors.New("no MCP servers configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	err := c.session.Manage(ctx, action, name, func(link string) error {
		_, err := fmt.Fprintf(out, "Open this URL in your browser to sign in to %q:\n%s\n", name, link)
		return err
	})
	// A failed reconnect can also remove tools. Never leave old tools in
	// the prompt or the script runtime after the server disconnected.
	c.refresh()
	return err
}
