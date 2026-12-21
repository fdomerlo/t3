package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestCreateSnapshotAndVerifyIntegrity(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open live store: %v", err)
	}
	defer func() { _ = store.Close() }()

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Snapshot active work",
		Status:    domain.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := store.StartTimer(ctx, task.ID, "working", time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)); err != nil {
		t.Fatalf("start timer: %v", err)
	}

	// Snapshot into nested non-existent directory.
	snapPath := filepath.Join(dir, "backups", "nested", "snap.db")
	if err := store.CreateSnapshot(ctx, snapPath); err != nil {
		t.Fatalf("create snapshot: %v", err)
	}

	// Creating again at same path without Overwrite fails explicitly.
	if err := store.CreateSnapshot(ctx, snapPath); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput when snapshot exists, got %v", err)
	}

	// Verify snapshot integrity passes.
	if err := sqlite.VerifyDatabaseIntegrity(ctx, snapPath); err != nil {
		t.Fatalf("verify snapshot integrity: %v", err)
	}

	// Verify snapshot contains the task and active timer cleanly.
	snapStore, err := sqlite.Open(ctx, snapPath)
	if err != nil {
		t.Fatalf("open snapshot store: %v", err)
	}
	defer func() { _ = snapStore.Close() }()

	gotTask, err := snapStore.GetTaskByCode(ctx, "INBOX-1")
	if err != nil || gotTask.Title != "Snapshot active work" {
		t.Fatalf("unexpected task in snapshot: %+v err=%v", gotTask, err)
	}
	active, err := snapStore.GetActiveTimer(ctx)
	if err != nil || active.Task.Code != "INBOX-1" {
		t.Fatalf("expected active timer in snapshot, got %+v err=%v", active, err)
	}
}

func TestVerifyDatabaseIntegrityRejectsInvalidFiles(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Non-existent file.
	if err := sqlite.VerifyDatabaseIntegrity(ctx, filepath.Join(dir, "missing.db")); err == nil {
		t.Fatal("expected error for missing file")
	}

	// Empty file.
	emptyPath := filepath.Join(dir, "empty.db")
	if err := os.WriteFile(emptyPath, nil, 0o600); err != nil {
		t.Fatalf("write empty file: %v", err)
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, emptyPath); err == nil {
		t.Fatal("expected error for empty file")
	}

	// Non-SQLite text file.
	textPath := filepath.Join(dir, "not_sqlite.db")
	if err := os.WriteFile(textPath, []byte("hello world not a sqlite file"), 0o600); err != nil {
		t.Fatalf("write text file: %v", err)
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, textPath); err == nil {
		t.Fatal("expected error for non-SQLite file")
	}

	// Valid SQLite DB missing base tables.
	wrongSchemaPath := filepath.Join(dir, "wrong_schema.db")
	rawDB, err := sql.Open("sqlite", wrongSchemaPath)
	if err != nil {
		t.Fatalf("open wrong schema db: %v", err)
	}
	if _, err := rawDB.ExecContext(ctx, `CREATE TABLE unrelated (id INTEGER PRIMARY KEY)`); err != nil {
		t.Fatalf("create unrelated table: %v", err)
	}
	_ = rawDB.Close()

	if err := sqlite.VerifyDatabaseIntegrity(ctx, wrongSchemaPath); err == nil || !strings.Contains(err.Error(), "missing base table") {
		t.Fatalf("expected missing base table error, got %v", err)
	}

	// Corrupted SQLite file (corrupt B-tree payload page of a valid snapshot).
	livePath := filepath.Join(dir, "live.db")
	s, err := sqlite.Open(ctx, livePath)
	if err != nil {
		t.Fatalf("open live store: %v", err)
	}
	corruptSrc := filepath.Join(dir, "snap_to_corrupt.db")
	if err := s.CreateSnapshot(ctx, corruptSrc); err != nil {
		t.Fatalf("create snap to corrupt: %v", err)
	}
	_ = s.Close()

	data, err := os.ReadFile(corruptSrc)
	if err != nil {
		t.Fatalf("read snap bytes: %v", err)
	}
	if len(data) > 200 {
		for i := 100; i < len(data) && i < 4096; i++ {
			data[i] ^= 0xFF
		}
	}
	corruptPath := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corruptPath, data, 0o600); err != nil {
		t.Fatalf("write corrupt db: %v", err)
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, corruptPath); err == nil {
		t.Fatal("expected error for corrupted SQLite file")
	}
}

func TestRestoreSnapshotCreatesBackupCleansWALAndReplacesAtomically(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// 1. Build snapshot source with task "From snapshot".
	srcLivePath := filepath.Join(dir, "src_live.db")
	srcStore, err := sqlite.Open(ctx, srcLivePath)
	if err != nil {
		t.Fatalf("open src live: %v", err)
	}
	coreSrc, err := srcStore.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get src INBOX: %v", err)
	}
	if _, err := srcStore.CreateTask(ctx, domain.Task{
		ProjectID: coreSrc.ID,
		Title:     "From snapshot",
		Status:    domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create src task: %v", err)
	}
	snapPath := filepath.Join(dir, "good_snap.db")
	if err := srcStore.CreateSnapshot(ctx, snapPath); err != nil {
		t.Fatalf("create good snapshot: %v", err)
	}
	_ = srcStore.Close()

	// 2. Build target DB with task "Original local task", then close it.
	targetPath := filepath.Join(dir, "target.db")
	targetStore, err := sqlite.Open(ctx, targetPath)
	if err != nil {
		t.Fatalf("open target: %v", err)
	}
	coreTgt, err := targetStore.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get target INBOX: %v", err)
	}
	if _, err := targetStore.CreateTask(ctx, domain.Task{
		ProjectID: coreTgt.ID,
		Title:     "Original local task",
		Status:    domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create target task: %v", err)
	}
	_ = targetStore.Close()

	// Plant residual -wal and -shm files to verify cleanup on restore.
	if err := os.WriteFile(targetPath+"-wal", []byte("stale wal"), 0o600); err != nil {
		t.Fatalf("write stale wal: %v", err)
	}
	if err := os.WriteFile(targetPath+"-shm", []byte("stale shm"), 0o600); err != nil {
		t.Fatalf("write stale shm: %v", err)
	}

	// Restoring an invalid snapshot must fail without touching targetDB or creating a .bak.
	badSnap := filepath.Join(dir, "bad.db")
	if err := os.WriteFile(badSnap, []byte("invalid"), 0o600); err != nil {
		t.Fatalf("write bad snap: %v", err)
	}
	if _, err := sqlite.RestoreSnapshot(ctx, badSnap, targetPath); err == nil {
		t.Fatal("expected RestoreSnapshot to reject invalid snapshot")
	}

	// Restore good snapshot onto targetPath.
	backupPath, err := sqlite.RestoreSnapshot(ctx, snapPath, targetPath)
	if err != nil {
		t.Fatalf("restore snapshot: %v", err)
	}
	if !strings.HasPrefix(backupPath, targetPath+".bak.") {
		t.Fatalf("expected backup path %s.bak.<timestamp>, got %q", targetPath, backupPath)
	}

	// Verify residual -wal and -shm were removed before/during rename.
	if _, err := os.Stat(targetPath + "-wal"); !os.IsNotExist(err) {
		t.Fatalf("expected residual -wal removed, stat err=%v", err)
	}
	if _, err := os.Stat(targetPath + "-shm"); !os.IsNotExist(err) {
		t.Fatalf("expected residual -shm removed, stat err=%v", err)
	}

	// Verify restored DB has "From snapshot".
	restored, err := sqlite.Open(ctx, targetPath)
	if err != nil {
		t.Fatalf("open restored db: %v", err)
	}
	t1, err := restored.GetTaskByCode(ctx, "INBOX-1")
	if err != nil || t1.Title != "From snapshot" {
		t.Fatalf("expected 'From snapshot' in restored DB, got %+v err=%v", t1, err)
	}
	_ = restored.Close()

	// Verify .bak preserves "Original local task".
	bakStore, err := sqlite.Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("open backup db: %v", err)
	}
	bakT1, err := bakStore.GetTaskByCode(ctx, "INBOX-1")
	if err != nil || bakT1.Title != "Original local task" {
		t.Fatalf("expected 'Original local task' in backup DB, got %+v err=%v", bakT1, err)
	}
	_ = bakStore.Close()
}

func TestCreateSnapshotAtomicPermissionsAndOverwritePreserve(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open live store: %v", err)
	}
	defer func() { _ = store.Close() }()

	snapPath := filepath.Join(dir, "snap.db")
	if err := store.CreateSnapshot(ctx, snapPath); err != nil {
		t.Fatalf("create initial snapshot: %v", err)
	}
	info, err := os.Stat(snapPath)
	if err != nil {
		t.Fatalf("stat snapshot: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Fatalf("expected snapshot permissions 0600, got %o", perm)
	}

	// Overwrite with canceled context must fail and preserve the existing snapshot.
	canceledCtx, cancel := context.WithCancel(ctx)
	cancel()
	if err := store.CreateSnapshotWithOptions(canceledCtx, snapPath, sqlite.SnapshotOptions{Overwrite: true}); err == nil {
		t.Fatal("expected error when overwriting snapshot with canceled context")
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, snapPath); err != nil {
		t.Fatalf("existing snapshot should remain intact after failed overwrite: %v", err)
	}
}

func TestRestoreSnapshotBackupPreservesWALAndCorruptFallback(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()

	// Create clean source snapshot.
	srcPath := filepath.Join(dir, "src.db")
	srcStore, err := sqlite.Open(ctx, srcPath)
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	snapPath := filepath.Join(dir, "src_snap.db")
	if err := srcStore.CreateSnapshot(ctx, snapPath); err != nil {
		t.Fatalf("create src snap: %v", err)
	}
	_ = srcStore.Close()

	// Create target DB in WAL mode and keep a committed row in WAL while open.
	targetPath := filepath.Join(dir, "target.db")
	tgtStore, err := sqlite.Open(ctx, targetPath)
	if err != nil {
		t.Fatalf("open target: %v", err)
	}
	inbox, err := tgtStore.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	if _, err := tgtStore.CreateTask(ctx, domain.Task{
		ProjectID: inbox.ID,
		Title:     "Committed in WAL",
		Status:    domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create WAL task: %v", err)
	}
	// RestoreSnapshot must capture WAL commits into backup before cleaning sidecars.
	backupPath, err := sqlite.RestoreSnapshot(ctx, snapPath, targetPath)
	_ = tgtStore.Close()
	if err != nil {
		t.Fatalf("RestoreSnapshot with active WAL: %v", err)
	}
	bakStore, err := sqlite.Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("open backup: %v", err)
	}
	got, err := bakStore.GetTaskByCode(ctx, "INBOX-1")
	_ = bakStore.Close()
	if err != nil || got.Title != "Committed in WAL" {
		t.Fatalf("expected WAL commit preserved in backup, got %+v err=%v", got, err)
	}

	// Corrupt target fallback still restores cleanly.
	corruptTarget := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corruptTarget, []byte("not sqlite"), 0o600); err != nil {
		t.Fatalf("write corrupt target: %v", err)
	}
	corruptBak, err := sqlite.RestoreSnapshot(ctx, snapPath, corruptTarget)
	if err != nil {
		t.Fatalf("RestoreSnapshot over corrupt target: %v", err)
	}
	if corruptBak == "" {
		t.Fatal("expected fallback backup path for corrupt target")
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, corruptTarget); err != nil {
		t.Fatalf("restored target integrity failed: %v", err)
	}
}
