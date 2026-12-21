package radius

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/url"
	"strconv"

	"github.com/gonnafaraway/pi-go/chord/replica"
)

type slot struct {
	After   *int64          `json:"after"`
	To      *int64          `json:"to"`
	Device  *string         `json:"device"`
	Folded  json.RawMessage `json:"folded"`
	Archive json.RawMessage `json:"archive"`
}

func (r *Remote) List(ctx context.Context, id string) (replica.Listing, error) {
	var wire struct {
		Batches   []slot   `json:"batches"`
		Snapshots []*int64 `json:"snapshots"`
	}
	err := r.decode(ctx, id, "", &wire)
	if errors.Is(err, fs.ErrNotExist) {
		return replica.Listing{Batches: []replica.BatchInfo{}, Snapshots: []int64{}}, nil
	}
	if err != nil {
		return replica.Listing{}, err
	}
	if wire.Batches == nil || wire.Snapshots == nil {
		return replica.Listing{}, ErrMalformed
	}
	out := replica.Listing{
		Batches:   make([]replica.BatchInfo, len(wire.Batches)),
		Snapshots: make([]int64, len(wire.Snapshots)),
	}
	for i, b := range wire.Batches {
		if b.After == nil || b.To == nil || b.Device == nil || !validSeq(*b.After) || !validSeq(*b.To) {
			return replica.Listing{}, ErrMalformed
		}
		out.Batches[i] = replica.BatchInfo{
			After:   *b.After,
			To:      *b.To,
			Device:  *b.Device,
			Archive: string(b.Archive) == "true",
			Folded:  string(b.Folded) == "true",
		}
	}
	for i, at := range wire.Snapshots {
		if at == nil || !validSeq(*at) {
			return replica.Listing{}, ErrMalformed
		}
		out.Snapshots[i] = *at
	}
	return out, nil
}

type Page struct {
	Sessions []replica.SessionSummary `json:"sessions"`
	Cursor   string                   `json:"cursor"`
	More     bool                     `json:"more"`
}

type session struct {
	ID         *string         `json:"id"`
	Head       *int64          `json:"head"`
	Meta       json.RawMessage `json:"meta"`
	HeadDevice json.RawMessage `json:"headDevice"`
	HeadAt     json.RawMessage `json:"headAt"`
}

func (s session) summary() (replica.SessionSummary, error) {
	if s.ID == nil || s.Head == nil || !validSeq(*s.Head) {
		return replica.SessionSummary{}, ErrMalformed
	}
	out := replica.SessionSummary{ID: *s.ID, Head: *s.Head}
	if s.Meta != nil && string(s.Meta) != "null" {
		if s.Meta[0] != '{' {
			return replica.SessionSummary{}, ErrMalformed
		}
		out.Meta = s.Meta
	}
	if s.HeadDevice != nil && (string(s.HeadDevice) == "null" || json.Unmarshal(s.HeadDevice, &out.HeadDevice) != nil) {
		return replica.SessionSummary{}, ErrMalformed
	}
	if s.HeadAt != nil && (string(s.HeadAt) == "null" || json.Unmarshal(s.HeadAt, &out.HeadAt) != nil) {
		return replica.SessionSummary{}, ErrMalformed
	}
	return out, nil
}

// Sessions returns up to 100 updates. Start with an empty cursor and retain
// the returned cursor to fetch the next page or the next set of changes.
func (r *Remote) Sessions(ctx context.Context, cursor string) (Page, error) {
	if cursor == "" {
		cursor = "0"
	}
	var wire struct {
		Sessions []session `json:"sessions"`
		Cursor   *int64    `json:"cursor"`
		More     *bool     `json:"more"`
	}
	if err := r.decode(ctx, "", "?cursor="+url.QueryEscape(cursor)+"&limit=100", &wire); err != nil {
		return Page{}, err
	}
	if wire.Sessions == nil || wire.Cursor == nil || !validSeq(*wire.Cursor) || wire.More == nil {
		return Page{}, ErrMalformed
	}
	page := Page{
		Cursor:   strconv.FormatInt(*wire.Cursor, 10),
		More:     *wire.More,
		Sessions: make([]replica.SessionSummary, len(wire.Sessions)),
	}
	for i, item := range wire.Sessions {
		summary, err := item.summary()
		if err != nil {
			return Page{}, err
		}
		page.Sessions[i] = summary
	}
	return page, nil
}

func (r *Remote) GetMeta(ctx context.Context, id string) (json.RawMessage, error) {
	var meta json.RawMessage
	if err := r.decode(ctx, id, "/meta", &meta); err != nil {
		return nil, err
	}
	if len(meta) == 0 || meta[0] != '{' {
		return nil, ErrMalformed
	}
	return meta, nil
}

func (r *Remote) PutMeta(ctx context.Context, id string, meta map[string]any) error {
	if meta == nil {
		return errors.New("missing session metadata")
	}
	raw, err := json.Marshal(meta)
	if err != nil {
		return err
	}
	return r.change(ctx, http.MethodPut, id, "/meta", "application/json", bytes.NewReader(raw))
}

func (r *Remote) DeleteSession(ctx context.Context, id string) error {
	return r.change(ctx, http.MethodDelete, id, "", "", nil)
}

func (r *Remote) change(ctx context.Context, method, id, tail, kind string, body io.Reader) error {
	resp, err := r.request(ctx, method, id, tail, kind, body)
	if err != nil {
		return err
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= 200 && resp.StatusCode < 300 {
		return nil
	}
	failure, _ := responseError(resp)
	return failure
}
