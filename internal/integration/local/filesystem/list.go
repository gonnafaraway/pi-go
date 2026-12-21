package filesystem

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"time"

	"github.com/gonnafaraway/pi-go/internal/domain/execution"
	"github.com/gonnafaraway/pi-go/internal/integration/local/tools"
)

type Listing struct {
	Count     int
	Truncated bool
	Data      []byte
}

func List(ctx context.Context, path string, o execution.ListOptions, budget int) (Listing, error) {
	if !filepath.IsAbs(path) {
		return Listing{}, syscall.EINVAL
	}
	st, err := os.Lstat(path)
	if err != nil {
		return Listing{}, err
	}
	if !st.IsDir() {
		return Listing{}, syscall.ENOTDIR
	}
	value := func(n *int, fallback int) int {
		if n != nil {
			return *n
		}
		return fallback
	}
	limit := value(o.MaxEntries, 50000)
	size := min(value(o.MaxBytes, 4<<20), budget)
	timeout := value(o.TimeoutMS, 10000)
	if limit < 0 || size < 0 || timeout < 0 {
		return Listing{}, syscall.EINVAL
	}
	timed, cancel := context.WithTimeout(ctx, time.Duration(min(timeout, 2147483647))*time.Millisecond)
	defer cancel()
	var ignored map[string]bool
	if o.GitIgnore == nil || *o.GitIgnore {
		ignored = tools.IgnoredPaths(timed, path)
	}
	var data []byte
	count := 0
	truncated := false
	err = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if timed.Err() != nil {
			truncated = true
			return fs.SkipAll
		}
		if err != nil {
			if p == path {
				return err
			}
			return nil
		}
		if p == path {
			return nil
		}
		if d.Name() == ".git" || ignored[p] || slices.Contains(o.Exclude, d.Name()) ||
			o.Hidden != nil && !*o.Hidden && strings.HasPrefix(d.Name(), ".") {
			if d.IsDir() {
				return fs.SkipDir
			}
			return nil
		}
		var kind byte
		switch {
		case d.IsDir():
			kind = 'd'
		case d.Type()&os.ModeSymlink != 0:
			kind = 'l'
		case d.Type().IsRegular():
			kind = 'f'
		default:
			return nil
		}
		name, err := filepath.Rel(path, p)
		if err != nil {
			return err
		}
		name = strings.ToValidUTF8(filepath.ToSlash(name), "�")
		if count >= limit || len(data)+len(name)+2 > size {
			truncated = true
			return fs.SkipAll
		}
		data = append(data, kind)
		data = append(data, name...)
		data = append(data, 0)
		count++
		return nil
	})
	if ctx.Err() != nil {
		return Listing{}, ctx.Err()
	}
	return Listing{Count: count, Truncated: truncated, Data: data}, err
}
