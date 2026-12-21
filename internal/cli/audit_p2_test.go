package cli_test

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"io"
	"path/filepath"
	"strings"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/fdomerlo/t3/internal/cli"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/tui"
)

func execCLISplit(t *testing.T, opts cli.Options, args ...string) (stdout, stderr string, err error) {
	t.Helper()
	cmd := cli.NewRootCmd(opts)
	var outBuf, errBuf bytes.Buffer
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetArgs(args)
	err = cmd.ExecuteContext(context.Background())
	return outBuf.String(), errBuf.String(), err
}

func TestCLIAuditP2EditAtomicityMoveBlockedLogAndTZ(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "audit-p2.db")
	art := time.FixedZone("ART", -3*3600)
	// 2026-12-21 02:00 UTC == 2026-12-20 23:00 ART (previous day in ART!)
	now := time.Date(2026, 12, 21, 2, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: art,
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "First task", "-e", "1h"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Blocker task"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}

	// 1. Atomic edit: invalid --status must NOT persist --title change.
	if _, err := execCLI(t, opts, "--db", dbPath, "edit", "INBOX-1", "--title", "Should Not Persist", "--status", "bogus"); err == nil {
		t.Fatalf("expected error for invalid --status")
	}
	listOut, err := execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	var items []map[string]any
	if err := json.Unmarshal([]byte(listOut), &items); err != nil {
		t.Fatalf("unmarshal list: %v\n%s", err, listOut)
	}
	if items[0]["title"] != "First task" {
		t.Fatalf("expected atomic edit rollback (title unchanged), got %v", items[0]["title"])
	}

	// Also verify invalid --project does not persist --title.
	if _, err := execCLI(t, opts, "--db", dbPath, "edit", "INBOX-1", "--title", "No Project", "--project", "NOPE"); err == nil {
		t.Fatalf("expected error for nonexistent --project")
	}

	// 2. Empty relation list --json emits [] (not null).
	relOut, err := execCLI(t, opts, "--db", dbPath, "relation", "list", "INBOX-1", "--json")
	if err != nil {
		t.Fatalf("relation list --json: %v", err)
	}
	if !strings.Contains(relOut, `"relations": []`) {
		t.Fatalf("expected empty relations array [], got:\n%s", relOut)
	}

	// 3. list --json exposes is_blocked / blocked_by_count.
	if _, err := execCLI(t, opts, "--db", dbPath, "relation", "add", "INBOX-1", "blocked_by", "INBOX-2"); err != nil {
		t.Fatalf("relation add: %v", err)
	}
	listOut, err = execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list --json blocked: %v", err)
	}
	items = nil
	if err := json.Unmarshal([]byte(listOut), &items); err != nil {
		t.Fatalf("unmarshal blocked list: %v", err)
	}
	var foundBlocked bool
	for _, it := range items {
		if it["code"] == "INBOX-1" {
			foundBlocked = it["is_blocked"] == true && it["blocked_by_count"] == float64(1)
		}
	}
	if !foundBlocked {
		t.Fatalf("expected INBOX-1 is_blocked=true blocked_by_count=1, got %s", listOut)
	}

	// 4. Multi-task positional status move: `t3 move INBOX-1 INBOX-2 done`.
	if _, err := execCLI(t, opts, "--db", dbPath, "move", "INBOX-1", "INBOX-2", "done"); err != nil {
		t.Fatalf("multi move positional done: %v", err)
	}
	listOut, err = execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list --json after move: %v", err)
	}
	items = nil
	if err := json.Unmarshal([]byte(listOut), &items); err != nil {
		t.Fatalf("unmarshal after move: %v", err)
	}
	for _, it := range items {
		if it["status"] != "done" || it["is_blocked"] != false || it["blocked_by_count"] != float64(0) {
			t.Fatalf("expected all done & unblocked after move, got %+v", it)
		}
	}

	// 5. Log list & project list respect Options.Location (ART = UTC-3 -> 2026-12-20).
	if _, err := execCLI(t, opts, "--db", dbPath, "project", "add", "OPS", "Operations"); err != nil {
		t.Fatalf("project add OPS: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "INBOX-1", "--duration", "30m", "-n", "initial"); err != nil {
		t.Fatalf("log add: %v", err)
	}
	projTable, err := execCLI(t, opts, "--db", dbPath, "project", "list")
	if err != nil {
		t.Fatalf("project list: %v", err)
	}
	if !strings.Contains(projTable, "2026-12-20") {
		t.Fatalf("expected project list date in ART (2026-12-20), got:\n%s", projTable)
	}
	logTable, err := execCLI(t, opts, "--db", dbPath, "log", "list", "INBOX-1")
	if err != nil {
		t.Fatalf("log list: %v", err)
	}
	if !strings.Contains(logTable, "2026-12-20") {
		t.Fatalf("expected log list date in ART (2026-12-20), got:\n%s", logTable)
	}

	// 6. Log edit & delete (including invalid ID and active timer rejection).
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "edit", "abc", "--duration", "45m"); err == nil {
		t.Fatalf("expected error on invalid log edit id")
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "delete", "0"); err == nil {
		t.Fatalf("expected error on invalid log delete id")
	}
	editOut, err := execCLI(t, opts, "--db", dbPath, "log", "edit", "1", "--duration", "45m", "-n", "updated")
	if err != nil {
		t.Fatalf("log edit: %v", err)
	}
	if !strings.Contains(editOut, "Updated entry #1 [00:45:00]") {
		t.Fatalf("unexpected log edit output: %q", editOut)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "delete", "1"); err != nil {
		t.Fatalf("log delete: %v", err)
	}
	emptyLog, err := execCLI(t, opts, "--db", dbPath, "log", "list", "INBOX-1", "--json")
	if err != nil {
		t.Fatalf("log list after delete: %v", err)
	}
	if strings.TrimSpace(emptyLog) != "[]" {
		t.Fatalf("expected empty log JSON [], got %q", emptyLog)
	}

	// Active timer cannot be edited (reopen INBOX-1 first because done tasks reject timers).
	if _, err := execCLI(t, opts, "--db", dbPath, "move", "INBOX-1", "todo"); err != nil {
		t.Fatalf("reopen INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "start", "INBOX-1"); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "edit", "2", "--duration", "15m"); err == nil {
		t.Fatalf("expected error editing active time entry")
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "stop"); err != nil {
		t.Fatalf("stop timer: %v", err)
	}

	// 7. Compact single-line status --json contract preserved.
	stOut, err := execCLI(t, opts, "--db", dbPath, "status", "--json")
	if err != nil {
		t.Fatalf("status --json: %v", err)
	}
	if strings.Count(strings.TrimSpace(stOut), "\n") != 0 {
		t.Fatalf("expected single-line status --json, got %q", stOut)
	}
}

func TestCLIPreMigrationNoticeGoesToStderr(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "premig.db")
	opts := cli.Options{Location: time.UTC}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Keep stdout clean"); err != nil {
		t.Fatalf("seed db: %v", err)
	}

	// Simulate an older DB by removing the latest migration entry from schema_migrations.
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	if _, err := db.Exec(`DELETE FROM schema_migrations WHERE version = '013_indexes.sql'`); err != nil {
		_ = db.Close()
		t.Fatalf("delete migration record: %v", err)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close raw db: %v", err)
	}

	stdout, stderr, err := execCLISplit(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list --json with migration: %v (stderr=%q)", err, stderr)
	}
	if !strings.Contains(stderr, "pre-migration backup") {
		t.Fatalf("expected pre-migration notice on stderr, got %q", stderr)
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(stdout), &arr); err != nil {
		t.Fatalf("expected valid JSON on stdout without notice pollution: %v\n%s", err, stdout)
	}
	if len(arr) != 1 || arr[0]["title"] != "Keep stdout clean" {
		t.Fatalf("unexpected stdout items: %+v", arr)
	}
}

func TestCLISnapshotRestoreRestartLoop(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "live.db")
	snapPath := filepath.Join(dir, "backup.db")
	opts := cli.Options{Location: time.UTC}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Original state"); err != nil {
		t.Fatalf("add original: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "snapshot", "create", snapPath); err != nil {
		t.Fatalf("create snapshot: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "After snapshot"); err != nil {
		t.Fatalf("add after: %v", err)
	}

	runs := 0
	var secondNotice string
	opts.TUIRunner = func(ctx context.Context, cfg tui.Config, _ io.Writer) error {
		runs++
		if runs == 1 {
			if cfg.SnapshotVerifyFunc == nil || cfg.SnapshotRestoreFunc == nil {
				t.Fatalf("expected snapshot verify/restore callbacks wired in TUI config")
			}
			res, err := cfg.SnapshotRestoreFunc(ctx, snapPath)
			if err != nil {
				return err
			}
			if !res.NeedsRestart {
				t.Fatalf("expected NeedsRestart=true from root.go restore callback")
			}
			return nil
		}
		secondNotice = cfg.StartupNotice
		return nil
	}

	if _, err := execCLI(t, opts, "--db", dbPath); err != nil {
		t.Fatalf("run root TUI restore loop: %v", err)
	}
	if runs != 2 {
		t.Fatalf("expected TUI restart (2 runs), got %d", runs)
	}
	if !strings.Contains(secondNotice, "Snapshot restaurado") {
		t.Fatalf("expected restore notice on second TUI launch, got %q", secondNotice)
	}

	if err := sqlite.VerifyDatabaseIntegrity(context.Background(), dbPath); err != nil {
		t.Fatalf("verify restored db: %v", err)
	}
	listOut, err := execCLI(t, cli.Options{Location: time.UTC}, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list after restore: %v", err)
	}
	if strings.Contains(listOut, "After snapshot") || !strings.Contains(listOut, "Original state") {
		t.Fatalf("expected DB restored to snapshot state, got:\n%s", listOut)
	}
}
