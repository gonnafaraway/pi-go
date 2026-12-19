// Package session stores append-only Pi v3 JSONL logs.
package session

import (
	"bufio"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/gonnafaraway/pi-go/internal/api/domain/agent"
)

type Log struct {
	ID, Path string
	parent   *string
}
type entry struct {
	Type      string         `json:"type"`
	ID        string         `json:"id"`
	Parent    *string        `json:"parentId"`
	Timestamp string         `json:"timestamp"`
	Message   *agent.Message `json:"message,omitempty"`
	Version   int            `json:"version,omitempty"`
	CWD       string         `json:"cwd,omitempty"`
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
	err = l.write(entry{Type: "session", ID: l.ID, Version: 3, CWD: cwd}, os.O_CREATE|os.O_EXCL)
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
	entries := map[string]entry{}
	header := false
	for scan.Scan() {
		var e entry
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
		if e.Type == "compaction" || e.Type == "branch_summary" {
			return nil, fmt.Errorf("unsupported session entry %s", e.Type)
		}
		if e.Type == "message" && e.Message == nil {
			return nil, errors.New("missing message")
		}
		entries[e.ID] = e
		l.parent = &e.ID
	}
	if err := scan.Err(); err != nil {
		return nil, err
	}
	if !header {
		return nil, errors.New("empty session file")
	}
	var history []agent.Message
	for id := l.parent; id != nil; {
		e := entries[*id]
		if e.Message != nil {
			history = append(history, *e.Message)
		}
		id = e.Parent
	}
	slices.Reverse(history)
	return history, nil
}

func (l *Log) write(e entry, flags int) error {
	e.Timestamp = time.Now().UTC().Format(time.RFC3339Nano)
	f, err := os.OpenFile(l.Path, flags|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	err = json.NewEncoder(f).Encode(e)
	return errors.Join(err, f.Close())
}

func (l *Log) Append(m agent.Message) error {
	if l.Path == "" {
		return nil
	}
	var b [8]byte
	rand.Read(b[:])
	id := hex.EncodeToString(b[:])
	if err := l.write(entry{Type: "message", ID: id, Parent: l.parent, Message: &m}, os.O_APPEND); err != nil {
		return err
	}
	l.parent = &id
	return nil
}
