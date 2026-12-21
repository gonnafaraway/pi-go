package replica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"iter"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

func EncodeSnapshot(ctx context.Context, w io.Writer, parts iter.Seq[json.RawMessage]) error {
	return encode(ctx, w, func(emit func(any) error) error {
		for part := range parts {
			if err := emit(part); err != nil {
				return err
			}
		}
		return nil
	})
}

func DecodeSnapshot(ctx context.Context, r io.Reader, visit func(json.RawMessage) error) error {
	return lines(ctx, r, true, func(data []byte) error {
		var part json.RawMessage
		if err := json.Unmarshal(data, &part); err != nil {
			return err
		}
		return visit(part)
	})
}

type archive struct {
	state
	ctx      context.Context
	table    string
	manifest bool
	ended    bool
	count    int64
	id       int64
	seq      int64
	version  int64
}

func (a *archive) completeDocument() error {
	if a.id == 0 {
		return nil
	}
	doc := a.docs[a.id]
	if doc.Record.RetiredAt == 0 && (a.seq == 0 || a.version != doc.Record.Version) {
		return fmt.Errorf("document %d is missing its current base or version", a.id)
	}
	return nil
}

func (a *archive) accept(data json.RawMessage) error {
	var part struct {
		write
		Format  int64  `json:"format"`
		Schema  int64  `json:"schema"`
		LastSeq *int64 `json:"lastSeq"`
		NextID  int64  `json:"nextId"`
		Writes  *int64 `json:"writes"`
	}
	if err := json.Unmarshal(data, &part); err != nil {
		return err
	}
	if !a.manifest {
		if part.Kind != "manifest" || part.Format != 1 || !positive(part.Schema) || part.LastSeq == nil ||
			*part.LastSeq < 0 || *part.LastSeq > chord.MaxSafeInteger || !positive(part.NextID) {
			return errors.New("invalid archive manifest")
		}
		a.manifest = true
		a.head = *part.LastSeq
		a.nextID = part.NextID
		return nil
	}
	if a.ended {
		return errors.New("unexpected data after end of snapshot")
	}
	switch part.Kind {
	case "table", "put", "index":
		var item struct{ Table string }
		if err := json.Unmarshal(data, &item); err != nil {
			return err
		}
		if a.id != 0 || part.Kind == "table" && a.tables[item.Table] != nil ||
			part.Kind != "table" && item.Table != a.table {
			return errors.New("unexpected table archive order")
		}
		if err := a.tables.apply(a.ctx, nil, part.Kind, data); err != nil {
			return err
		}
		a.table = item.Table
	case "document.create":
		if err := a.completeDocument(); err != nil {
			return err
		}
		record := part.Record
		if record == nil || !record.valid() || record.ID <= a.id || record.CreatedAt > a.head ||
			record.RetiredAt != 0 &&
				(record.RetiredAt < record.CreatedAt || record.RetiredAt > a.head) {
			return errors.New("invalid document record")
		}
		a.id, a.seq, a.version = record.ID, 0, record.Version
		a.docs[a.id] = Document{Record: *record}
	case "document.revision":
		doc := a.docs[a.id]
		if a.id == 0 || part.ID != a.id || part.Seq <= a.seq || part.Seq > a.head || part.Seq < doc.Record.CreatedAt ||
			part.Content == nil || a.seq == 0 && part.Content.Kind != "base" {
			return errors.New("invalid document revision")
		}
		if err := doc.change(part.Content, true); err != nil {
			return err
		}
		a.seq = part.Seq
		a.docs[a.id] = doc
	case "end":
		if part.Writes == nil || *part.Writes != a.count {
			return errors.New("incorrect snapshot write count")
		}
		a.ended = true
		return a.completeDocument()
	default:
		return fmt.Errorf("unsupported archive part %q", part.Kind)
	}
	a.count++
	return nil
}

// Restore replaces the projection with a complete format 1 archive.
func (r *Replica) Restore(ctx context.Context, body io.Reader) error {
	before := r.read()
	a := archive{ctx: ctx, state: state{docs: map[int64]Document{}, tables: make(tableSet)}}
	if err := DecodeSnapshot(ctx, body, a.accept); err != nil {
		return err
	}
	if !a.ended {
		return errors.New("incomplete snapshot")
	}
	return r.publish(ctx, before, &a.state)
}
