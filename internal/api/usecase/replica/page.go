package replica

import (
	"bytes"
	"container/heap"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/gonnafaraway/pi-go/internal/api/domain/chord"
)

// PageOptions selects rows in one direction. Where uses the same JSON
// condition as recorded table writes. Omit it to select every row.
type PageOptions struct {
	Where      json.RawMessage
	OrderBy    []string
	Descending bool
	After      string
	Limit      int
}

// Page contains detached rows and an opaque cursor, empty on the final page.
type Page struct {
	Rows []Row
	Next string
}

type pageCursor struct {
	Table     string   `json:"t"`
	Order     []string `json:"o"`
	Direction string   `json:"d"`
	Values    []any    `json:"v"`
}

var errCursor = errors.New("invalid Chord cursor for table order")

func (t *table) cursor(opts PageOptions) (pageCursor, error) {
	if len(opts.OrderBy) > 0 && !t.validKeys(opts.OrderBy, false) {
		return pageCursor{}, errors.New("expected distinct required string or integer columns")
	}
	c := pageCursor{Table: t.Table, Order: slices.Clone(opts.OrderBy), Direction: "asc"}
	for _, name := range t.Key {
		if !slices.Contains(opts.OrderBy, name) {
			c.Order = append(c.Order, name)
		}
	}
	if opts.Descending {
		c.Direction = "desc"
	}
	if opts.After == "" {
		return c, nil
	}
	if len(opts.After) > base64.RawURLEncoding.EncodedLen(maxLineBytes) {
		return pageCursor{}, errCursor
	}
	encoding := base64.RawURLEncoding
	if strings.HasSuffix(opts.After, "=") {
		encoding = base64.URLEncoding
	}
	data, err := encoding.DecodeString(opts.After)
	var supplied pageCursor
	if err != nil || !utf8.Valid(data) || json.Unmarshal(data, &supplied) != nil || supplied.Table != c.Table ||
		supplied.Direction != c.Direction || !slices.Equal(supplied.Order, c.Order) || len(supplied.Values) != len(c.Order) {
		return pageCursor{}, errCursor
	}
	for i, name := range c.Order {
		if !t.Columns[name].accepts(supplied.Values[i]) {
			return pageCursor{}, errCursor
		}
	}
	c.Values = supplied.Values
	return c, nil
}

func (c pageCursor) encode(last Row) (string, error) {
	c.Values = make([]any, len(c.Order))
	for i, name := range c.Order {
		c.Values[i] = last.Values[name]
	}
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	if err := enc.Encode(c); err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(bytes.TrimSpace(buf.Bytes())), nil
}

func (r *Replica) selection(name string, where json.RawMessage) (*table, condition, error) {
	state := r.read()
	if state == nil || state.tables[name] == nil {
		return nil, nil, fmt.Errorf("unknown Chord table %q", name)
	}
	tab := state.tables[name]
	if len(where) == 0 {
		return tab, func(Row) truth { return yes }, nil
	}
	var raw any
	if err := json.Unmarshal(where, &raw); err != nil {
		return nil, nil, fmt.Errorf("decode Chord condition: %w", err)
	}
	check, err := tab.where(raw, 0)
	return tab, check, err
}

// Count counts matching rows in one published snapshot.
func (r *Replica) Count(ctx context.Context, name string, where json.RawMessage) (int, error) {
	tab, check, err := r.selection(name, where)
	if err != nil {
		return 0, err
	}
	count := 0
	for _, row := range tab.rows {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if check(row) == yes {
			count++
		}
	}
	return count, ctx.Err()
}

// Page reads one published snapshot. Order ties are broken by the remaining
// key columns. A subsequent call can see newer commits, just like Pi's readPage.
func (r *Replica) Page(ctx context.Context, name string, opts PageOptions) (Page, error) {
	if opts.Limit < 1 || float64(opts.Limit) > chord.MaxSafeInteger {
		return Page{}, errors.New("expected a positive page size within the safe integer range")
	}
	tab, check, err := r.selection(name, opts.Where)
	if err != nil {
		return Page{}, err
	}
	cursor, err := tab.cursor(opts)
	if err != nil {
		return Page{}, err
	}
	h := &pageHeap{pageCursor: cursor}
	more := false
	for _, row := range tab.rows {
		if err := ctx.Err(); err != nil {
			return Page{}, err
		}
		if check(row) != yes || !cursor.after(row) {
			continue
		}
		if h.Len() < opts.Limit {
			heap.Push(h, row)
			continue
		}
		more = true
		if h.compare(row, h.rows[0]) < 0 {
			h.rows[0] = row
			heap.Fix(h, 0)
		}
	}
	if err := ctx.Err(); err != nil {
		return Page{}, err
	}
	slices.SortFunc(h.rows, h.compare)
	page := Page{Rows: make([]Row, len(h.rows))}
	for i, row := range h.rows {
		if err := ctx.Err(); err != nil {
			return Page{}, err
		}
		page.Rows[i] = detached(row)
	}
	if more {
		page.Next, err = cursor.encode(h.rows[len(h.rows)-1])
	}
	return page, err
}

func (c pageCursor) after(row Row) bool {
	if c.Values == nil {
		return true
	}
	for i, name := range c.Order {
		if n := compareValues(row.Values[name], c.Values[i]); n != 0 {
			return (n < 0) == (c.Direction == "desc")
		}
	}
	return false
}

// A max-heap keeps only the requested page, even for an unbounded table.
type pageHeap struct {
	pageCursor
	rows []Row
}

func (h *pageHeap) compare(a, b Row) int {
	for _, name := range h.Order {
		if n := compareValues(a.Values[name], b.Values[name]); n != 0 {
			if h.Direction == "desc" {
				return -n
			}
			return n
		}
	}
	return 0
}

func (h *pageHeap) Len() int           { return len(h.rows) }
func (h *pageHeap) Less(i, j int) bool { return h.compare(h.rows[i], h.rows[j]) > 0 }
func (h *pageHeap) Swap(i, j int)      { h.rows[i], h.rows[j] = h.rows[j], h.rows[i] }
func (h *pageHeap) Push(x any)         { h.rows = append(h.rows, x.(Row)) }
func (h *pageHeap) Pop() any {
	i := len(h.rows) - 1
	row := h.rows[i]
	h.rows[i] = Row{}
	h.rows = h.rows[:i]
	return row
}
