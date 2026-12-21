package editor

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestEditorProcess(t *testing.T) {
	if os.Getenv("PI_GO_EDITOR_TEST") != "1" {
		return
	}
	path := os.Args[len(os.Args)-1]
	if filepath.Base(path) != "prompt.md" {
		os.Exit(2)
	}
	data, err := os.ReadFile(path)
	if err != nil || string(data) != "draft" {
		os.Exit(3)
	}
	if os.WriteFile(path, []byte("\ufeffГотово\r\nстрока 2\r\n"), 0o600) != nil {
		os.Exit(4)
	}
	if os.Getenv("PI_GO_EDITOR_FAIL") == "1" {
		os.Exit(5)
	}
	os.Exit(0)
}

func TestDraftRoundTrip(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	for _, key := range []string{"TMPDIR", "TEMP", "TMP"} {
		t.Setenv(key, dir)
	}
	t.Setenv("PI_GO_EDITOR_TEST", "1")
	t.Setenv("VISUAL", `"`+exe+`" -test.run=^TestEditorProcess$ --`)
	t.Setenv("EDITOR", "other-unavailable")
	for _, fail := range []string{"0", "1"} {
		t.Setenv("PI_GO_EDITOR_FAIL", fail)
		cmd, err := New(t.Context(), "", "draft")
		if err != nil {
			t.Fatal(err)
		}
		err = cmd.Run()
		if fail == "1" {
			if err == nil || cmd.Text() != "draft" {
				t.Fatal("failed editor changed draft")
			}
		} else if err != nil || cmd.Text() != "Готово\nстрока 2" {
			t.Fatal(err, cmd.Text())
		}
		files, err := os.ReadDir(dir)
		if err != nil || len(files) != 0 {
			t.Fatal("temporary prompt remained", files, err)
		}
	}
}

func TestEditorArguments(t *testing.T) {
	cmd, err := New(t.Context(), `"C:\Program Files\Sample\edit.exe" --wait 'two words' "$HOME"`, "")
	if err != nil ||
		!slices.Equal(cmd.args, []string{`C:\Program Files\Sample\edit.exe`, "--wait", "two words", "$HOME"}) {
		t.Fatal(err, cmd)
	}
	if _, err = New(t.Context(), `"unfinished`, ""); err == nil {
		t.Fatal("accepted unfinished quote")
	}
}
