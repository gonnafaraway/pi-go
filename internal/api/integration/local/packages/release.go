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
func UpdateRelease(ctx context.Context, force, withTools bool, out, stderr io.Writer) error {
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	exe, err = filepath.EvalSymlinks(exe)
	if err != nil {
		return err
	}
	r := release{platform: runtime.GOOS, arch: runtime.GOARCH}
	dir := filepath.Dir(exe)
	if filepath.Base(exe) != r.binary() && filepath.Base(exe) != r.binary()+".previous" {
		return fmt.Errorf("expected executable named %s", r.binary())
	}
	if _, err := os.Lstat(filepath.Join(dir, releaseJournal)); err == nil {
		lock, err := lockRelease(dir)
		if err != nil {
			return err
		}
		defer func() { _ = lock.Close() }()
		if err := r.recoverBundle(dir); err != nil {
			return err
		}
		_, err = fmt.Fprintln(
			out,
			"Recovered an interrupted update. Run pi update --release again to check for updates.",
		)
		return err
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	if filepath.Base(exe) != r.binary() {
		return errors.New("no interrupted update to recover")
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
	r.tag = strings.TrimSpace(string(raw))
	install, err := checkRelease(version.Current(), r.tag, force)
	if err != nil {
		return err
	}
	if !install {
		_, err = fmt.Fprintln(out, "Already running pi-go", r.tag)
		return err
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
	installed, err := r.install(ctx, stage, filepath.Dir(exe), withTools)
	if err != nil {
		return err
	}
	_, err = fmt.Fprintln(out, "Updated", strings.Join(installed, ", "), "to", r.tag)
	return err
}
