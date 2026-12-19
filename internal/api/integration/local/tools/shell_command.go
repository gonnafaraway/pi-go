package tools

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

func shellEnvironment(inherited []string, meta agent.ShellContext) []string {
	values := map[string]string{"PI_SESSION_ID": meta.ID, "PI_SESSION_FILE": meta.File, "PI_PROVIDER": meta.Provider, "PI_MODEL": meta.Model, "PI_REASONING_LEVEL": meta.Thinking}
	result := make([]string, 0, len(inherited)+len(values))
	for _, pair := range inherited {
		key, _, _ := strings.Cut(pair, "=")
		if runtime.GOOS == "windows" {
			key = strings.ToUpper(key)
		}
		if _, ok := values[key]; !ok {
			result = append(result, pair)
		}
	}
	for key, value := range values {
		if value != "" {
			result = append(result, key+"="+value)
		}
	}
	return result
}

func bashPath(custom string) (string, error) {
	if custom != "" {
		if !filepath.IsAbs(custom) {
			return "", errors.New("shellPath must be an absolute path")
		}
		path, err := exec.LookPath(custom)
		if err != nil {
			return "", fmt.Errorf("custom shell: %w", err)
		}
		return path, nil
	}
	if runtime.GOOS != "windows" {
		if path, err := exec.LookPath("/bin/bash"); err == nil {
			return path, nil
		}
		if path, err := exec.LookPath("bash"); err == nil {
			return path, nil
		}
		return exec.LookPath("sh")
	}
	for _, key := range []string{"ProgramFiles", "ProgramFiles(x86)"} {
		if root := os.Getenv(key); filepath.IsAbs(root) {
			if path, err := exec.LookPath(filepath.Join(root, "Git", "bin", "bash.exe")); err == nil {
				return path, nil
			}
		}
	}
	if git, err := exec.LookPath("git.exe"); err == nil {
		root := filepath.Dir(filepath.Dir(git))
		if path, err := exec.LookPath(filepath.Join(root, "bin", "bash.exe")); err == nil {
			return path, nil
		}
	}
	return exec.LookPath("bash.exe")
}

func (s Set) shellCommand(name, command string) (*exec.Cmd, error) {
	if name == "powershell" {
		binary := "pwsh"
		if _, err := exec.LookPath(binary); err != nil && runtime.GOOS == "windows" {
			binary = "powershell.exe"
			if root := os.Getenv("ProgramFiles"); filepath.IsAbs(root) {
				if path, err := exec.LookPath(filepath.Join(root, "PowerShell", "7", "pwsh.exe")); err == nil {
					binary = path
				}
			}
		}
		return exec.Command(binary, "-NoProfile", "-NonInteractive", "-Command", command), nil
	}
	path, err := bashPath(s.shellPath)
	if err != nil {
		return nil, err
	}
	if s.prefix != "" {
		command = s.prefix + "\n" + command
	}
	if runtime.GOOS != "windows" || !strings.EqualFold(filepath.Base(path), "bash.exe") {
		return exec.Command(path, "-c", command), nil
	}
	root := os.Getenv("SystemRoot")
	for _, dir := range []string{"System32", "Sysnative"} {
		if strings.EqualFold(path, filepath.Join(root, dir, "bash.exe")) {
			cmd := exec.Command(path, "-s")
			cmd.Stdin = strings.NewReader(command + "\n")
			return cmd, nil
		}
	}
	if strings.Contains(strings.ToLower(path), "\\windowsapps\\") {
		return exec.Command(path, "-c", command), nil
	}
	// MSYS may truncate long quoted argv values. Expand once inside Bash and
	// clear the transport variable before running the first command.
	cmd := exec.Command(path, "-c", `: "${PI_BASH_COMMAND?missing command}"; eval -- "unset PI_BASH_COMMAND; $PI_BASH_COMMAND"`)
	cmd.Env = append(os.Environ(), "PI_BASH_COMMAND="+command)
	return cmd, nil
}
