package tools

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"regexp"
	"strings"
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

func matches(pattern, file string) bool {
	if pattern == "" {
		return true
	}
	if !strings.Contains(pattern, "/") {
		file = path.Base(file)
	}
	p, rest, more := strings.Cut(pattern, "/")
	head, tail, nested := strings.Cut(file, "/")
	if p == "**" {
		return !more || matches(rest, file) || nested && matches(pattern, tail)
	}
	ok, _ := path.Match(p, head)
	return ok && more == nested && (!more || matches(rest, tail))
}

func search(ctx context.Context, name string, a args) (string, error) {
	if a.Path == "" {
		a.Path = "."
	}
	if a.Limit == 0 {
		a.Limit = 500
		if name == "grep" {
			a.Limit = 100
		}
	}
	if name != "ls" && a.Pattern == "" {
		return "", errors.New("missing pattern")
	}
	var out output
	if name == "ls" {
		entries, err := os.ReadDir(a.Path)
		if err != nil {
			return "", err
		}
		for i, e := range entries {
			if i >= a.Limit {
				_, _ = fmt.Fprintln(&out, "[limit reached]")
				break
			}
			label := e.Name()
			if e.IsDir() {
				label += "/"
			}
			_, _ = fmt.Fprintln(&out, label)
		}
		return out.String(), nil
	}
	if name == "find" {
		a.Glob = a.Pattern
		a.Pattern = ""
	}
	if a.Literal {
		a.Pattern = regexp.QuoteMeta(a.Pattern)
	}
	if a.IgnoreCase {
		a.Pattern = "(?i)" + a.Pattern
	}
	re, err := regexp.Compile(a.Pattern)
	if err != nil {
		return "", err
	}
	ignored := IgnoredPaths(ctx, a.Path)
	err = filepath.WalkDir(a.Path, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if ignored[filepath.Clean(file)] {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return fs.SkipDir
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rel, err := filepath.Rel(a.Path, file)
		if err != nil {
			return err
		}
		if rel == "." {
			rel = d.Name()
		}
		rel = filepath.ToSlash(rel)
		if !matches(a.Glob, rel) {
			return nil
		}
		if name == "find" {
			_, _ = fmt.Fprintln(&out, rel)
			a.Limit--
		} else if err := grep(ctx, file, rel, re, &out, &a); err != nil {
			return err
		}
		if a.Limit == 0 || len(out.data) > maxBytes {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	if a.Limit == 0 {
		_, _ = fmt.Fprintln(&out, "[limit reached]")
	}
	return out.String(), nil
}

func grep(ctx context.Context, file, rel string, re *regexp.Regexp, out *output, a *args) error {
	f, err := os.Open(file)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, 4<<20)
	var before []string
	last, through := 0, 0
	for i := 1; scan.Scan(); i++ {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		line := scan.Text()
		if strings.ContainsRune(line, 0) {
			return nil
		}
		if re.MatchString(line) {
			for j, s := range before {
				n := i - len(before) + j
				if n > last {
					_, _ = fmt.Fprintf(out, "%s-%d- %s\n", rel, n, s)
				}
			}
			_, _ = fmt.Fprintf(out, "%s:%d: %s\n", rel, i, line)
			through = i + a.Context
			last = i
			a.Limit--
		} else if i <= through {
			_, _ = fmt.Fprintf(out, "%s-%d- %s\n", rel, i, line)
			last = i
		}
		if a.Limit == 0 || len(out.data) > maxBytes {
			return nil
		}
		if a.Context > 0 {
			before = append(before, line)
			if len(before) > a.Context {
				before = before[1:]
			}
		}
	}
	return scan.Err()
}
