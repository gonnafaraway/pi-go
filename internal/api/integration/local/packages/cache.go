package packages

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"time"

	"github.com/gofrs/flock"
)

const releaseMarker = ".pi-go-release"

var generation = regexp.MustCompile(`^release-[0-9]{1,10}$`)

func (s source) cacheDir(base string) string {
	sum := sha256.Sum256([]byte(s.spec + "@" + s.ref))
	return filepath.Join(base, "cache", "pi-go", fmt.Sprintf("%x", sum))
}

func lockCache(ctx context.Context, dir string) (*flock.Flock, error) {
	lock := flock.New(filepath.Join(dir, ".lock"))
	ok, err := lock.TryLockContext(ctx, 25*time.Millisecond)
	if err != nil || !ok {
		_ = lock.Close()
		if err == nil {
			err = errors.New("package cache busy")
		}
		return nil, err
	}
	return lock, nil
}

// Open each segment separately. A link inside the profile must not redirect
// removal to a different cache, even if its target is also inside the profile.
func openCache(base, key string) (*os.Root, error) {
	info, err := os.Lstat(base)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, errors.New("package profile must be a directory for removal")
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, err
	}
	for _, part := range []string{"cache", "pi-go", key} {
		info, err := root.Lstat(part)
		if err == nil && !info.IsDir() {
			err = errors.New("unexpected package cache path")
		}
		if err != nil {
			_ = root.Close()
			return nil, err
		}
		next, err := root.OpenRoot(part)
		_ = root.Close()
		if err != nil {
			return nil, err
		}
		root = next
	}
	return root, nil
}

func cacheValue(root *os.Root, name string) (string, error) {
	info, err := root.Lstat(name)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > 128 {
		return "", errors.New("invalid package cache metadata")
	}
	data, err := root.ReadFile(name)
	return string(data), err
}

// Only the current release and earlier generations published by this cache
// may be removed. Unmarked, inactive directories may belong to another tool.
func (s source) removeCache(ctx context.Context, base string) error {
	if s.kind == "local" {
		return nil
	}
	dir := s.cacheDir(base)
	key := filepath.Base(dir)
	root, err := openCache(base, key)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	lock, err := lockCache(ctx, dir)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	current, err := cacheValue(root, "current")
	if err != nil {
		return err
	}
	if current != "" && !generation.MatchString(current) {
		return errors.New("invalid package release name")
	}
	releases, err := s.releases(root, key, current)
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	for _, name := range releases {
		if err = root.RemoveAll(name); err != nil {
			return err
		}
	}
	if current != "" {
		return root.Remove("current")
	}
	return nil
}

func (s source) releases(root *os.Root, key, current string) ([]string, error) {
	entries, err := fs.ReadDir(root.FS(), ".")
	if err != nil {
		return nil, err
	}
	var names []string
	for _, entry := range entries {
		name := entry.Name()
		if !generation.MatchString(name) {
			continue
		}
		if !entry.IsDir() {
			if name == current {
				return nil, errors.New("package release is not a directory")
			}
			continue
		}
		marker, err := cacheValue(root, filepath.Join(name, releaseMarker))
		if err != nil {
			return nil, err
		}
		if marker == key {
			names = append(names, name)
			continue
		}
		if name != current {
			continue
		}
		// Older pi-go releases had a current pointer but no provenance marker.
		if marker != "" || !s.legacyRelease(root, name) {
			return nil, errors.New("unrecognized package release")
		}
		names = append(names, name)
	}
	return names, nil
}

func (s source) legacyRelease(root *os.Root, name string) bool {
	path := filepath.Join(name, "repo", ".git")
	if s.kind == "npm" {
		path = filepath.Join(name, "node_modules", s.name)
	}
	info, err := root.Lstat(path)
	return err == nil && info.IsDir()
}
