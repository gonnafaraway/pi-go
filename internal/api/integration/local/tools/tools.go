// Package tools provides local coding tools. Shell access is unrestricted when enabled.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type schema = map[string]any

func fields(required []string, optional ...string) schema {
	props := schema{}
	for _, name := range append(slices.Clone(required), optional...) {
		kind := "string"
		switch name {
		case "offset", "limit", "timeout", "context":
			kind = "integer"
		case "literal", "ignoreCase":
			kind = "boolean"
		case "edits":
			props[name] = schema{"type": "array", "minItems": 1, "items": fields([]string{"oldText", "newText"})}
			continue
		}
		props[name] = schema{"type": kind}
	}
	return schema{"type": "object", "properties": props, "required": required}
}

type Set struct{ defs []agent.Tool }

func New(names, exclude string) (Set, error) {
	all := map[string]agent.Tool{
		"read":       {Name: "read", Description: "Read a text file. Offset starts at line 1. Limit counts lines.", Parameters: fields([]string{"path"}, "offset", "limit")},
		"write":      {Name: "write", Description: "Create or overwrite a text file, creating parent directories.", Parameters: fields([]string{"path", "content"})},
		"edit":       {Name: "edit", Description: "Apply exact, unique, non-overlapping replacements against the original text.", Parameters: fields([]string{"path", "edits"})},
		"bash":       {Name: "bash", Description: "Execute a bash command. Optional timeout in seconds.", Parameters: fields([]string{"command"}, "timeout")},
		"powershell": {Name: "powershell", Description: "Run a PowerShell command with optional timeout in seconds.", Parameters: fields([]string{"command"}, "timeout")},
		"ls":         {Name: "ls", Description: "List a directory.", Parameters: fields([]string{}, "path", "limit")},
		"find":       {Name: "find", Description: "Find files by glob, including ** for nested directories.", Parameters: fields([]string{"pattern"}, "path", "limit")},
		"grep":       {Name: "grep", Description: "Search file contents using a Go regular expression or literal text.", Parameters: fields([]string{"pattern"}, "path", "glob", "limit", "literal", "ignoreCase", "context")},
	}
	var set Set
	seen := map[string]bool{}
	for index, list := range []string{exclude, names} {
		for _, name := range strings.Split(list, ",") {
			name = strings.TrimSpace(name)
			if name == "" || seen[name] {
				continue
			}
			def, ok := all[name]
			if !ok {
				return Set{}, fmt.Errorf("unknown tool %q", name)
			}
			seen[name] = true
			if index == 1 {
				set.defs = append(set.defs, def)
			}
		}
	}
	return set, nil
}
func (s Set) Definitions() []agent.Tool { return s.defs }

type args struct {
	Path, Pattern, Glob, Command    string
	Content                         *string
	Offset, Limit, Context, Timeout int
	Literal, IgnoreCase             bool
	Edits                           []change
	change
}

func (s Set) Execute(ctx context.Context, name string, data json.RawMessage) (string, error) {
	if err := ctx.Err(); err != nil {
		return "", err
	}
	if !slices.ContainsFunc(s.defs, func(t agent.Tool) bool { return t.Name == name }) {
		return "", fmt.Errorf("tool %q disabled", name)
	}
	var a args
	if err := json.Unmarshal(data, &a); err != nil {
		return "", err
	}
	if strings.HasPrefix(a.Path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		a.Path = filepath.Join(home, a.Path[2:])
	}
	if a.Offset < 0 || a.Limit < 0 || a.Timeout < 0 || a.Timeout > 86400 || a.Context < 0 || a.Context > 1000 {
		return "", errors.New("invalid numeric argument")
	}
	switch name {
	case "bash", "powershell":
		return shell(ctx, name, a)
	case "ls", "find", "grep":
		return search(ctx, name, a)
	case "read":
		return read(a)
	case "write":
		if a.Content == nil {
			return "", errors.New("missing content")
		}
		if err := os.MkdirAll(filepath.Dir(a.Path), 0755); err != nil {
			return "", err
		}
		return save(a.Path, []byte(*a.Content))
	default:
		return edit(a)
	}
}

const maxBytes = 50 * 1024

type output struct{ data []byte }

func (w *output) Write(p []byte) (int, error) {
	w.data = append(w.data, p[:min(len(p), maxBytes+1-len(w.data))]...)
	return len(p), nil
}
func (w *output) String() string {
	if len(w.data) > maxBytes {
		return strings.ToValidUTF8(string(w.data[:maxBytes]), "") + "\n[output truncated]"
	}
	return strings.ToValidUTF8(string(w.data), "�")
}

func shell(ctx context.Context, name string, a args) (string, error) {
	if a.Command == "" {
		return "", errors.New("missing command")
	}
	if a.Timeout == 0 {
		a.Timeout = 120
	}
	ctx, cancel := context.WithTimeout(ctx, time.Duration(a.Timeout)*time.Second)
	defer cancel()
	argv := []string{"-c", a.Command}
	if name == "powershell" {
		name = "pwsh"
		if _, err := exec.LookPath(name); err != nil && runtime.GOOS == "windows" {
			name = "powershell.exe"
		}
		argv = []string{"-NoProfile", "-NonInteractive", "-Command", a.Command}
	}
	cmd := exec.CommandContext(ctx, name, argv...)
	cmd.WaitDelay = time.Second
	var out output
	cmd.Stdout = &out
	cmd.Stderr = &out
	err := cmd.Run()
	if ctx.Err() != nil {
		return "", ctx.Err()
	}
	if err != nil {
		return "", fmt.Errorf("%w: %s", err, out.String())
	}
	return out.String(), nil
}

func read(a args) (string, error) {
	data, err := os.ReadFile(a.Path)
	if err != nil {
		return "", err
	}
	if !utf8.Valid(data) {
		return "", errors.New("expected UTF-8 text")
	}
	lines := strings.Split(string(data), "\n")
	start := max(1, a.Offset) - 1
	if start >= len(lines) {
		return "", fmt.Errorf("offset exceeds %d lines", len(lines))
	}
	if a.Limit == 0 {
		a.Limit = 2000
	}
	end := start + min(a.Limit, len(lines)-start)
	var out output
	for i := start; i < end; i++ {
		if i > start {
			_, _ = out.Write([]byte("\n"))
		}
		_, _ = out.Write([]byte(lines[i]))
		if len(out.data) > maxBytes {
			break
		}
	}
	if end < len(lines) {
		return fmt.Sprintf("%s\n[continue at offset %d]", out.String(), end+1), nil
	}
	return out.String(), nil
}
