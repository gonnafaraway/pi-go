// Package sqlite manages Chord schema metadata over database/sql.
package sqlite

import (
	"context"
	"database/sql"

	migrations "github.com/gonnafaraway/pi-go/internal/storage/sqlite"
)

type (
	Migration = migrations.Migration
	StoreMeta = migrations.StoreMeta
)

const (
	BoundLimit  = migrations.BoundLimit
	StoreSchema = migrations.StoreSchema
)

// ApplyStoreSchema opens or upgrades the Chord store tables in db.
func ApplyStoreSchema(ctx context.Context, db *sql.DB) (StoreMeta, error) {
	return migrations.ApplyStoreSchema(ctx, db)
}

func ValidatePrefix(name string) error {
	return migrations.ValidatePrefix(name)
}

// Apply runs trusted migration statements in one transaction. Each migration
// owns its statements, while Apply owns transaction control and metadata.
func Apply(ctx context.Context, db *sql.DB, table string, plan []Migration) error {
	return migrations.Apply(ctx, db, table, plan)
}
