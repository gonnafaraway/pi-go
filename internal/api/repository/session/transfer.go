package session

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// ExportBranch chooses the interactive export format. RPC export_html stays HTML-only.
func (l *Log) ExportBranch(path string) (string, error) {
	if !strings.EqualFold(filepath.Ext(path), ".jsonl") {
		return l.Export(path)
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return "", err
	}
	if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return "", err
	}
	if err = l.writeBranch(path); err != nil {
		return "", err
	}
	return path, nil
}

func (l *Log) writeBranch(path string) error {
	cwd := l.cwd
	if cwd == "" {
		var err error
		cwd, err = os.Getwd()
		if err != nil {
			return err
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	enc := json.NewEncoder(f)
	header := struct {
		Type      string `json:"type"`
		Version   int    `json:"version"`
		ID        string `json:"id"`
		Timestamp string `json:"timestamp"`
		CWD       string `json:"cwd"`
	}{"session", 3, l.ID, time.Now().UTC().Format("2006-01-02T15:04:05.000Z"), cwd}
	err = enc.Encode(header)
	for _, e := range l.branch(l.parent) {
		if err != nil {
			break
		}
		err = enc.Encode(e)
	}
	if err = errors.Join(err, f.Close()); err != nil {
		return errors.Join(err, os.Remove(path))
	}
	return nil
}

// Import copies the active branch. A session's recorded cwd is metadata only.
func Import(ctx context.Context, dir, path string, disabled bool) (*Log, error) {
	if !strings.EqualFold(filepath.Ext(path), ".jsonl") {
		return nil, errors.New("expected a .jsonl session")
	}
	info, err := os.Stat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("expected a regular session file")
	}
	l, err := Load(path)
	if err != nil {
		return nil, err
	}
	if !validID.MatchString(l.ID) {
		return nil, errors.New("invalid session ID")
	}
	if disabled {
		l.legacy, l.newline, l.Path = false, false, ""
		l.entries = l.branch(l.parent)
		return l, nil
	}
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
	unlock, err := lockIDs(ctx, dir)
	if err != nil {
		return nil, err
	}
	defer unlock()
	existing, err := findID(ctx, dir, l.ID, false)
	if err != nil {
		return nil, err
	}
	if existing != "" {
		return nil, errors.New("session ID already exists, use /resume or /fork")
	}
	dest := filepath.Join(dir, time.Now().UTC().Format("2006-01-02T15-04-05.000Z")+"_"+l.ID+".jsonl")
	if err = l.writeBranch(dest); err != nil {
		return nil, err
	}
	return Load(dest)
}
