package env

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"slices"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
	"github.com/gonnafaraway/pi-go/internal/api/integration/local/tools"
	"github.com/gonnafaraway/pi-go/internal/processgroup"
)

// Tools dispatches only the configured tools through a single environment.
// CWD is a working directory, not an access boundary.
type Tools struct {
	connection  *Connection
	remote      *Remote
	cwd         string
	definitions []agent.Tool
}

func (c *Connection) Tools(cwd string, names ...string) (*Tools, error) {
	if cwd == "" {
		cwd = c.Hello.CWD
	}
	root, err := resolve(c.Hello, c.Hello.CWD, cwd)
	if err != nil {
		return nil, err
	}
	for _, name := range names {
		if !slices.Contains([]string{"read", "write", "edit", "bash", "powershell"}, name) {
			return nil, fmt.Errorf("unsupported environment tool %q", name)
		}
	}
	base, err := tools.New(strings.Join(names, ","), "")
	if err != nil {
		return nil, err
	}
	return &Tools{connection: c, cwd: root, definitions: base.Definitions()}, nil
}

func resolve(info Hello, cwd, name string) (string, error) {
	if name == "" || strings.ContainsRune(name, 0) {
		return "", errors.New("invalid environment path")
	}
	windows := info.OS == "windows"
	if windows {
		name = strings.ReplaceAll(name, "\\", "/")
		cwd = strings.ReplaceAll(cwd, "\\", "/")
	}
	if name == "~" || strings.HasPrefix(name, "~/") {
		name = strings.TrimSuffix(strings.ReplaceAll(info.Home, "\\", "/"), "/") + name[1:]
	}
	if !windows {
		if path.IsAbs(name) {
			return path.Clean(name), nil
		}
		if !path.IsAbs(cwd) {
			return "", errors.New("expected absolute working directory")
		}
		return path.Join(cwd, name), nil
	}
	if strings.HasPrefix(name, "//") || strings.HasPrefix(cwd, "//") {
		return "", errors.New("UNC paths are unsupported")
	}
	if len(name) > 1 && name[1] == ':' {
		if len(name) < 3 || name[2] != '/' {
			return "", errors.New("drive-relative path is unsupported")
		}
		cwd = name[:3]
		name = name[2:]
	}
	if len(cwd) < 3 || cwd[1:3] != ":/" {
		return "", errors.New("expected absolute Windows working directory")
	}
	if !path.IsAbs(name) {
		name = path.Join(cwd[2:], name)
	}
	return cwd[:2] + strings.ReplaceAll(path.Clean(name), "/", "\\"), nil
}
func (t *Tools) Definitions() []agent.Tool { return slices.Clone(t.definitions) }
func (t *Tools) Parallel(name string) bool { return name == "read" }
func (t Tools) Execute(ctx context.Context, name string, raw json.RawMessage) (string, error) {
	if !slices.ContainsFunc(t.definitions, func(d agent.Tool) bool { return d.Name == name }) {
		return "", fmt.Errorf("tool %q disabled", name)
	}
	var args struct {
		Path, Command string
		Content       *string
		Offset, Limit int
		Timeout       *float64
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return "", err
	}
	if args.Offset < 0 || args.Limit < 0 {
		return "", errors.New("invalid numeric argument")
	}
	conn, err := t.active(ctx)
	if err != nil {
		return "", err
	}
	t.connection = conn
	if name == "bash" || name == "powershell" {
		return t.shell(ctx, name, args.Command, args.Timeout)
	}
	file, err := resolve(t.connection.Hello, t.cwd, args.Path)
	if err != nil {
		return "", err
	}
	var next string
	switch name {
	case "read", "edit":
		data, err := t.connection.ReadFile(ctx, file, 32<<20)
		if err != nil {
			return "", err
		}
		if name == "read" {
			return tools.ReadText(bytes.NewReader(data), args.Offset, args.Limit)
		}
		next, err = tools.ApplyEdits(data, raw)
		if err != nil {
			return "", err
		}
	case "write":
		if args.Content == nil {
			return "", errors.New("missing content")
		}
		next = *args.Content
	}
	var st struct{ Kind string }
	_, err = t.connection.Call(ctx, "lstat", object{"path": file}, nil, &st, nil)
	var remote *Error
	if err != nil && (!errors.As(err, &remote) || remote.Code != "ENOENT") {
		return "", err
	}
	if err == nil && st.Kind != "file" {
		return "", errors.New("expected regular file")
	}
	if err = t.connection.WriteFile(ctx, file, []byte(next), false); err != nil {
		return "", err
	}
	return fmt.Sprintf("Wrote %d bytes to %s", len(next), file), nil
}

func (t *Tools) shell(ctx context.Context, name, command string, seconds *float64) (string, error) {
	timeout, err := processgroup.Timeout(seconds)
	if err != nil {
		return "", err
	}
	fields := object{"cwd": t.cwd, "inheritEnv": true, "env": object{}}
	if name == "powershell" {
		binary := "pwsh"
		if t.connection.Hello.OS == "windows" {
			binary = "powershell.exe"
		}
		fields["argv"] = []string{binary, "-NoProfile", "-NonInteractive", "-Command", command}
	} else {
		fields["command"] = command
	}
	if timeout > 0 {
		fields["timeoutMs"] = timeout.Milliseconds()
	}
	fields["spill"] = object{"afterBytes": 50 << 10, "afterLines": 2000}
	fields["window"] = object{"maxBytes": 50 << 10, "maxLines": 2000, "minIntervalMs": 100, "bytesPerSecond": 512 << 10}
	var result struct {
		ExitCode  int
		SpillPath string
	}
	var tail []byte
	truncated := false
	_, err = t.connection.Call(ctx, "exec", fields, nil, &result, func(f Frame) {
		var meta struct{ Skipped *omitted }
		if json.Unmarshal(f.JSON, &meta) == nil && meta.Skipped != nil {
			truncated = true
			tail = nil
		}
		tail = append(tail, f.Data...)
		if len(tail) > 50<<10 {
			truncated = true
			tail = tail[len(tail)-(50<<10):]
		}
	})
	if err != nil {
		return "", err
	}
	lines := bytes.Count(tail, []byte{'\n'})
	if len(tail) > 0 && tail[len(tail)-1] != '\n' {
		lines++
	}
	for lines > 2000 {
		tail = tail[bytes.IndexByte(tail, '\n')+1:]
		lines--
		truncated = true
	}
	out := strings.ToValidUTF8(string(tail), "�")
	if truncated {
		out = "[output truncated]\n" + out
		if result.SpillPath != "" {
			out += "\nFull output: " + result.SpillPath
		}
	}
	if result.ExitCode != 0 {
		return "", fmt.Errorf("exit status %d: %s", result.ExitCode, out)
	}
	return out, nil
}
