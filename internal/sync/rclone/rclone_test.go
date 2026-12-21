package rclone

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestResolveRemotePriority(t *testing.T) {
	t.Run("flag wins over env and default", func(t *testing.T) {
		got := resolveRemote("s3:bucket/t3.db", func(string) string { return "gdrive:env/data.db" })
		if got != "s3:bucket/t3.db" {
			t.Fatalf("got %q, want %q", got, "s3:bucket/t3.db")
		}
	})

	t.Run("T3_RCLONE_REMOTE wins over default", func(t *testing.T) {
		got := resolveRemote("", func(k string) string {
			if k == EnvRemote {
				return "dropbox:t3/data.db"
			}
			return ""
		})
		if got != "dropbox:t3/data.db" {
			t.Fatalf("got %q, want %q", got, "dropbox:t3/data.db")
		}
	})

	t.Run("default gdrive:apps/t3/data.db", func(t *testing.T) {
		got := resolveRemote("   ", func(string) string { return "" })
		if got != DefaultRemote {
			t.Fatalf("got %q, want %q", got, DefaultRemote)
		}
	})
}

func TestMissingRcloneReturnsHelpfulError(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	dbPath := filepath.Join(t.TempDir(), "data.db")

	err := Push(context.Background(), dbPath, "")
	if !errors.Is(err, ErrRcloneNotFound) {
		t.Fatalf("expected ErrRcloneNotFound on push, got %v", err)
	}
	if !strings.Contains(err.Error(), "rclone config") {
		t.Fatalf("expected install/config instructions in error, got %v", err)
	}

	_, err = Pull(context.Background(), dbPath, "")
	if !errors.Is(err, ErrRcloneNotFound) {
		t.Fatalf("expected ErrRcloneNotFound on pull, got %v", err)
	}
}

func setupFakeRclone(t *testing.T) (remoteStoreDir string) {
	t.Helper()
	binDir := t.TempDir()
	remoteStoreDir = t.TempDir()

	scriptPath := filepath.Join(binDir, "rclone")
	script := `#!/usr/bin/env bash
set -euo pipefail
cmd="${1:-}"
shift || true
if [[ "${1:-}" == "--" ]]; then shift; fi
src="${1:-}"
dst="${2:-}"
if [[ "$cmd" != "copyto" ]]; then
  echo "unsupported rclone subcommand: $cmd" >&2
  exit 2
fi
STORE_DIR="` + remoteStoreDir + `"
map_remote() {
  local p="$1"
  local safe="${p//:/__}"
  echo "$STORE_DIR/$safe"
}
if [[ "$src" == *:* ]]; then
  rfile="$(map_remote "$src")"
  if [[ ! -f "$rfile" ]]; then
    echo "remote file not found: $src" >&2
    exit 3
  fi
  mkdir -p "$(dirname "$dst")"
  cp "$rfile" "$dst"
else
  if [[ ! -f "$src" ]]; then
    echo "local file not found: $src" >&2
    exit 4
  fi
  rfile="$(map_remote "$dst")"
  mkdir -p "$(dirname "$rfile")"
  cp "$src" "$rfile"
fi
`
	if err := os.WriteFile(scriptPath, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake rclone script: %v", err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))
	return remoteStoreDir
}

func TestPushAndPullWithFakeRclone(t *testing.T) {
	ctx := context.Background()
	remoteDir := setupFakeRclone(t)

	// Ensure temp files created by Push/Pull are cleaned up in a private temp dir.
	customTmp := t.TempDir()
	t.Setenv("TMPDIR", customTmp)

	localDir := t.TempDir()
	dbPath := filepath.Join(localDir, "local.db")

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open local db: %v", err)
	}
	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	if _, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Synced task v1",
		Status:    domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	_ = store.Close()

	// Push to remote via T3_RCLONE_REMOTE.
	t.Setenv(EnvRemote, "gdrive:apps/t3/test.db")
	var buf bytes.Buffer
	if err := PushWithOutput(ctx, dbPath, "", &buf); err != nil {
		t.Fatalf("rclone push: %v", err)
	}
	if !strings.Contains(buf.String(), "Pushed snapshot") || !strings.Contains(buf.String(), "gdrive:apps/t3/test.db") {
		t.Fatalf("unexpected push summary: %q", buf.String())
	}

	// Verify temp dir has zero leftover snapshot files.
	entries, err := os.ReadDir(customTmp)
	if err != nil {
		t.Fatalf("read temp dir: %v", err)
	}
	if len(entries) != 0 {
		t.Fatalf("expected temp snapshot cleaned up, found %d entries", len(entries))
	}

	// Verify remote copy is valid SQLite.
	remoteStoredFile := filepath.Join(remoteDir, "gdrive__apps", "t3", "test.db")
	if err := sqlite.VerifyDatabaseIntegrity(ctx, remoteStoredFile); err != nil {
		t.Fatalf("verify pushed remote db: %v", err)
	}

	// Mutate local DB locally so we can verify Pull restores v1 and backs up v2.
	localStore, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen local db: %v", err)
	}
	if _, err := localStore.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Local unsynced task v2",
		Status:    domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create local v2 task: %v", err)
	}
	_ = localStore.Close()

	// Pull from remote.
	backupPath, err := Pull(ctx, dbPath, "")
	if err != nil {
		t.Fatalf("rclone pull: %v", err)
	}
	if !strings.HasPrefix(backupPath, dbPath+".bak.") {
		t.Fatalf("expected .bak backup path, got %q", backupPath)
	}

	// Verify temp dir still clean after pull.
	entries, err = os.ReadDir(customTmp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected temp download cleaned up after pull, entries=%d err=%v", len(entries), err)
	}

	// Local DB now matches remote v1 (only INBOX-1, no INBOX-2).
	restored, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open restored local db: %v", err)
	}
	if _, err := restored.GetTaskByCode(ctx, "INBOX-1"); err != nil {
		t.Fatalf("expected INBOX-1 after pull: %v", err)
	}
	if _, err := restored.GetTaskByCode(ctx, "INBOX-2"); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("expected INBOX-2 absent after pull, got %v", err)
	}
	_ = restored.Close()

	// Backup DB preserves INBOX-2.
	bakStore, err := sqlite.Open(ctx, backupPath)
	if err != nil {
		t.Fatalf("open backup db: %v", err)
	}
	if _, err := bakStore.GetTaskByCode(ctx, "INBOX-2"); err != nil {
		t.Fatalf("expected INBOX-2 preserved in backup: %v", err)
	}
	_ = bakStore.Close()

	// Corrupt remote file: Pull must fail integrity check and leave local DB intact.
	if err := os.WriteFile(remoteStoredFile, []byte("corrupted remote bytes"), 0o600); err != nil {
		t.Fatalf("corrupt remote file: %v", err)
	}
	if _, err := Pull(ctx, dbPath, ""); err == nil || !strings.Contains(err.Error(), "integrity check failed") {
		t.Fatalf("expected integrity check failure on corrupt remote pull, got %v", err)
	}
}

func TestPushDoesNotMutateOrMigrateOlderDB(t *testing.T) {
	ctx := context.Background()
	setupFakeRclone(t)

	customTmp := t.TempDir()
	t.Setenv("TMPDIR", customTmp)

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "older.db")
	st, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM schema_migrations WHERE version = '013_indexes.sql'`); err != nil {
		t.Fatalf("simulate pending migration: %v", err)
	}
	_ = st.Close()

	var buf bytes.Buffer
	if err := PushWithOutput(ctx, dbPath, "gdrive:apps/t3/older.db", &buf); err != nil {
		t.Fatalf("PushWithOutput: %v", err)
	}

	// Must not have created any .pre-migration backup files.
	matches, _ := filepath.Glob(dbPath + ".pre-migration.*.bak")
	if len(matches) != 0 {
		t.Fatalf("expected no pre-migration backups from push, got %v", matches)
	}
	// Must still show 013_indexes.sql as pending.
	migStatus, err := sqlite.InspectMigrations(ctx, dbPath)
	if err != nil {
		t.Fatalf("InspectMigrations: %v", err)
	}
	if len(migStatus.Pending) != 1 || migStatus.Pending[0] != "013_indexes.sql" {
		t.Fatalf("expected 013_indexes.sql to remain pending after push, got %+v", migStatus.Pending)
	}
	entries, err := os.ReadDir(customTmp)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected TMPDIR cleaned up after push, entries=%d err=%v", len(entries), err)
	}
}
