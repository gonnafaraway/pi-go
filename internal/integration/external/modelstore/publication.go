package modelstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"time"

	"github.com/gofrs/flock"
)

// Published returns a snapshot of just the IDs declared by one extension.
// The shared Pi file preserves model fields the Go chat adapter does not use.
func (s *Store) Published(ids []string) (map[string]json.RawMessage, error) {
	entries, err := readEntries[json.RawMessage](filepath.Join(s.dir, "models-store.json"))
	if err != nil {
		return nil, err
	}
	out := make(map[string]json.RawMessage, len(ids))
	for _, id := range ids {
		if data, ok := entries[id]; ok {
			out[id] = data
		}
	}
	return out, nil
}

// Publish compares the previous provider entry under the writer lock. A stale
// refresh returns false so its in-memory update is skipped too. Null deletes.
func (s *Store) Publish(ctx context.Context, id string, previous, next json.RawMessage) (bool, error) {
	if id == "" || len(next) > 8<<20 {
		return false, errInvalidCache
	}
	if !bytes.Equal(next, []byte("null")) {
		if err := validatePublication(next); err != nil {
			return false, err
		}
	}
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return false, err
	}
	path := filepath.Join(s.dir, "models-store.json")
	lock := flock.New(path + ".pi-go.lock")
	defer func() { _ = lock.Close() }()
	ok, err := lock.TryLockContext(ctx, 25*time.Millisecond)
	if err != nil || !ok {
		return false, err
	}
	entries, err := readEntries[json.RawMessage](path)
	if err != nil {
		return false, err
	}
	if !sameEntry(entries[id], previous) {
		return false, nil
	}
	if bytes.Equal(next, []byte("null")) {
		delete(entries, id)
	} else {
		entries[id] = next
	}
	if err := saveEntries(ctx, path, entries); err != nil {
		return false, err
	}
	return true, nil
}

func sameEntry(a, b json.RawMessage) bool {
	if bytes.Equal(a, b) {
		return true
	}
	if a == nil || b == nil {
		return false
	}
	// The file may have been reindented or HTML escaped by a different writer.
	left, err := json.Marshal(a)
	if err != nil {
		return false
	}
	right, err := json.Marshal(b)
	return err == nil && bytes.Equal(left, right)
}

func validatePublication(raw json.RawMessage) error {
	var entry struct {
		Models                  []struct{ ID, Type string }
		Source, ETag            string
		CheckedAt, LastModified *int64
	}
	if json.Unmarshal(raw, &entry) != nil || entry.Models == nil {
		return errInvalidCache
	}
	seen := make(map[[2]string]bool, len(entry.Models))
	for _, m := range entry.Models {
		if m.Type == "" {
			m.Type = "chat"
		}
		key := [2]string{m.Type, m.ID}
		if m.ID == "" || seen[key] {
			return errors.New("expected unique model IDs within each type")
		}
		seen[key] = true
	}
	return nil
}
