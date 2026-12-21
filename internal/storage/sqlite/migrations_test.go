package sqlite

import (
	"database/sql"
	"testing"

	_ "modernc.org/sqlite"
)

func TestMigrations(t *testing.T) {
	db, err := sql.Open("sqlite", ":memory:")
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	apply := func(plan ...Migration) error { return Apply(t.Context(), db, "metadata", plan) }
	first := Migration{1, []string{"CREATE TABLE items(name TEXT)", "INSERT INTO items VALUES ('a')"}}
	second := Migration{2, []string{"INSERT INTO items VALUES ('b')"}}
	broken := Migration{3, []string{"INSERT INTO missing VALUES (1)"}}
	if err = apply(first); err != nil {
		t.Fatal(err)
	}
	if apply(first, second, broken) == nil {
		t.Fatal("broken migration accepted")
	}
	var n, version int
	if err = db.QueryRow("SELECT count(*),(SELECT version FROM metadata) FROM items").
		Scan(&n, &version); err != nil || n != 1 ||
		version != 1 {
		t.Fatal(n, version, err)
	}
	for range 2 {
		if err = apply(first, second); err != nil {
			t.Fatal(err)
		}
	}
	if apply(first) == nil || apply(second) == nil {
		t.Fatal("downgrade or missing version accepted")
	}
	for _, p := range []string{"1test", "x;", "SQLITE_master", "bad-name", ""} {
		if ValidatePrefix(p) == nil {
			t.Fatal(p)
		}
	}
}
