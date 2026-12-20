package tools

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

func search(ctx context.Context, name string, a args) (string, error) {
	if a.Path == "" {
		a.Path = "."
	}
	if a.Limit == 0 {
		switch name {
		case "find":
			a.Limit = 1000
		case "grep":
			a.Limit = 100
		default:
			a.Limit = 500
		}
	}
	if name == "ls" {
		return listDirectory(a)
	}
	if a.Pattern == "" {
		return "", errors.New("missing pattern")
	}
	find := name == "find"
	if find {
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
	glob, err := parseGlob(a.Glob, find)
	if err != nil {
		return "", err
	}
	root, err := searchRoot(a.Path)
	if err != nil {
		return "", err
	}
	filter := newSearchFilter(ctx, root, find)
	var out output
	limit := a.Limit
	err = filepath.WalkDir(root, func(file string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if file == root && d.IsDir() {
			return nil
		}
		if filter.skip(file, d) {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		if !find && !d.Type().IsRegular() {
			return nil
		}
		rel := strings.TrimPrefix(file, root)
		rel = filepath.ToSlash(strings.TrimPrefix(rel, string(filepath.Separator)))
		if rel == "" {
			rel = d.Name()
		}
		if !glob.matches(file, rel, d.Name()) {
			return nil
		}
		if find {
			if a.Limit == 0 {
				out.limited = true
				return fs.SkipAll
			}
			if d.IsDir() {
				rel += "/"
			}
			_, _ = fmt.Fprintln(&out, rel)
			a.Limit--
		} else if err := grep(ctx, file, rel, re, &out, &a); err != nil {
			return err
		}
		if out.limited || len(out.data) > maxBytes {
			return fs.SkipAll
		}
		return nil
	})
	if err != nil {
		return "", err
	}
	return out.searchResult(find, limit), nil
}

func searchRoot(name string) (string, error) {
	root, err := filepath.Abs(name)
	if err != nil {
		return "", err
	}
	st, err := os.Lstat(root)
	if err != nil {
		return "", err
	}
	if st.Mode()&os.ModeSymlink != 0 {
		return filepath.EvalSymlinks(root)
	}
	return root, nil
}

func listDirectory(a args) (string, error) {
	var out output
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

func (w *output) searchResult(find bool, limit int) string {
	if len(w.data) == 0 {
		if find {
			return "No files found matching pattern"
		}
		return "No matches found"
	}
	result := strings.TrimSuffix(w.String(), "\n")
	var notes []string
	if w.limited {
		kind := "matches"
		if find {
			kind = "results"
		}
		notes = append(
			notes,
			fmt.Sprintf("%d %s limit reached. Use limit=%d for more, or refine pattern", limit, kind, limit*2),
		)
	}
	if w.longLines {
		notes = append(notes, "Some lines truncated to 500 chars. Use read tool to see full lines")
	}
	if len(notes) > 0 {
		result += "\n\n[" + strings.Join(notes, ". ") + "]"
	}
	return result
}
