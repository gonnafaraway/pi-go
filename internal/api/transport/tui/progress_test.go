package tui

import (
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func TestToolProgressStatus(t *testing.T) {
	s := queuedScreen(t)
	s.width = 32
	update := agent.ToolUpdate{Content: agent.Text("2/3\n\x1b[31mReading a very long file name")}
	s.event(agent.Event{Type: "tool_execution_update", ToolName: "index", PartialResult: &update})
	if !strings.Contains(s.status, "2/3") || strings.ContainsAny(s.status, "\n\x1b") ||
		ansi.StringWidth(s.status) > s.width {
		t.Fatal(s.status)
	}
}
