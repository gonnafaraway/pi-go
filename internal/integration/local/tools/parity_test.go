package tools

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestMixedEndings(t *testing.T) {
	file := filepath.Join(t.TempDir(), "mixed.txt")
	original := "\ufeffstart\n“hello” — 世界  \r\nnext\r\nend\n"
	if err := os.WriteFile(file, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	replacement := "updated\nline"
	_, err := edit(args{Path: file, Edits: []change{{OldText: `"hello" - 世界`, NewText: &replacement}}})
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(file)
	if err != nil || string(data) != "\ufeffstart\nupdated\r\nline  \r\nnext\r\nend\n" {
		t.Fatalf("unexpected edit %q %v", data, err)
	}
}

func TestReadContinuation(t *testing.T) {
	file := filepath.Join(t.TempDir(), "lines.txt")
	content := strings.Repeat("x", maxBytes-3) + "\nsecond\nthird"
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	first, err := read(args{Path: file})
	if err != nil || !strings.HasSuffix(first, "[continue at offset 2]") {
		t.Fatalf("offset: %v", err)
	}
	second, err := read(args{Path: file, Offset: 2})
	if err != nil || second != "second\nthird" {
		t.Fatal(second, err)
	}
}

func TestShellTail(t *testing.T) {
	t.Setenv("TMPDIR", t.TempDir())
	t.Setenv("TMP", t.TempDir())
	var w shellOutput
	text := strings.Repeat("long line\n", 7000) + "final error"
	_, _ = w.Write([]byte(text))
	w.close()
	if w.file == nil || !strings.Contains(w.String(), "final error") {
		t.Fatal("missing output tail")
	}
	data, err := os.ReadFile(w.file.Name())
	if err != nil || string(data) != text {
		t.Fatal("missing full output", err)
	}
}

func TestIgnore(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("requires git")
	}
	t.Chdir(t.TempDir())
	if err := exec.Command("git", "init", "-q").Run(); err != nil {
		t.Fatal(err)
	}
	for name, data := range map[string]string{".gitignore": "ignored.txt\n", "ignored.txt": "test", "visible.txt": "test"} {
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	got, err := search(t.Context(), "find", args{Pattern: "*.txt"})
	if err != nil || strings.TrimSpace(got) != "visible.txt" {
		t.Fatal(got, err)
	}
}
