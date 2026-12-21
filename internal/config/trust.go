package config

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

func loadTrust(path string) (map[string]*bool, error) {
	decisions := map[string]*bool{}
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return decisions, nil
	}
	if err != nil {
		return nil, err
	}
	if err = json.Unmarshal(
		bytes.TrimPrefix(data, []byte{0xef, 0xbb, 0xbf}),
		&decisions,
	); err != nil ||
		decisions == nil {
		return nil, fmt.Errorf("invalid trust file %q", path)
	}
	return decisions, nil
}

func sameFolder(a, b string) bool {
	a, b = filepath.Clean(a), filepath.Clean(b)
	return a == b || runtime.GOOS == "windows" && strings.EqualFold(a, b)
}

func nearest(decisions map[string]*bool, cwd string) (string, *bool) {
	for _, dir := range ancestors(cwd) {
		var trusted *bool
		for saved, decision := range decisions {
			if decision != nil && sameFolder(saved, dir) {
				if !*decision {
					return dir, decision
				}
				trusted = decision
			}
		}
		if trusted != nil {
			return dir, trusted
		}
	}
	return "", nil
}

// TrustCommand changes only future sessions and only from a local interactive command.
func TrustCommand(ctx context.Context, agentDir, action string) (string, error) {
	cwd, err := filepath.Abs(".")
	if err != nil {
		return "", err
	}
	cwd, err = filepath.EvalSymlinks(cwd)
	if err != nil {
		return "", err
	}
	path := filepath.Join(agentDir, "trust.json")
	if action == "" {
		store, err := loadTrust(path)
		if err != nil {
			return "", err
		}
		state := "No saved decision"
		if dir, decision := nearest(store, cwd); decision != nil {
			state = fmt.Sprintf("Saved decision for %q: %t", dir, *decision)
		}
		return fmt.Sprintf(
			"%s\n/trust allow  %q\n/trust parent  %q and its descendants\n/trust deny  %q\n/trust clear  remove this folder's decision\nChanges apply at next startup.",
			state,
			cwd,
			filepath.Dir(cwd),
			cwd,
		), nil
	}
	target := cwd
	switch action {
	case "parent":
		target = filepath.Dir(cwd)
		if target == cwd {
			return "", errors.New("no parent folder")
		}
	case "allow", "deny", "clear":
	default:
		return "", errors.New("expected /trust allow, parent, deny or clear")
	}
	if err = os.MkdirAll(agentDir, 0o700); err != nil {
		return "", err
	}
	lock := flock.New(path + ".pi-go.lock")
	defer func() { _ = lock.Close() }()
	wait, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	ok, err := lock.TryLockContext(wait, 25*time.Millisecond)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("trust file is busy")
	}
	store, err := loadTrust(path)
	if err != nil {
		return "", err
	}
	for key := range store {
		if sameFolder(key, cwd) || sameFolder(key, target) {
			delete(store, key)
		}
	}
	if action != "clear" {
		store[target] = new(action != "deny")
	}
	data, err := json.MarshalIndent(store, "", "  ")
	if err != nil {
		return "", err
	}
	file, err := os.CreateTemp(agentDir, ".trust-*")
	if err != nil {
		return "", err
	}
	defer func() { _ = os.Remove(file.Name()) }()
	_, err = file.Write(append(data, '\n'))
	if err = errors.Join(err, file.Close()); err != nil {
		return "", err
	}
	if err = os.Rename(file.Name(), path); err != nil {
		return "", err
	}
	return fmt.Sprintf("Updated trust for %q (%s). Changes apply at next startup.", target, action), nil
}
