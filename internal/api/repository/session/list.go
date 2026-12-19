package session

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"
)

func defaultDir(cwd string) (string, error) {
	home, err := os.UserHomeDir()
	if err != nil {
		return "", err
	}
	safe := strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(strings.TrimLeft(cwd, "/\\"))
	return filepath.Join(home, ".pi-go", "sessions", "--"+safe+"--"), nil
}

// Info contains searchable text from all branches. Tool output is excluded.
type Info struct {
	ID, Path, Name, First, Messages string
	CWD, ParentSession              string
	Modified                        time.Time
	Count                           int
}

// List returns readable conversations, newest first. It never creates or migrates files.
func List(ctx context.Context, dir string) ([]Info, error) {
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
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var result []Info
	for _, f := range files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if !f.Type().IsRegular() || filepath.Ext(f.Name()) != ".jsonl" {
			continue
		}
		stat, err := f.Info()
		if err != nil {
			continue
		}
		log := Log{Path: filepath.Join(dir, f.Name())}
		info := Info{Path: log.Path, Modified: stat.ModTime()}
		var messages []string
		err = log.readEntries(ctx, func(entry Entry) {
			if entry.Type == "session_info" {
				info.Name = entry.Name
			}
			m := entry.Message
			if m == nil || (m.Role != "user" && m.Role != "assistant") {
				return
			}
			text := Text(*m)
			if info.First == "" && m.Role == "user" {
				info.First = text
			}
			messages = append(messages, text)
			info.Count++
		})
		if err != nil {
			if ctx.Err() != nil {
				return nil, ctx.Err()
			}
			continue
		}
		info.ID, info.CWD, info.ParentSession = log.ID, log.cwd, log.parentSession
		if info.Count > 0 {
			info.Messages = strings.Join(append(messages, ""), "\n")
			result = append(result, info)
		}
	}
	slices.SortStableFunc(result, func(a, b Info) int { return b.Modified.Compare(a.Modified) })
	return result, nil
}
