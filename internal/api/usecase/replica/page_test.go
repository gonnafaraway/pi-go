package replica

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"slices"
	"testing"
)

const pageTable = "demo:pages"

func pageReplica(t *testing.T) (*Replica, []map[string]any) {
	t.Helper()
	tab := &table{Schema: Schema{Table: pageTable, Key: []string{"owner", "id"}, Columns: map[string]Column{
		"owner": {Type: "str"}, "id": {Type: "int"}, "score": {Type: "int"}, "title": {Type: "str", Optional: true},
	}}, rows: map[string]Row{}}
	var source []map[string]any
	for _, owner := range []string{"<a&b>", "Мир", "😺"} {
		for i := range 5 {
			var title any
			if i%2 == 0 {
				title = "done"
			}
			values := map[string]any{"owner": owner, "id": float64(i), "score": float64(i%3) - 1, "title": title}
			key, err := tab.key(values)
			if err != nil {
				t.Fatal(err)
			}
			tab.rows[key] = Row{Values: values, Version: 1}
			source = append(source, values)
		}
	}
	return &Replica{current: &state{tables: tableSet{pageTable: tab}}}, source
}

func TestTablePages(t *testing.T) {
	r, _ := pageReplica(t)
	ctx := t.Context()
	opts := PageOptions{
		Where:   json.RawMessage(`{"not":{"isNull":"title"}}`),
		OrderBy: []string{"score", "owner"},
		Limit:   3,
	}
	count, err := r.Count(ctx, pageTable, opts.Where)
	if err != nil || count != 9 {
		t.Fatal(count, err)
	}
	var ids []int
	for i := range 3 {
		p, err := r.Page(ctx, pageTable, opts)
		if err != nil || len(p.Rows) != 3 || (p.Next == "") != (i == 2) {
			t.Fatal(i, p, err)
		}
		for _, row := range p.Rows {
			ids = append(ids, int(row.Values["id"].(float64)))
			row.Values["score"] = "mutated"
		}
		opts.After = p.Next
	}
	if !slices.Equal(ids, []int{0, 0, 0, 4, 4, 4, 2, 2, 2}) {
		t.Fatal(ids)
	}
	row, ok := r.Row(pageTable, "Мир", 0)
	if !ok || row.Values["score"] != float64(-1) {
		t.Fatal(row)
	}
	opts.Where = json.RawMessage(`{"or":[]}`)
	empty, err := r.Page(ctx, pageTable, opts)
	if err != nil || len(empty.Rows) > 0 || empty.Next != "" {
		t.Fatal(empty, err)
	}
}

func TestRejectInvalidTablePage(t *testing.T) {
	r, _ := pageReplica(t)
	ctx := t.Context()
	p, err := r.Page(ctx, pageTable, PageOptions{Limit: 1})
	if err != nil || p.Next == "" {
		t.Fatal(err)
	}
	for _, opts := range []PageOptions{
		{},
		{Limit: -1},
		{Limit: 1, OrderBy: []string{"id", "id"}},
		{Limit: 1, OrderBy: []string{"title"}},
		{Limit: 1, OrderBy: []string{"missing"}},
		{Limit: 1, Where: json.RawMessage(`{"missing":[] }`)},
		{Limit: 1, After: p.Next, Descending: true},
		{Limit: 1, After: p.Next, OrderBy: []string{"id"}},
		{Limit: 1, After: "bad!"},
	} {
		if _, err := r.Page(ctx, pageTable, opts); err == nil {
			t.Fatal(opts)
		}
	}
	for _, raw := range []string{
		`{"t":"else:where","o":["owner","id"],"d":"asc","v":["a",1]}`,
		`{"t":"demo:pages","o":["owner","id"],"d":"asc","v":["a",1.3]}`,
		`{"t":"demo:pages","o":["owner","id"],"d":"asc","v":["a"]}`,
		`{"t":"demo:pages","o":["owner","id"],"d":"asc","v":[null,0]}`,
	} {
		opts := PageOptions{Limit: 1, After: base64.RawURLEncoding.EncodeToString([]byte(raw))}
		if _, err := r.Page(ctx, pageTable, opts); !errors.Is(err, errCursor) {
			t.Fatal(raw, err)
		}
	}
	ctx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := r.Page(ctx, pageTable, PageOptions{Limit: 1}); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if _, err := r.Count(ctx, pageTable, nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

func TestPageAgainstPiSQLite(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to original Pi checkout")
	}
	r, source := pageReplica(t)
	type result struct {
		Rows []map[string]any `json:"rows"`
		Next string           `json:"next"`
	}
	var cases []map[string]any
	var got []result
	for _, direction := range []string{"asc", "desc"} {
		for _, raw := range []string{"", `{"gte":["score",0]}`, `{"isNull":"title"}`, `{"prefix":["owner","М"]}`} {
			opts := PageOptions{Limit: 3, OrderBy: []string{"score"}, Descending: direction == "desc"}
			if raw != "" {
				opts.Where = json.RawMessage(raw)
			}
			for i := 0; ; i++ {
				if i >= len(source) {
					t.Fatal("cursor did not advance")
				}
				cases = append(cases, map[string]any{
					"order": []string{"score", "owner", "id"}, "direction": direction,
					"where": opts.Where, "limit": opts.Limit, "after": opts.After,
				})
				page, err := r.Page(t.Context(), pageTable, opts)
				if err != nil {
					t.Fatal(err)
				}
				res := result{Next: page.Next}
				for _, row := range page.Rows {
					res.Rows = append(res.Rows, row.Values)
				}
				got = append(got, res)
				if page.Next == "" {
					break
				}
				opts.After = page.Next
			}
		}
	}
	data, err := json.Marshal(map[string]any{"rows": source, "cases": cases})
	if err != nil {
		t.Fatal(err)
	}
	script := filepath.Join("..", "..", "..", "..", "benchmarks", "chord-page.mjs")
	cmd := exec.CommandContext(t.Context(), "node", "--no-warnings", "--experimental-strip-types", script, root)
	cmd.Stdin = bytes.NewReader(data)
	raw, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatal(err, string(raw))
	}
	var want []result
	if err := json.Unmarshal(raw, &want); err != nil || len(want) != len(got) {
		t.Fatal(err, string(raw))
	}
	for i, res := range got {
		if !reflect.DeepEqual(res, want[i]) {
			t.Fatalf("page %d: Go %#v, Pi %#v", i, res, want[i])
		}
	}
	t.Logf("%d pages and cursors matched Pi", len(got))
}
