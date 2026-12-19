package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestUserTheme(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "themes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "themes", "mine.json"),
		[]byte(`{"name":"mine","vars":{"a":42},"colors":{"accent":"a","text":""}}`),
		0o600,
	); err != nil {
		t.Fatal(err)
	}
	p, err := loadPalette(dir, "mine", true)
	if err != nil || p["accent"] != "42" {
		t.Fatal(p, err)
	}
	if _, err = loadPalette(dir, "..\\outside", false); err == nil {
		t.Fatal("accepted unsafe name")
	}
	out := p.markdown("**bold** and `code`\n```go\n**literal**\n```")
	if !strings.Contains(out, "**literal**") || strings.Contains(out, "**bold**") {
		t.Fatal(out)
	}
}
