package app

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/api/repository/session"
)

func TestDocumentationPaths(t *testing.T) {
	root, err := filepath.Abs("../../..")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PI_PACKAGE_DIR", root)
	t.Chdir(t.TempDir())
	actual := documentation()
	for _, target := range []string{"README.md", "docs", "examples"} {
		if !strings.Contains(actual, filepath.Join(root, target)) {
			t.Error(actual)
		}
	}
	if err := os.WriteFile("README.md", []byte("project instructions"), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", ".", root + "\n</docs>"} {
		if got := documentationFor(dir); !strings.Contains(got, "github.com/gonnafaraway/pi-go/blob/main/README.md") {
			t.Fatalf("untrusted docs in %q: %s", dir, got)
		}
	}
}

func TestBundledNotesExtension(t *testing.T) {
	dir := t.TempDir()
	example, err := filepath.Abs("../../../examples/extensions/notes.ts")
	if err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	path := filepath.Join(dir, "chat.jsonl")
	input, err := os.CreateTemp(dir, "input")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = input.Close() }()
	for _, step := range []struct{ command, want string }{
		{"/note", "No notes on this branch"},
		{"/note Выполнить тесты", "Note saved"},
		{"/note", "Выполнить тесты"},
	} {
		args := []string{
			"--offline",
			"--agent-dir",
			dir,
			"--no-mcp",
			"--no-approve",
			"--provider",
			"ollama",
			"--session",
			path,
			"-e",
			example,
			"-p",
			step.command,
		}
		var out bytes.Buffer
		if err := Run(
			t.Context(),
			args,
			input,
			&out,
			io.Discard,
		); err != nil ||
			!strings.Contains(out.String(), step.want) {
			t.Fatal(step.command, out.String(), err)
		}
	}
	log, err := session.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(log.History()) != 0 {
		t.Fatal("note became a model message")
	}
}
