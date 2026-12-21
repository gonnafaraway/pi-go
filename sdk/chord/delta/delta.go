// Package delta applies and encodes Chord JSON operation batches.
// Values use encoding/json containers, shared immutably across revisions.
package delta

import (
	changes "github.com/gonnafaraway/pi-go/internal/api/domain/chord/delta"
)

type (
	Op       = changes.Op
	Batch    = changes.Batch
	Tracker  = changes.Tracker
	Prepared = changes.Prepared
	Encoder  = changes.Encoder
	Decoder  = changes.Decoder
)

var (
	ErrPath  = changes.ErrPath
	ErrShape = changes.ErrShape
	ErrStale = changes.ErrStale
)

// Apply replays batches without mutating earlier revisions or the input operations.
func Apply(base any, batches ...Batch) (any, error) {
	return changes.Apply(base, batches...)
}

// Diff produces deterministic operations without modifying either revision.
func Diff(base, next any) Batch {
	return changes.Diff(base, next)
}

func Track(initial any) (*Tracker, error) {
	return changes.Track(initial)
}
