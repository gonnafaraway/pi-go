package replica

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
	"github.com/gonnafaraway/pi-go/internal/api/domain/chord/delta"
)

type Record struct {
	ID          int64   `json:"id"`
	Owner       string  `json:"owner"`
	Namespace   string  `json:"namespace"`
	Kind        string  `json:"kind"`
	Key         *string `json:"key,omitempty"`
	History     string  `json:"history"`
	CreatedAt   int64   `json:"createdAt"`
	RetiredAt   int64   `json:"retiredAt,omitempty"`
	Meta        *string `json:"meta,omitempty"`
	Host        *string `json:"host,omitempty"`
	Revision    int64   `json:"revision"`
	Version     int64   `json:"version"`
	Fingerprint string  `json:"fingerprint"`
}

type Document struct {
	Record Record
	Value  any
}

type content struct {
	Kind        string          `json:"kind"`
	Version     int64           `json:"version"`
	Fingerprint *string         `json:"fingerprint,omitempty"`
	Value       json.RawMessage `json:"value,omitempty"`
	Ops         delta.Batch     `json:"ops,omitempty"`
}

type write struct {
	Kind     string   `json:"kind"`
	ID       int64    `json:"id,omitempty"`
	Revision int64    `json:"revision,omitempty"`
	Seq      int64    `json:"seq,omitempty"`
	Record   *Record  `json:"record,omitempty"`
	Base     *content `json:"base,omitempty"`
	Content  *content `json:"content,omitempty"`
}

func positive(n int64) bool { return n > 0 && n <= chord.MaxSafeInteger }

func (r Record) valid() bool {
	if !positive(r.ID) || !positive(r.Revision) || !positive(r.Version) || !positive(r.CreatedAt) {
		return false
	}
	switch r.History {
	case "none", "latest", "rewindable":
		return true
	}
	return false
}

func (d *Document) change(c *content, archive bool) error {
	if c == nil || !positive(c.Version) {
		return errors.New("invalid document content")
	}
	switch c.Kind {
	case "base":
		if !archive && c.Fingerprint == nil {
			return errors.New("missing base fingerprint")
		}
		var value any
		if err := json.Unmarshal(c.Value, &value); err != nil {
			return err
		}
		d.Value = value
		d.Record.Version = c.Version
		if c.Fingerprint != nil {
			d.Record.Fingerprint = *c.Fingerprint
		}
	case "delta":
		if c.Ops == nil || d.Record.Version != c.Version {
			return errors.New("invalid delta version or operations")
		}
		next, err := delta.Apply(d.Value, c.Ops)
		if err != nil {
			return err
		}
		d.Value = next
	default:
		return errors.New("unknown document content kind")
	}
	return nil
}

func (s *state) applyWrite(ctx context.Context, prior tableSet, seq int64, raw json.RawMessage) error {
	docs := s.docs
	var w write
	if err := json.Unmarshal(raw, &w); err != nil {
		return err
	}
	switch w.Kind {
	case "document.create":
		if w.Record == nil || !w.Record.valid() || w.Record.CreatedAt != seq {
			return errors.New("invalid document creation")
		}
		if w.Record.RetiredAt != 0 || w.Record.Revision != 1 {
			return errors.New("expected a new live document")
		}
		if w.Base == nil || w.Base.Version != w.Record.Version || w.Base.Fingerprint == nil ||
			*w.Base.Fingerprint != w.Record.Fingerprint {
			return errors.New("document base does not match the record")
		}
		if _, ok := docs[w.Record.ID]; ok {
			return errors.New("document already exists")
		}
		d := Document{Record: *w.Record}
		w.Base.Kind = "base"
		if err := d.change(w.Base, false); err != nil {
			return err
		}
		docs[d.Record.ID] = d
	case "document.change", "document.retire":
		d, ok := docs[w.ID]
		if !ok || d.Record.RetiredAt != 0 || d.Record.Revision != w.Revision {
			return fmt.Errorf("document %d is not live at revision %d", w.ID, w.Revision)
		}
		if w.Kind == "document.change" {
			if w.Revision == chord.MaxSafeInteger {
				return errors.New("revision overflow")
			}
			if err := d.change(w.Content, false); err != nil {
				return err
			}
			d.Record.Revision++
		} else {
			if d.Record.History == "none" {
				delete(docs, w.ID)
				return nil
			}
			d.Record.RetiredAt = seq
			if d.Record.History == "latest" {
				d.Value = nil
			}
		}
		docs[w.ID] = d
	default:
		return s.tables.apply(ctx, prior, w.Kind, raw)
	}
	return nil
}
