package tui

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/charmbracelet/x/ansi"
)

func customTheme(t *testing.T, transform func(*themeFile)) []byte {
	t.Helper()
	data, err := builtins.ReadFile("dark.json")
	if err != nil {
		t.Fatal(err)
	}
	var theme themeFile
	if err = json.Unmarshal(data, &theme); err != nil {
		t.Fatal(err)
	}
	theme.Name = "mine"
	transform(&theme)
	raw, err := json.Marshal(
		map[string]any{
			"name":       theme.Name,
			"appearance": theme.Appearance,
			"vars":       theme.Vars,
			"colors":     theme.Colors,
			"export":     theme.Export,
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestUserTheme(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "themes"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(
		filepath.Join(dir, "themes", "mine.json"),
		customTheme(
			t,
			func(theme *themeFile) { theme.Vars["a"] = 42; theme.Colors["accent"] = "a"; theme.Colors["text"] = "" },
		),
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
	if ansi.Strip(out) != "bold and code\n```go\n  **literal**\n```" {
		t.Fatal(out)
	}
}
