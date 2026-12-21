package replica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

var sessionID = regexp.MustCompile(`^[A-Za-z0-9_-][A-Za-z0-9._-]*$`)

// Directory implements Pi's folder remote. As in Pi, one writer instance
// owns the directory. Readers can use it while a batch streams to disk.
type Directory struct {
	root    *os.Root
	mu      sync.Mutex
	writing map[string]chan struct{}
}

func OpenDirectory(path string) (*Directory, error) {
	root, err := os.OpenRoot(path)
	if err != nil {
		return nil, err
	}
	return &Directory{root: root, writing: make(map[string]chan struct{})}, nil
}

func (d *Directory) Close() error { return d.root.Close() }

func checkID(id string) error {
	if !sessionID.MatchString(id) || !filepath.IsLocal(id) || strings.HasSuffix(id, ".") {
		return fmt.Errorf("invalid sync session ID %q", id)
	}
	return nil
}

func slotName(id string, after int64) string {
	return filepath.Join(id, "slots", fmt.Sprintf("%016d.json", after))
}

func bodyName(id, folder string, seq int64) string {
	return filepath.Join(id, folder, fmt.Sprintf("%016d.batch", seq))
}

func (d *Directory) slot(id string, after int64) (BatchInfo, error) {
	raw, err := d.root.ReadFile(slotName(id, after))
	if err != nil {
		return BatchInfo{}, err
	}
	var b BatchInfo
	if err = json.Unmarshal(raw, &b); err != nil || b.After != after || !b.valid() {
		return BatchInfo{}, fmt.Errorf("invalid sync slot at %d", after)
	}
	return b, nil
}

func (d *Directory) GetBatch(ctx context.Context, id string, after int64) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := checkID(id); err != nil {
		return nil, err
	}
	b, err := d.slot(id, after)
	if err != nil {
		return nil, err
	}
	if b.Folded {
		return nil, fs.ErrNotExist
	}
	return d.root.Open(bodyName(id, "batches", after))
}

func (d *Directory) GetSnapshot(ctx context.Context, id string, to int64) (io.ReadCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := checkID(id); err != nil {
		return nil, err
	}
	return d.root.Open(bodyName(id, "snapshots", to))
}

func (d *Directory) sequences(ctx context.Context, id, folder, suffix string) ([]int64, error) {
	names, err := fs.ReadDir(d.root.FS(), id+"/"+folder)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, err
	}
	seqs := make([]int64, 0, len(names))
	for _, entry := range names {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		digits, ok := strings.CutSuffix(entry.Name(), suffix)
		if !ok || len(digits) != 16 || digits[0] < '0' || digits[0] > '9' {
			continue
		}
		n, err := strconv.ParseInt(digits, 10, 64)
		if err == nil && validSeq(n) {
			seqs = append(seqs, n)
		}
	}
	return seqs, nil
}

func (d *Directory) List(ctx context.Context, id string) (Listing, error) {
	if err := ctx.Err(); err != nil {
		return Listing{}, err
	}
	if err := checkID(id); err != nil {
		return Listing{}, err
	}
	starts, err := d.sequences(ctx, id, "slots", ".json")
	if err != nil {
		return Listing{}, err
	}
	batches := make([]BatchInfo, 0, len(starts))
	for _, start := range starts {
		if err := ctx.Err(); err != nil {
			return Listing{}, err
		}
		batch, err := d.slot(id, start)
		if err != nil {
			return Listing{}, err
		}
		batches = append(batches, batch)
	}
	snapshots, err := d.sequences(ctx, id, "snapshots", ".batch")
	if err != nil {
		return Listing{}, err
	}
	return Listing{Batches: batches, Snapshots: snapshots}, nil
}

type folderHead struct {
	Head   int64  `json:"head"`
	Device string `json:"device,omitempty"`
	At     int64  `json:"at,omitempty"`
}

// A slot is authoritative. Follow slots past a stale head file if a writer
// stopped after publishing the slot but before updating head.json.
func (d *Directory) head(ctx context.Context, id string) (folderHead, error) {
	raw, err := d.root.ReadFile(filepath.Join(id, "head.json"))
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return folderHead{}, err
	}
	var h folderHead
	if json.Unmarshal(raw, &h) != nil || !validSeq(h.Head) {
		h = folderHead{}
	}
	for {
		if err := ctx.Err(); err != nil {
			return folderHead{}, err
		}
		b, err := d.slot(id, h.Head)
		if errors.Is(err, fs.ErrNotExist) {
			break
		}
		if err != nil {
			return folderHead{}, err
		}
		h = folderHead{Head: b.To, Device: b.Device}
	}
	if h.Device == "" && h.Head > 0 {
		listing, err := d.List(ctx, id)
		if err != nil {
			return folderHead{}, err
		}
		for _, b := range listing.Batches {
			if b.To == h.Head {
				h.Device = b.Device
				break
			}
		}
	}
	return h, nil
}

type SessionSummary struct {
	ID         string          `json:"id"`
	Head       int64           `json:"head"`
	Meta       json.RawMessage `json:"meta,omitempty"`
	HeadDevice string          `json:"headDevice,omitempty"`
	HeadAt     int64           `json:"headAt,omitempty"`
}

func (d *Directory) Sessions(ctx context.Context) ([]SessionSummary, error) {
	entries, err := fs.ReadDir(d.root.FS(), ".")
	if err != nil {
		return nil, err
	}
	result := []SessionSummary{}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		id := entry.Name()
		if !entry.IsDir() || checkID(id) != nil {
			continue
		}
		head, err := d.head(ctx, id)
		if err != nil {
			return nil, err
		}
		meta, err := d.GetMeta(ctx, id)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return nil, err
		}
		result = append(
			result,
			SessionSummary{ID: id, Head: head.Head, HeadDevice: head.Device, HeadAt: head.At, Meta: meta},
		)
	}
	return result, nil
}

func (d *Directory) GetMeta(ctx context.Context, id string) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := checkID(id); err != nil {
		return nil, err
	}
	raw, err := d.root.ReadFile(filepath.Join(id, "meta.json"))
	if err != nil {
		return nil, err
	}
	if !json.Valid(raw) {
		return nil, errors.New("invalid session metadata")
	}
	return raw, nil
}
