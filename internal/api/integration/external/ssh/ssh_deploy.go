package ssh

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/integration/local/process"
)

// sshInstaller only uses paths constructed from known platforms and the
// local content digest. Remote probe output is never a local file name.
type sshInstaller struct {
	executable string
	prefix     []string
	directory  string
	loginShell bool
}

type sshPlatform struct {
	system, arch string
}

const platformProbe = `sh -c 'printf "PI-ENV-PROBE %s %s %s\n" "$(uname -s)" "$(uname -m)" "$(uname -o 2>/dev/null || echo -)"'`

func parsePlatform(result string) (sshPlatform, error) {
	fields := strings.Fields(result)
	marker := slices.Index(fields, "PI-ENV-PROBE")
	if marker < 0 || len(fields) < marker+3 {
		return sshPlatform{}, errors.New("missing pi-env platform probe")
	}
	fields = fields[marker+1:]
	var platform sshPlatform
	switch fields[0] {
	case "Linux":
		platform.system = "linux"
		if len(fields) > 2 && fields[2] == "Android" {
			platform.system = "android"
		}
	case "Windows":
		platform.system = "windows"
	case "Darwin":
		platform.system = "darwin"
	default:
		return sshPlatform{}, errors.New("unsupported remote operating system for pi-env deployment")
	}
	switch strings.ToLower(fields[1]) {
	case "amd64", "x86_64", "x64":
		platform.arch = "x64"
	case "arm64", "aarch64":
		platform.arch = "arm64"
	default:
		return sshPlatform{}, errors.New("unsupported remote architecture for pi-env deployment")
	}
	return platform, nil
}

func (p sshPlatform) toolsDirectory() string {
	if p.system == "darwin" {
		return "$HOME/Library/Application Support/Pi/tools"
	}
	return "$HOME/.local/share/pi/tools"
}

func (i sshInstaller) run(ctx context.Context, command string, input io.Reader) (string, error) {
	timeout := time.Minute
	if input != nil {
		timeout = 5 * time.Minute
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	args := append(slices.Clone(i.prefix), command)
	cmd := exec.CommandContext(ctx, i.executable, args...)
	var output, diagnostic process.Diagnostic
	cmd.Stdin, cmd.Stdout, cmd.Stderr = input, &output, &diagnostic
	cmd.WaitDelay = 2 * time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", fmt.Errorf("SSH deployment: %w (%s)", err, diagnostic.Message())
	}
	return output.Message(), nil
}

func (i sshInstaller) deploy(ctx context.Context) (string, error) {
	platform, err := i.detect(ctx)
	if err != nil {
		return "", err
	}
	name := "pi-env-" + platform.system + "-" + platform.arch
	executable := "pi-env"
	if platform.system == "windows" {
		executable += ".exe"
	}
	binary, err := os.Open(filepath.Join(i.directory, name, executable))
	if err != nil {
		return "", fmt.Errorf("open local pi-env package: %w", err)
	}
	defer func() { _ = binary.Close() }()
	info, err := binary.Stat()
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() == 0 {
		return "", errors.New("invalid local pi-env package")
	}
	h := sha256.New()
	if _, err = io.Copy(h, binary); err != nil {
		return "", err
	}
	digest := hex.EncodeToString(h.Sum(nil))
	remote := "\"" + platform.toolsDirectory() + "/pi-env-" + digest[:32] + "\""
	check, upload := deploymentScripts(remote, digest)
	if platform.system == "windows" {
		remote, check, upload, err = i.windowsCommands(ctx, digest)
		if err != nil {
			return "", err
		}
	}
	if i.loginShell && platform.system != "windows" {
		remote = loginCommand(remote)
	}
	status, err := i.run(ctx, check, nil)
	if err != nil {
		return "", err
	}
	switch lastField(status) {
	case "present":
		return remote, nil
	case "missing":
	case "nohash":
		return "", errors.New("remote pi-env verification requires sha256sum, shasum or openssl")
	default:
		return "", errors.New("invalid pi-env verification response")
	}
	if _, err = binary.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	result, err := i.run(ctx, upload, binary)
	if err != nil {
		return "", err
	}
	if lastField(result) != "deployed" {
		return "", errors.New("remote pi-env upload unconfirmed")
	}
	return remote, nil
}

func lastField(s string) string {
	fields := strings.Fields(s)
	if len(fields) == 0 {
		return ""
	}
	return fields[len(fields)-1]
}
