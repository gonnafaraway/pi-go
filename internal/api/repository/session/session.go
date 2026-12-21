// Package session stores append-only Pi v3 JSONL logs.
package session

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Log struct {
	isVirtual      func(provider, id string) bool
	header         Entry
	parentSession  string
	cwd            string
	legacy         bool
	newline        bool
	ID, Path, Name string
	entries        []Entry
	parent         *string
}

func (l *Log) SessionID() string { return l.ID }

func latest(dir string) (string, error) {
	files, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	var last time.Time
	var name string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".jsonl") || !f.Type().IsRegular() {
			continue
		}
		info, err := f.Info()
		if err != nil {
			return "", err
		}
		path := filepath.Join(dir, f.Name())
		if info.ModTime().After(last) && headerID(path) != "" {
			last = info.ModTime()
			name = path
		}
	}
	return name, nil
}

// OpenPath opens an explicit journal or starts a private in-memory conversation for an empty path.
func OpenPath(path string) (*Log, []agent.Message, error) {
	return Open("", path, false, path == "")
}

func Open(dir, file string, resume, disabled bool) (*Log, []agent.Message, error) {
	return open(dir, file, resume, disabled, "", "")
}

func open(dir, file string, resume, disabled bool, parent, id string) (*Log, []agent.Message, error) {
	if id == "" {
		generated, err := uuid.NewV7()
		if err != nil {
			return nil, nil, err
		}
		id = generated.String()
	} else if !validID.MatchString(id) {
		return nil, nil, errors.New("invalid session ID")
	}
	l := &Log{ID: id, parentSession: parent}
	if disabled {
		return l, nil, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	l.cwd = cwd
	if dir == "" {
		dir, err = defaultDir(cwd)
		if err != nil {
			return nil, nil, err
		}
	}
	if resume && file == "" {
		file, err = latest(dir)
		if err != nil {
			return nil, nil, err
		}
	}
	if file != "" {
		l.Path = file
		history, err := l.load()
		if !errors.Is(err, os.ErrNotExist) {
			return l, history, err
		}
	} else {
		l.Path = filepath.Join(dir, time.Now().UTC().Format("2006-01-02T15-04-05.000Z")+"_"+l.ID+".jsonl")
	}
	if err := os.MkdirAll(filepath.Dir(l.Path), 0o700); err != nil {
		return nil, nil, err
	}
	err = l.write(Entry{ParentSession: parent, Type: "session", ID: l.ID, Version: 3, CWD: cwd}, os.O_CREATE|os.O_EXCL)
	return l, nil, err
}

func (l *Log) load() ([]agent.Message, error) {
	if err := l.readEntries(context.Background(), nil); err != nil {
		return nil, err
	}
	return l.History(), nil
}

// readEntries uses the same validation for opening a session and indexing it.
// A visitor can discard v3 entries immediately. Legacy upgrades need the
// preceding entries to translate positional references into stable IDs.
func (l *Log) readEntries(ctx context.Context, visit func(Entry)) error {
	f, err := os.Open(l.Path)
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, 64<<20)
	seen := make(map[string]bool)
	header := false
	version := 0
	if info, err := f.Stat(); err == nil && info.Size() > 0 {
		var last [1]byte
		if _, err = f.ReadAt(last[:], info.Size()-1); err != nil {
			return err
		}
		l.newline = last[0] != '\n'
	}
	for scan.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		raw := bytes.TrimPrefix(bytes.TrimSpace(scan.Bytes()), []byte("\ufeff"))
		if len(raw) == 0 {
			continue
		}
		var e Entry
		if err := json.Unmarshal(raw, &e); err != nil {
			// Pi skips incomplete physical lines. A complete record with
			// an invalid schema or broken ancestry remains a hard error.
			if !json.Valid(raw) {
				continue
			}
			return fmt.Errorf("read session: %w", err)
		}
		if !header {
			if e.Type != "session" || e.Version < 0 || e.Version > 3 || e.ID == "" {
				return errors.New("expected Pi v1, v2 or v3 session")
			}
			header = true
			version = e.Version
			l.legacy = version < 3
			l.header = e
			l.header.raw = bytes.Clone(raw)
			l.ID = e.ID
			l.cwd = e.CWD
			l.parentSession = e.ParentSession
			continue
		}
		if visit == nil || l.legacy {
			e.raw = bytes.Clone(raw)
		}
		if l.legacy {
			if err := l.upgrade(&e, version); err != nil {
				return err
			}
		}
		if e.ID == "" || seen[e.ID] {
			return errors.New("missing or duplicate entry ID")
		}
		if e.Parent != nil && !seen[*e.Parent] {
			return errors.New("unknown session parent")
		}
		if e.Type == "message" && e.Message == nil {
			return errors.New("missing message")
		}
		seen[e.ID] = true
		if visit == nil || l.legacy {
			l.remember(e)
		}
		if visit != nil {
			visit(e)
		}
	}
	if err := scan.Err(); err != nil {
		return err
	}
	if !header {
		return errors.New("empty session file")
	}
	return nil
}

func (l *Log) write(e Entry, flags int) error {
	if e.Timestamp == "" {
		e.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	f, err := os.OpenFile(l.Path, flags|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if l.newline {
		if _, err = f.WriteString("\n"); err != nil {
			_ = f.Close()
			return err
		}
		l.newline = false
	}
	if e.Type == "session" {
		l.header = e
	}
	err = json.NewEncoder(f).Encode(e)
	return errors.Join(err, f.Close())
}

func (l *Log) SessionIdentity() (string, string) { return l.ID, l.Path }

func (l *Log) Append(m agent.Message) error {
	return l.appendEntry(Entry{Type: "message", Message: &m})
}
