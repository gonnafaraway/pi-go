// Package modelstore caches public provider metadata for a single Pi profile.
package modelstore

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/gofrs/flock"

	"github.com/gonnafaraway/pi-go/internal/api/domain/catalog"
)

const (
	maxStore = 64 << 20
	// The embedded catalog comes from Pi revision b26feb7. Its generated
	// manifest is absent from the source distribution, so use the commit time.
	bundledAt = 1797697328000
)

var errInvalidCache = errors.New("invalid model cache")

type entry struct {
	// Returned by an authenticated Radius refresh. Never persist an account's default.
	radiusDefault string
	Source        string          `json:"source,omitempty"`
	Account       *routerAccount  `json:"openRouter,omitempty"`
	Models        []catalog.Model `json:"models"`
	ETag          string          `json:"etag,omitempty"`
	CheckedAt     int64           `json:"checkedAt"`
	LastModified  *int64          `json:"lastModified,omitempty"`
}

type Store struct {
	dir     string
	base    string
	client  *http.Client
	mu      sync.RWMutex
	entries map[string]entry
}

func Open(dir string) *Store {
	s := &Store{
		dir:  dir,
		base: "https://pi.dev",
		client: &http.Client{
			Timeout:       4 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
		},
	}
	entries, err := s.read()
	if err == nil {
		s.entries = entries
	}
	return s
}

func readEntries[T any](path string) (map[string]T, error) {
	f, err := os.Open(path)
	if errors.Is(err, os.ErrNotExist) {
		return make(map[string]T), nil
	}
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	raw, err := readLimited(f, maxStore)
	if err != nil {
		return nil, err
	}
	var entries map[string]T
	if err = json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &entries); err != nil || entries == nil {
		return nil, errInvalidCache
	}
	return entries, nil
}

func (s *Store) read() (map[string]entry, error) {
	entries, err := readEntries[entry](filepath.Join(s.dir, "models-store.pi-go.json"))
	if err != nil {
		return nil, err
	}
	for provider, value := range entries {
		value.Models = sanitize(provider, value.Models)
		entries[provider] = value
	}
	return entries, nil
}

func readLimited(r io.Reader, limit int64) ([]byte, error) {
	raw, err := io.ReadAll(io.LimitReader(r, limit+1))
	if err == nil && int64(len(raw)) > limit {
		return nil, fmt.Errorf("model data exceeds %d bytes", limit)
	}
	return raw, err
}

// Snapshot returns immutable model lists. A refresh swaps the complete map
// under the lock, so readers never observe partially downloaded providers.
func (s *Store) Snapshot() map[string][]catalog.Model {
	if s == nil {
		return nil
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	var result map[string][]catalog.Model
	for p, e := range s.entries {
		if p == "radius" || !e.current() {
			continue
		}
		if result == nil {
			result = make(map[string][]catalog.Model)
		}
		result[p] = e.Models
	}
	return result
}

func (e entry) current() bool {
	return e.LastModified != nil && *e.LastModified > bundledAt && len(e.Models) > 0
}

func (s *Store) Lookup(provider, kind, id string) (catalog.Model, bool) {
	if s == nil {
		return catalog.Model{}, false
	}
	s.mu.RLock()
	e := s.entries[provider]
	s.mu.RUnlock()
	if provider != "radius" && e.current() {
		for _, m := range e.Models {
			if m.Type == kind && m.ID == id {
				return m, true
			}
		}
	}
	return catalog.Model{}, false
}

// Update only the providers fetched by this process. Two terminals may
// refresh different accounts concurrently without losing one another's work.
func (s *Store) persist(ctx context.Context, changes map[string]entry) error {
	if err := os.MkdirAll(s.dir, 0o700); err != nil {
		return err
	}
	path := filepath.Join(s.dir, "models-store.pi-go.json")
	lock := flock.New(path + ".lock")
	defer func() { _ = lock.Close() }()
	ok, err := lock.TryLockContext(ctx, 25*time.Millisecond)
	if err != nil {
		return err
	}
	if !ok {
		return errors.New("model cache is busy")
	}
	entries, err := s.read()
	if errors.Is(err, errInvalidCache) {
		entries = make(map[string]entry)
	} else if err != nil {
		return err
	}
	for p, e := range changes {
		if e.CheckedAt >= entries[p].CheckedAt {
			entries[p] = e
		}
	}
	if err := saveEntries(ctx, path, entries); err != nil {
		return err
	}
	s.mu.Lock()
	if _, updated := changes["radius"]; !updated {
		if old, ok := s.entries["radius"]; ok {
			current := entries["radius"]
			if current.Source == old.Source && current.CheckedAt == old.CheckedAt {
				current.radiusDefault = old.radiusDefault
				entries["radius"] = current
			}
		}
	}
	s.entries = entries
	s.mu.Unlock()
	return nil
}

func saveEntries(ctx context.Context, path string, entries any) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".models-*.tmp")
	if err != nil {
		return err
	}
	defer func() { _ = os.Remove(tmp.Name()) }()
	err = json.NewEncoder(tmp).Encode(entries)
	if closeErr := tmp.Close(); err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err = ctx.Err(); err != nil {
		return err
	}
	info, err := os.Stat(tmp.Name())
	if err != nil {
		return err
	}
	if info.Size() > maxStore {
		return errors.New("model store exceeds 64 MiB")
	}
	return os.Rename(tmp.Name(), path)
}
