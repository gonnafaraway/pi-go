package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type MCPServer struct {
	Name  string
	State string
	Tools int
	OAuth bool
}

type mcpControl interface {
	MCPServers() []MCPServer
	ManageMCP(ctx context.Context, action, name string, in *os.File, out io.Writer) error
}

type mcpResult struct {
	name   string
	action string
	err    error
}

// Let the terminal display the authorization URL outside chat history.
type mcpCommand struct {
	control      mcpControl
	ctx          context.Context
	action, name string
	in           *os.File
	out          io.Writer
}

func (c *mcpCommand) SetStdin(r io.Reader)  { c.in, _ = r.(*os.File) }
func (c *mcpCommand) SetStdout(w io.Writer) { c.out = w }
func (c *mcpCommand) SetStderr(io.Writer)   {}
func (c *mcpCommand) Run() error {
	return c.control.ManageMCP(c.ctx, c.action, c.name, c.in, c.out)
}

func (row MCPServer) label() string {
	switch row.State {
	case "needs-auth":
		return row.Name + "  ·  sign in with /mcp login " + row.Name
	case "connected":
		return fmt.Sprintf("%s  ·  connected  ·  %d tools", row.Name, row.Tools)
	default:
		return row.Name + "  ·  " + row.State
	}
}

func (s *screen) mcp(arg string) tea.Cmd {
	control, ok := s.model.(mcpControl)
	if !ok {
		s.status = "MCP management unavailable"
		return nil
	}
	action, name, _ := strings.Cut(arg, " ")
	name = strings.TrimSpace(name)
	switch action {
	case "", "login", "logout", "reconnect":
	default:
		s.status = "Use /mcp [login|logout|reconnect] [server]"
		return nil
	}
	var lines []string
	var rows []treeRow
	var preferred []string
	for _, server := range control.MCPServers() {
		if server.Name == "" || strings.ContainsFunc(server.Name, unicode.IsControl) {
			continue
		}
		label := safe(server.label())
		lines = append(lines, label)
		if server.State == "disabled" || action != "reconnect" && !server.OAuth {
			continue
		}
		if name != "" && name != server.Name {
			continue
		}
		rows = append(rows, treeRow{server.Name, label})
		if action == "login" && server.State == "needs-auth" {
			preferred = append(preferred, server.Name)
		}
	}
	switch {
	case len(lines) == 0:
		s.status = "No MCP servers configured"
		return nil
	case action == "":
		s.note(strings.Join(lines, "\n"))
		return nil
	case len(rows) == 0:
		s.status = "No eligible MCP server. Use /mcp to list servers."
		return nil
	case len(rows) == 1:
		name = rows[0].id
	case len(preferred) == 1:
		name = preferred[0]
	default:
		s.picker = &treePicker{
			command: "/mcp " + action,
			hint:    "↑↓ select   Type to filter   Enter confirm   Esc back",
			rows:    rows,
			visible: rows,
		}
		return nil
	}
	cmd := &mcpCommand{control: control, ctx: s.ctx, action: action, name: name}
	return tea.Exec(cmd, func(err error) tea.Msg { return mcpResult{name, action, err} })
}

func (s *screen) mcpDone(result mcpResult) {
	switch {
	case result.err != nil:
		s.status = safe(result.err.Error())
	case result.action == "logout":
		s.status = "Removed MCP credentials for " + safe(result.name)
	default:
		s.status = "Connected to MCP server " + safe(result.name)
	}
}
