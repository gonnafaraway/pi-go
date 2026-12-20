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

// A backend publishes all checkpoints in a batch as one transaction. Only a single
// scheduler may write a given file. Readers can inspect committed snapshots.
type backend interface {
	load() (map[string][]byte, error)
	save([]record) error
	close() error
}

type record struct {
	id   string
	data []byte
}

type memory struct{}

func (memory) load() (map[string][]byte, error) { return map[string][]byte{}, nil }
func (memory) save([]record) error              { return nil }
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

func (s sqlite) save(batch []record) error {
	const query = "INSERT INTO pi_go_conversations VALUES(?,?) ON CONFLICT(id) DO UPDATE SET checkpoint=excluded.checkpoint"
	if len(batch) == 1 {
		_, err := s.db.Exec(query, batch[0].id, batch[0].data)
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, row := range batch {
		if _, err := tx.Exec(query, row.id, row.data); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s sqlite) close() error { return s.db.Close() }

type journal struct {
	file     *os.File
	readOnly bool
}

func (j journal) close() error { return j.file.Close() }
func (j journal) save(batch []record) error {
	var buf bytes.Buffer
	if len(batch) == 1 {
		buf.Write(batch[0].data)
	} else {
		buf.WriteByte('[')
		for i, row := range batch {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(row.data)
		}
		buf.WriteByte(']')
	}
	buf.WriteByte('\n')
	if _, err := j.file.Write(buf.Bytes()); err != nil {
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
		if err := loadRecord(result, bytes.TrimSpace(raw)); err != nil {
			return nil, fmt.Errorf("journal checkpoint at byte %d: %w", valid, err)
		}
		valid += int64(len(raw))
	}
}

// Single checkpoints keep the original object format. Multi-conversation
// commits occupy one line so a torn append cannot expose a partial cascade.
func loadRecord(rows map[string][]byte, data []byte) error {
	batch := []json.RawMessage{data}
	if len(data) > 0 && data[0] == '[' {
		if err := json.Unmarshal(data, &batch); err != nil || len(batch) == 0 {
			return errors.New("invalid checkpoint batch")
		}
	}
	for _, raw := range batch {
		var header struct {
			ID     string
			Format int
		}
		if json.Unmarshal(raw, &header) != nil || header.ID == "" || header.Format != 1 {
			return errors.New("invalid checkpoint")
		}
		rows[header.ID] = raw
	}
	return nil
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

func (h *Harness) fail(err error) {
	h.failed = err
	h.stopTimers()
	h.cancel()
	h.notify()
}

func (h *Harness) commit(states ...*checkpoint) error {
	if h.options.ReadOnly {
		return ErrReadOnly
	}
	if h.failed != nil {
		return h.failed
	}
	if h.closed {
		return ErrClosed
	}
	var err error
	states, err = h.withSettlements(states)
	if err != nil {
		return err
	}
	now := time.Now().UnixMilli()
	batch := make([]record, len(states))
	for i, state := range states {
		state.Revision++
		state.Updated = now
		data, err := json.Marshal(state)
		if err != nil {
			return err
		}
		batch[i] = record{id: state.ID, data: data}
	}
	if err := h.storage.save(batch); err != nil {
		h.fail(fmt.Errorf("save checkpoint: %w", err))
		return h.failed
	}
	for _, row := range batch {
		h.rows[row.id] = row.data
	}
	// Schedule only after the entire transaction (including settlements)
	// is visible. An unrelated commit cannot wake a parked conversation.
	for _, s := range states {
		if _, ok := h.parked[s.ID]; ok {
			h.start(s)
		}
	}
	h.notify()
	return nil
}
