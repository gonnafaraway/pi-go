package ssh

import (
	"bytes"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestWindowsSSHDeployment(t *testing.T) {
	shell, err := exec.LookPath("powershell.exe")
	if err != nil {
		t.Skip("requires Windows PowerShell")
	}
	root := t.TempDir()
	data := filepath.Join(root, "test user's data")
	if err = os.Mkdir(data, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("LOCALAPPDATA", data)
	t.Setenv("PI_TEST_SSH_CHILD", "yes")
	t.Setenv("PI_TEST_DEPLOY_SHELL", shell)
	t.Setenv("PI_TEST_DEPLOY_WINDOWS", "yes")
	t.Setenv("PI_TEST_WINDOWS_SHELL", "Windows_NT")
	t.Setenv("PI_TEST_DAMAGE", "no")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	target := sshFixture(t)
	args, err := target.arguments()
	if err != nil {
		t.Fatal(err)
	}
	installer := sshInstaller{executable: target.Executable, prefix: args[:len(args)-1], directory: root}
	payload := bytes.Repeat([]byte{0, 26, 10, 13, 255, 42}, 1000)
	for _, arch := range []string{"x64", "arm64"} {
		dir := filepath.Join(root, "pi-env-windows-"+arch)
		if err = os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(filepath.Join(dir, "pi-env.exe"), payload, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ctx := t.Context()
	command, err := installer.deploy(ctx)
	if err != nil || !strings.HasPrefix(command, `"%LOCALAPPDATA%\Pi\tools\pi-env-`) {
		t.Fatal(command, err)
	}
	tools := filepath.Join(data, "Pi", "tools")
	files, err := os.ReadDir(tools)
	if err != nil || len(files) != 1 {
		t.Fatal(files, err)
	}
	path := filepath.Join(tools, files[0].Name())
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, payload) {
		t.Fatal("binary contents changed", err)
	}
	t.Setenv("PI_TEST_WINDOWS_SHELL", "%OS%")
	t.Setenv("PI_TEST_DAMAGE", "yes")
	command, err = installer.deploy(ctx)
	if err != nil || !strings.HasPrefix(command, `& (Join-Path $env:LOCALAPPDATA`) {
		t.Fatal(command, err)
	}
	if err = os.WriteFile(path, []byte("existing"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err = installer.deploy(ctx); err == nil {
		t.Fatal("corrupt upload succeeded")
	}
	if raw, err := os.ReadFile(path); err != nil || string(raw) != "existing" {
		t.Fatal("failed upload replaced old binary", err)
	}
	if files, err = os.ReadDir(tools); err != nil || len(files) != 1 {
		t.Fatal("lost temporary file", err)
	}
	t.Setenv("PI_TEST_DAMAGE", "no")
	if _, err = installer.deploy(ctx); err != nil {
		t.Fatal(err)
	}
	if raw, err := os.ReadFile(path); err != nil || !bytes.Equal(raw, payload) {
		t.Fatal("did not repair old binary", err)
	}
}
