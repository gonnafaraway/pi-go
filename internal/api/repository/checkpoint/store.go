// Package checkpoint persists durable conversation batches in SQLite or JSONL.
package checkpoint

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

	"github.com/gofrs/flock"
	_ "modernc.org/sqlite"

	migrations "github.com/gonnafaraway/pi-go/internal/api/storage/sqlite"
)

var ErrBusy = errors.New("conversation or storage busy")

// A Store publishes all checkpoints in a batch as one transaction. Only a single
// scheduler may write a given file. Readers can inspect committed snapshots.
type Store interface {
	Load() (map[string][]byte, error)
	Save([]Record) error
	Close() error
}

type Record struct {
	ID   string
	Data []byte
}

type memory struct{}

func (memory) Load() (map[string][]byte, error) { return map[string][]byte{}, nil }
func (memory) Save([]Record) error              { return nil }
func (memory) Close() error                     { return nil }

type sqlite struct{ db *sql.DB }

func openSQLite(path string, readOnly bool) (Store, error) {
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

func (s sqlite) Load() (map[string][]byte, error) {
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

func (s sqlite) Save(batch []Record) error {
	const query = "INSERT INTO pi_go_conversations VALUES(?,?) ON CONFLICT(id) DO UPDATE SET checkpoint=excluded.checkpoint"
	if len(batch) == 1 {
		_, err := s.db.Exec(query, batch[0].ID, batch[0].Data)
		return err
	}
	tx, err := s.db.Begin()
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	for _, row := range batch {
		if _, err := tx.Exec(query, row.ID, row.Data); err != nil {
			return err
		}
	}
	return tx.Commit()
}
func (s sqlite) Close() error { return s.db.Close() }

type journal struct {
	file     *os.File
	readOnly bool
}

func (j journal) Close() error { return j.file.Close() }
func (j journal) Save(batch []Record) error {
	var buf bytes.Buffer
	if len(batch) == 1 {
		buf.Write(batch[0].Data)
	} else {
		buf.WriteByte('[')
		for i, row := range batch {
			if i > 0 {
				buf.WriteByte(',')
			}
			buf.Write(row.Data)
		}
		buf.WriteByte(']')
	}
	buf.WriteByte('\n')
	if _, err := j.file.Write(buf.Bytes()); err != nil {
		return err
	}
	return j.file.Sync()
}

func (j journal) Load() (map[string][]byte, error) {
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

func Open(path string, readOnly bool) (Store, error) {
	if path == "" {
		return memory{}, nil
	}
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, err
	}
	var lock *flock.Flock
	if !readOnly {
		if err = os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
			return nil, err
		}
		lock = flock.New(path + ".lock")
		acquired, err := lock.TryLock()
		if err != nil || !acquired {
			_ = lock.Close()
			return nil, errors.Join(ErrBusy, err)
		}
	}
	flags := os.O_RDONLY
	if !readOnly {
		flags = os.O_CREATE | os.O_RDWR
	}
	file, err := os.OpenFile(path, flags, 0o600)
	var storage Store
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
	if err != nil || lock == nil {
		return storage, err
	}
	return locked{storage, lock}, nil
}

type locked struct {
	Store
	lock *flock.Flock
}

func (s locked) Close() error {
	return errors.Join(s.Store.Close(), s.lock.Close())
}
