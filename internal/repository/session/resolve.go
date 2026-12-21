package session

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"time"

	"github.com/gofrs/flock"
)

var validID = regexp.MustCompile(`^[A-Za-z0-9](?:[A-Za-z0-9._-]*[A-Za-z0-9])?$`)

func headerID(path string) string {
	f, err := os.Open(path)
	if err != nil {
		return ""
	}
	defer func() { _ = f.Close() }()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, 1<<20)
	for scan.Scan() {
		line := strings.TrimPrefix(strings.TrimSpace(scan.Text()), "\ufeff")
		if line == "" {
			continue
		}
		var header struct{ ID, Type string }
		if err := json.Unmarshal([]byte(line), &header); err != nil {
			if !json.Valid([]byte(line)) {
				continue
			}
			return ""
		}
		if header.Type == "session" {
			return header.ID
		}
		break
	}
	return ""
}

func findID(ctx context.Context, dir, id string, prefix bool) (string, error) {
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return "", err
		}
		dir, err = defaultDir(cwd)
		if err != nil {
			return "", err
		}
	}
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var last time.Time
	var match string
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return "", err
		}
		if !f.Type().IsRegular() || filepath.Ext(f.Name()) != ".jsonl" {
			continue
		}
		path := filepath.Join(dir, f.Name())
		found := headerID(path)
		if found == id {
			return path, nil
		}
		if prefix && strings.HasPrefix(found, id) {
			if stat, err := f.Info(); err == nil && stat.ModTime().After(last) {
				match = path
				last = stat.ModTime()
			}
		}
	}
	return match, nil
}

// Resolve accepts an explicit path or a local ID. Exact matches precede recent prefix matches.
func Resolve(ctx context.Context, dir, arg string) (string, error) {
	if arg == "" {
		return "", errors.New("empty session selector")
	}
	if strings.ContainsAny(arg, "/\\") || strings.HasSuffix(arg, ".jsonl") {
		if strings.HasPrefix(arg, "~/") || strings.HasPrefix(arg, "~\\") {
			home, err := os.UserHomeDir()
			if err != nil {
				return "", err
			}
			arg = filepath.Join(home, arg[2:])
		}
		return filepath.Abs(arg)
	}
	path, err := findID(ctx, dir, arg, true)
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", fmt.Errorf("no session found matching %q", arg)
	}
	return path, nil
}

func lockIDs(ctx context.Context, dir string) (func(), error) {
	if dir == "" {
		cwd, err := os.Getwd()
		if err != nil {
			return nil, err
		}
		dir, err = defaultDir(cwd)
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	lock := flock.New(filepath.Join(dir, ".session-id.lock"))
	ok, err := lock.TryLockContext(ctx, 10*time.Millisecond)
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errors.New("cannot lock session directory")
	}
	return func() { _ = lock.Unlock() }, nil
}

func OpenID(ctx context.Context, dir, id string, disabled bool) (*Log, error) {
	if !validID.MatchString(id) {
		return nil, errors.New("invalid session ID")
	}
	if !disabled {
		unlock, err := lockIDs(ctx, dir)
		if err != nil {
			return nil, err
		}
		defer unlock()
		path, err := findID(ctx, dir, id, false)
		if err != nil {
			return nil, err
		}
		if path != "" {
			return Load(path)
		}
	}
	log, _, err := open(dir, "", false, disabled, "", id)
	return log, err
}

func ForkFrom(ctx context.Context, dir, source, target string) (*Log, error) {
	if target != "" {
		if !validID.MatchString(target) {
			return nil, errors.New("invalid session ID")
		}
		unlock, err := lockIDs(ctx, dir)
		if err != nil {
			return nil, err
		}
		defer unlock()
		existing, err := findID(ctx, dir, target, false)
		if err != nil {
			return nil, err
		}
		if existing != "" {
			return nil, fmt.Errorf("session %q already exists", target)
		}
	}
	path, err := Resolve(ctx, dir, source)
	if err != nil {
		return nil, err
	}
	log, err := Load(path)
	if err != nil {
		return nil, err
	}
	fork, _, err := log.fork("", true, dir, target)
	return fork, err
}
