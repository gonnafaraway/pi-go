package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

const StoreSchema = 4

// StoreMeta is the allocator and outbox state at the time the store opens.
type StoreMeta struct {
	LastSeq, NextID int64
	Outbox          bool
	OutboxFloor     int64
}

// ApplyStoreSchema initializes a Chord store or upgrades an existing one.
// Opening a current store also works on a read-only connection.
func ApplyStoreSchema(ctx context.Context, db *sql.DB) (StoreMeta, error) {
	var meta StoreMeta
	var version int
	var encoding string
	err := db.QueryRowContext(ctx, `SELECT s.version,e.encoding,m.last_seq,m.next_id,m.outbox,m.outbox_floor
 FROM chord_store_schema s,pragma_encoding e,chord_meta m WHERE s.singleton=1 AND m.singleton=1`).
		Scan(&version, &encoding, &meta.LastSeq, &meta.NextID, &meta.Outbox, &meta.OutboxFloor)
	if err == nil && version == StoreSchema && encoding == "UTF-8" {
		return meta, nil
	}
	if err := db.QueryRowContext(ctx, "PRAGMA encoding").Scan(&encoding); err != nil {
		return StoreMeta{}, err
	}
	if encoding != "UTF-8" {
		return StoreMeta{}, fmt.Errorf("store requires UTF-8, found %s", encoding)
	}
	if err := Apply(ctx, db, "chord_store_schema", storeMigrations()); err != nil {
		return StoreMeta{}, err
	}
	err = db.QueryRowContext(ctx, `SELECT last_seq,next_id,outbox,outbox_floor FROM chord_meta WHERE singleton=1`).
		Scan(&meta.LastSeq, &meta.NextID, &meta.Outbox, &meta.OutboxFloor)
	if errors.Is(err, sql.ErrNoRows) {
		return StoreMeta{}, errors.New("store metadata row is missing")
	}
	if err != nil {
		return StoreMeta{}, err
	}
	return meta, nil
}

func storeMigrations() []Migration {
	return []Migration{
		{Version: 1, Statements: []string{
			`CREATE TABLE chord_meta (
 singleton INTEGER PRIMARY KEY CHECK(singleton=1), last_seq INTEGER NOT NULL, next_id INTEGER NOT NULL,
 outbox INTEGER NOT NULL CHECK(outbox IN (0,1)), outbox_floor INTEGER NOT NULL
 ) STRICT`,
			`INSERT INTO chord_meta (singleton,last_seq,next_id,outbox,outbox_floor) VALUES (1,0,2,0,0)`,
			`CREATE TABLE chord_tables (name TEXT PRIMARY KEY, definition TEXT NOT NULL) STRICT, WITHOUT ROWID`,
			`CREATE TABLE chord_documents (
 id INTEGER PRIMARY KEY, owner TEXT NOT NULL, namespace TEXT NOT NULL, kind TEXT NOT NULL, key TEXT NOT NULL,
 history TEXT NOT NULL CHECK(history IN ('none','latest','rewindable')),
 created_at INTEGER NOT NULL, retired_at INTEGER, meta TEXT, revision INTEGER NOT NULL,
 version INTEGER NOT NULL, fingerprint TEXT NOT NULL
 ) STRICT`,
			`CREATE UNIQUE INDEX chord_documents_live ON chord_documents(owner,namespace,kind,key) WHERE retired_at IS NULL`,
			`CREATE TABLE chord_revisions (
 document_id INTEGER NOT NULL, seq INTEGER NOT NULL, kind TEXT NOT NULL CHECK(kind IN ('base','delta')),
 version INTEGER NOT NULL, content TEXT NOT NULL, PRIMARY KEY(document_id,seq)
 ) STRICT, WITHOUT ROWID`,
			`CREATE TABLE chord_outbox (
 seq INTEGER PRIMARY KEY, format INTEGER NOT NULL,next_id INTEGER NOT NULL,writes TEXT NOT NULL
 ) STRICT`,
		}},
		{Version: 2, Statements: []string{
			`CREATE INDEX chord_documents_address ON chord_documents(owner,namespace,kind,key,created_at)`,
			`CREATE INDEX chord_documents_scope ON chord_documents(owner,namespace,id)`,
			`CREATE INDEX chord_revisions_bases ON chord_revisions(document_id,seq) WHERE kind='base'`,
		}},
		{Version: 3, Statements: []string{
			`ALTER TABLE chord_documents ADD COLUMN host TEXT`,
			`CREATE INDEX chord_documents_host ON chord_documents(host) WHERE host IS NOT NULL`,
		}},
		// Readers predating Roam's definition reset must refuse a converted store.
		{Version: 4},
	}
}
