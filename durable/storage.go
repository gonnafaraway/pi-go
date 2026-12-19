package durable

import (
	"bufio"
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"

	migrations "github.com/gonnafaraway/pi-go/chord/sqlite"
)

// A backend stores one immutable checkpoint per transaction. Only a single
// scheduler may write a given file. Readers can inspect committed snapshots.
type backend interface {
	load() (map[string][]byte, error)
	save(string, []byte) error
	close() error
}

type memory struct{}

func (memory) load() (map[string][]byte, error) { return map[string][]byte{}, nil }
func (memory) save(string, []byte) error        { return nil }
func (memory) close() error                     { return nil }

type sqlite struct{ db *sql.DB }

func openSQLite(path string, readOnly bool) (backend, error) {
	db, err := sql.Open("sqlite", path)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(1)
	if !readOnly {
		_, err = db.Exec("PRAGMA journal_mode=WAL; PRAGMA synchronous=FULL")
		if err == nil {
			err = migrations.Apply(
				context.Background(),
				db,
				"pi_go_schema",
				[]migrations.Migration{
					{
						Version: 1,
						Statements: []string{
							"CREATE TABLE IF NOT EXISTS pi_go_conversations (id TEXT PRIMARY KEY, checkpoint BLOB NOT NULL)",
						},
					},
				},
			)
		}
	} else {
		_, err = db.Exec("PRAGMA query_only=ON")
	}
	if err != nil {
		_ = db.Close()
		return nil, err
	}
	return sqlite{db}, nil
}

func (s sqlite) load() (map[string][]byte, error) {
	rows, err := s.db.Query("SELECT id,checkpoint FROM pi_go_conversations")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	result := map[string][]byte{}
	for rows.Next() {
		var id string
		var data []byte
		if err = rows.Scan(&id, &data); err != nil {
			return nil, err
		}
		result[id] = data
	}
	return result, rows.Err()
}

func (s sqlite) save(id string, data []byte) error {
	_, err := s.db.Exec(
		"INSERT INTO pi_go_conversations VALUES(?,?) ON CONFLICT(id) DO UPDATE SET checkpoint=excluded.checkpoint",
		id,
		data,
	)
	return err
}
func (s sqlite) close() error { return s.db.Close() }

type journal struct {
	file     *os.File
	readOnly bool
}

func (j journal) close() error { return j.file.Close() }
func (j journal) save(_ string, data []byte) error {
	if _, err := j.file.Write(append(bytes.Clone(data), '\n')); err != nil {
		return err
	}
	return j.file.Sync()
}

func (j journal) load() (map[string][]byte, error) {
	if _, err := j.file.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}
	reader := bufio.NewReader(j.file)
	result := map[string][]byte{}
	var valid int64
	for {
		raw, err := reader.ReadBytes('\n')
		if errors.Is(err, io.EOF) {
			if len(raw) > 0 && !j.readOnly {
				if valid == 0 {
					return nil, errors.New("unrecognized or incomplete initial checkpoint")
				}
				if err = j.file.Truncate(valid); err != nil {
					return nil, err
				}
			}
			if !j.readOnly {
				if _, err = j.file.Seek(0, io.SeekEnd); err != nil {
					return nil, err
				}
			}
			return result, nil
		}
		if err != nil {
			return nil, err
		}
		var header struct {
			ID     string
			Format int
		}
		if json.Unmarshal(raw, &header) != nil || header.ID == "" || header.Format != 1 {
			return nil, fmt.Errorf("invalid journal checkpoint at byte %d", valid)
		}
		result[header.ID] = bytes.TrimSpace(raw)
		valid += int64(len(raw))
	}
}

func openBackend(path string, readOnly bool) (backend, *flock.Flock, error) {
	if path == "" {
		return memory{}, nil, nil
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, nil, err
	}
	var lock *flock.Flock
	if !readOnly {
		if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, nil, err
		}
		lock = flock.New(path + ".lock")
		acquired, err := lock.TryLock()
		if err != nil || !acquired {
			_ = lock.Close()
			return nil, nil, errors.Join(ErrBusy, err)
		}
	}
	flags := os.O_RDONLY
	if !readOnly {
		flags = os.O_CREATE | os.O_RDWR
	}
	file, err := os.OpenFile(path, flags, 0o600)
	var storage backend
	if err == nil {
		if strings.EqualFold(filepath.Ext(path), ".jsonl") {
			storage = journal{file, readOnly}
		} else {
			_ = file.Close()
			storage, err = openSQLite(path, readOnly)
		}
	}
	if err != nil && lock != nil {
		_ = lock.Close()
	}
	return storage, lock, err
}

func (h *Harness) commit(state *checkpoint) error {
	if h.options.ReadOnly {
		return ErrReadOnly
	}
	if h.failed != nil {
		return h.failed
	}
	if h.closed {
		return ErrClosed
	}
	state.Revision++
	state.Updated = time.Now().UnixMilli()
	data, err := json.Marshal(state)
	if err != nil {
		return err
	}
	if err = h.storage.save(state.ID, data); err != nil {
		h.failed = fmt.Errorf("save checkpoint: %w", err)
		h.cancel()
		h.notify()
		return h.failed
	}
	h.rows[state.ID] = data
	h.notify()
	return nil
}
