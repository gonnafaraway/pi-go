package cli

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// agentDirArgs resolves the global flag before dispatch, without mutating the
// process environment or interpreting arguments after the literal separator.
func agentDirArgs(args []string) ([]string, error) {
	var dir string
	rest := make([]string, 0, len(args))
	for i := 0; i < len(args); i++ {
		arg := args[i]
		if arg == "--" {
			rest = append(rest, args[i:]...)
			break
		}
		switch {
		case arg == "--agent-dir":
			i++
			if i == len(args) || args[i] == "--" {
				return nil, errors.New("--agent-dir requires a directory")
			}
			dir = args[i]
		case strings.HasPrefix(arg, "--agent-dir="):
			dir = strings.TrimPrefix(arg, "--agent-dir=")
		default:
			rest = append(rest, arg)
			continue
		}
		if dir == "" {
			return nil, errors.New("--agent-dir requires a directory")
		}
	}
	if dir == "" {
		return rest, nil
	}
	if dir == "~" || strings.HasPrefix(dir, "~/") || strings.HasPrefix(dir, "~\\") {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, err
		}
		dir = filepath.Join(home, strings.TrimLeft(dir[1:], "/\\"))
	}
	path, err := filepath.Abs(dir)
	if err != nil {
		return nil, err
	}
	pos := 0
	if len(rest) > 0 {
		switch rest[0] {
		case "auth", "mcp":
			if len(rest) < 2 || rest[1] == "--help" || rest[1] == "-h" {
				return rest, nil
			}
			pos = 2
		case "list", "update", "install", "remove", "uninstall":
			pos = 1
		}
	}
	return slices.Insert(rest, pos, "--agent-dir", path), nil
}
