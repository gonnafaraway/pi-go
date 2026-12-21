package coding

import (
	"context"
	"errors"
	"io"
	"os"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/integration/external/mcp"
	"github.com/gonnafaraway/pi-go/internal/integration/local/console"
)

type mcpControl struct {
	session *mcp.Session
	refresh func()
}

// PollMCP runs on the idle UI thread. The turn observer owns publication
// while an agent request is active.
func (c mcpControl) PollMCP() (changed, pending bool) {
	if c.session == nil {
		return false, false
	}
	if changed = c.session.PollStartup(); changed {
		c.refresh()
	}
	return changed, c.session.Pending()
}

func (c mcpControl) MCPServers() []agent.MCPServer {
	if c.session == nil {
		return nil
	}
	var rows []agent.MCPServer
	for _, server := range c.session.Servers() {
		row := agent.MCPServer{
			InProject: server.InProject, ProjectOverride: server.ProjectOverride, Temporary: server.Temporary,
			Name: server.Name, State: server.State, Tools: server.Tools, OAuth: server.OAuth,
			Transport: server.Transport, Exposure: server.Exposure,
		}
		for _, tool := range server.Inventory {
			row.Inventory = append(
				row.Inventory,
				agent.MCPTool{Name: tool.Name, Exposure: tool.Exposure, Description: tool.Description},
			)
		}
		rows = append(rows, row)
	}
	return rows
}

func (c mcpControl) ManageMCP(ctx context.Context, action, name string, in *os.File, out io.Writer) error {
	if c.session == nil {
		return errors.New("no MCP servers configured")
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()
	err := c.session.Manage(ctx, action, name, console.MCPLoginPrompt(name, in, out, false))
	// A failed reconnect can also remove tools. Never leave old tools in
	// the prompt or the script runtime after the server disconnected.
	c.refresh()
	return err
}
