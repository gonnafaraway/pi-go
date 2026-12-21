package replica

import (
	"database/sql"
	"encoding/json"
	"errors"
	"testing"
	"unicode/utf8"

	_ "modernc.org/sqlite"
)

func TestReplacePrefixAgainstSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	const stmt = "SELECT CASE WHEN substr(?1,1,?2)=?3 THEN ?4 || substr(?1,?2+1) ELSE ?1 END"
	for _, value := range []any{nil, "", "abc", "a\x00z", "🌲/新", "🌲/\x00新", "e\u0301/"} {
		for _, prefix := range []string{"", "a", "a\x00", "🌲/", "é/"} {
			var expected any
			err := db.QueryRowContext(t.Context(), stmt, value, utf8.RuneCountInString(prefix), prefix, "new/").
				Scan(&expected)
			if err != nil {
				t.Fatal(err)
			}
			actual, err := replacePrefix(constant(value), prefix, "new/")(Row{})
			if err != nil || actual != expected {
				t.Errorf("text %q prefix %q: got %q, SQLite %q, error %v", value, prefix, actual, expected, err)
			}
		}
	}
}

func TestMembershipAgainstSQLite(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	s := Schema{Columns: map[string]Column{"n": {Type: "int", Optional: true}}}
	for _, list := range []string{"[]", "[1,2]", "[0,1,1,2,3,4,5,6,7,8]"} {
		var values []any
		if err := json.Unmarshal([]byte(list), &values); err != nil {
			t.Fatal(err)
		}
		in := map[string]any{"inArray": []any{"n", values}}
		member, err := s.where(in, 0)
		if err != nil {
			t.Fatal(err)
		}
		notMember, err := s.where(map[string]any{"not": in}, 0)
		if err != nil {
			t.Fatal(err)
		}
		for _, v := range []any{nil, float64(1), float64(8), float64(10)} {
			row := Row{Values: map[string]any{"n": v}}
			var result sql.NullBool
			if err := db.QueryRowContext(t.Context(), "SELECT ? IN (SELECT value FROM json_each(?))", v, list).
				Scan(&result); err != nil {
				t.Fatal(err)
			}
			want, neg := unknown, unknown
			if result.Valid {
				want = truthOf(result.Bool)
				neg = truthOf(!result.Bool)
			}
			if member(row) != want || notMember(row) != neg {
				t.Errorf("%v in %s: %v/%v, SQLite %v/%v", v, list, member(row), notMember(row), want, neg)
			}
		}
	}
}

func TestColumnTypesCheckedBeforeRowScan(t *testing.T) {
	tab := table{Schema: Schema{Columns: map[string]Column{
		"i": {Type: "int"}, "n": {Type: "num"}, "s": {Type: "str"}, "opt": {Type: "str", Optional: true},
		"h": {Type: "str", Host: "user"}, "active": {Type: "bool"}, "j": {Type: "json"},
	}}}
	for _, raw := range []string{
		`{"eq":["i",true]}`, `{"inArray":["active",[0,1]]}`, `{"prefix":["i","1"]}`,
		`{"lt":["h","abc"]}`, `{"isNull":"h"}`, `{"eq":["$v",0.5]}`, `{"inArray":["i",[2,3.5]]}`,
	} {
		var condition any
		if err := json.Unmarshal([]byte(raw), &condition); err != nil {
			t.Fatal(err)
		}
		if _, err := tab.where(condition, 0); !errors.Is(err, errExpression) {
			t.Errorf("accepted %s", raw)
		}
	}
	for _, raw := range []string{
		`{"i":{"col":"n"}}`, `{"s":{"col":"opt"}}`, `{"s":{"col":"h"}}`, `{"s":null}`, `{"j":"text"}`,
		`{"s":{"max":["a","z"]}}`, `{"i":{"when":[{"and":[]},2,false]}}`, `{"n":{"add":[1,2]}}`,
		`{"i":{"min":[0,1.2]}}`, `{"active":{"concat":["t","rue"]}}`,
	} {
		var set map[string]any
		if err := json.Unmarshal([]byte(raw), &set); err != nil {
			t.Fatal(err)
		}
		if _, err := tab.compileSet(&mutation{Set: set, Versions: map[string]int64{}}); !errors.Is(err, errExpression) {
			t.Errorf("accepted %s", raw)
		}
	}
}

func TestIntermediateIntegerOverflowAndCoalesce(t *testing.T) {
	s := Schema{Columns: map[string]Column{"opt": {Type: "str", Optional: true}}}
	for _, raw := range []string{
		`{"min":[0,{"add":[9007199254740991,1]}]}`, `{"max":[0,{"sub":[-9007199254740991,1]}]}`,
	} {
		var input any
		if err := json.Unmarshal([]byte(raw), &input); err != nil {
			t.Fatal(err)
		}
		e, err := s.expression(input, Column{Type: "int"}, 0)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := e.eval(Row{}); !errors.Is(err, errExpression) {
			t.Errorf("accepted %s", raw)
		}
	}
	node := map[string]any{"coalesce": []any{map[string]any{"col": "opt"}, "fallback"}}
	e, err := s.expression(node, Column{Type: "str"}, 0)
	if err != nil || e.nullable {
		t.Fatal(err, e.nullable)
	}
	if result, err := e.eval(Row{}); err != nil || result != "fallback" {
		t.Fatal(result, err)
	}
}
