package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestBuiltinCommands(t *testing.T) {
	// packages/coding-agent/src/core/slash-commands.ts at b26feb7
	expected := strings.Fields(
		"settings model tree thinking scoped-models export import share bug copy name session changelog hotkeys fork clone trust login logout new compact resume reload quit",
	)
	names := builtinNames()
	help := commandHelp()
	for _, name := range expected {
		if !slices.Contains(names, name) || !strings.Contains(help, "/"+name) {
			t.Errorf("missing /%s", name)
		}
	}
	slices.Sort(names)
	if len(slices.Compact(names)) != len(names) {
		t.Error("duplicate built-in commands")
	}
}

func TestLocalReports(t *testing.T) {
	s := queuedScreen(t)
	s.cancel = nil
	s.options.AgentDir = t.TempDir()
	for _, cmd := range []string{"/help", "/changelog", "/bug long lines"} {
		if _, ok := s.command(cmd); !ok || s.status != "" {
			t.Fatalf("%s: %s", cmd, s.status)
		}
	}
	files, err := os.ReadDir(filepath.Join(s.options.AgentDir, "bug-reports"))
	if err != nil || len(files) != 1 || !strings.HasSuffix(files[0].Name(), ".zip") {
		t.Fatal(files, err)
	}
	if !strings.Contains(s.transcript.String(), "Transcript excluded") ||
		!strings.Contains(s.transcript.String(), "Recent changes") {
		t.Fatal(s.transcript.String())
	}
}
