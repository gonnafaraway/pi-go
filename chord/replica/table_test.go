package replica

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"reflect"
	"slices"
	"strings"
	"testing"
)

const testTable = "demo:tasks"

func mixedReplica(t testing.TB) *Replica {
	t.Helper()
	var r Replica
	raw, err := os.ReadFile("testdata/tables.gz")
	if err != nil {
		t.Fatal(err)
	}
	if err := r.Restore(t.Context(), bytes.NewReader(raw)); err != nil {
		t.Fatal(err)
	}
	return &r
}

func TestPiMixedTablesAndDocuments(t *testing.T) {
	r := mixedReplica(t)
	schema, ok := r.Schema(testTable)
	if !ok || !slices.Equal(schema.Indexes["by_ready"], []string{"ready", "owner"}) {
		t.Fatal(schema)
	}
	before, ok := r.Row(testTable, "team", 1)
	if !ok || before.Versions["data"] != 1 {
		t.Fatal(before)
	}
	if v, present := before.Values["data"]; v != nil || !present {
		t.Fatal("lost JSON null")
	}
	schema.Key[0] = "corrupted"
	schema.Indexes["by_ready"][0] = "corrupted"
	before.Values["count"] = 0
	changes := readFixture(t, "changes")
	for range 2 {
		if err := r.Apply(t.Context(), bytes.NewReader(changes), 3); err != nil {
			t.Fatal(err)
		}
	}
	schema, ok = r.Schema(testTable)
	if !ok || schema.Version != 2 || !slices.Equal(schema.Key, []string{"owner", "id"}) ||
		!slices.Equal(schema.Indexes["by_name"], []string{"name"}) ||
		len(schema.Indexes) != 1 ||
		schema.Columns["note"].Type != "" {
		t.Fatal(schema)
	}
	row, ok := r.Row(testTable, "team", 1)
	if !ok || row.Values["name"] != "done-1!" || row.Values["count"] != float64(14) ||
		row.Values["score"] != float64(42) ||
		row.Versions["data"] != 2 {
		t.Fatal(row)
	}
	row.Values["data"].(map[string]any)["changed"] = false
	again, _ := r.Row(testTable, "team", 1)
	if again.Values["data"].(map[string]any)["changed"] != true {
		t.Fatal("nested row alias")
	}
	for _, id := range []int{2, 3} {
		if _, ok := r.Row(testTable, "team", id); ok {
			t.Fatal("deleted row visible", id)
		}
	}
	doc, ok := r.Get(1)
	if !ok || doc.Value.(map[string]any)["text"] != "Hello, мир!" {
		t.Fatal(doc)
	}
}

func TestMixedBatchRejectsDivergenceAtomically(t *testing.T) {
	r := mixedReplica(t)
	ctx := t.Context()
	before := r.read()
	var commits []Commit
	err := DecodeBatch(
		ctx,
		bytes.NewReader(readFixture(t, "changes")),
		func(c Commit) error { commits = append(commits, c); return nil },
	)
	if err != nil {
		t.Fatal(err)
	}
	last := &commits[len(commits)-1]
	last.Writes = append(
		last.Writes,
		json.RawMessage(`{"kind":"deleteWhere","table":"demo:tasks","where":{"gte":["count",10]},"count":5}`),
	)
	var buf bytes.Buffer
	if err := EncodeBatch(ctx, &buf, slices.Values(commits)); err != nil {
		t.Fatal(err)
	}
	if err := r.Apply(ctx, &buf, 3); err == nil {
		t.Fatal("accepted incorrect affected row count")
	}
	if before != r.read() || r.Head() != 1 {
		t.Fatal("partially published batch")
	}
	schema, _ := r.Schema(testTable)
	doc, _ := r.Get(1)
	row, _ := r.Row(testTable, "team", 1)
	if doc.Value.(map[string]any)["text"] != "Hello" || row.Values["title"] != "задача-1" ||
		schema.Columns["name"].Type != "" ||
		!slices.Equal(schema.Indexes["by_ready"], []string{"ready", "owner"}) {
		t.Fatal(doc, row, schema)
	}
}

func TestTableWriteValidation(t *testing.T) {
	r := mixedReplica(t)
	for _, write := range []string{
		`"kind":"put","version":2,"columns":{},"row":{}`,
		`"kind":"put","version":1,"columns":{"data":3},"row":{"owner":"team","id":1,"count":0,"title":"bad","ready":true,"data":null}`,
		`"kind":"alter","version":2,"edit":{"kind":"drop","name":"owner"}`,
		`"kind":"index","name":"idx","columns":["data"]`,
		`"kind":"dropIndex","name":"other"`,
		`"kind":"update","key":{"owner":"team","id":1},"set":{"id":2},"columns":{},"count":1`,
		`"kind":"updateWhere","where":{"not":{"eq":["note","missing"]}},"set":{"count":5},"columns":{},"count":2`,
		`"kind":"deleteWhere","where":{"exists":[]},"count":0`,
		`"kind":"delete","key":{"id":1},"count":0`,
		`"kind":"deleteWhere","where":{"eq":["data",0]},"count":0`,
	} {
		line := fmt.Sprintf(`{"v":2,"seq":2,"nextId":2,"writes":[{"table":"demo:tasks",%s}]}`, write)
		if err := r.Apply(t.Context(), body(t, line+"\n"), 2); err == nil {
			t.Error("accepted", write)
		}
	}
	if !reflect.DeepEqual(r.read(), mixedReplica(t).read()) {
		t.Fatal("failed write changed table")
	}
}

func TestVersionedUpdatesAndNulls(t *testing.T) {
	r := mixedReplica(t)
	line := `{"v":2,"seq":2,"nextId":2,"writes":[{"kind":"updateWhere","table":"demo:tasks","version":2,"columns":{"data":2},"count":2,
 "where":{"or":[{"lt":["$v",2]},{"not":{"ne":["id",5]}}]},
 "set":{"count":{"min":[20,{"max":[{"col":"count"},14]}]},"data":{"json":null},"note":null}}]}`
	if err := r.Apply(t.Context(), body(t, strings.ReplaceAll(line, "\n", "")+"\n"), 2); err != nil {
		t.Fatal(err)
	}
	row, ok := r.Row(testTable, "team", 2)
	if !ok || row.Version != 2 || row.Values["count"] != float64(14) || row.Versions["data"] != 2 {
		t.Fatal(row)
	}
	if _, ok := row.Values["note"]; ok {
		t.Fatal("nullable value retained")
	}
	if v, ok := row.Values["data"]; !ok || v != nil {
		t.Fatal("lost JSON null")
	}
}
