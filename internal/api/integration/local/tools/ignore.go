package tools

import (
	"bufio"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/bmatcuk/doublestar/v4"
)

// IgnoredPaths returns ignored paths under dir, or nil outside a Git worktree.
func IgnoredPaths(ctx context.Context, dir string) map[string]bool {
	cmd := exec.CommandContext(
		ctx,
		"git",
		"-c",
		"core.fsmonitor=false",
		"ls-files",
		"-z",
		"--others",
		"--ignored",
		"--exclude-standard",
		"--directory",
		"--",
		".",
	)
	cmd.Dir = dir
	data, err := cmd.Output()
	if err != nil {
		return nil
	}
	ignored := map[string]bool{}
	for name := range strings.SplitSeq(string(data), "\x00") {
		if name != "" {
			ignored[filepath.Join(dir, filepath.FromSlash(name))] = true
		}
	}
	return ignored
}

type searchFilter struct {
	ignored map[string]bool
	scopes  map[string]*ignoreScope
}

func newSearchFilter(ctx context.Context, root string, find bool) searchFilter {
	var filter searchFilter
	st, err := os.Stat(root)
	if err != nil || !st.IsDir() {
		return filter
	}
	filter.ignored = IgnoredPaths(ctx, root)
	if find && filter.ignored == nil {
		filter.scopes = map[string]*ignoreScope{root: loadScope(nil, root)}
	}
	return filter
}

func (filter searchFilter) skip(file string, d os.DirEntry) bool {
	if d.Name() == ".git" || filter.ignored[file] {
		return true
	}
	if filter.scopes == nil {
		return false
	}
	scope := filter.scopes[filepath.Dir(file)]
	if scope.excludes(file, d.IsDir()) {
		return true
	}
	if d.IsDir() {
		filter.scopes[file] = loadScope(scope, file)
	}
	return false
}

// Outside worktrees, find still follows local .gitignore rules. Keep a
// separate set per directory so patterns cannot affect sibling subtrees.
type ignoreRule struct {
	pattern                      string
	directory, negated, anchored bool
}

type ignoreScope struct {
	parent *ignoreScope
	base   string
	rules  []ignoreRule
}

func loadScope(scope *ignoreScope, dir string) *ignoreScope {
	file := filepath.Join(dir, ".gitignore")
	info, err := os.Lstat(file)
	if err != nil || !info.Mode().IsRegular() {
		return scope
	}
	f, err := os.Open(file)
	if err != nil {
		return scope
	}
	defer func() { _ = f.Close() }()
	next := &ignoreScope{parent: scope, base: dir}
	scanner := bufio.NewScanner(io.LimitReader(f, 1<<20))
	scanner.Buffer(nil, 1<<20)
	for scanner.Scan() {
		line := strings.TrimPrefix(scanner.Text(), "\ufeff")
		for strings.HasSuffix(line, " ") && !strings.HasSuffix(line, "\\ ") {
			line = strings.TrimSuffix(line, " ")
		}
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		pattern, negated := strings.CutPrefix(line, "!")
		pattern, directory := strings.CutSuffix(pattern, "/")
		anchored := strings.Contains(pattern, "/")
		pattern = strings.TrimPrefix(pattern, "/")
		// Braces are literals in gitignore, even though find supports alternatives.
		pattern = strings.ReplaceAll(strings.ReplaceAll(pattern, "{", "\\{"), "}", "\\}")
		if pattern != "" && doublestar.ValidatePattern(pattern) {
			next.rules = append(next.rules, ignoreRule{pattern, directory, negated, anchored})
		}
	}
	return next
}

func (scope *ignoreScope) excludes(file string, isDir bool) bool {
	if scope == nil {
		return false
	}
	name := filepath.Base(file)
	for ; scope != nil; scope = scope.parent {
		var rel string
		for i := len(scope.rules) - 1; i >= 0; i-- {
			r := scope.rules[i]
			if r.directory && !isDir {
				continue
			}
			candidate := name
			if r.anchored {
				if rel == "" {
					path, err := filepath.Rel(scope.base, file)
					if err != nil {
						break
					}
					rel = filepath.ToSlash(path)
				}
				candidate = rel
			}
			if doublestar.MatchUnvalidated(r.pattern, candidate) {
				return !r.negated
			}
		}
	}
	return false
}
