package sqlite

import (
	"context"
	"database/sql"
	"embed"
	"fmt"
	"io/fs"
	"path"
	"sort"
	"strings"
	"time"
)

//go:embed migrations/*.sql
var migrationsFS embed.FS

func runMigrations(ctx context.Context, db *sql.DB) error {
	if _, err := db.ExecContext(ctx, `
		CREATE TABLE IF NOT EXISTS schema_migrations (
			version TEXT PRIMARY KEY,
			applied_at TEXT NOT NULL
		);
	`); err != nil {
		return fmt.Errorf("create schema_migrations table: %w", err)
	}

	entries, err := fs.ReadDir(migrationsFS, "migrations")
	if err != nil {
		return fmt.Errorf("read embedded migrations directory: %w", err)
	}

	var files []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".sql") {
			continue
		}
		files = append(files, entry.Name())
	}
	sort.Strings(files)

	for _, name := range files {
		var exists int
		err := db.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = ?`, name).Scan(&exists)
		if err != nil {
			return fmt.Errorf("check migration %s: %w", name, err)
		}
		if exists > 0 {
			continue
		}

		content, err := fs.ReadFile(migrationsFS, path.Join("migrations", name))
		if err != nil {
			return fmt.Errorf("read embedded migration %s: %w", name, err)
		}

		tx, err := db.BeginTx(ctx, nil)
		if err != nil {
			return fmt.Errorf("begin migration %s transaction: %w", name, err)
		}

		if err := applyMigration(ctx, tx, name, string(content)); err != nil {
			_ = tx.Rollback()
			return err
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO schema_migrations (version, applied_at) VALUES (?, ?)`,
			name,
			formatTime(time.Now().UTC()),
		); err != nil {
			_ = tx.Rollback()
			return fmt.Errorf("record migration %s: %w", name, err)
		}

		if err := tx.Commit(); err != nil {
			return fmt.Errorf("commit migration %s: %w", name, err)
		}
	}

	return nil
}

// applyMigration executes a single embedded migration inside tx.
//
// Historical note (v0.8.1 -> v0.10.0 incident):
// Early builds from the feat-git-sync branch shipped the sync identity DDL as
// "005_sync_identity.sql". On main, migrations 005..007 were already taken by
// checklists, recurrence, and focus_settings, so the sync identity migration was
// renumbered to "008_sync_identity.sql". Any database opened with that branch build
// already contained the sync_id/device_id columns and sync_tombstones table while
// recording "005_sync_identity.sql" in schema_migrations. Because SQLite lacks
// "ALTER TABLE ... ADD COLUMN IF NOT EXISTS", re-running 008_sync_identity.sql
// blindly failed with "duplicate column name: sync_id".
//
// To keep upgrades idempotent for affected workstations (while keeping
// 008_sync_identity.sql intact for fresh installs), 008_sync_identity.sql checks
// PRAGMA table_info before issuing ALTER TABLE ... ADD COLUMN.
// Prevention rule: never reuse/renumber a migration once executed on real DBs,
// and always test branch builds against a separate --db / T3_DB_PATH path.
func applyMigration(ctx context.Context, tx *sql.Tx, name, content string) error {
	if name == "008_sync_identity.sql" {
		if err := applySyncIdentityMigration(ctx, tx); err != nil {
			return fmt.Errorf("execute migration %s: %w", name, err)
		}
		return nil
	}
	if _, err := tx.ExecContext(ctx, content); err != nil {
		return fmt.Errorf("execute migration %s: %w", name, err)
	}
	return nil
}

func applySyncIdentityMigration(ctx context.Context, tx *sql.Tx) error {
	type columnSpec struct {
		table string
		col   string
		ddl   string
	}
	columns := []columnSpec{
		{table: "cycles", col: "sync_id", ddl: `ALTER TABLE cycles ADD COLUMN sync_id TEXT`},
		{table: "tasks", col: "sync_id", ddl: `ALTER TABLE tasks ADD COLUMN sync_id TEXT`},
		{table: "time_entries", col: "sync_id", ddl: `ALTER TABLE time_entries ADD COLUMN sync_id TEXT`},
		{table: "time_entries", col: "device_id", ddl: `ALTER TABLE time_entries ADD COLUMN device_id TEXT NOT NULL DEFAULT ''`},
	}
	for _, spec := range columns {
		exists, err := txHasColumn(ctx, tx, spec.table, spec.col)
		if err != nil {
			return err
		}
		if !exists {
			if _, err := tx.ExecContext(ctx, spec.ddl); err != nil {
				return err
			}
		}
	}

	stmts := []string{
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_cycles_sync_id ON cycles(sync_id) WHERE sync_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_sync_id ON tasks(sync_id) WHERE sync_id IS NOT NULL`,
		`CREATE UNIQUE INDEX IF NOT EXISTS idx_time_entries_sync_id ON time_entries(sync_id) WHERE sync_id IS NOT NULL`,
		`CREATE TABLE IF NOT EXISTS sync_tombstones (
			entity_type TEXT NOT NULL,
			sync_id TEXT NOT NULL,
			deleted_at TEXT NOT NULL,
			device_id TEXT NOT NULL DEFAULT '',
			PRIMARY KEY (entity_type, sync_id)
		)`,
	}
	for _, stmt := range stmts {
		if _, err := tx.ExecContext(ctx, stmt); err != nil {
			return err
		}
	}
	return nil
}

func txHasColumn(ctx context.Context, tx *sql.Tx, table, column string) (bool, error) {
	rows, err := tx.QueryContext(ctx, fmt.Sprintf(`PRAGMA table_info(%q)`, table))
	if err != nil {
		return false, fmt.Errorf("inspect columns for %s: %w", table, err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			cid       int
			name      string
			colType   string
			notNull   int
			dfltValue sql.NullString
			pk        int
		)
		if err := rows.Scan(&cid, &name, &colType, &notNull, &dfltValue, &pk); err != nil {
			return false, fmt.Errorf("scan table_info for %s: %w", table, err)
		}
		if strings.EqualFold(name, column) {
			return true, nil
		}
	}
	if err := rows.Err(); err != nil {
		return false, fmt.Errorf("iterate table_info for %s: %w", table, err)
	}
	return false, nil
}
