package packages

import (
	"context"
	"errors"
	"fmt"
	goversion "go/version"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"

	"github.com/gonnafaraway/pi-go/internal/version"
)

var stableRelease = regexp.MustCompile(`^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)$`)

type release struct {
	tag, platform, arch string
}

func (r release) base() string { return "pi-go_" + r.tag + "_" + r.platform + "_" + r.arch }

func (r release) archive() string {
	if r.platform == "windows" {
		return r.base() + ".zip"
	}
	return r.base() + ".tar.gz"
}

func (r release) binary() string {
	if r.platform == "windows" {
		return "pi.exe"
	}
	return "pi"
}

func checkRelease(current, tag string, force bool) (bool, error) {
	if !stableRelease.MatchString(tag) {
		return false, fmt.Errorf("expected a stable pi-go release, got %q", tag)
	}
	if !stableRelease.MatchString("v" + current) {
		if !force {
			return false, errors.New("use --force to replace a development build with a stable release")
		}
		return true, nil
	}
	order := goversion.Compare("go"+current, "go"+tag[1:])
	if order > 0 {
		return false, fmt.Errorf("refusing to downgrade pi-go %s to %s", current, tag)
	}
	return order < 0 || force, nil
}

// UpdateRelease is explicit. Never infer ownership of a binary from its
// location or consult a repository's updater settings.
func UpdateRelease(ctx context.Context, force bool, out, stderr io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	gh := func(args ...string) *exec.Cmd {
		cmd := exec.CommandContext(ctx, "gh", append([]string{"release"}, args...)...)
		cmd.Dir = home
		cmd.Stderr = stderr
		return cmd
	}
	raw, err := gh("view", "--repo", moduleName, "--json", "tagName", "--jq", ".tagName").Output()
	if err != nil {
		return fmt.Errorf("resolve latest release with GitHub CLI: %w", err)
	}
	r := release{tag: strings.TrimSpace(string(raw)), platform: runtime.GOOS, arch: runtime.GOARCH}
	install, err := checkRelease(version.Current(), r.tag, force)
	if err != nil {
		return err
	}
	if !install {
		_, err = fmt.Fprintln(out, "Already running pi-go", r.tag)
		return err
	}
	if filepath.Base(exe) != r.binary() {
		return fmt.Errorf("expected executable named %s", r.binary())
	}
	stage, err := os.MkdirTemp(filepath.Dir(exe), ".pi-update-")
	if err != nil {
		return err
	}
	defer func() {
		if err := os.RemoveAll(stage); err != nil {
			_, _ = fmt.Fprintln(stderr, "Could not clean the update directory:", stage, err)
		}
	}()
	cmd := gh(
		"download",
		r.tag,
		"--repo",
		moduleName,
		"--pattern",
		r.archive(),
		"--pattern",
		"SHA256SUMS",
		"--dir",
		stage,
	)
	if err = cmd.Run(); err != nil {
		return fmt.Errorf("download %s: %w", r.archive(), err)
	}
	next := filepath.Join(stage, r.binary())
	if err = r.prepare(stage, next); err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	if err = r.replace(next, exe); err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Updated pi-go CLI to", r.tag)
	return err
}

func (r release) replace(next, exe string) error {
	if r.platform != "windows" {
		return os.Rename(next, exe)
	}
	// Windows keeps the mapped executable locked until the process exits.
	// Keep one rollback copy and never rotate an unrelated file or symlink.
	backup := exe + ".previous"
	if info, err := os.Lstat(backup); err == nil {
		if !info.Mode().IsRegular() || r.checkBinary(backup) != nil {
			return fmt.Errorf("unrecognized backup at %s", backup)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if err := os.Rename(exe, backup); err != nil {
		return err
	}
	if err := os.Rename(next, exe); err != nil {
		if restore := os.Rename(backup, exe); restore != nil {
			return fmt.Errorf("restore original from %s: %w", backup, errors.Join(err, restore))
		}
		return err
	}
	return nil
}
