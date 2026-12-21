package packages

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime/debug"
	"strings"
)

const (
	moduleName  = "github.com/gonnafaraway/pi-go"
	commandName = moduleName + "/cmd/pi"
)

// Only the user's global settings can configure executable commands. Do not
// consult .pi/settings.json in the current project, even in a trusted folder.
func updateArgs(dir string) ([]string, error) {
	if args := strings.Fields(os.Getenv("PI_SELF_UPDATE_COMMAND")); len(args) > 0 {
		return args, nil
	}
	cfg, err := read(dir)
	if err != nil {
		return nil, err
	}
	var args []string
	if raw, ok := cfg.raw["selfUpdateCommand"]; ok {
		if json.Unmarshal(raw, &args) != nil || len(args) == 0 || strings.TrimSpace(args[0]) == "" {
			return nil, errors.New("selfUpdateCommand must be a nonempty argument array")
		}
	}
	return args, nil
}

func installArgs(template []string, version string) []string {
	expand := strings.NewReplacer(
		"{packageName}",
		commandName,
		"{version}",
		version,
		"{installSpec}",
		commandName+"@"+version,
	)
	args := make([]string, len(template))
	for i, arg := range template {
		args[i] = expand.Replace(arg)
	}
	return args
}

func latestGoVersion(ctx context.Context, home string) (string, error) {
	cmd := exec.CommandContext(ctx, "go", "list", "-m", "-json", moduleName+"@latest")
	cmd.Dir = home
	cmd.Env = append(os.Environ(), "GOWORK=off")
	data, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("resolve latest pi-go module: %w", err)
	}
	var info struct{ Path, Version string }
	if json.Unmarshal(data, &info) != nil || info.Path != moduleName || !strings.HasPrefix(info.Version, "v") {
		return "", errors.New("go list returned no pi-go version")
	}
	return info.Version, nil
}

func managedBinary(ctx context.Context, home string) bool {
	exe, err := os.Executable()
	if err != nil {
		return false
	}
	cmd := exec.CommandContext(ctx, "go", "env", "-json", "GOBIN", "GOPATH")
	cmd.Dir = home
	data, err := cmd.Output()
	if err != nil {
		return false
	}
	var dirs struct{ GOBIN, GOPATH string }
	if json.Unmarshal(data, &dirs) != nil {
		return false
	}
	bin := dirs.GOBIN
	if bin == "" {
		paths := filepath.SplitList(dirs.GOPATH)
		if len(paths) == 0 {
			return false
		}
		bin = filepath.Join(paths[0], "bin")
	}
	actual, err := os.Stat(exe)
	if err != nil {
		return false
	}
	name := "pi"
	if filepath.Ext(exe) == ".exe" {
		name += ".exe"
	}
	expected, err := os.Stat(filepath.Join(bin, name))
	return err == nil && os.SameFile(actual, expected)
}

func UpdateSelf(ctx context.Context, dir string, force bool, out, stderr io.Writer) error {
	args, err := updateArgs(dir)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	if len(args) == 0 {
		if !managedBinary(ctx, home) {
			return fmt.Errorf(
				"unmanaged pi-go executable, configure selfUpdateCommand or use go install %s@latest",
				commandName,
			)
		}
		args = []string{"go", "install", "{installSpec}"}
	}
	version := ""
	for _, arg := range args {
		if strings.Contains(arg, "{installSpec}") || strings.Contains(arg, "{version}") {
			version, err = latestGoVersion(ctx, home)
			if err != nil {
				return err
			}
			break
		}
	}
	if info, ok := debug.ReadBuildInfo(); ok && !force && version != "" && info.Main.Path == moduleName &&
		info.Main.Version == version {
		_, err = fmt.Fprintln(out, "Already up to date", version)
		return err
	}
	expanded := installArgs(args, version)
	cmd := exec.CommandContext(ctx, expanded[0], expanded[1:]...)
	cmd.Dir = home
	cmd.Stdout = out
	cmd.Stderr = stderr
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("self-update command failed: %w", err)
	}
	_, err = fmt.Fprintln(out, "Update command completed. Run pi --version to check the installed executable.")
	return err
}
