// Package editor hands a draft to a local editor without invoking a shell.
package editor

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

type Command struct {
	ctx            context.Context
	args           []string
	stdin          io.Reader
	stdout, stderr io.Writer
	text           string
}

func New(ctx context.Context, configured, draft string) (*Command, error) {
	command := strings.TrimSpace(configured)
	for _, key := range []string{"VISUAL", "EDITOR"} {
		if command == "" {
			command = strings.TrimSpace(os.Getenv(key))
		}
	}
	if command == "" {
		command = "nano"
		if runtime.GOOS == "windows" {
			command = "notepad"
		}
	}
	args, err := split(command)
	if err != nil {
		return nil, err
	}
	return &Command{ctx: ctx, args: args, text: draft}, nil
}

// Accept quoted file names and arguments. Backslashes are literal so Windows
// paths work with the same configuration as Unix paths.
func split(command string) ([]string, error) {
	var args []string
	var word strings.Builder
	var quote rune
	var started bool
	for _, r := range command {
		switch {
		case r == 0 || r == '\r' || r == '\n':
			return nil, errors.New("invalid editor command")
		case quote != 0:
			if r == quote {
				quote = 0
			} else {
				word.WriteRune(r)
			}
		case r == '"' || r == '\'':
			quote = r
			started = true
		case unicode.IsSpace(r):
			if started {
				args = append(args, word.String())
				word.Reset()
				started = false
			}
		default:
			word.WriteRune(r)
			started = true
		}
	}
	if started {
		args = append(args, word.String())
	}
	if quote != 0 || len(args) == 0 || args[0] == "" {
		return nil, errors.New("invalid editor command")
	}
	return args, nil
}

func (c *Command) SetStdin(r io.Reader)  { c.stdin = r }
func (c *Command) SetStdout(w io.Writer) { c.stdout = w }
func (c *Command) SetStderr(w io.Writer) { c.stderr = w }
func (c *Command) Text() string          { return c.text }

func (c *Command) Run() error {
	dir, err := os.MkdirTemp("", "pi-editor-*")
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(dir) }()
	path := filepath.Join(dir, "prompt.md")
	if err = os.WriteFile(path, []byte(c.text), 0o600); err != nil {
		return err
	}
	child := exec.CommandContext(c.ctx, c.args[0], append(c.args[1:], path)...)
	child.Stdin, child.Stdout, child.Stderr = c.stdin, c.stdout, c.stderr
	if err = child.Run(); err != nil {
		return fmt.Errorf("external editor: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	data, err := root.ReadFile("prompt.md")
	if err != nil {
		return err
	}
	text := strings.TrimPrefix(string(data), "\ufeff")
	text = strings.ReplaceAll(text, "\r\n", "\n")
	c.text = strings.TrimSuffix(text, "\n")
	return nil
}
