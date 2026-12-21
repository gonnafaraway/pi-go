package acceptance_test

import (
	"bytes"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/gonnafaraway/pi-go/internal/app"
	"github.com/gonnafaraway/pi-go/internal/repository/session"
)

func TestBundledNotesExtension(t *testing.T) {
	dir := t.TempDir()
	example, err := filepath.Abs("../../examples/extensions/notes.ts")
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
		if err := app.Run(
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
