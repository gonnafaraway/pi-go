// Package sqlite manages Chord schema metadata over database/sql.
package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"regexp"
	"strings"
)

const BoundLimit = "LIMIT +?"

type Migration struct {
	Version    int
	Statements []string
}

var identifier = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

func ValidatePrefix(name string) error {
	if !identifier.MatchString(name) || strings.HasPrefix(strings.ToLower(name), "sqlite_") {
		return fmt.Errorf("invalid or reserved SQLite prefix %q", name)
	}
	return nil
}

// Apply runs trusted migration statements in one transaction. Each migration
// owns its statements, while Apply owns transaction control and metadata.
func Apply(ctx context.Context, db *sql.DB, table string, plan []Migration) error {
	if err := ValidatePrefix(table); err != nil {
		return err
	}
	for i, m := range plan {
		if m.Version != i+1 {
			return errors.New("SQLite migrations must have contiguous versions starting at 1")
		}
	}
	table = `"` + table + `"`
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	if _, err = tx.ExecContext(
		ctx,
		"CREATE TABLE IF NOT EXISTS "+table+" (singleton INTEGER PRIMARY KEY CHECK(singleton=1), version INTEGER NOT NULL CHECK(version>=0)) STRICT",
	); err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, "INSERT OR IGNORE INTO "+table+" (singleton,version) VALUES (1,0)"); err != nil {
		return err
	}
	var version int
	if err = tx.QueryRowContext(ctx, "SELECT version FROM "+table+" WHERE singleton=1").Scan(&version); err != nil {
		return err
	}
	if version < 0 || version > len(plan) {
		return fmt.Errorf("unsupported SQLite schema version %d (latest %d)", version, len(plan))
	}
	for _, m := range plan[version:] {
		for i, stmt := range m.Statements {
			if _, err = tx.ExecContext(ctx, stmt); err != nil {
				return fmt.Errorf("migration %d statement %d: %w", m.Version, i+1, err)
			}
		}
		if _, err = tx.ExecContext(ctx, "UPDATE "+table+" SET version=? WHERE singleton=1", m.Version); err != nil {
			return err
		}
	}
	return tx.Commit()
}
