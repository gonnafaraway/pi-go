package sqlite

import (
	"database/sql"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	_ "modernc.org/sqlite"
)

func storeDB(t *testing.T, path string) *sql.DB {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	db.SetMaxOpenConns(1)
	t.Cleanup(func() { _ = db.Close() })
	return db
}

func execStore(t *testing.T, db *sql.DB, query string) {
	t.Helper()
	if _, err := db.ExecContext(t.Context(), query); err != nil {
		t.Fatal(err)
	}
}

func TestStoreSchema(t *testing.T) {
	for previous := 0; previous <= StoreSchema; previous++ {
		t.Run(fmt.Sprintf("from-%d", previous), func(t *testing.T) {
			db := storeDB(t, ":memory:")
			ctx := t.Context()
			if previous != 0 {
				if err := Apply(ctx, db, "chord_store_schema", storeMigrations()[:previous]); err != nil {
					t.Fatal(err)
				}
			}
			meta, err := ApplyStoreSchema(ctx, db)
			if err != nil || meta != (StoreMeta{NextID: 2}) {
				t.Fatal(meta, err)
			}
			execStore(t, db, "UPDATE chord_meta SET next_id=15,outbox=1")
			const doc = `INSERT INTO chord_documents(owner,namespace,kind,key,history,created_at,revision,version,fingerprint,host)
 VALUES ('demo','test','note','a','latest',1,1,1,'v1','dev')`
			execStore(t, db, doc)
			if _, err := db.ExecContext(ctx, doc); err == nil {
				t.Fatal("duplicate live address was accepted")
			}
			execStore(t, db, "UPDATE chord_documents SET retired_at=2")
			execStore(t, db, doc)
			if err := Apply(ctx, db, "chord_store_schema", storeMigrations()[:3]); err == nil {
				t.Fatal("version 3 opened reset store")
			}
			execStore(t, db, "PRAGMA query_only=ON")
			meta, err = ApplyStoreSchema(ctx, db)
			if err != nil || meta != (StoreMeta{NextID: 15, Outbox: true}) {
				t.Fatal(meta, err)
			}
		})
	}
}

func TestStoreRefusesIncompatibleDatabase(t *testing.T) {
	for name, query := range map[string]string{
		"encoding": "PRAGMA encoding='UTF-16le'; CREATE TABLE example (name TEXT)",
		"future":   "UPDATE chord_store_schema SET version=5",
		"missing":  "DELETE FROM chord_meta",
	} {
		t.Run(name, func(t *testing.T) {
			db := storeDB(t, ":memory:")
			if name != "encoding" {
				if _, err := ApplyStoreSchema(t.Context(), db); err != nil {
					t.Fatal(err)
				}
			}
			execStore(t, db, query)
			if _, err := ApplyStoreSchema(t.Context(), db); err == nil {
				t.Fatal("incompatible database accepted")
			}
		})
	}
}

func TestPiStoreInteroperability(t *testing.T) {
	root := os.Getenv("PI_TEST_PI_SOURCE")
	if root == "" {
		t.Skip("set PI_TEST_PI_SOURCE to a Pi checkout")
	}
	for _, creator := range []string{"go", "pi"} {
		t.Run(creator, func(t *testing.T) {
			path := filepath.Join(t.TempDir(), "store.sqlite")
			pi := func(mode string) {
				t.Helper()
				script := filepath.Join("..", "..", "..", "benchmarks", "chord-store.mjs")
				cmd := exec.CommandContext(t.Context(), "node", "--experimental-strip-types", script, root, path, mode)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatal(err, string(out))
				}
			}
			if creator == "pi" {
				pi("create")
			}
			db := storeDB(t, path)
			meta, err := ApplyStoreSchema(t.Context(), db)
			if err != nil {
				t.Fatal(err)
			}
			if creator == "pi" && meta != (StoreMeta{LastSeq: 11, NextID: 19, Outbox: true, OutboxFloor: 5}) {
				t.Fatal(meta)
			}
			execStore(t, db, "UPDATE chord_meta SET next_id=23,last_seq=12,outbox=1,outbox_floor=5")
			execStore(t, db, "INSERT INTO chord_outbox(seq,format,next_id,writes) VALUES(12,1,23,'[]')")
			execStore(
				t,
				db,
				`INSERT INTO chord_documents(id,owner,namespace,kind,key,history,created_at,revision,version,fingerprint,host)
 VALUES (2,'demo','test','note','a','latest',1,1,1,'v1','dev')`,
			)
			if err := db.Close(); err != nil {
				t.Fatal(err)
			}
			pi("check")
		})
	}
}
