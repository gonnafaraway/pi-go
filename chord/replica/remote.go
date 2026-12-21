package replica

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
)

const SyncProtocol = 1

var ErrHistoryUnavailable = errors.New("remote history does not continue from the local head")

type BatchInfo struct {
	After   int64  `json:"after"`
	To      int64  `json:"to"`
	Device  string `json:"device"`
	Folded  bool   `json:"folded,omitempty"`
	Archive bool   `json:"archive,omitempty"`
}

type Listing struct {
	Batches   []BatchInfo `json:"batches"`
	Snapshots []int64     `json:"snapshots"`
}

type History struct {
	Snapshot *int64      `json:"snapshot,omitempty"`
	Batches  []BatchInfo `json:"batches"`
	Head     int64       `json:"head"`
}

func validSeq(n int64) bool { return n >= 0 && n <= maxSafeInteger }

func (b BatchInfo) valid() bool {
	return validSeq(b.After) && validSeq(b.To) && b.After < b.To
}

// History chooses the newest complete state for a fresh replica. An existing
// replica resumes inside a partially applied batch, never across an archive.
func (l Listing) History(from int64) (History, error) {
	if !validSeq(from) {
		return History{}, errors.New("invalid local head")
	}
	chain := make(map[int64]BatchInfo, len(l.Batches))
	for _, batch := range l.Batches {
		if !batch.valid() {
			return History{}, errors.New("invalid batch interval")
		}
		if _, duplicate := chain[batch.After]; duplicate {
			return History{}, fmt.Errorf("duplicate slot at %d", batch.After)
		}
		chain[batch.After] = batch
	}
	h := History{Head: from, Batches: []BatchInfo{}}
	if from == 0 {
		for _, to := range l.Snapshots {
			if !validSeq(to) {
				return History{}, errors.New("invalid snapshot sequence")
			}
			if h.Snapshot == nil || to > h.Head {
				h.Snapshot = &to
				h.Head = to
			}
		}
	} else {
		for _, batch := range l.Batches {
			if batch.After < from && from < batch.To {
				if len(h.Batches) > 0 {
					return History{}, errors.New("overlapping remote batches")
				}
				h.Batches = append(h.Batches, batch)
				h.Head = batch.To
			}
		}
	}
	for {
		next, ok := chain[h.Head]
		if !ok {
			break
		}
		if from == 0 && next.Archive {
			h.Snapshot = nil
			h.Batches = h.Batches[:0]
		}
		h.Batches = append(h.Batches, next)
		h.Head = next.To
	}
	for head := int64(0); ; {
		next, ok := chain[head]
		if !ok {
			break
		}
		if next.To > h.Head {
			return History{}, fmt.Errorf("%w at %d", ErrHistoryUnavailable, h.Head)
		}
		head = next.To
	}
	return h, nil
}

// Source exposes Chord sync bodies. The caller closes each returned reader.
// A missing or folded body is reported with fs.ErrNotExist.
type Source interface {
	List(ctx context.Context, id string) (Listing, error)
	GetSnapshot(ctx context.Context, id string, to int64) (io.ReadCloser, error)
	GetBatch(ctx context.Context, id string, after int64) (io.ReadCloser, error)
}

// Pull publishes all selected bodies together. A concurrent local import wins
// over this pull. An incomplete history requires a fresh replica.
func (r *Replica) Pull(ctx context.Context, source Source, id string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	previous := r.read()
	staged := Replica{current: previous}
	listing, err := source.List(ctx, id)
	if err != nil {
		return err
	}
	h, err := listing.History(staged.Head())
	if err != nil {
		return err
	}
	if h.Snapshot != nil {
		body, err := source.GetSnapshot(ctx, id, *h.Snapshot)
		if err := staged.consume(ctx, body, err, *h.Snapshot, true); err != nil {
			return err
		}
	}
	for _, batch := range h.Batches {
		if err := ctx.Err(); err != nil {
			return err
		}
		if batch.Folded || batch.Archive && staged.read() != nil {
			return fmt.Errorf("%w at %d", ErrHistoryUnavailable, staged.Head())
		}
		body, err := source.GetBatch(ctx, id, batch.After)
		if err := staged.consume(ctx, body, err, batch.To, batch.Archive); err != nil {
			return err
		}
	}
	if staged.current == previous {
		return ctx.Err()
	}
	return r.publish(ctx, previous, staged.current)
}

func (r *Replica) consume(ctx context.Context, body io.ReadCloser, openErr error, to int64, archive bool) error {
	if errors.Is(openErr, fs.ErrNotExist) {
		return fmt.Errorf("%w at %d", ErrHistoryUnavailable, r.Head())
	}
	if openErr != nil {
		return openErr
	}
	var err error
	if archive {
		err = r.Restore(ctx, body)
		if err == nil && r.Head() != to {
			err = fmt.Errorf("snapshot ends at %d, want %d", r.Head(), to)
		}
	} else {
		err = r.Apply(ctx, body, to)
	}
	return errors.Join(err, body.Close())
}
