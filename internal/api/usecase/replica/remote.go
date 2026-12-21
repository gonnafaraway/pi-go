package replica

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

// Source exposes Chord sync bodies. The caller closes each returned reader.
// A missing or folded body is reported with fs.ErrNotExist.
type Source interface {
	List(ctx context.Context, id string) (chord.Listing, error)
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
			return fmt.Errorf("%w at %d", chord.ErrHistoryUnavailable, staged.Head())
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
		return fmt.Errorf("%w at %d", chord.ErrHistoryUnavailable, r.Head())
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
