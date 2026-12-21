package tui

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/x/ansi"

	"github.com/gonnafaraway/pi-go/internal/api/env"
	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
	"github.com/gonnafaraway/pi-go/internal/api/usecase/chat"
)

func TestDisplaySettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PI_HARDWARE_CURSOR", "0")
	t.Setenv("PI_HYPERLINKS", "0")
	settings := `{
 "showHardwareCursor":true,"editorPaddingX":7,"outputPad":0,"fullscreenWheelScrollLines":102,
 "terminal":{"hyperlinks":true},"markdown":{"codeBlockIndent":"| ","showLinkUrls":false}
}`
	if err := os.WriteFile(filepath.Join(dir, "settings.json"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	o, err := env.Parse([]string{"--agent-dir", dir, "--no-approve", "--model", "openai/chat-latest"}, io.Discard)
	if err != nil {
		t.Fatal(err)
	}
	log := new(session.Log)
	s := newScreen(t.Context(), o, chat.New(echo{}, echo{}, log, nil), log, nil)
	s.extensions.widgets = map[string]extensionWidget{"status": {lines: []string{"first", "second"}}}
	s.resize(40, 20)
	s.editor.Focus()
	s.editor.SetValue("hello")
	cursor := s.View().Cursor
	editor := s.editor.Cursor()
	if cursor == nil || editor == nil || cursor.X != editor.X+3 || cursor.Y != editor.Y+s.view.Height()+4 ||
		s.view.MouseWheelDelta != 100 || s.view.Width() != 40 {
		t.Fatal(cursor, editor, s.options.Display)
	}
	s.searching = true
	if s.View().Cursor != nil {
		t.Error("cursor over search")
	}
	code := s.markdown("```go\none\ntwo\n```")
	if !strings.Contains(ansi.Strip(code), "| one\n| two") {
		t.Fatal(code)
	}
	result := s.markdown("[Pi](https://example.org/pi)")
	if ansi.Strip(result) != "Pi" || !strings.Contains(result, ansi.SetHyperlink("https://example.org/pi")) ||
		!strings.Contains(result, ansi.ResetHyperlink()) {
		t.Fatalf("%q", result)
	}
	s.options.Display.ShowLinkURLs = true
	if got := ansi.Strip(s.markdown("[Pi](https://example.org/pi)")); got != "Pi (https://example.org/pi)" {
		t.Fatal(got)
	}
}

func TestTerminalLinks(t *testing.T) {
	t.Setenv("PI_HYPERLINKS", "")
	t.Setenv("TERM_PROGRAM", "kitty")
	t.Setenv("TERM", "xterm-256color")
	t.Setenv("TMUX", "")
	if !terminalLinks(nil) {
		t.Error("undetected Kitty")
	}
	t.Setenv("TMUX", "test")
	if terminalLinks(nil) {
		t.Error("assumed terminal capability inside tmux")
	}
	t.Setenv("PI_HYPERLINKS", "1")
	if !terminalLinks(nil) {
		t.Error("ignored explicit override")
	}
	for _, target := range []string{"javascript:alert(1)", "data:text/html,test", "https://bad\x1b]52;", "/local/path", "https://bad\nline", "ssh://example.org"} {
		if linkTarget(target) {
			t.Errorf("accepted %q", target)
		}
	}
	s := screen{links: true}
	for _, input := range []string{"<hello@example.org>", "https://example.org", "[file](file:///tmp/test.go)"} {
		if got := s.markdown(input); !strings.Contains(got, "\x1b]8;") || strings.Contains(ansi.Strip(got), " (") {
			t.Errorf("%s => %q", input, got)
		}
	}
}

func TestDisplayDefaults(t *testing.T) {
	t.Setenv("PI_HARDWARE_CURSOR", "1")
	o, err := env.Parse(
		[]string{"--agent-dir", t.TempDir(), "--no-approve", "--model", "openai/chat-latest"},
		io.Discard,
	)
	if err != nil {
		t.Fatal(err)
	}
	d := o.Display
	if d.CodeIndent != "  " || !d.HardwareCursor || d.OutputPadding != 1 || d.EditorPadding != 0 || d.WheelLines != 0 ||
		d.Hyperlinks != nil || d.Scrollbar != "auto" || d.ExitOutput != "transcript" || !d.CopyOnSelect || d.TerminalProgress {
		t.Fatal(d)
	}
}
