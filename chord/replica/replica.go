package replica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"sync"
)

var ErrConflict = errors.New("replica changed during import")

type state struct {
	head   int64
	nextID int64
	docs   map[int64]Document
	tables tableSet
}

// Replica is a read-only projection of Chord documents and tables. Imports are
// staged outside the lock and published once the entire body is verified.
type Replica struct {
	mu      sync.RWMutex
	current *state
}

func (r *Replica) read() *state {
	r.mu.RLock()
	defer r.mu.RUnlock()
	return r.current
}

func (r *Replica) Head() int64 {
	if s := r.read(); s != nil {
		return s.head
	}
	return 0
}

// Get returns a detached copy. Callers may edit it without affecting later
// deltas or other readers.
func (r *Replica) Get(id int64) (Document, bool) {
	s := r.read()
	if s == nil {
		return Document{}, false
	}
	doc, ok := s.docs[id]
	if !ok || doc.Record.RetiredAt != 0 {
		return Document{}, false
	}
	data, err := json.Marshal(doc)
	if err != nil {
		return Document{}, false
	}
	var detached Document
	if json.Unmarshal(data, &detached) != nil {
		return Document{}, false
	}
	return detached, true
}

func (r *Replica) publish(ctx context.Context, previous, next *state) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	if r.current != previous {
		return ErrConflict
	}
	if previous != nil && next.head < previous.head {
		return errors.New("refusing to roll back the replica")
	}
	r.current = next
	return nil
}

// Apply accepts a v2 batch ending at to. Already applied commits at the start
// of a retransmitted batch are skipped.
func (r *Replica) Apply(ctx context.Context, body io.Reader, to int64) error {
	previous := r.read()
	var prior tableSet
	next := &state{docs: map[int64]Document{}, nextID: 1, tables: make(tableSet)}
	if previous != nil {
		next.head = previous.head
		next.nextID = previous.nextID
		next.docs = maps.Clone(previous.docs)
		prior = previous.tables
		next.tables = maps.Clone(prior)
	}
	err := DecodeBatch(ctx, body, func(c Commit) error {
		if c.Seq > to {
			return errors.New("commit exceeds batch end")
		}
		if c.Seq <= next.head {
			return nil
		}
		if c.NextID < next.nextID {
			return errors.New("allocator moved backwards")
		}
		for i, raw := range c.Writes {
			if err := ctx.Err(); err != nil {
				return err
			}
			if err := next.applyWrite(ctx, prior, c.Seq, raw); err != nil {
				return fmt.Errorf("write %d: %w", i, err)
			}
		}
		next.head, next.nextID = c.Seq, c.NextID
		return nil
	})
	if err != nil {
		return err
	}
	if next.head != to {
		return fmt.Errorf("batch stopped at %d, expected %d", next.head, to)
	}
	return r.publish(ctx, previous, next)
}
