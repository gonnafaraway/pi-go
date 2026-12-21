package tools

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestBashCommandTransport(t *testing.T) {
	s, err := New("bash", "")
	if err != nil {
		t.Fatal(err)
	}
	s = s.WithShell("", "export PI_TEST_PREFIX='два слова'")
	script := "# " + strings.Repeat(
		"x",
		13000,
	) + "\n" + `printf '%s|%s|%s' "$PI_TEST_PREFIX" "${PI_BASH_COMMAND-unset}" 'a "quoted" $word'`
	result, err := s.Bash(t.Context(), script)
	if err != nil || result.Output != `два слова|unset|a "quoted" $word` {
		t.Fatal(result, err)
	}
	if _, err = s.WithShell(filepath.Join(t.TempDir(), "missing"), "").Bash(t.Context(), "echo oops"); err == nil {
		t.Fatal("missing custom shell fell back")
	}
}
