package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/packages"
)

func TestExtensionNotesOnlyOnNewScreen(t *testing.T) {
	s := queuedScreen(t)
	dir := t.TempDir()
	s.options.AgentDir = dir
	s.options.ExtensionPackages = []packages.ExtensionPackage{{Root: dir, Source: "sample", Scope: "user"}}
	put := func(path, text string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, path), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	put("package.json", `{"version":"1.0.0"}`)
	put("CHANGELOG.md", "## 1.0.0\nold")
	s.showExtensionUpdates()
	put("package.json", `{"version":"2.0.0"}`)
	put("CHANGELOG.md", "## 2.0.0\nnews\x1b]2;ignored\x07")
	s.options.Resume = true
	s.showExtensionUpdates()
	if s.transcript.Len() != 0 {
		t.Fatal(s.transcript.String())
	}
	s.options.Resume = false
	s.showExtensionUpdates()
	output := s.transcript.String()
	if !strings.Contains(output, "Extension Updates") || !strings.Contains(output, "news") ||
		strings.Contains(output, "\x1b]2;") {
		t.Fatal(output)
	}
	s.openSettings()
	s.updateSetting("collapseChangelog")
	put("package.json", `{"version":"2.1.0"}`)
	put("CHANGELOG.md", "## [2.1.0]\nhidden")
	s.showExtensionUpdates()
	output = s.transcript.String()
	if !strings.Contains(output, "Updated sample to v2.1.0.") || strings.Contains(output, "hidden") {
		t.Fatal(output)
	}
}
