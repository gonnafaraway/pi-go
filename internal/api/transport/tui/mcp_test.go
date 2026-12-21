package tui

import (
	"context"
	"io"
	"os"
	"strings"
	"testing"

	tea "charm.land/bubbletea/v2"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

type testMCP struct {
	pickerModels
	called string
}

func (m *testMCP) MCPServers() []MCPServer {
	return []MCPServer{
		{Name: "docs", State: "needs-auth", OAuth: true},
		{Name: "notes", State: "connected", Tools: 3, OAuth: true},
		{
			Name: "local", State: "connected", Tools: 1, Transport: "stdio", Exposure: "codemode",
			Inventory: []MCPTool{{Name: "inspect", Exposure: "direct", Description: "Read files\x1b[2J\nsecond line"}},
		},
		{Name: "disabled", State: "disabled", OAuth: true},
	}
}

func (m *testMCP) ManageMCP(_ context.Context, action, name string, _ *os.File, _ io.Writer) error {
	m.called = action + " " + name
	return nil
}

func TestMCPCommands(t *testing.T) {
	log := new(session.Log)
	control := new(testMCP)
	s := newScreen(t.Context(), env.Options{}, chat.New(echo{}, echo{}, log, nil), log, control)
	s.submit("/mcp list", false)
	if !strings.Contains(s.transcript.String(), "/mcp login docs") ||
		!strings.Contains(s.transcript.String(), "3 tools") {
		t.Fatal(s.transcript.String())
	}
	if cmd := s.submit("/mcp login", false); cmd == nil || s.picker != nil {
		t.Fatal("expected the only pending sign-in")
	}
	if cmd := s.submit("/mcp logout", false); cmd != nil || s.picker == nil || len(s.picker.visible) != 2 {
		t.Fatal("expected only enabled OAuth servers")
	}
	s.Update(tea.PasteMsg{Content: "NOTES"})
	_, cmd := s.Update(tea.KeyPressMsg{Code: tea.KeyEnter})
	if cmd == nil || s.picker != nil || control.called != "" {
		t.Fatal("action should be deferred until terminal release")
	}
	run := mcpCommand{control: control, ctx: s.ctx, action: "logout", name: "notes"}
	run.SetStdout(io.Discard)
	if err := run.Run(); err != nil || control.called != "logout notes" {
		t.Fatal(err, control.called)
	}
	s.Update(mcpResult{name: "notes", action: "logout"})
	if !strings.Contains(s.status, "notes") {
		t.Fatal(s.status)
	}
	if cmd := s.submit("/mcp reconnect local", false); cmd == nil {
		t.Fatal("missing reconnect command")
	}
	for _, text := range []string{"/mcp login local", "/mcp reconnect disabled", "/mcp login docs private", "/mcp\nprivate"} {
		if cmd := s.submit(text, false); cmd != nil || strings.Contains(s.status, "private") {
			t.Fatal("accepted invalid command")
		}
	}
	s.cancel = func() {}
	s.submit("/mcp login docs", false)
	if len(s.history) != 0 || len(s.queue.Next(false)) != 0 || len(s.chat.History()) != 0 {
		t.Fatal("MCP control leaked into model input")
	}
}

func TestMCPServerAndToolPicker(t *testing.T) {
	log := new(session.Log)
	control := new(testMCP)
	s := newScreen(t.Context(), env.Options{}, chat.New(echo{}, echo{}, log, nil), log, control)
	key := func(k rune) tea.Cmd {
		_, cmd := s.Update(tea.KeyPressMsg{Code: k})
		return cmd
	}
	s.submit("/mcp", false)
	list := s.picker
	if list == nil || len(list.visible) != 4 {
		t.Fatal(list)
	}
	s.Update(tea.PasteMsg{Content: "local"})
	key(tea.KeyEnter)
	server := s.picker
	if server == nil || len(server.visible) != 4 || server.visible[0].id != "tools" ||
		!strings.Contains(server.command, "stdio") {
		t.Fatal(server)
	}
	key(tea.KeyEnter)
	if p := s.picker; p == nil || len(p.visible) != 1 || !strings.Contains(p.visible[0].text, "inspect") ||
		!strings.Contains(
			p.visible[0].text,
			"direct",
		) || strings.ContainsAny(p.visible[0].text, "\n\x1b") || strings.Contains(p.visible[0].text, "second line") {
		t.Fatal(p)
	}
	key(tea.KeyEsc)
	if s.picker != server {
		t.Fatal("lost server selection")
	}
	key(tea.KeyEsc)
	if s.picker != list || len(list.visible) != 1 || list.query != "local" {
		t.Fatal("lost server filter")
	}
	key(tea.KeyEsc)
	if s.picker != nil || len(s.history) != 0 || len(s.chat.History()) != 0 || control.called != "" {
		t.Fatal("menu caused an action")
	}
	s.submit("/mcp", false)
	key(tea.KeyEnter)
	if s.picker == nil || s.picker.visible[0].id != "login" {
		t.Fatal("missing sign-in")
	}
	if cmd := key(tea.KeyEnter); cmd == nil || s.picker != nil || control.called != "" {
		t.Fatal("expected deferred sign-in")
	}
}

func TestMCPExposureSelection(t *testing.T) {
	log := new(session.Log)
	control := new(testMCP)
	s := newScreen(t.Context(), env.Options{}, chat.New(echo{}, echo{}, log, nil), log, control)
	s.submit("/mcp", false)
	root := s.picker
	server := MCPServer{Name: "docs", State: "connected", Exposure: "deferred", ProjectOverride: true}
	s.openMCPServer(root, server)
	actions := s.picker
	if actions.visible[len(actions.visible)-1].id != "disable-project" {
		t.Fatal(actions)
	}
	actions.selectRow("exposure")
	p := s.picker
	if p.visible[p.cursor].id != "deferred" || len(p.visible) != 3 {
		t.Fatal(p)
	}
	if p.selectRow("deferred") != nil || s.picker != actions {
		t.Fatal("unchanged exposure should return to server menu")
	}
	actions.selectRow("exposure")
	if s.picker.selectRow("direct") == nil || s.picker != nil || control.called != "" {
		t.Fatal("expected deferred update")
	}
	server.State = "disabled"
	s.openMCPServer(root, server)
	if len(s.picker.visible) != 2 || s.picker.visible[0].id != "enable" || s.picker.visible[1].id != "enable-project" {
		t.Fatal(s.picker)
	}
}

type connectingMCP struct {
	testMCP
	ready bool
}

func (m *connectingMCP) MCPServers() []MCPServer {
	row := MCPServer{Name: "docs", State: "connecting"}
	if m.ready {
		row.State = "connected"
		row.Tools = 1
	}
	return []MCPServer{row}
}

func (m *connectingMCP) PollMCP() (bool, bool) {
	m.ready = true
	return true, false
}

func TestMCPBackgroundInventory(t *testing.T) {
	s := queuedScreen(t)
	control := new(connectingMCP)
	s.model = control
	s.openMCP(control.MCPServers())
	if s.watchMCP() == nil {
		t.Fatal("missing startup timer")
	}
	first := mcpPoll(s.mcpRevision)
	if s.publishMCP(first) == nil || control.ready {
		t.Fatal("published during active turn")
	}
	s.cancel = nil
	s.publishMCP(first)
	if control.ready {
		t.Fatal("stale poll crossed a revision")
	}
	if s.publishMCP(mcpPoll(s.mcpRevision)) != nil || !control.ready ||
		!strings.Contains(s.picker.rows[0].text, "1 tool") {
		t.Fatal("idle poll did not refresh the open inventory", s.picker.rows)
	}
}
