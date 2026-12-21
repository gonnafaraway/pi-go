package tui

import (
	"context"
	"fmt"
	"io"
	"os"
	"strings"
	"time"
	"unicode"

	tea "charm.land/bubbletea/v2"
)

type MCPTool struct {
	Name, Exposure, Description string
}

type MCPServer struct {
	ProjectOverride, InProject bool
	Temporary                  bool
	Transport, Exposure        string
	Inventory                  []MCPTool
	Name                       string
	State                      string
	Tools                      int
	OAuth                      bool
}

type mcpControl interface {
	MCPServers() []MCPServer
	ManageMCP(ctx context.Context, action, name string, in *os.File, out io.Writer) error
}

type mcpPoll uint64

type mcpStartup interface {
	PollMCP() (changed, pending bool)
}

func (s *screen) watchMCP() tea.Cmd {
	s.mcpRevision++
	if _, ok := s.model.(mcpStartup); !ok {
		return nil
	}
	revision := mcpPoll(s.mcpRevision)
	return tea.Tick(150*time.Millisecond, func(time.Time) tea.Msg { return revision })
}

func (s *screen) publishMCP(revision mcpPoll) tea.Cmd {
	if revision != mcpPoll(s.mcpRevision) {
		return nil
	}
	if s.cancel != nil || s.hookCancel != nil || s.extensions.dialog != nil {
		return s.watchMCP()
	}
	control, ok := s.model.(mcpStartup)
	if !ok {
		return nil
	}
	changed, pending := control.PollMCP()
	if changed && s.picker != nil && s.picker.command == "MCP servers" {
		if manager, ok := s.model.(mcpControl); ok {
			prev := s.picker
			s.openMCP(manager.MCPServers())
			s.picker.query = prev.query
			s.picker.filter()
			s.picker.cursor = max(0, min(prev.cursor, len(s.picker.visible)-1))
		}
	}
	if pending {
		return s.watchMCP()
	}
	return nil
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
		if row.Tools == 1 {
			return row.Name + "  ·  connected  ·  1 tool"
		}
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
	case "", "list", "login", "logout", "reconnect":
	default:
		s.status = "Use /mcp [list|login|logout|reconnect] [server]"
		return nil
	}
	var lines []string
	var servers []MCPServer
	var rows []treeRow
	var preferred []string
	for _, server := range control.MCPServers() {
		if server.Name == "" || strings.ContainsFunc(server.Name, unicode.IsControl) {
			continue
		}
		label := safe(server.label())
		lines = append(lines, label)
		servers = append(servers, server)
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
		s.openMCP(servers)
		return nil
	case action == "list":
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
	return s.runMCP(action, name)
}

func (s *screen) runMCP(action, name string) tea.Cmd {
	control, ok := s.model.(mcpControl)
	if !ok {
		s.status = "MCP management unavailable"
		return nil
	}
	cmd := &mcpCommand{control: control, ctx: s.ctx, action: action, name: name}
	return terminalExec(cmd, func(err error) tea.Msg { return mcpResult{name, action, err} })
}

func (s *screen) openMCP(servers []MCPServer) {
	rows := make([]treeRow, 0, len(servers))
	for _, server := range servers {
		rows = append(rows, treeRow{server.Name, oneLine(server.label())})
	}
	p := &treePicker{command: "MCP servers", rows: rows, visible: rows}
	p.selectRow = func(name string) tea.Cmd {
		for _, server := range servers {
			if server.Name == name {
				s.openMCPServer(p, server)
				break
			}
		}
		return nil
	}
	s.picker = p
}

func (s *screen) openMCPServer(parent *treePicker, server MCPServer) {
	title := oneLine(server.Name + "  ·  " + server.Transport + "  ·  " + server.State + "  ·  " + server.Exposure)
	var rows []treeRow
	if server.State == "disabled" {
		rows = append(rows, treeRow{"enable", "Enable  ·  " + server.saveLocation()})
		if server.ProjectOverride {
			rows = append(rows, treeRow{"enable-project", "Enable in this project"})
		}
	} else {
		if server.OAuth && server.State == "needs-auth" {
			rows = append(rows, treeRow{"login", "Sign in"})
		}
		if server.State == "connected" {
			rows = append(rows, treeRow{"tools", fmt.Sprintf("View tools (%d)", server.Tools)})
		}
		rows = append(rows, treeRow{"reconnect", "Reconnect"})
		if server.OAuth && server.State != "needs-auth" {
			rows = append(
				rows,
				treeRow{"login", "Sign in again"},
				treeRow{"logout", "Sign out and remove saved credentials"},
			)
		}
		rows = append(
			rows,
			treeRow{"exposure", "Change tool exposure  ·  " + server.Exposure},
			treeRow{"disable", "Disable  ·  " + server.saveLocation()},
		)
		if server.ProjectOverride {
			rows = append(rows, treeRow{"disable-project", "Disable in this project"})
		}
	}
	p := &treePicker{command: title, previous: parent, rows: rows, visible: rows}
	p.selectRow = func(action string) tea.Cmd {
		switch action {
		case "exposure":
			s.openMCPExposure(p, server)
		case "tools":
			s.openMCPTools(p, server)
		default:
			s.picker = nil
			return s.runMCP(action, server.Name)
		}
		return nil
	}
	s.picker = p
}

func (server MCPServer) saveLocation() string {
	if server.Temporary {
		return "apply to this session"
	}
	if server.InProject {
		return "save to project mcp.json"
	}
	return "save to source mcp.json"
}

func (s *screen) openMCPExposure(parent *treePicker, server MCPServer) {
	rows := []treeRow{
		{"codemode", "codemode  ·  Call from scripts"},
		{"deferred", "deferred  ·  Load with tool_search before direct calls"},
		{"direct", "direct  ·  Declare tools to the model immediately"},
	}
	p := &treePicker{
		command: "Exposure of " + oneLine(server.Name), previous: parent, rows: rows, visible: rows,
		hint: "Enter to " + server.saveLocation() + "   Esc back",
	}
	for i, row := range rows {
		if row.id == server.Exposure {
			p.cursor = i
		}
	}
	p.selectRow = func(mode string) tea.Cmd {
		if mode == server.Exposure {
			s.picker = parent
			return nil
		}
		s.picker = nil
		return s.runMCP("exposure:"+mode, server.Name)
	}
	s.picker = p
}

func (s *screen) openMCPTools(parent *treePicker, server MCPServer) {
	rows := make([]treeRow, 0, len(server.Inventory))
	for _, tool := range server.Inventory {
		description, _, _ := strings.Cut(tool.Description, "\n")
		text := oneLine(tool.Name + "  ·  " + tool.Exposure + "  ·  " + description)
		rows = append(rows, treeRow{tool.Name, text})
	}
	if len(rows) == 0 {
		rows = append(rows, treeRow{"", "The server offers no tools."})
	}
	s.picker = &treePicker{
		command: "Tools of " + oneLine(server.Name), previous: parent, rows: rows, visible: rows,
		hint:      "↑↓ select   Type to filter   Enter or Esc back",
		selectRow: func(string) tea.Cmd { s.picker = parent; return nil },
	}
}

func (s *screen) mcpDone(result mcpResult) {
	switch {
	case result.err != nil:
		s.status = safe(result.err.Error())
	case strings.HasPrefix(result.action, "disable"):
		s.status = "Disabled MCP server " + safe(result.name)
	case strings.HasPrefix(result.action, "exposure:"):
		s.status = "Updated tool exposure for " + safe(result.name)
	case result.action == "logout":
		s.status = "Removed MCP credentials for " + safe(result.name)
	default:
		s.status = "Connected to MCP server " + safe(result.name)
	}
}
