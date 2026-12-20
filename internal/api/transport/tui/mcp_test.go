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
		{Name: "local", State: "connected", Tools: 1},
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
	s.submit("/mcp", false)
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
