package replica

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

// Serialize writes to one session. Waiting for an occupied slot must not
// block readers, unrelated sessions or a caller that cancels its request.
func (d *Directory) begin(ctx context.Context, id string) (func(), error) {
	if err := checkID(id); err != nil {
		return nil, err
	}
	if runtime.GOOS == "windows" {
		id = strings.ToLower(id)
	}
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		d.mu.Lock()
		previous := d.writing[id]
		if previous == nil {
			done := make(chan struct{})
			d.writing[id] = done
			d.mu.Unlock()
			return func() {
				d.mu.Lock()
				delete(d.writing, id)
				close(done)
				d.mu.Unlock()
			}, nil
		}
		d.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-previous:
		}
	}
}

// PutResult distinguishes a new slot from a retry, an occupied slot and a
// writer that started past the remote head.
type PutResult struct {
	Reason string `json:"reason,omitempty"`
	Type   string `json:"type"`
	To     int64  `json:"to,omitempty"`
	Device string `json:"device,omitempty"`
	Head   *int64 `json:"head,omitempty"`
}

func (d *Directory) PutBatch(ctx context.Context, id string, b BatchInfo, body io.Reader) (PutResult, error) {
	if !b.valid() || b.Folded {
		return PutResult{}, errors.New("invalid new batch")
	}
	finish, err := d.begin(ctx, id)
	if err != nil {
		return PutResult{}, err
	}
	defer finish()
	if err := ctx.Err(); err != nil {
		return PutResult{}, err
	}
	existing, err := d.slot(id, b.After)
	if err == nil {
		return PutResult{Type: "exists", To: existing.To, Device: existing.Device}, nil
	}
	if !errors.Is(err, fs.ErrNotExist) {
		return PutResult{}, err
	}
	h, err := d.head(ctx, id)
	if err != nil {
		return PutResult{}, err
	}
	if h.Head != b.After {
		return PutResult{Type: "not_head", Head: &h.Head}, nil
	}
	if h.Head == 0 {
		if err := d.prepare(id); err != nil {
			return PutResult{}, err
		}
	}
	if err := d.write(ctx, bodyName(id, "batches", b.After), body); err != nil {
		return PutResult{}, err
	}
	// The slot publishes the body. A retry after this point sees "exists".
	if err := d.writeJSON(ctx, slotName(id, b.After), b); err != nil {
		return PutResult{}, err
	}
	h = folderHead{Head: b.To, Device: b.Device, At: time.Now().UnixMilli()}
	if err := d.writeJSON(ctx, filepath.Join(id, "head.json"), h); err != nil {
		return PutResult{}, err
	}
	return PutResult{Type: "created"}, nil
}

func (d *Directory) prepare(id string) error {
	for _, folder := range []string{"slots", "batches"} {
		if err := d.root.MkdirAll(filepath.Join(id, folder), 0o700); err != nil {
			return err
		}
	}
	if err := d.flush(id); err != nil {
		return err
	}
	return d.flush(".")
}

func (d *Directory) PutMeta(ctx context.Context, id string, meta map[string]any) error {
	if meta == nil {
		return errors.New("expected a metadata object")
	}
	finish, err := d.begin(ctx, id)
	if err != nil {
		return err
	}
	defer finish()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.prepare(id); err != nil {
		return err
	}
	return d.writeJSON(ctx, filepath.Join(id, "meta.json"), meta)
}

func (d *Directory) PutSnapshot(ctx context.Context, id string, to int64, body io.Reader) error {
	if !validSeq(to) {
		return errors.New("invalid snapshot sequence")
	}
	finish, err := d.begin(ctx, id)
	if err != nil {
		return err
	}
	defer finish()
	if err := ctx.Err(); err != nil {
		return err
	}
	if err := d.root.Mkdir(filepath.Join(id, "snapshots"), 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
		return err
	}
	if err := d.flush(id); err != nil {
		return err
	}
	return d.write(ctx, bodyName(id, "snapshots", to), body)
}

func (d *Directory) writeJSON(ctx context.Context, path string, value any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return d.write(ctx, path, bytes.NewReader(raw))
}

type contextReader struct {
	ctx context.Context
	src io.Reader
}

func (r contextReader) Read(p []byte) (int, error) {
	if err := r.ctx.Err(); err != nil {
		return 0, err
	}
	return r.src.Read(p)
}

func (d *Directory) write(ctx context.Context, path string, body io.Reader) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	if body == nil {
		return errors.New("missing sync body")
	}
	tmp := path + "." + rand.Text() + ".tmp"
	f, err := d.root.OpenFile(tmp, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = d.root.Remove(tmp) }()
	_, err = io.Copy(f, contextReader{ctx: ctx, src: body})
	if err == nil {
		err = f.Sync()
	}
	if err = errors.Join(err, f.Close(), ctx.Err()); err != nil {
		return err
	}
	if err = d.root.Rename(tmp, path); err != nil {
		return err
	}
	return d.flush(filepath.Dir(path))
}

func (d *Directory) flush(path string) error {
	if runtime.GOOS == "windows" {
		return nil
	}
	dir, err := d.root.Open(path)
	if err != nil {
		return err
	}
	return errors.Join(dir.Sync(), dir.Close())
}

// FoldBatches keeps each slot and drops its payload. The caller publishes
// a covering snapshot before invoking this maintenance operation.
func (d *Directory) FoldBatches(ctx context.Context, id string, afters []int64) error {
	finish, err := d.begin(ctx, id)
	if err != nil {
		return err
	}
	defer finish()
	for _, after := range afters {
		if err := ctx.Err(); err != nil {
			return err
		}
		b, err := d.slot(id, after)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return err
		}
		if !b.Folded {
			b.Folded = true
			if err := d.writeJSON(ctx, slotName(id, after), b); err != nil {
				return err
			}
		}
		if err := d.remove(bodyName(id, "batches", after)); err != nil {
			return err
		}
	}
	return nil
}

func (d *Directory) DeleteSnapshots(ctx context.Context, id string, seqs []int64) error {
	finish, err := d.begin(ctx, id)
	if err != nil {
		return err
	}
	defer finish()
	for _, seq := range seqs {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validSeq(seq) {
			return errors.New("invalid snapshot sequence")
		}
		if err := d.remove(bodyName(id, "snapshots", seq)); err != nil {
			return err
		}
	}
	return nil
}

func (d *Directory) remove(name string) error {
	err := d.root.Remove(name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return d.flush(filepath.Dir(name))
}
