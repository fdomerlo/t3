package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

var requiredBaseTables = []string{
	"projects",
	"tasks",
	"time_entries",
	"schema_migrations",
}

type SnapshotOptions struct {
	Overwrite bool
}

// CreateSnapshot writes a compact, transactionally consistent SQLite copy to destPath
// using VACUUM INTO without blocking concurrent readers.
func (s *Store) CreateSnapshot(ctx context.Context, destPath string) error {
	return s.CreateSnapshotWithOptions(ctx, destPath, SnapshotOptions{})
}

// CreateSnapshotWithOptions writes a SQLite snapshot to destPath, failing if destPath
// already exists unless opts.Overwrite is true.
func (s *Store) CreateSnapshotWithOptions(ctx context.Context, destPath string, opts SnapshotOptions) error {
	if s == nil || s.db == nil {
		return fmt.Errorf("%w: store is not open", domain.ErrInvalidInput)
	}

	destPath = strings.TrimSpace(destPath)
	if destPath == "" || isInMemoryDSN(destPath) {
		return fmt.Errorf("%w: invalid snapshot destination path %q", domain.ErrInvalidInput, destPath)
	}

	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return fmt.Errorf("resolve snapshot destination path: %w", err)
	}

	if dir := filepath.Dir(absDest); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create snapshot directory %q: %w", dir, err)
		}
	}

	if info, err := os.Stat(absDest); err == nil {
		if info.IsDir() {
			return fmt.Errorf("%w: snapshot destination %q is a directory", domain.ErrInvalidInput, destPath)
		}
		if !opts.Overwrite {
			return fmt.Errorf("%w: snapshot destination %q already exists", domain.ErrInvalidInput, destPath)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("stat snapshot destination %q: %w", absDest, err)
	}

	return vacuumIntoAtomic(ctx, s.db, absDest)
}

func vacuumIntoAtomic(ctx context.Context, db *sql.DB, absDest string) error {
	destDir := filepath.Dir(absDest)
	tmpDir, err := os.MkdirTemp(destDir, ".t3-snap-*")
	if err != nil {
		return fmt.Errorf("create temp snapshot directory in %q: %w", destDir, err)
	}
	defer func() { _ = os.RemoveAll(tmpDir) }()

	tmpSnap := filepath.Join(tmpDir, "snapshot.db")
	escaped := strings.ReplaceAll(tmpSnap, "'", "''")
	query := fmt.Sprintf("VACUUM INTO '%s'", escaped)
	if _, err := db.ExecContext(ctx, query); err != nil {
		return fmt.Errorf("vacuum into snapshot %q: %w", absDest, err)
	}
	if err := os.Chmod(tmpSnap, 0o600); err != nil {
		return fmt.Errorf("set snapshot permissions %q: %w", absDest, err)
	}
	if err := os.Rename(tmpSnap, absDest); err != nil {
		return fmt.Errorf("atomically move snapshot to %q: %w", absDest, err)
	}
	return nil
}

// SnapshotFile writes a consistent, 0600 SQLite snapshot of srcDBPath to destPath
// without running migrations or modifying srcDBPath.
func SnapshotFile(ctx context.Context, srcDBPath, destPath string) error {
	srcDBPath = strings.TrimSpace(srcDBPath)
	destPath = strings.TrimSpace(destPath)
	if srcDBPath == "" || destPath == "" || isInMemoryDSN(srcDBPath) || isInMemoryDSN(destPath) {
		return fmt.Errorf("%w: invalid source or destination snapshot path", domain.ErrInvalidInput)
	}

	absSrc, err := filepath.Abs(srcDBPath)
	if err != nil {
		return fmt.Errorf("resolve source database path %q: %w", srcDBPath, err)
	}
	srcInfo, err := os.Stat(absSrc)
	if err != nil {
		return fmt.Errorf("stat source database %q: %w", absSrc, err)
	}
	if srcInfo.IsDir() {
		return fmt.Errorf("%w: source path %q is a directory", domain.ErrInvalidInput, absSrc)
	}

	absDest, err := filepath.Abs(destPath)
	if err != nil {
		return fmt.Errorf("resolve snapshot destination path: %w", err)
	}
	if dir := filepath.Dir(absDest); dir != "" && dir != "." {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return fmt.Errorf("create snapshot directory %q: %w", dir, err)
		}
	}

	db, err := sql.Open("sqlite", appendDSNParam(absSrc, "_pragma", "busy_timeout(5000)"))
	if err != nil {
		return fmt.Errorf("open source database for snapshot: %w", err)
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	return vacuumIntoAtomic(ctx, db, absDest)
}

// VerifyDatabaseIntegrity opens dbPath in read-only mode, verifies PRAGMA integrity_check == "ok",
// and ensures all required base tables exist.
func VerifyDatabaseIntegrity(ctx context.Context, dbPath string) error {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" || isInMemoryDSN(dbPath) {
		return fmt.Errorf("%w: invalid database path %q", domain.ErrInvalidInput, dbPath)
	}

	absPath, err := filepath.Abs(dbPath)
	if err != nil {
		return fmt.Errorf("resolve database path %q: %w", dbPath, err)
	}

	info, err := os.Stat(absPath)
	if err != nil {
		return fmt.Errorf("stat database %q: %w", absPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: %q is a directory, not a SQLite file", domain.ErrInvalidInput, absPath)
	}
	if info.Size() == 0 {
		return fmt.Errorf("%w: %q is an empty file, not a valid SQLite database", domain.ErrInvalidInput, absPath)
	}

	roURI := (&url.URL{
		Scheme:   "file",
		Path:     filepath.ToSlash(absPath),
		RawQuery: "mode=ro&_pragma=busy_timeout(5000)",
	}).String()

	db, err := sql.Open("sqlite", roURI)
	if err != nil {
		return fmt.Errorf("open database read-only: %w", err)
	}
	defer db.Close()

	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	rows, err := db.QueryContext(ctx, `PRAGMA integrity_check`)
	if err != nil {
		return fmt.Errorf("run PRAGMA integrity_check: %w", err)
	}
	var results []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			_ = rows.Close()
			return fmt.Errorf("scan integrity_check result: %w", err)
		}
		results = append(results, line)
	}
	if err := rows.Err(); err != nil {
		_ = rows.Close()
		return fmt.Errorf("read integrity_check results: %w", err)
	}
	_ = rows.Close()

	if len(results) != 1 || results[0] != "ok" {
		return fmt.Errorf("database integrity check failed: %s", strings.Join(results, "; "))
	}

	tableRows, err := db.QueryContext(
		ctx,
		`SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('projects', 'tasks', 'time_entries', 'schema_migrations')`,
	)
	if err != nil {
		return fmt.Errorf("check base tables: %w", err)
	}
	defer tableRows.Close()

	found := make(map[string]bool, len(requiredBaseTables))
	for tableRows.Next() {
		var name string
		if err := tableRows.Scan(&name); err != nil {
			return fmt.Errorf("scan table name: %w", err)
		}
		found[name] = true
	}
	if err := tableRows.Err(); err != nil {
		return fmt.Errorf("iterate base tables: %w", err)
	}

	var missing []string
	for _, tbl := range requiredBaseTables {
		if !found[tbl] {
			missing = append(missing, tbl)
		}
	}
	if len(missing) > 0 {
		return fmt.Errorf("invalid snapshot schema, missing base table(s): %s", strings.Join(missing, ", "))
	}

	return nil
}

// RestoreSnapshot validates srcPath with VerifyDatabaseIntegrity, backs up targetDBPath
// to <targetDBPath>.bak.<YYYYMMDD-HHMMSS> if it exists, removes residual -wal/-shm files,
// and atomically replaces targetDBPath. Callers must ensure no active Store connection is open
// on targetDBPath before calling RestoreSnapshot.
func RestoreSnapshot(ctx context.Context, srcPath string, targetDBPath string) (string, error) {
	srcPath = strings.TrimSpace(srcPath)
	targetDBPath = strings.TrimSpace(targetDBPath)
	if srcPath == "" || targetDBPath == "" || isInMemoryDSN(srcPath) || isInMemoryDSN(targetDBPath) {
		return "", fmt.Errorf("%w: invalid source or target database path", domain.ErrInvalidInput)
	}

	if err := VerifyDatabaseIntegrity(ctx, srcPath); err != nil {
		return "", fmt.Errorf("verify snapshot %q: %w", srcPath, err)
	}

	absTarget, err := filepath.Abs(targetDBPath)
	if err != nil {
		return "", fmt.Errorf("resolve target database path: %w", err)
	}
	targetDir := filepath.Dir(absTarget)
	if err := os.MkdirAll(targetDir, 0o755); err != nil {
		return "", fmt.Errorf("create target directory %q: %w", targetDir, err)
	}

	var backupPath string
	if info, err := os.Stat(absTarget); err == nil {
		if info.IsDir() {
			return "", fmt.Errorf("%w: target path %q is a directory", domain.ErrInvalidInput, absTarget)
		}
		backupPath = nextBackupPath(absTarget, time.Now().UTC())
		if err := SnapshotFile(ctx, absTarget, backupPath); err != nil {
			if copyErr := copyFileSync(absTarget, backupPath, 0o600); copyErr != nil {
				return "", fmt.Errorf("create backup %q: %w", backupPath, copyErr)
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return "", fmt.Errorf("stat target database %q: %w", absTarget, err)
	}

	tmpFile, err := os.CreateTemp(targetDir, ".t3-restore-*.tmp")
	if err != nil {
		return "", fmt.Errorf("create temp restore file: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanupTmp := true
	defer func() {
		if cleanupTmp {
			_ = os.Remove(tmpPath)
		}
	}()

	srcFile, err := os.Open(srcPath)
	if err != nil {
		_ = tmpFile.Close()
		return "", fmt.Errorf("open snapshot %q: %w", srcPath, err)
	}
	if _, err := io.Copy(tmpFile, srcFile); err != nil {
		_ = srcFile.Close()
		_ = tmpFile.Close()
		return "", fmt.Errorf("copy snapshot to temp file: %w", err)
	}
	if err := srcFile.Close(); err != nil {
		_ = tmpFile.Close()
		return "", fmt.Errorf("close snapshot %q: %w", srcPath, err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return "", fmt.Errorf("sync temp restore file: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return "", fmt.Errorf("close temp restore file: %w", err)
	}
	_ = os.Chmod(tmpPath, 0o600)

	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(absTarget + suffix); err != nil && !errors.Is(err, os.ErrNotExist) {
			return "", fmt.Errorf("remove residual %s file: %w", suffix, err)
		}
	}

	if err := os.Rename(tmpPath, absTarget); err != nil {
		return "", fmt.Errorf("atomically replace %q: %w", absTarget, err)
	}
	cleanupTmp = false

	return backupPath, nil
}

func nextBackupPath(targetPath string, now time.Time) string {
	base := fmt.Sprintf("%s.bak.%s", targetPath, now.Format("20060102-150405"))
	if _, err := os.Stat(base); errors.Is(err, os.ErrNotExist) {
		return base
	}
	for i := 1; i < 1000; i++ {
		candidate := fmt.Sprintf("%s.%d", base, i)
		if _, err := os.Stat(candidate); errors.Is(err, os.ErrNotExist) {
			return candidate
		}
	}
	return fmt.Sprintf("%s.%d", base, now.UnixNano())
}

func copyFileSync(srcPath, dstPath string, mode os.FileMode) error {
	src, err := os.Open(srcPath)
	if err != nil {
		return err
	}
	defer src.Close()

	dst, err := os.OpenFile(dstPath, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	if err := dst.Sync(); err != nil {
		_ = dst.Close()
		_ = os.Remove(dstPath)
		return err
	}
	return dst.Close()
}
