package ssh

import (
	"context"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gonnafaraway/pi-go/internal/transport/pienv"
)

// This test transport never contacts a host. It runs the actual check,
// upload and launch scripts against a private home folder.
func runDeploymentChild(shell string) {
	index := slices.Index(os.Args, "--")
	if index < 0 || index+2 >= len(os.Args) || os.Args[index+1] != "fixture" {
		os.Exit(2)
	}
	command := strings.Join(os.Args[index+2:], " ")
	if os.Getenv("PI_TEST_DEPLOY_WINDOWS") == "yes" {
		if command == platformProbe {
			os.Exit(1)
		}
		if command == "echo %OS%" {
			_, _ = fmt.Println(os.Getenv("PI_TEST_WINDOWS_SHELL"))
			return
		}
		args := strings.Fields(command)
		if len(args) != 5 || args[0] != "powershell.exe" {
			os.Exit(3)
		}
		cmd := exec.Command(shell, args[1:]...)
		cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
		if os.Getenv("PI_TEST_DAMAGE") == "yes" {
			cmd.Stdin = io.MultiReader(strings.NewReader("broken"), os.Stdin)
		}
		if cmd.Run() != nil {
			os.Exit(3)
		}
		return
	}
	if command == platformProbe {
		_, _ = fmt.Println("login banner\nPI-ENV-PROBE Linux x86_64 GNU/Linux")
		return
	}
	cmd := exec.Command(shell, "-c", command)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	if strings.Contains(command, "cat >") && os.Getenv("PI_TEST_DAMAGE") == "yes" {
		cmd.Stdin = io.MultiReader(strings.NewReader("broken"), os.Stdin)
	}
	if cmd.Run() != nil {
		os.Exit(3)
	}
}

func TestDeploymentPlatforms(t *testing.T) {
	for input, want := range map[string]sshPlatform{
		"PI-ENV-PROBE Darwin arm64 -":               {"darwin", "arm64"},
		"banner PI-ENV-PROBE Linux aarch64 Android": {"android", "arm64"},
		"PI-ENV-PROBE Linux AMD64 GNU/Linux":        {"linux", "x64"},
	} {
		got, err := parsePlatform(input)
		if err != nil || got != want {
			t.Error(got, err)
		}
	}
	for _, raw := range []string{"", "Linux", "PI-ENV-PROBE Linux ../", "PI-ENV-PROBE bogus ARM64 -"} {
		if _, err := parsePlatform(raw); err == nil {
			t.Error(raw)
		}
	}
	target := sshFixture(t)
	target.DeployDir = "relative"
	if _, err := pienv.StartRemote(t.Context(), target); err == nil {
		t.Fatal("relative package directory")
	}
	target.DeployDir = t.TempDir()
	target.Daemon = "pi-env"
	if _, err := pienv.StartRemote(t.Context(), target); err == nil {
		t.Fatal("ambiguous target")
	}
}

func TestSSHDeployment(t *testing.T) {
	shell, err := exec.LookPath("sh")
	if runtime.GOOS == "windows" {
		shell = filepath.Join(os.Getenv("ProgramFiles"), "Git", "bin", "sh.exe")
		_, err = os.Stat(shell)
	}
	if err != nil {
		t.Skip("requires a POSIX shell")
	}
	home := filepath.Join(t.TempDir(), "user's home")
	if err = os.Mkdir(home, 0o700); err != nil {
		t.Fatal(err)
	}
	target := sshFixture(t)
	target.DeployDir = t.TempDir()
	target.LoginShell = true
	// Verify -lc and argument order without sourcing the developer's profile.
	login := filepath.Join(home, "login")
	const wrapper = `#!/bin/sh
[ "$1" = "-lc" ] || exit 3
shift
exec sh -c "$@"
`
	if err := os.WriteFile(login, []byte(wrapper), 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SHELL", filepath.ToSlash(login))
	dir := filepath.Join(target.DeployDir, "pi-env-linux-x64")
	if err = os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	const script = "#!/bin/sh\nexec \"$PI_DEPLOY_TEST_SERVER\" \"$@\"\n"
	if err = os.WriteFile(filepath.Join(dir, "pi-env"), []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", filepath.ToSlash(home))
	t.Setenv("PI_TEST_SSH_CHILD", "yes")
	t.Setenv("PI_TEST_DEPLOY_SHELL", shell)
	t.Setenv("PI_DEPLOY_TEST_SERVER", filepath.ToSlash(target.Executable))
	t.Setenv("PI_TEST_DAMAGE", "no")
	t.Setenv("GORACE", "atexit_sleep_ms=0")
	ctx, cancel := context.WithTimeout(t.Context(), 40*time.Second)
	defer cancel()
	remote, err := pienv.StartRemote(ctx, target)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = remote.Close() }()
	connect := func() {
		t.Helper()
		conn, err := remote.Connect(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if err = conn.Close(); err != nil {
			t.Fatal(err)
		}
	}
	connect()
	dest := filepath.Join(home, ".local", "share", "pi", "tools")
	files, err := os.ReadDir(dest)
	if err != nil || len(files) != 1 || !strings.HasPrefix(files[0].Name(), "pi-env-") {
		t.Fatal(files, err)
	}
	path := filepath.Join(dest, files[0].Name())
	t.Setenv("PI_TEST_DAMAGE", "yes")
	// A valid cached copy must skip the now corrupted upload channel.
	connect()
	if err = os.WriteFile(path, []byte("old"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err = remote.Connect(ctx); err == nil || !strings.Contains(err.Error(), "upload is corrupt") {
		t.Fatal(err)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "old" {
		t.Fatal("old file changed", err)
	}
	if files, err = os.ReadDir(dest); err != nil || len(files) != 1 {
		t.Fatal("temporary files", files, err)
	}
	t.Setenv("PI_TEST_DAMAGE", "no")
	connect()
	if data, err := os.ReadFile(path); err != nil || string(data) != script {
		t.Fatal("failed to restore package", err)
	}
}
