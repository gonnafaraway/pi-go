// Package chord defines the shared backup protocol and validates remote history.
package chord

import (
	"errors"
	"fmt"
)

const MaxSafeInteger = 1<<53 - 1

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

func ValidSequence(n int64) bool { return n >= 0 && n <= MaxSafeInteger }

func (b BatchInfo) Valid() bool {
	return ValidSequence(b.After) && ValidSequence(b.To) && b.After < b.To
}

// History chooses the newest complete state for a fresh replica. An existing
// replica resumes inside a partially applied batch, never across an archive.
func (l Listing) History(from int64) (History, error) {
	if !ValidSequence(from) {
		return History{}, errors.New("invalid local head")
	}
	chain := make(map[int64]BatchInfo, len(l.Batches))
	for _, batch := range l.Batches {
		if !batch.Valid() {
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
			if !ValidSequence(to) {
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

// PutResult distinguishes a new slot from a retry, an occupied slot and a
// writer that started past the remote head.
type PutResult struct {
	Reason string `json:"reason,omitempty"`
	Type   string `json:"type"`
	To     int64  `json:"to,omitempty"`
	Device string `json:"device,omitempty"`
	Head   *int64 `json:"head,omitempty"`
}

// SyncState is a per-device bookmark. Keep the local state directory
// separate from the shared backup directory.
type SyncState struct {
	SyncedHead int64  `json:"syncedHead"`
	SyncedHash string `json:"syncedHash,omitempty"`
	Pulling    *int64 `json:"pulling,omitempty"`
}

func (s SyncState) Valid() bool {
	return ValidSequence(s.SyncedHead) && (s.Pulling == nil || ValidSequence(*s.Pulling))
}
