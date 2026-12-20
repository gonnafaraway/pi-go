// Package tools provides local coding tools. Shell access is unrestricted when enabled.
package tools

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/service/attachment"
	"github.com/gonnafaraway/pi-go/internal/processgroup"
)

type schema = map[string]any

func fields(required []string, optional ...string) schema {
	props := schema{}
	for _, name := range append(slices.Clone(required), optional...) {
		kind := "string"
		switch name {
		case "timeout":
			kind = "number"
		case "offset", "limit", "context":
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

type Set struct {
	images            *attachment.Policy
	defs              []agent.Tool
	shellPath, prefix string
}

func (s Set) WithImagePolicy(images *attachment.Policy) Set {
	s.images = images
	return s
}

func (s Set) WithShell(path, prefix string) Set { s.shellPath = path; s.prefix = prefix; return s }

func builtins() map[string]agent.Tool {
	return map[string]agent.Tool{
		"read": {
			Name:        "read",
			Description: "Read a text file or an image. Offset starts at line 1. Limit counts lines.",
			Parameters:  fields([]string{"path"}, "offset", "limit"),
		},
		"write": {
			Name:        "write",
			Description: "Create or overwrite a text file, creating parent directories.",
			Parameters:  fields([]string{"path", "content"}),
		},
		"edit": {
			Name:        "edit",
			Description: "Apply exact, unique, non-overlapping replacements against the original text.",
			Parameters:  fields([]string{"path", "edits"}),
		},
		"bash": {
			Name:        "bash",
			Description: "Execute a bash command. Optional timeout in seconds.",
			Parameters:  fields([]string{"command"}, "timeout"),
		},
		"powershell": {
			Name:        "powershell",
			Description: "Run a PowerShell command with optional timeout in seconds.",
			Parameters:  fields([]string{"command"}, "timeout"),
		},
		"ls": {Name: "ls", Description: "List a directory.", Parameters: fields([]string{}, "path", "limit")},
		"find": {
			Name:        "find",
			Description: "Find files by glob, including ** for nested directories.",
			Parameters:  fields([]string{"pattern"}, "path", "limit"),
		},
		"grep": {
			Name:        "grep",
			Description: "Search file contents using a Go regular expression or literal text.",
			Parameters:  fields([]string{"pattern"}, "path", "glob", "limit", "literal", "ignoreCase", "context"),
		},
	}
}

func Select(patterns, exclude []string) (Set, error) {
	available := slices.Sorted(maps.Keys(builtins()))
	var selected []string
	for _, pattern := range patterns {
		for _, name := range available {
			if agent.MatchTool([]string{pattern}, name) && !agent.MatchTool(exclude, name) {
				selected = append(selected, name)
			}
		}
	}
	return New(strings.Join(selected, ","), "")
}

func New(names, exclude string) (Set, error) {
	all := builtins()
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
	Path, Pattern, Glob, Command string
	Content                      *string
	Offset, Limit, Context       int
	Timeout                      *float64
	Literal, IgnoreCase          bool
	Edits                        []change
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
	if a.Offset < 0 || a.Limit < 0 || a.Context < 0 || a.Context > 1000 {
		return "", errors.New("invalid numeric argument")
	}
	switch name {
	case "bash", "powershell":
		return s.shell(ctx, name, a)
	case "ls", "find", "grep":
		return search(ctx, name, a)
	case "read":
		return read(a)
	case "write":
		if a.Content == nil {
			return "", errors.New("missing content")
		}
		if err := os.MkdirAll(filepath.Dir(a.Path), 0o755); err != nil {
			return "", err
		}
		return save(a.Path, []byte(*a.Content))
	default:
		return edit(a)
	}
}

const maxBytes = 50 * 1024

type output struct {
	data               []byte
	limited, longLines bool
}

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

func (s Set) shell(ctx context.Context, name string, a args) (string, error) {
	result, err := s.runShell(ctx, name, a, nil)
	if err != nil {
		return "", err
	}
	if result.Cancelled {
		return "", context.Canceled
	}
	if result.ExitCode != nil && *result.ExitCode != 0 {
		return "", fmt.Errorf("exit status %d: %s", *result.ExitCode, result.Output)
	}
	return result.Output, nil
}

type ShellResult = agent.ShellResult

// Shell uses only a shell explicitly present in the active tool set.
func (s Set) Shell(ctx context.Context, command string) (ShellResult, error) {
	for _, def := range s.defs {
		if def.Name == "bash" || def.Name == "powershell" {
			return s.runShell(ctx, def.Name, args{Command: command}, nil)
		}
	}
	return ShellResult{}, errors.New("shell disabled")
}

func (s Set) Bash(ctx context.Context, command string) (ShellResult, error) {
	return s.StreamBash(ctx, command, nil)
}

// StreamBash publishes combined stdout and stderr while retaining the
// bounded result and overflow file used by non-streaming callers.
func (s Set) StreamBash(ctx context.Context, command string, emit func(string)) (ShellResult, error) {
	if !slices.ContainsFunc(s.defs, func(t agent.Tool) bool { return t.Name == "bash" }) {
		return ShellResult{}, errors.New("bash disabled")
	}
	return s.runShell(ctx, "bash", args{Command: command}, emit)
}

func (s Set) runShell(ctx context.Context, name string, a args, emit func(string)) (ShellResult, error) {
	if a.Command == "" {
		return ShellResult{}, errors.New("missing command")
	}
	timeout, err := processgroup.Timeout(a.Timeout)
	if err != nil {
		return ShellResult{}, err
	}
	if timeout > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, timeout)
		defer cancel()
	}
	cmd, err := s.shellCommand(name, a.Command)
	if err != nil {
		return ShellResult{}, err
	}
	cmd.Env = shellEnvironment(cmd.Environ(), agent.ShellContextFrom(ctx))
	cmd.WaitDelay = time.Second
	var out shellOutput
	defer out.close()
	cmd.Stdout = out.stream(emit)
	cmd.Stderr = cmd.Stdout
	err = processgroup.Run(ctx, cmd)
	if errors.Is(err, context.DeadlineExceeded) {
		return ShellResult{}, fmt.Errorf("command timed out after %s: %w", timeout, err)
	}
	result := ShellResult{Output: out.String(), Truncated: out.truncated, Cancelled: ctx.Err() != nil}
	if out.err != nil {
		result.FullOutputError = out.err.Error()
	} else if out.file != nil {
		result.FullOutputPath = out.file.Name()
	}
	if result.Cancelled {
		return result, nil
	}
	var exit *exec.ExitError
	if err != nil && !errors.As(err, &exit) {
		return ShellResult{}, err
	}
	code := cmd.ProcessState.ExitCode()
	result.ExitCode = &code
	return result, nil
}
