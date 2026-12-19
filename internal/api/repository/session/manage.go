package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ListAll searches the Go agent's own default project directories. Never
// derive another project's directory from a log header or a custom path.
func ListAll(ctx context.Context) ([]Info, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil, err
	}
	return listProjects(ctx, filepath.Join(home, ".pi-go", "sessions"))
}

func listProjects(ctx context.Context, root string) ([]Info, error) {
	dirs, err := os.ReadDir(root)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []Info
	for _, d := range dirs {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !d.IsDir() || !strings.HasPrefix(d.Name(), "--") || !strings.HasSuffix(d.Name(), "--") {
			continue
		}
		records, err := List(ctx, filepath.Join(root, d.Name()))
		if err != nil {
			if errors.Is(err, os.ErrPermission) {
				continue
			}
			return nil, err
		}
		result = append(result, records...)
	}
	slices.SortStableFunc(result, func(a, b Info) int { return b.Modified.Compare(a.Modified) })
	return result, nil
}

// Recheck the listed log before a rename or removal. A stale selection must
// not change a replacement file or discard new messages from another writer.
func (i Info) check() error {
	stat, err := os.Lstat(i.Path)
	if err != nil {
		return err
	}
	if filepath.Ext(i.Path) != ".jsonl" || !stat.Mode().IsRegular() || i.ID == "" ||
		!stat.ModTime().Equal(i.Modified) ||
		headerID(i.Path) != i.ID {
		return errors.New("session changed, reopen the list")
	}
	return nil
}

func (i Info) Rename(active *Log, name string) error {
	if err := i.check(); err != nil {
		return err
	}
	if active != nil && active.ID == i.ID && active.Path == i.Path {
		return active.Rename(name)
	}
	log, err := Load(i.Path)
	if err != nil {
		return err
	}
	return log.Rename(name)
}

func (i Info) Remove(active *Log) error {
	if active != nil && (i.ID == active.ID || i.Path == active.Path) {
		return errors.New("cannot delete the active session")
	}
	if err := i.check(); err != nil {
		return err
	}
	return os.Remove(i.Path)
}
