// Package sqlite manages Chord schema metadata over database/sql.
package sqlite

import (
	"context"
	"database/sql"

	migrations "github.com/gonnafaraway/pi-go/internal/api/storage/sqlite"
)

type (
	Migration = migrations.Migration
)

const (
	BoundLimit = migrations.BoundLimit
)

func ValidatePrefix(name string) error {
	return migrations.ValidatePrefix(name)
}

// Apply runs trusted migration statements in one transaction. Each migration
// owns its statements, while Apply owns transaction control and metadata.
func Apply(ctx context.Context, db *sql.DB, table string, plan []Migration) error {
	return migrations.Apply(ctx, db, table, plan)
}
