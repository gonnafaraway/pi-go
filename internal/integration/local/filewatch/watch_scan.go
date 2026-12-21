package filewatch

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"hash/maphash"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/domain/execution"
	"github.com/gonnafaraway/pi-go/internal/integration/local/filesystem"
)

// WatchTarget names a path on the daemon host. A missing path is watched
// for creation. Symlinks below a directory are never traversed.
type WatchTarget struct {
	Path      string       `json:"path"`
	Recursive bool         `json:"recursive"`
	Exclude   WatchExclude `json:"exclude"`
}

type WatchExclude struct {
	Hidden bool     `json:"hidden"`
	Names  []string `json:"names"`
}

func (t WatchTarget) excluded(name string) bool {
	return t.Exclude.Hidden && strings.HasPrefix(name, ".") || slices.Contains(t.Exclude.Names, name)
}

type watchStamp struct {
	kind           os.FileMode
	dev, ino       uint64
	size, modified int64
	digest         uint64
	hashed         bool
}

type watchSnapshot struct {
	files   map[string]watchStamp
	dirs    map[string]bool
	counted map[string]bool
}

type watchScanner struct {
	targets []WatchTarget
	maxDirs int
	seed    maphash.Seed
	polling bool
}

// Compare small recently written files even on file systems whose timestamps
// are too coarse to distinguish successive edits of the same size.
func (s *watchScanner) stamp(path string, info os.FileInfo) watchStamp {
	dev, ino := filesystem.Identity(info)
	item := watchStamp{kind: info.Mode().Type(), dev: dev, ino: ino}
	if info.IsDir() {
		return item
	}
	item.size = info.Size()
	item.modified = info.ModTime().UnixNano()
	const maxBytes = 256 << 10
	if !s.polling || !info.Mode().IsRegular() || info.Size() > maxBytes || time.Since(info.ModTime()) >= 5*time.Second {
		return item
	}
	file, err := os.Open(path)
	if err != nil {
		return item
	}
	defer func() { _ = file.Close() }()
	current, err := file.Stat()
	if err != nil || !os.SameFile(info, current) {
		return item
	}
	var hash maphash.Hash
	hash.SetSeed(s.seed)
	if n, err := io.Copy(&hash, io.LimitReader(file, maxBytes+1)); err == nil && n == info.Size() {
		item.digest, item.hashed = hash.Sum64(), true
	}
	return item
}

func (s *watchScanner) scan(ctx context.Context) (watchSnapshot, error) {
	state := watchSnapshot{files: map[string]watchStamp{}, dirs: map[string]bool{}, counted: map[string]bool{}}
	for _, target := range s.targets {
		if err := ctx.Err(); err != nil {
			return state, err
		}
		// A parent notification catches an atomic replacement or a missing target.
		for dir := filepath.Dir(target.Path); ; dir = filepath.Dir(dir) {
			if info, err := os.Stat(dir); err == nil && info.IsDir() {
				state.dirs[dir] = true
				break
			}
			if dir == filepath.Dir(dir) {
				break
			}
		}
		info, err := os.Stat(target.Path)
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				return state, err
			}
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return state, err
		}
		state.files[target.Path] = s.stamp(target.Path, info)
		if info.IsDir() {
			if err := s.directory(ctx, &state, target, target.Path); err != nil {
				return state, err
			}
		} else if linked, err := filepath.EvalSymlinks(target.Path); err == nil && linked != target.Path {
			state.dirs[filepath.Dir(linked)] = true
		}
	}
	return state, nil
}

func (s *watchScanner) directory(ctx context.Context, state *watchSnapshot, t WatchTarget, dir string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	state.counted[dir] = true
	if len(state.counted) > s.maxDirs {
		return &execution.Error{Code: "EINVAL", Message: fmt.Sprintf("Watched paths exceed %d directories", s.maxDirs)}
	}
	state.dirs[dir] = true
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	for _, e := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if t.excluded(e.Name()) {
			continue
		}
		path := filepath.Join(dir, e.Name())
		info, err := e.Info()
		if errors.Is(err, os.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if _, exists := state.files[path]; !exists {
			state.files[path] = s.stamp(path, info)
		}
		if t.Recursive && info.IsDir() && info.Mode()&os.ModeSymlink == 0 {
			if err := s.directory(ctx, state, t, path); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *watchScanner) eventPaths(path string, changes map[string]bool) {
	for _, target := range s.targets {
		rel, err := filepath.Rel(target.Path, path)
		if err != nil {
			continue
		}
		if rel == "." || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			if parent, err := filepath.Rel(
				path,
				target.Path,
			); err == nil &&
				(parent == "." || filepath.IsLocal(parent)) {
				changes[target.Path] = true
			}
			continue
		}
		parts := strings.Split(rel, string(filepath.Separator))
		if (target.Recursive || len(parts) == 1) && !slices.ContainsFunc(parts, target.excluded) {
			changes[path] = true
		}
	}
}

func changedPaths(old, next watchSnapshot, changes map[string]bool) []string {
	for path, value := range next.files {
		prev, ok := old.files[path]
		if !ok || prev != value {
			changes[path] = true
		}
	}
	for path := range old.files {
		if _, ok := next.files[path]; !ok {
			changes[path] = true
		}
	}
	paths := make([]string, 0, len(changes))
	for path := range changes {
		paths = append(paths, path)
	}
	// Pi orders paths by UTF-16 code units, including supplementary characters.
	slices.SortFunc(paths, compareWatchPaths)
	return paths
}

// The only difference from code point order is that surrogate pairs sort
// before the remaining BMP range. Compare the first differing rune directly.
func compareWatchPaths(a, b string) int {
	for len(a) > 0 && len(b) > 0 {
		left, n := utf8.DecodeRuneInString(a)
		right, m := utf8.DecodeRuneInString(b)
		if left != right {
			if left > 0xffff && right >= 0xe000 && right <= 0xffff {
				return -1
			}
			if right > 0xffff && left >= 0xe000 && left <= 0xffff {
				return 1
			}
			return cmp.Compare(left, right)
		}
		a, b = a[n:], b[m:]
	}
	return cmp.Compare(len(a), len(b))
}
