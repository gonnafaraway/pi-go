// Package session stores append-only Pi v3 JSONL logs.
package session

import (
	"bufio"
	"crypto/rand"

	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Log struct {
	ID, Path, Name string
	entries        []Entry
	parent         *string
}

func uuid() string {
	var b [16]byte
	rand.Read(b[:])
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	return fmt.Sprintf("%x-%x-%x-%x-%x", b[:4], b[4:6], b[6:8], b[8:10], b[10:])
}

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
		if info.ModTime().After(last) {
			last = info.ModTime()
			name = filepath.Join(dir, f.Name())
		}
	}
	return name, nil
}

func Open(dir, file string, resume, disabled bool) (*Log, []agent.Message, error) {
	return open(dir, file, resume, disabled, "")
}
func open(dir, file string, resume, disabled bool, parent string) (*Log, []agent.Message, error) {
	l := &Log{ID: uuid()}
	if disabled {
		return l, nil, nil
	}
	cwd, err := os.Getwd()
	if err != nil {
		return nil, nil, err
	}
	if dir == "" {
		home, err := os.UserHomeDir()
		if err != nil {
			return nil, nil, err
		}
		safe := strings.NewReplacer("/", "-", "\\", "-", ":", "-").Replace(strings.TrimLeft(cwd, "/\\"))
		dir = filepath.Join(home, ".pi-go", "sessions", "--"+safe+"--")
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
	if err := os.MkdirAll(filepath.Dir(l.Path), 0700); err != nil {
		return nil, nil, err
	}
	err = l.write(Entry{ParentSession: parent, Type: "session", ID: l.ID, Version: 3, CWD: cwd}, os.O_CREATE|os.O_EXCL)
	return l, nil, err
}

func (l *Log) load() ([]agent.Message, error) {
	f, err := os.Open(l.Path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	scan := bufio.NewScanner(f)
	scan.Buffer(nil, 64<<20)
	entries := map[string]Entry{}
	header := false
	for scan.Scan() {
		var e Entry
		if err := json.Unmarshal(scan.Bytes(), &e); err != nil {
			return nil, fmt.Errorf("read session: %w", err)
		}
		if !header {
			if e.Type != "session" || e.Version != 3 || e.ID == "" {
				return nil, errors.New("expected Pi v3 session")
			}
			header = true
			l.ID = e.ID
			continue
		}
		if e.ID == "" || entries[e.ID].ID != "" {
			return nil, errors.New("missing or duplicate entry ID")
		}
		if e.Parent != nil && entries[*e.Parent].ID == "" {
			return nil, errors.New("unknown session parent")
		}
		if e.Type == "message" && e.Message == nil {
			return nil, errors.New("missing message")
		}
		entries[e.ID] = e
		e.raw = append(json.RawMessage(nil), scan.Bytes()...)
		l.remember(e)
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if !header {
		return nil, errors.New("empty session file")
	}
	return l.History(), nil
}
func (l *Log) write(e Entry, flags int) error {
	if e.Timestamp == "" {
		e.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	}
	f, err := os.OpenFile(l.Path, flags|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(e)
	return errors.Join(err, f.Close())
}

func (l *Log) Append(m agent.Message) error {
	return l.appendEntry(Entry{Type: "message", Message: &m})
}
