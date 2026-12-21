package packages

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
)

// Replace the CLI last. Until that succeeds a retry still sees the old version.
func (r release) commands() []string {
	if r.platform == "windows" {
		return []string{"pi-env.exe", "pi-evals.exe", "pi-app.exe", r.binary()}
	}
	return []string{"pi-env", "pi-evals", r.binary()}
}

// Only installed companions built from the matching pi-go module are eligible.
// An unrelated binary, link, or backup blocks the update before any rename.
func (r release) installed(dir string, withTools bool) ([]string, error) {
	var commands []string
	for _, name := range r.commands() {
		if !withTools && name != r.binary() {
			continue
		}
		path := filepath.Join(dir, name)
		info, err := os.Lstat(path)
		if errors.Is(err, os.ErrNotExist) && name != r.binary() {
			continue
		}
		if err != nil {
			return nil, err
		}
		if !info.Mode().IsRegular() {
			return nil, fmt.Errorf("expected a regular file at %s", path)
		}
		if err := r.checkBinary(path, name); err != nil {
			return nil, fmt.Errorf("unrecognized executable %s: %w", path, err)
		}
		commands = append(commands, name)
	}
	return commands, nil
}

func (r release) install(ctx context.Context, stage, dir string, withTools bool) ([]string, error) {
	lock, err := lockRelease(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = lock.Close() }()
	if err := r.recoverBundle(dir); err != nil {
		return nil, err
	}
	commands, err := r.installed(dir, withTools)
	if err != nil {
		return nil, err
	}
	if err = r.prepare(stage, stage, commands); err != nil {
		return nil, err
	}
	if err = ctx.Err(); err != nil {
		return nil, err
	}
	if r.platform != "windows" && len(commands) == 1 {
		return commands, os.Rename(filepath.Join(stage, r.binary()), filepath.Join(dir, r.binary()))
	}
	if err := recordBundle(dir, stage, commands); err != nil {
		return nil, err
	}
	if err := ctx.Err(); err != nil {
		return nil, errors.Join(err, finishBundle(dir))
	}
	if err := r.replaceBundle(stage, dir, commands); err != nil {
		return nil, errors.Join(err, r.recoverBundle(dir))
	}
	return commands, finishBundle(dir)
}

func (r release) replaceBundle(stage, dir string, commands []string) error {
	for _, name := range commands {
		backup := filepath.Join(dir, name) + ".previous"
		info, err := os.Lstat(backup)
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !info.Mode().IsRegular() || r.checkBinary(backup, name) != nil {
			return fmt.Errorf("unrecognized backup at %s", backup)
		}
	}
	for i, name := range commands {
		exe := filepath.Join(dir, name)
		if err := r.replace(filepath.Join(stage, name), exe); err != nil {
			for j := i - 1; j >= 0; j-- {
				err = errors.Join(err, restorePrevious(filepath.Join(dir, commands[j])))
			}
			return err
		}
	}
	return nil
}

func (r release) replace(next, exe string) error {
	backup := exe + ".previous"
	if r.platform == "windows" {
		// A mapped Windows executable can be renamed, but not overwritten.
		if err := os.Rename(exe, backup); err != nil {
			return err
		}
		if err := os.Rename(next, exe); err != nil {
			return errors.Join(err, restorePrevious(exe))
		}
		return nil
	}
	// Keep the old executable accessible until the atomic replacement.
	link := next + ".rollback"
	if err := os.Link(exe, link); err != nil {
		return err
	}
	if err := os.Rename(link, backup); err != nil {
		return err
	}
	// Persist the rollback link before switching the installed name.
	if err := syncInstallDir(filepath.Dir(exe)); err != nil {
		return err
	}
	return os.Rename(next, exe)
}

func restorePrevious(exe string) error {
	if err := os.Rename(exe+".previous", exe); err != nil {
		return fmt.Errorf("restore %s from its .previous backup: %w", exe, err)
	}
	return nil
}
