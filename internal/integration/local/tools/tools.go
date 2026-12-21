// Package tools provides local coding tools. Shell access is unrestricted when enabled.
package tools

import (
	"context"
	_ "embed"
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

	"github.com/gonnafaraway/pi-go/internal/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/processgroup"
	"github.com/gonnafaraway/pi-go/internal/service/attachment"
)

// Pi's eight built-in schemas and prompt contributions, checked by the
// upstream RpcClient in internal/acceptance/testdata/rpc-client.mjs.
//
//go:embed builtins.json
var definitions []byte

// Each set owns its schemas. Extensions and request adapters can safely
// transform one set without modifying another conversation.
func builtins() (map[string]agent.Tool, error) {
	var list []agent.Tool
	if err := json.Unmarshal(definitions, &list); err != nil {
		return nil, fmt.Errorf("read built-in tools: %w", err)
	}
	all := make(map[string]agent.Tool, len(list))
	for _, tool := range list {
		all[tool.Name] = tool
	}
	return all, nil
}

type Set struct {
	cache             *readCache
	images            *attachment.Policy
	defs              []agent.Tool
	shellPath, prefix string
}

func (s Set) WithImagePolicy(images *attachment.Policy) Set {
	s.images = images
	return s
}

func (s Set) WithShell(path, prefix string) Set { s.shellPath = path; s.prefix = prefix; return s }

func Select(patterns, exclude []string) (Set, error) {
	all, err := builtins()
	if err != nil {
		return Set{}, err
	}
	available := slices.Sorted(maps.Keys(all))
	var selected []string
	for _, pattern := range patterns {
		for _, name := range available {
			if agent.MatchTool([]string{pattern}, name) && !agent.MatchTool(exclude, name) {
				selected = append(selected, name)
			}
		}
	}
	return newSet(all, selected, nil)
}

func New(names, exclude string) (Set, error) {
	all, err := builtins()
	if err != nil {
		return Set{}, err
	}
	return newSet(all, strings.Split(names, ","), strings.Split(exclude, ","))
}

func newSet(all map[string]agent.Tool, names, exclude []string) (Set, error) {
	set := Set{cache: new(readCache)}
	seen := map[string]bool{}
	for index, list := range [][]string{exclude, names} {
		for _, name := range list {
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
	if err := a.validate(name); err != nil {
		return "", err
	}
	if strings.HasPrefix(a.Path, "~/") {
		home, err := os.UserHomeDir()
		if err != nil {
			return "", err
		}
		a.Path = filepath.Join(home, a.Path[2:])
	}

	switch name {
	case "bash", "powershell":
		return s.shell(ctx, name, a)
	case "ls", "find", "grep":
		return search(ctx, name, a)
	case "read":
		return s.cache.read(a)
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
