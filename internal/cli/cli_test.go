package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/cli"
	"github.com/fdomerlo/t3/internal/sync/git"
	"github.com/fdomerlo/t3/internal/tui"
	"github.com/fdomerlo/t3/internal/version"
)

func execCLI(t *testing.T, opts cli.Options, args ...string) (string, error) {
	t.Helper()
	cmd := cli.NewRootCmd(opts)
	var buf bytes.Buffer
	cmd.SetOut(&buf)
	cmd.SetErr(&buf)
	cmd.SetArgs(args)
	err := cmd.ExecuteContext(context.Background())
	return buf.String(), err
}

func TestCLIWorkflowAndStatusFormatting(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli.db")
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock: func() time.Time { return now },
	}

	// Status when idle.
	out, err := execCLI(t, opts, "--db", dbPath, "status")
	if err != nil {
		t.Fatalf("status idle: %v", err)
	}
	if out != "idle\n" {
		t.Fatalf("got %q, want %q", out, "idle\n")
	}

	// Add tasks.
	out, err = execCLI(t, opts, "--db", dbPath, "add", "Implement", "CLI", "-e", "30m", "--priority", "high")
	if err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if !strings.Contains(out, "Created INBOX-1: Implement CLI (est: 30m)") {
		t.Fatalf("unexpected add output: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "add", "Write docs", "-s", "backlog")
	if err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}
	if !strings.Contains(out, "Created INBOX-2: Write docs") {
		t.Fatalf("unexpected add output: %q", out)
	}

	// Start timer on INBOX-1 and verify script-friendly status format after 24m15s.
	out, err = execCLI(t, opts, "--db", dbPath, "start", "INBOX-1")
	if err != nil {
		t.Fatalf("start INBOX-1: %v", err)
	}
	if !strings.Contains(out, "Started INBOX-1: Implement CLI") {
		t.Fatalf("unexpected start output: %q", out)
	}

	now = now.Add(24*time.Minute + 15*time.Second)
	out, err = execCLI(t, opts, "--db", dbPath, "status")
	if err != nil {
		t.Fatalf("status active: %v", err)
	}
	if out != "INBOX-1 [00:24:15]\n" {
		t.Fatalf("got %q, want %q", out, "INBOX-1 [00:24:15]\n")
	}

	// Start INBOX-2 -> switches active timer cleanly.
	out, err = execCLI(t, opts, "--db", dbPath, "start", "2")
	if err != nil {
		t.Fatalf("start INBOX-2: %v", err)
	}
	if !strings.Contains(out, "Started INBOX-2: Write docs (previous timer closed)") {
		t.Fatalf("unexpected switch start output: %q", out)
	}

	// List filtered by in_progress.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--status", "in_progress")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "INBOX-1") || !strings.Contains(out, "INBOX-2") {
		t.Fatalf("expected both tasks in_progress in list output: %q", out)
	}

	// Stop active timer.
	now = now.Add(1*time.Hour + 2*time.Minute + 3*time.Second)
	out, err = execCLI(t, opts, "--db", dbPath, "stop")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if out != "Stopped INBOX-2 [01:02:03]\n" {
		t.Fatalf("got %q, want %q", out, "Stopped INBOX-2 [01:02:03]\n")
	}

	// Done command.
	out, err = execCLI(t, opts, "--db", dbPath, "done", "INBOX-1")
	if err != nil {
		t.Fatalf("done INBOX-1: %v", err)
	}
	if out != "Completed INBOX-1: Implement CLI\n" {
		t.Fatalf("got %q, want %q", out, "Completed INBOX-1: Implement CLI\n")
	}

	// Verify list filtered by done.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "-s", "done")
	if err != nil {
		t.Fatalf("list done: %v", err)
	}
	if !strings.Contains(out, "INBOX-1") || strings.Contains(out, "INBOX-2") {
		t.Fatalf("unexpected done list output: %q", out)
	}
}

func TestRootCommandInvokesTUIAndRespectsEnvPrecedence(t *testing.T) {
	envDB := filepath.Join(t.TempDir(), "env.db")
	flagDB := filepath.Join(t.TempDir(), "flag.db")
	t.Setenv("T3_DB_PATH", envDB)

	// Running with T3_DB_PATH creates envDB, not flagDB.
	tuiCalled := false
	opts := cli.Options{
		TUIRunner: func(ctx context.Context, cfg tui.Config, out io.Writer) error {
			tuiCalled = true
			if cfg.TaskSvc == nil || cfg.TimerSvc == nil || cfg.ProjectSvc == nil || cfg.CycleSvc == nil || cfg.ReportSvc == nil {
				t.Fatal("expected initialized services passed to TUI runner")
			}
			_, err := io.WriteString(out, "custom tui stub\n")
			return err
		},
	}

	out, err := execCLI(t, opts)
	if err != nil {
		t.Fatalf("root tui run: %v", err)
	}
	if !tuiCalled || out != "custom tui stub\n" {
		t.Fatalf("expected TUI runner invoked, tuiCalled=%v out=%q", tuiCalled, out)
	}
	if _, err := os.Stat(envDB); err != nil {
		t.Fatalf("expected envDB created at %q: %v", envDB, err)
	}

	// Passing --db overrides T3_DB_PATH and passes --pomodoro / --break to TUI config.
	tuiFlagCalled := false
	flagOpts := cli.Options{
		TUIRunner: func(ctx context.Context, cfg tui.Config, out io.Writer) error {
			tuiFlagCalled = true
			if cfg.TaskSvc == nil || cfg.TimerSvc == nil || cfg.ProjectSvc == nil || cfg.CycleSvc == nil || cfg.ReportSvc == nil {
				t.Fatal("expected initialized services passed to TUI runner")
			}
			if cfg.PomodoroDuration != 15*time.Minute || cfg.BreakDuration != 3*time.Minute {
				t.Fatalf("expected pomodoro=15m break=3m, got %v / %v", cfg.PomodoroDuration, cfg.BreakDuration)
			}
			_, err := io.WriteString(out, "flag tui ok\n")
			return err
		},
	}
	out, err = execCLI(t, flagOpts, "--db", flagDB, "--pomodoro", "15m", "--break", "3m")
	if err != nil {
		t.Fatalf("root tui with --db flag: %v", err)
	}
	if !tuiFlagCalled || out != "flag tui ok\n" {
		t.Fatalf("expected TUI runner invoked with --db, tuiFlagCalled=%v out=%q", tuiFlagCalled, out)
	}
	if _, err := os.Stat(flagDB); err != nil {
		t.Fatalf("expected flagDB created at %q: %v", flagDB, err)
	}
}

func TestHelpDoesNotCreateDatabaseFile(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "should_not_exist.db")
	if _, err := execCLI(t, cli.Options{}, "--db", dbPath, "--help"); err != nil {
		t.Fatalf("help command: %v", err)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("expected --help not to create db file, stat err=%v", err)
	}
}

func TestCLIProjectCycleAndLogWorkflow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "iter2.db")
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	opts := cli.Options{Clock: func() time.Time { return now }}

	// Project add & list.
	out, err := execCLI(t, opts, "--db", dbPath, "project", "add", "ops", "Operations")
	if err != nil {
		t.Fatalf("project add: %v", err)
	}
	if !strings.Contains(out, "Created project OPS: Operations") {
		t.Fatalf("unexpected project add output: %q", out)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "project", "list")
	if err != nil {
		t.Fatalf("project list: %v", err)
	}
	if !strings.Contains(out, "INBOX") || !strings.Contains(out, "OPS") {
		t.Fatalf("expected INBOX and OPS in project list: %q", out)
	}

	// Cycle add, list, activate.
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint 1", "--start", "2026-12-01", "--end", "2026-12-14", "--active")
	if err != nil {
		t.Fatalf("cycle add 1: %v", err)
	}
	if !strings.Contains(out, "Created cycle 1: Sprint 1 (2026-12-01..2026-12-14, active)") {
		t.Fatalf("unexpected cycle add 1 output: %q", out)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint 2", "--start", "2026-12-15", "--end", "2026-12-28")
	if err != nil {
		t.Fatalf("cycle add 2: %v", err)
	}
	if !strings.Contains(out, "Created cycle 2: Sprint 2") {
		t.Fatalf("unexpected cycle add 2 output: %q", out)
	}

	// Creating another active cycle directly fails.
	if _, err := execCLI(t, opts, "--db", dbPath, "cycle", "add", "Bad Active", "--active"); err == nil {
		t.Fatal("expected error creating second active cycle")
	}

	// Tasks in OPS and INBOX; backlog task should NOT auto-assign to active cycle.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Deploy cluster", "-p", "OPS"); err != nil {
		t.Fatalf("add OPS-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Backlog item", "-p", "OPS", "-s", "backlog"); err != nil {
		t.Fatalf("add OPS-2: %v", err)
	}

	// list --cycle active --project OPS -> OPS-1 only.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--cycle", "active", "--project", "OPS")
	if err != nil {
		t.Fatalf("list --cycle active: %v", err)
	}
	if !strings.Contains(out, "OPS-1") || strings.Contains(out, "OPS-2") {
		t.Fatalf("expected only OPS-1 in active cycle, got: %q", out)
	}

	// list --cycle none -> OPS-2 only.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--cycle", "none")
	if err != nil {
		t.Fatalf("list --cycle none: %v", err)
	}
	if !strings.Contains(out, "OPS-2") || strings.Contains(out, "OPS-1") {
		t.Fatalf("expected only OPS-2 with no cycle, got: %q", out)
	}

	// log add manual entry.
	out, err = execCLI(t, opts, "--db", dbPath, "log", "add", "OPS-1", "--duration", "45m", "--note", "terraform")
	if err != nil {
		t.Fatalf("log add: %v", err)
	}
	if !strings.Contains(out, "Logged OPS-1 [00:45:00]") {
		t.Fatalf("unexpected log add output: %q", out)
	}

	// Close Sprint 1 migrating pending tasks to Sprint 2, then activate Sprint 2.
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "close", "1", "--next", "2")
	if err != nil {
		t.Fatalf("cycle close: %v", err)
	}
	if !strings.Contains(out, "Closed cycle 1: Sprint 1 (migrated 1 pending task(s) to cycle 2)") {
		t.Fatalf("unexpected cycle close output: %q", out)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "activate", "2")
	if err != nil {
		t.Fatalf("cycle activate 2: %v", err)
	}
	if !strings.Contains(out, "Activated cycle 2: Sprint 2") {
		t.Fatalf("unexpected cycle activate output: %q", out)
	}

	// list --cycle 2 -> OPS-1 is now in Sprint 2.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--cycle", "2")
	if err != nil {
		t.Fatalf("list --cycle 2: %v", err)
	}
	if !strings.Contains(out, "OPS-1") {
		t.Fatalf("expected OPS-1 migrated to cycle 2, got: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "list")
	if err != nil {
		t.Fatalf("cycle list: %v", err)
	}
	if !strings.Contains(out, "Sprint 1") || !strings.Contains(out, "closed") || !strings.Contains(out, "Sprint 2") || !strings.Contains(out, "active") {
		t.Fatalf("unexpected cycle list output: %q", out)
	}
}

func TestCLIReportTableJSONAndTimezones(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "report.db")
	loc := time.FixedZone("ART", -3*3600)
	// Start at 2026-12-14T02:00:00Z (which is 2026-12-13 23:00:00 local ART).
	now := time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: loc,
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "project", "add", "OPS", "Operations"); err != nil {
		t.Fatalf("project add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint 1", "--active"); err != nil {
		t.Fatalf("cycle add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Build report", "-s", "todo", "-e", "1h"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Deploy", "-p", "OPS", "-e", "30m"); err != nil {
		t.Fatalf("add OPS-1: %v", err)
	}

	// Start INBOX-1 at 02:00Z (23:00 Dec 13 local) and stop at 04:00Z (01:00 Dec 14 local): 1h yesterday, 1h today.
	if _, err := execCLI(t, opts, "--db", dbPath, "start", "INBOX-1"); err != nil {
		t.Fatalf("start INBOX-1: %v", err)
	}
	now = time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)
	if _, err := execCLI(t, opts, "--db", dbPath, "stop"); err != nil {
		t.Fatalf("stop INBOX-1: %v", err)
	}

	// Log 15m on OPS-1 at 13:00Z (10:00 Dec 14 local), then complete INBOX-1 at 13:00Z.
	now = time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "OPS-1", "--duration", "15m"); err != nil {
		t.Fatalf("log add OPS-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "done", "INBOX-1"); err != nil {
		t.Fatalf("done INBOX-1: %v", err)
	}

	// Table output for today.
	out, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "today")
	if err != nil {
		t.Fatalf("report table today: %v", err)
	}
	if !strings.Contains(out, "Total: 01:15:00") || !strings.Contains(out, "Completed: 1") ||
		!strings.Contains(out, "INBOX-1") || !strings.Contains(out, "100.0%") ||
		!strings.Contains(out, "OPS-1") || !strings.Contains(out, "50.0%") {
		t.Fatalf("unexpected report table output:\n%s", out)
	}

	// Yesterday JSON output (only the 1h slice before local midnight).
	jsonOut, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "yesterday", "--json")
	if err != nil {
		t.Fatalf("report json yesterday: %v", err)
	}
	var payload struct {
		Period         string `json:"period"`
		From           string `json:"from"`
		TotalSeconds   int64  `json:"total_seconds"`
		TotalHMS       string `json:"total_hms"`
		CompletedCount int    `json:"completed_count"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &payload); err != nil {
		t.Fatalf("unmarshal json report: %v\nraw:\n%s", err, jsonOut)
	}
	if payload.Period != "yesterday" || payload.From != "2026-12-13" || payload.TotalSeconds != 3600 || payload.TotalHMS != "01:00:00" || payload.CompletedCount != 0 {
		t.Fatalf("unexpected yesterday json payload: %+v", payload)
	}

	// Week report (2026-12-14 is Monday) filtered by --project INBOX and --cycle active -> 3600s (1h).
	weekJSON, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "--project", "INBOX", "--cycle", "active", "--json")
	if err != nil {
		t.Fatalf("report week json: %v", err)
	}
	if err := json.Unmarshal([]byte(weekJSON), &payload); err != nil {
		t.Fatalf("unmarshal week json: %v", err)
	}
	if payload.TotalSeconds != 3600 || payload.CompletedCount != 1 {
		t.Fatalf("expected 3600s and 1 completed for INBOX active cycle week, got %+v", payload)
	}

	// Custom --from 2026-12-13 --to 2026-12-14 captures both hours (7200s).
	spanJSON, err := execCLI(t, opts, "--db", dbPath, "report", "--from", "2026-12-13", "--to", "2026-12-14", "--project", "INBOX", "--json")
	if err != nil {
		t.Fatalf("report span json: %v", err)
	}
	if err := json.Unmarshal([]byte(spanJSON), &payload); err != nil {
		t.Fatalf("unmarshal span json: %v", err)
	}
	if payload.TotalSeconds != 7200 || payload.CompletedCount != 1 {
		t.Fatalf("expected 7200s and 1 completed for INBOX span, got %+v", payload)
	}
}

func TestCLISnapshotAndSyncWorkflow(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(dir, "xdg-config"))
	dbPath := filepath.Join(dir, "t3.db")
	snapPath := filepath.Join(dir, "snaps", "backup.db")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:          func() time.Time { return now },
		SyncConfigPath: filepath.Join(dir, "sync.json"),
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Task in snapshot"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}

	// t3 snapshot create
	out, err := execCLI(t, opts, "--db", dbPath, "snapshot", "create", snapPath)
	if err != nil {
		t.Fatalf("snapshot create: %v", err)
	}
	if !strings.Contains(out, "Created snapshot "+snapPath) {
		t.Fatalf("unexpected snapshot create output: %q", out)
	}

	// Add a second local task after snapshot.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Local only task"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}

	// t3 snapshot restore
	out, err = execCLI(t, opts, "--db", dbPath, "snapshot", "restore", snapPath)
	if err != nil {
		t.Fatalf("snapshot restore: %v", err)
	}
	if !strings.Contains(out, "Restored snapshot "+snapPath+" -> "+dbPath) || !strings.Contains(out, "backup: "+dbPath+".bak.") {
		t.Fatalf("unexpected snapshot restore output: %q", out)
	}

	// Verify INBOX-2 is gone after restore.
	listOut, err := execCLI(t, opts, "--db", dbPath, "list")
	if err != nil {
		t.Fatalf("list after restore: %v", err)
	}
	if !strings.Contains(listOut, "INBOX-1") || strings.Contains(listOut, "INBOX-2") {
		t.Fatalf("expected only INBOX-1 after restore, got:\n%s", listOut)
	}

	// Fake rclone script for t3 sync push & pull.
	binDir := t.TempDir()
	remoteDir := t.TempDir()
	rcloneScript := filepath.Join(binDir, "rclone")
	script := `#!/usr/bin/env bash
set -euo pipefail
cmd="${1:-}"
shift || true
if [[ "${1:-}" == "--" ]]; then shift; fi
src="${1:-}"
dst="${2:-}"
STORE_DIR="` + remoteDir + `"
if [[ "$src" == *:* ]]; then
  cp "$STORE_DIR/${src//:/__}" "$dst"
else
  mkdir -p "$(dirname "$STORE_DIR/${dst//:/__}")"
  cp "$src" "$STORE_DIR/${dst//:/__}"
fi
`
	if err := os.WriteFile(rcloneScript, []byte(script), 0o755); err != nil {
		t.Fatalf("write fake rclone: %v", err)
	}
	t.Setenv("PATH", binDir+":"+os.Getenv("PATH"))

	// t3 sync push --backend rclone --remote
	out, err = execCLI(t, opts, "--db", dbPath, "sync", "push", "--backend", "rclone", "--remote", "gdrive:apps/t3/cli.db")
	if err != nil {
		t.Fatalf("sync push: %v", err)
	}
	if !strings.Contains(out, "Pushed snapshot") || !strings.Contains(out, "gdrive:apps/t3/cli.db") {
		t.Fatalf("unexpected sync push output: %q", out)
	}

	// Add INBOX-2 locally again, then t3 sync pull --backend rclone --remote.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Before pull"); err != nil {
		t.Fatalf("add before pull: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "sync", "pull", "--backend", "rclone", "--remote", "gdrive:apps/t3/cli.db")
	if err != nil {
		t.Fatalf("sync pull: %v", err)
	}
	if !strings.Contains(out, "Pulled gdrive:apps/t3/cli.db -> "+dbPath) || !strings.Contains(out, "backup: "+dbPath+".bak.") {
		t.Fatalf("unexpected sync pull output: %q", out)
	}
}

func TestCLIMoveEditDeleteAndProjectCycleCRUD(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "crud.db")
	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	// Project create + rename.
	if _, err := execCLI(t, opts, "--db", dbPath, "project", "add", "API", "API Service"); err != nil {
		t.Fatalf("project add: %v", err)
	}
	out, err := execCLI(t, opts, "--db", dbPath, "project", "update", "API", "Backend API")
	if err != nil || !strings.Contains(out, "Updated project API: Backend API") {
		t.Fatalf("project update out=%q err=%v", out, err)
	}

	// Cycle create + update.
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint One", "--start", "2026-12-01", "--end", "2026-12-14", "--active")
	if err != nil {
		t.Fatalf("cycle add: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "update", "1", "--name", "Sprint Uno", "--end", "2026-12-20")
	if err != nil || !strings.Contains(out, "Updated cycle 1: Sprint Uno (2026-12-01..2026-12-20)") {
		t.Fatalf("cycle update out=%q err=%v", out, err)
	}

	// Add task in API, edit fields, move status & cycle.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "-p", "API", "-s", "backlog", "Build endpoint"); err != nil {
		t.Fatalf("add API-1: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "edit", "API-1", "--title", "Build v2 endpoint", "-e", "45m", "--priority", "high", "-d", "REST API")
	if err != nil || !strings.Contains(out, "Updated API-1: Build v2 endpoint") {
		t.Fatalf("edit API-1 out=%q err=%v", out, err)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "move", "API-1", "in_progress", "--cycle", "active")
	if err != nil || !strings.Contains(out, "Moved API-1: status=in_progress, cycle=1") {
		t.Fatalf("move API-1 out=%q err=%v", out, err)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "move", "API-1", "--status", "done", "--cycle", "none")
	if err != nil || !strings.Contains(out, "Moved API-1: status=done, cycle=none") {
		t.Fatalf("move API-1 done+none out=%q err=%v", out, err)
	}

	// Delete task -> delete empty project and cycle.
	out, err = execCLI(t, opts, "--db", dbPath, "delete", "API-1")
	if err != nil || !strings.Contains(out, "Deleted API-1: Build v2 endpoint") {
		t.Fatalf("delete API-1 out=%q err=%v", out, err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "project", "delete", "API")
	if err != nil || !strings.Contains(out, "Deleted project API") {
		t.Fatalf("project delete out=%q err=%v", out, err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "delete", "1")
	if err != nil || !strings.Contains(out, "Deleted cycle 1") {
		t.Fatalf("cycle delete out=%q err=%v", out, err)
	}
}

func TestCLIReviewAndCloseDay(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "review.db")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Carry me over"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Defer me"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Complete at close"); err != nil {
		t.Fatalf("add INBOX-3: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Already finished"); err != nil {
		t.Fatalf("add INBOX-4: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "INBOX-4", "--duration", "30m", "--note", "done"); err != nil {
		t.Fatalf("log INBOX-4: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "done", "INBOX-4"); err != nil {
		t.Fatalf("done INBOX-4: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "start", "INBOX-1"); err != nil {
		t.Fatalf("start INBOX-1: %v", err)
	}
	now = now.Add(25 * time.Minute)

	// t3 review table output
	out, err := execCLI(t, opts, "--db", dbPath, "review")
	if err != nil {
		t.Fatalf("t3 review: %v", err)
	}
	if !strings.Contains(out, "Daily Review (2026-12-14") ||
		!strings.Contains(out, "Total: 00:55:00") ||
		!strings.Contains(out, "Active timer: INBOX-1") ||
		!strings.Contains(out, "PENDING (CARRY-OVER CANDIDATES)") {
		t.Fatalf("unexpected t3 review output:\n%s", out)
	}

	// t3 review close with per-task decisions + carry-all + --json
	closeOut, err := execCLI(t, opts, "--db", dbPath, "review", "close", "--backlog", "INBOX-2", "--done", "INBOX-3", "--carry-all", "--json")
	if err != nil {
		t.Fatalf("t3 review close: %v", err)
	}
	var payload struct {
		CarriedOver      []string `json:"carried_over"`
		MovedToBacklog   []string `json:"moved_to_backlog"`
		Completed        []string `json:"completed"`
		StoppedTimerTask string   `json:"stopped_timer_task"`
	}
	if err := json.Unmarshal([]byte(closeOut), &payload); err != nil {
		t.Fatalf("unmarshal review close json: %v\n%s", err, closeOut)
	}
	if payload.StoppedTimerTask != "INBOX-1" ||
		len(payload.CarriedOver) != 1 || payload.CarriedOver[0] != "INBOX-1" ||
		len(payload.MovedToBacklog) != 1 || payload.MovedToBacklog[0] != "INBOX-2" ||
		len(payload.Completed) != 1 || payload.Completed[0] != "INBOX-3" {
		t.Fatalf("unexpected review close payload: %+v", payload)
	}
}

func TestCLIExportAndImportJSONAndMarkdown(t *testing.T) {
	dir := t.TempDir()
	db1 := filepath.Join(dir, "src.db")
	db2 := filepath.Join(dir, "dst.db")
	db3 := filepath.Join(dir, "md.db")

	now := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	if _, err := execCLI(t, opts, "--db", db1, "project", "add", "WEB", "Web App"); err != nil {
		t.Fatalf("project add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", db1, "cycle", "add", "Release 1", "--active"); err != nil {
		t.Fatalf("cycle add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", db1, "add", "-p", "WEB", "-e", "1h", "--priority", "high", "Ship export command"); err != nil {
		t.Fatalf("add WEB-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", db1, "log", "add", "WEB-1", "--duration", "30m", "--note", "cli work"); err != nil {
		t.Fatalf("log WEB-1: %v", err)
	}

	jsonFile := filepath.Join(dir, "export.json")
	mdFile := filepath.Join(dir, "export.md")

	out, err := execCLI(t, opts, "--db", db1, "export", "-o", jsonFile)
	if err != nil || !strings.Contains(out, "Exported (json) to "+jsonFile) {
		t.Fatalf("export json out=%q err=%v", out, err)
	}
	out, err = execCLI(t, opts, "--db", db1, "export", "-o", mdFile)
	if err != nil || !strings.Contains(out, "Exported (md) to "+mdFile) {
		t.Fatalf("export md out=%q err=%v", out, err)
	}

	// Import JSON into db2.
	out, err = execCLI(t, opts, "--db", db2, "import", jsonFile)
	if err != nil || !strings.Contains(out, "Imported (json): projects=+1, cycles=+1, tasks=+1 (updated=0, skipped=0), entries=+1") {
		t.Fatalf("import json out=%q err=%v", out, err)
	}
	listDB2, err := execCLI(t, opts, "--db", db2, "list", "-p", "WEB")
	if err != nil || !strings.Contains(listDB2, "WEB-1") || !strings.Contains(listDB2, "Ship export command") {
		t.Fatalf("list db2 after json import:\n%s err=%v", listDB2, err)
	}

	// Import Markdown into db3.
	out, err = execCLI(t, opts, "--db", db3, "import", mdFile)
	if err != nil || !strings.Contains(out, "Imported (md): projects=+1, cycles=+1, tasks=+1") {
		t.Fatalf("import md out=%q err=%v", out, err)
	}
	listDB3, err := execCLI(t, opts, "--db", db3, "list", "-p", "WEB")
	if err != nil || !strings.Contains(listDB3, "WEB-1") || !strings.Contains(listDB3, "Release 1") {
		t.Fatalf("list db3 after md import:\n%s err=%v", listDB3, err)
	}
}

func TestCLIVersionFlagAndSubcommand(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "never-created.db")
	info := version.Info{
		Version:   "v0.1.0",
		Commit:    "891bbaf",
		Date:      "2026-12-14T16:25:00Z",
		GoVersion: "go1.26.0",
		Platform:  "linux/amd64",
	}
	opts := cli.Options{Version: &info}

	flagOut, err := execCLI(t, opts, "--db", dbPath, "--version")
	if err != nil {
		t.Fatalf("--version failed: %v", err)
	}
	if flagOut != "t3 v0.1.0 (commit 891bbaf, built 2026-12-14T16:25:00Z)\n" {
		t.Fatalf("--version output = %q", flagOut)
	}

	subOut, err := execCLI(t, opts, "--db", dbPath, "version")
	if err != nil {
		t.Fatalf("version subcommand failed: %v", err)
	}
	for _, want := range []string{"t3 v0.1.0", "commit:  891bbaf", "built:   2026-12-14T16:25:00Z", "go:      go1.26.0", "os/arch: linux/amd64"} {
		if !strings.Contains(subOut, want) {
			t.Fatalf("version output missing %q:\n%s", want, subOut)
		}
	}

	jsonOut, err := execCLI(t, opts, "--db", dbPath, "version", "--json")
	if err != nil {
		t.Fatalf("version --json failed: %v", err)
	}
	var decoded version.Info
	if err := json.Unmarshal([]byte(jsonOut), &decoded); err != nil {
		t.Fatalf("unmarshal version json: %v\nraw:\n%s", err, jsonOut)
	}
	if decoded != info {
		t.Fatalf("decoded version = %+v, want %+v", decoded, info)
	}

	if _, statErr := os.Stat(dbPath); !os.IsNotExist(statErr) {
		t.Fatalf("expected version commands not to create db file, stat err=%v", statErr)
	}
}

func TestCLIStatusJSONWarnAfterAndListJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "json.db")
	now := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock: func() time.Time { return now },
	}

	// Empty list --json returns [].
	emptyListOut, err := execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list --json empty: %v", err)
	}
	if strings.TrimSpace(emptyListOut) != "[]" {
		t.Fatalf("got %q, want []", emptyListOut)
	}

	// Seed tasks across statuses.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Focus task", "-s", "todo", "-e", "1h", "--priority", "urgent"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Queued task", "-s", "todo"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Backlog task", "-s", "backlog"); err != nil {
		t.Fatalf("add INBOX-3: %v", err)
	}

	// Idle status --json (single line, no ANSI, pending_count=2).
	idleJSON, err := execCLI(t, opts, "--db", dbPath, "status", "--json")
	if err != nil {
		t.Fatalf("status --json idle: %v", err)
	}
	if strings.Contains(idleJSON, "\x1b") || strings.Count(strings.TrimSuffix(idleJSON, "\n"), "\n") != 0 {
		t.Fatalf("expected single-line clean JSON, got %q", idleJSON)
	}
	var statusPayload struct {
		Active           bool   `json:"active"`
		TaskCode         string `json:"task_code"`
		TaskTitle        string `json:"task_title"`
		ProjectKey       string `json:"project_key"`
		ElapsedSeconds   int64  `json:"elapsed_seconds"`
		ElapsedFormatted string `json:"elapsed_formatted"`
		Overdue          bool   `json:"overdue"`
		PendingCount     int    `json:"pending_count"`
	}
	if err := json.Unmarshal([]byte(idleJSON), &statusPayload); err != nil {
		t.Fatalf("unmarshal idle status: %v", err)
	}
	if statusPayload.Active || statusPayload.PendingCount != 2 || statusPayload.ElapsedFormatted != "00:00:00" || statusPayload.Overdue {
		t.Fatalf("unexpected idle payload: %+v", statusPayload)
	}

	// Start timer on INBOX-1 (transitions INBOX-1 to in_progress; pending_count stays 2).
	if _, err := execCLI(t, opts, "--db", dbPath, "start", "INBOX-1"); err != nil {
		t.Fatalf("start INBOX-1: %v", err)
	}

	// Advance 30m -> below --warn-after 50m.
	now = now.Add(30 * time.Minute)
	underOut, err := execCLI(t, opts, "--db", dbPath, "status", "--json", "--warn-after", "50m")
	if err != nil {
		t.Fatalf("status --json under warn-after: %v", err)
	}
	if err := json.Unmarshal([]byte(underOut), &statusPayload); err != nil {
		t.Fatalf("unmarshal under status: %v", err)
	}
	if !statusPayload.Active || statusPayload.TaskCode != "INBOX-1" || statusPayload.ProjectKey != "INBOX" ||
		statusPayload.ElapsedSeconds != 1800 || statusPayload.ElapsedFormatted != "00:30:00" ||
		statusPayload.Overdue || statusPayload.PendingCount != 2 {
		t.Fatalf("unexpected under payload: %+v", statusPayload)
	}

	// Advance another 20m -> exactly 50m => overdue=true.
	now = now.Add(20 * time.Minute)
	overOut, err := execCLI(t, opts, "--db", dbPath, "status", "--json", "--warn-after", "50m")
	if err != nil {
		t.Fatalf("status --json overdue: %v", err)
	}
	if strings.Count(strings.TrimSuffix(overOut, "\n"), "\n") != 0 {
		t.Fatalf("expected single-line JSON, got %q", overOut)
	}
	if err := json.Unmarshal([]byte(overOut), &statusPayload); err != nil {
		t.Fatalf("unmarshal overdue status: %v", err)
	}
	if !statusPayload.Overdue || statusPayload.ElapsedSeconds != 3000 || statusPayload.ElapsedFormatted != "00:50:00" {
		t.Fatalf("unexpected overdue payload: %+v", statusPayload)
	}

	// Invalid --warn-after rejected.
	if _, err := execCLI(t, opts, "--db", dbPath, "status", "--json", "--warn-after", "0s"); err == nil {
		t.Fatalf("expected error for non-positive --warn-after")
	}

	// Plain text status remains intact.
	plainOut, err := execCLI(t, opts, "--db", dbPath, "status")
	if err != nil || plainOut != "INBOX-1 [00:50:00]\n" {
		t.Fatalf("plain status = %q err=%v", plainOut, err)
	}

	// list --json includes tracked_seconds and expected fields.
	listOut, err := execCLI(t, opts, "--db", dbPath, "list", "--status", "in_progress", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	var listItems []struct {
		ID              int64  `json:"id"`
		Code            string `json:"code"`
		ProjectKey      string `json:"project_key"`
		CycleID         *int64 `json:"cycle_id"`
		Title           string `json:"title"`
		Status          string `json:"status"`
		Priority        string `json:"priority"`
		EstimateMinutes int    `json:"estimate_minutes"`
		TrackedSeconds  int64  `json:"tracked_seconds"`
	}
	if err := json.Unmarshal([]byte(listOut), &listItems); err != nil {
		t.Fatalf("unmarshal list --json: %v\nraw:\n%s", err, listOut)
	}
	if len(listItems) != 1 {
		t.Fatalf("got %d items, want 1", len(listItems))
	}
	it := listItems[0]
	if it.Code != "INBOX-1" || it.ProjectKey != "INBOX" || it.Status != "in_progress" ||
		it.Priority != "urgent" || it.EstimateMinutes != 60 || it.TrackedSeconds != 3000 {
		t.Fatalf("unexpected list item: %+v", it)
	}

	// list --json filtered by project and cycle=none returns all 3 INBOX tasks.
	allOut, err := execCLI(t, opts, "--db", dbPath, "list", "--project", "INBOX", "--cycle", "none", "--json")
	if err != nil {
		t.Fatalf("list --project INBOX --cycle none --json: %v", err)
	}
	if err := json.Unmarshal([]byte(allOut), &listItems); err != nil {
		t.Fatalf("unmarshal all list --json: %v", err)
	}
	if len(listItems) != 3 {
		t.Fatalf("got %d items for INBOX/none, want 3", len(listItems))
	}
}

func TestCLIMCPCommandStdio(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "cli-mcp.db")
	cmd := cli.NewRootCmd(cli.Options{})
	var inBuf, outBuf, errBuf bytes.Buffer
	inBuf.WriteString(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05"}}` + "\n")
	inBuf.WriteString(`{"jsonrpc":"2.0","method":"notifications/initialized"}` + "\n")
	inBuf.WriteString(`{"jsonrpc":"2.0","id":2,"method":"tools/call","params":{"name":"t3_list_projects","arguments":{}}}` + "\n")

	cmd.SetIn(&inBuf)
	cmd.SetOut(&outBuf)
	cmd.SetErr(&errBuf)
	cmd.SetArgs([]string{"--db", dbPath, "mcp"})

	if err := cmd.ExecuteContext(context.Background()); err != nil {
		t.Fatalf("t3 mcp failed: %v", err)
	}
	if errBuf.Len() != 0 {
		t.Fatalf("unexpected stderr: %q", errBuf.String())
	}
	lines := strings.Split(strings.TrimSpace(outBuf.String()), "\n")
	if len(lines) != 2 {
		t.Fatalf("got %d stdout lines, want 2:\n%s", len(lines), outBuf.String())
	}
	if !strings.Contains(lines[1], "INBOX") {
		t.Fatalf("expected INBOX project in response: %s", lines[1])
	}
}

func TestCLIDueDatesLabelsAndResume(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "features.db")
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	out, err := execCLI(t, opts, "--db", dbPath, "add", "Ship", "due", "dates", "--due", "2026-12-20", "-l", "Bug,backend")
	if err != nil {
		t.Fatalf("add with due/labels: %v", err)
	}
	if !strings.Contains(out, "Created INBOX-1: Ship due dates (due: 2026-12-20)") {
		t.Fatalf("unexpected add output: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "add", "No", "due", "task")
	if err != nil {
		t.Fatalf("add plain task: %v", err)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "list", "--due", "2026-12-20")
	if err != nil {
		t.Fatalf("list by due: %v", err)
	}
	if !strings.Contains(out, "INBOX-1") || !strings.Contains(out, "2026-12-20") || !strings.Contains(out, "backend,bug") {
		t.Fatalf("expected due task in list, got %q", out)
	}
	if strings.Contains(out, "INBOX-2") {
		t.Fatalf("expected INBOX-2 excluded from due filter, got %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "list", "--due", "overdue")
	if err != nil {
		t.Fatalf("list overdue: %v", err)
	}
	if strings.Contains(out, "INBOX-1") {
		t.Fatalf("expected no overdue tasks, got %q", out)
	}

	// Overdue ignores tasks in a terminal status.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Late", "but", "done", "--due", "2026-12-01", "--status", "done"); err != nil {
		t.Fatalf("add done task: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--due", "overdue")
	if err != nil {
		t.Fatalf("list overdue with done task: %v", err)
	}
	if strings.Contains(out, "Late but done") {
		t.Fatalf("expected done task excluded from overdue, got %q", out)
	}
	doneAll, err := execCLI(t, opts, "--db", dbPath, "list", "--status", "done")
	if err != nil {
		t.Fatalf("list done: %v", err)
	}
	if !strings.Contains(doneAll, "Late but done") {
		t.Fatalf("expected done task in --status done, got %q", doneAll)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "list", "--label", "BUG")
	if err != nil {
		t.Fatalf("list by label: %v", err)
	}
	if !strings.Contains(out, "INBOX-1") || strings.Contains(out, "INBOX-2") {
		t.Fatalf("expected only labeled task, got %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "label", "list")
	if err != nil {
		t.Fatalf("label list: %v", err)
	}
	if !strings.Contains(out, "backend") || !strings.Contains(out, "bug") {
		t.Fatalf("expected labels listed, got %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "label", "add", "Urgent")
	if err != nil {
		t.Fatalf("label add: %v", err)
	}
	if !strings.Contains(out, "urgent") {
		t.Fatalf("expected normalized label, got %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "edit", "INBOX-1", "--due", "none", "--label", "")
	if err != nil {
		t.Fatalf("edit clear due/labels: %v", err)
	}
	if !strings.Contains(out, "Updated INBOX-1") {
		t.Fatalf("unexpected edit output: %q", out)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--due", "2026-12-20")
	if err != nil {
		t.Fatalf("list after clear: %v", err)
	}
	if strings.Contains(out, "INBOX-1") {
		t.Fatalf("expected due date cleared, got %q", out)
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "label", "delete", "bug"); err != nil {
		t.Fatalf("label delete: %v", err)
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "start", "INBOX-2"); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	now = now.Add(5 * time.Minute)
	if _, err := execCLI(t, opts, "--db", dbPath, "stop"); err != nil {
		t.Fatalf("stop timer: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "resume")
	if err != nil {
		t.Fatalf("resume timer: %v", err)
	}
	if !strings.Contains(out, "Resumed INBOX-2") {
		t.Fatalf("unexpected resume output: %q", out)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "status")
	if err != nil {
		t.Fatalf("status after resume: %v", err)
	}
	if !strings.Contains(out, "INBOX-2") {
		t.Fatalf("expected active resumed timer, got %q", out)
	}
}

func TestCLIBatchMoveDoneAndDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "batch.db")
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	opts := cli.Options{Clock: func() time.Time { return now }}

	if _, err := execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint 1", "--active"); err != nil {
		t.Fatalf("cycle add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Batch task 1", "-s", "backlog"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Batch task 2", "-s", "backlog"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}

	out, err := execCLI(t, opts, "--db", dbPath, "move", "INBOX-1", "INBOX-2", "--status", "in_progress", "--priority", "high", "--cycle", "active")
	if err != nil {
		t.Fatalf("batch move: %v", err)
	}
	if !strings.Contains(out, "Moved INBOX-1: status=in_progress, cycle=1") || !strings.Contains(out, "Moved INBOX-2: status=in_progress, cycle=1") {
		t.Fatalf("unexpected batch move output:\n%s", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "done", "INBOX-1", "INBOX-2")
	if err != nil {
		t.Fatalf("batch done: %v", err)
	}
	if !strings.Contains(out, "Completed INBOX-1") || !strings.Contains(out, "Completed INBOX-2") {
		t.Fatalf("unexpected batch done output:\n%s", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "delete", "INBOX-1", "INBOX-2")
	if err != nil {
		t.Fatalf("batch delete: %v", err)
	}
	if !strings.Contains(out, "Deleted INBOX-1") || !strings.Contains(out, "Deleted INBOX-2") {
		t.Fatalf("unexpected batch delete output:\n%s", out)
	}

	listOut, err := execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil || strings.TrimSpace(listOut) != "[]" {
		t.Fatalf("expected empty list after batch delete, got %q err=%v", listOut, err)
	}
}

func TestCLIChecklistLifecycleAndListJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "checklist.db")
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	opts := cli.Options{Clock: func() time.Time { return now }}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Release checklist task"); err != nil {
		t.Fatalf("add task: %v", err)
	}

	out, err := execCLI(t, opts, "--db", dbPath, "checklist", "add", "INBOX-1", "Run", "migrations")
	if err != nil {
		t.Fatalf("checklist add 1: %v", err)
	}
	if !strings.Contains(out, "Added #1 to INBOX-1: Run migrations") {
		t.Fatalf("unexpected checklist add output: %q", out)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "checklist", "add", "INBOX-1", "Publish binary"); err != nil {
		t.Fatalf("checklist add 2: %v", err)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "checklist", "toggle", "1")
	if err != nil {
		t.Fatalf("checklist toggle: %v", err)
	}
	if !strings.Contains(out, "#1 [x] Run migrations") {
		t.Fatalf("unexpected toggle output: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "checklist", "done", "2")
	if err != nil {
		t.Fatalf("checklist done: %v", err)
	}
	if !strings.Contains(out, "#2 [x] Publish binary") {
		t.Fatalf("unexpected done output: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "checklist", "undone", "2")
	if err != nil {
		t.Fatalf("checklist undone: %v", err)
	}
	if !strings.Contains(out, "#2 [ ] Publish binary") {
		t.Fatalf("unexpected undone output: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "checklist", "list", "INBOX-1")
	if err != nil {
		t.Fatalf("checklist list: %v", err)
	}
	if !strings.Contains(out, "INBOX-1 Checklist (1/2)") || !strings.Contains(out, "#1 [x] Run migrations") || !strings.Contains(out, "#2 [ ] Publish binary") {
		t.Fatalf("unexpected checklist list output:\n%s", out)
	}

	listJSON, err := execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list json: %v", err)
	}
	var listed []struct {
		Code      string `json:"code"`
		Checklist *struct {
			Total int `json:"total"`
			Done  int `json:"done"`
		} `json:"checklist"`
	}
	if err := json.Unmarshal([]byte(listJSON), &listed); err != nil {
		t.Fatalf("unmarshal list json: %v\n%s", err, listJSON)
	}
	if len(listed) != 1 || listed[0].Checklist == nil || listed[0].Checklist.Total != 2 || listed[0].Checklist.Done != 1 {
		t.Fatalf("unexpected checklist rollup in list json: %+v", listed)
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "checklist", "delete", "2"); err != nil {
		t.Fatalf("checklist delete: %v", err)
	}
	itemsJSON, err := execCLI(t, opts, "--db", dbPath, "checklist", "list", "INBOX-1", "--json")
	if err != nil {
		t.Fatalf("checklist list json: %v", err)
	}
	var items []struct {
		ID    int64  `json:"id"`
		Title string `json:"title"`
		Done  bool   `json:"done"`
	}
	if err := json.Unmarshal([]byte(itemsJSON), &items); err != nil {
		t.Fatalf("unmarshal checklist items: %v", err)
	}
	if len(items) != 1 || items[0].ID != 1 || !items[0].Done {
		t.Fatalf("unexpected remaining checklist items: %+v", items)
	}
}

func TestCLIRecurrenceAndAgendaWorkflow(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "agenda.db")
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	out, err := execCLI(t, opts, "--db", dbPath, "add", "Daily standup", "--due", "today", "--recur", "daily", "-e", "15m")
	if err != nil {
		t.Fatalf("add recurring task: %v", err)
	}
	if !strings.Contains(out, "recur: daily") {
		t.Fatalf("expected recur in add output: %q", out)
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Plan later", "-e", "30m"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "INBOX-1", "--duration", "15m", "-n", "sync"); err != nil {
		t.Fatalf("log add: %v", err)
	}

	planOut, err := execCLI(t, opts, "--db", dbPath, "agenda", "plan", "INBOX-2", "--to", "tomorrow")
	if err != nil {
		t.Fatalf("agenda plan: %v", err)
	}
	if !strings.Contains(planOut, "Planned INBOX-2 (2026-12-16)") {
		t.Fatalf("unexpected plan output: %q", planOut)
	}

	agendaJSON, err := execCLI(t, opts, "--db", dbPath, "agenda", "--date", "today", "--json")
	if err != nil {
		t.Fatalf("agenda json: %v", err)
	}
	if !strings.Contains(agendaJSON, `"planned_minutes": 15`) || !strings.Contains(agendaJSON, `"tracked_day_seconds": 900`) || !strings.Contains(agendaJSON, `"recurrence": "daily"`) {
		t.Fatalf("unexpected agenda json:\n%s", agendaJSON)
	}

	// Completing INBOX-1 spawns INBOX-3 due 2026-12-16.
	if _, err := execCLI(t, opts, "--db", dbPath, "done", "INBOX-1"); err != nil {
		t.Fatalf("done INBOX-1: %v", err)
	}
	tomorrowOut, err := execCLI(t, opts, "--db", dbPath, "agenda", "--date", "tomorrow")
	if err != nil {
		t.Fatalf("agenda tomorrow: %v", err)
	}
	if !strings.Contains(tomorrowOut, "INBOX-2") || !strings.Contains(tomorrowOut, "INBOX-3") || !strings.Contains(tomorrowOut, "Daily standup") {
		t.Fatalf("expected planned + spawned recurring task on tomorrow's agenda:\n%s", tomorrowOut)
	}
}

func TestCLIMoveAndEditProjectReassignment(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "move_proj.db")
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	opts := cli.Options{Clock: func() time.Time { return now }}

	if _, err := execCLI(t, opts, "--db", dbPath, "project", "add", "OPS", "Operations"); err != nil {
		t.Fatalf("project add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Quick task 1"); err != nil {
		t.Fatalf("add INBOX-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Quick task 2"); err != nil {
		t.Fatalf("add INBOX-2: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Quick task 3"); err != nil {
		t.Fatalf("add INBOX-3: %v", err)
	}

	out, err := execCLI(t, opts, "--db", dbPath, "move", "INBOX-1", "INBOX-2", "--project", "OPS")
	if err != nil {
		t.Fatalf("batch move --project: %v", err)
	}
	if !strings.Contains(out, "Moved OPS-1:") || !strings.Contains(out, "Moved OPS-2:") || !strings.Contains(out, "project=OPS") {
		t.Fatalf("unexpected move --project output:\n%s", out)
	}

	editOut, err := execCLI(t, opts, "--db", dbPath, "edit", "INBOX-3", "-p", "OPS", "--title", "Ops task 3")
	if err != nil {
		t.Fatalf("edit -p OPS: %v", err)
	}
	if !strings.Contains(editOut, "Updated OPS-3: Ops task 3") {
		t.Fatalf("unexpected edit -p output: %q", editOut)
	}
}

func TestCLIGoalSetStatusAndStatusJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "goals.db")
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	opts := cli.Options{Clock: func() time.Time { return now }, Location: time.UTC}

	out, err := execCLI(t, opts, "--db", dbPath, "goal", "set", "--daily", "1h", "--weekly", "5h", "--break-every", "30m")
	if err != nil {
		t.Fatalf("goal set: %v", err)
	}
	if !strings.Contains(out, "daily=1h weekly=5h break=30m") {
		t.Fatalf("unexpected goal set output: %q", out)
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Deep work block"); err != nil {
		t.Fatalf("add task: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "start", "INBOX-1"); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	now = now.Add(45 * time.Minute)

	goalJSON, err := execCLI(t, opts, "--db", dbPath, "goal", "--json")
	if err != nil {
		t.Fatalf("goal --json: %v", err)
	}
	if !strings.Contains(goalJSON, `"daily_goal_minutes": 60`) || !strings.Contains(goalJSON, `"daily_tracked_seconds": 2700`) || !strings.Contains(goalJSON, `"break_every_minutes": 30`) {
		t.Fatalf("unexpected goal json:\n%s", goalJSON)
	}

	statusJSON, err := execCLI(t, opts, "--db", dbPath, "status", "--json")
	if err != nil {
		t.Fatalf("status --json: %v", err)
	}
	if !strings.Contains(statusJSON, `"break_due":true`) || !strings.Contains(statusJSON, `"daily_goal_minutes":60`) {
		t.Fatalf("expected break_due and daily_goal_minutes in status json: %s", statusJSON)
	}
}

func TestCLIGitSyncInitStatusPullPush(t *testing.T) {
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, string(out))
	}

	emptyHome := t.TempDir()
	gitClient := git.NewClient(git.WithEnv([]string{
		"HOME=" + emptyHome,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)

	tmpA := t.TempDir()
	dbA := filepath.Join(tmpA, "a.db")
	optsA := cli.Options{
		Clock:          func() time.Time { return now },
		Location:       time.UTC,
		SyncConfigPath: filepath.Join(tmpA, "sync-a.json"),
		SyncViewsPath:  filepath.Join(tmpA, "views-a.json"),
		SyncGitClient:  gitClient,
	}

	tmpB := t.TempDir()
	dbB := filepath.Join(tmpB, "b.db")
	optsB := cli.Options{
		Clock:          func() time.Time { return now },
		Location:       time.UTC,
		SyncConfigPath: filepath.Join(tmpB, "sync-b.json"),
		SyncViewsPath:  filepath.Join(tmpB, "views-b.json"),
		SyncGitClient:  gitClient,
	}

	if _, err := execCLI(t, optsA, "--db", dbA, "add", "CLI synced task", "--due", "2026-12-20", "--recur", "weekly", "--label", "sync,cli"); err != nil {
		t.Fatalf("add task on A: %v", err)
	}
	if _, err := execCLI(t, optsA, "--db", dbA, "checklist", "add", "INBOX-1", "Confirm sync"); err != nil {
		t.Fatalf("add checklist on A: %v", err)
	}
	if _, err := execCLI(t, optsA, "--db", dbA, "goal", "set", "--daily", "2h", "--break-every", "45m"); err != nil {
		t.Fatalf("set goal on A: %v", err)
	}

	out, err := execCLI(t, optsA, "--db", dbA, "sync", "init", remoteDir, "--repo-dir", filepath.Join(tmpA, "repo-a"))
	if err != nil {
		t.Fatalf("sync init A: %v out=%q", err, out)
	}
	if !strings.Contains(out, "pushed") {
		t.Fatalf("expected pushed in sync init output, got %q", out)
	}

	out, err = execCLI(t, optsA, "--db", dbA, "sync", "status", "--fetch", "--json")
	if err != nil {
		t.Fatalf("sync status --json A: %v", err)
	}
	var stPayload struct {
		Configured bool   `json:"configured"`
		Backend    string `json:"backend"`
		Git        struct {
			State string `json:"state"`
		} `json:"git"`
	}
	if err := json.Unmarshal([]byte(out), &stPayload); err != nil {
		t.Fatalf("parse sync status json: %v\n%s", err, out)
	}
	if !stPayload.Configured || stPayload.Backend != "git" || stPayload.Git.State != "synced" {
		t.Fatalf("unexpected sync status json: %+v", stPayload)
	}

	// Device B initializes and receives INBOX-1 (with recurrence, checklist) + focus settings.
	out, err = execCLI(t, optsB, "--db", dbB, "sync", "init", remoteDir, "--repo-dir", filepath.Join(tmpB, "repo-b"))
	if err != nil {
		t.Fatalf("sync init B: %v out=%q", err, out)
	}
	if !strings.Contains(out, "cloned") {
		t.Fatalf("expected cloned in B init output, got %q", out)
	}

	listB, err := execCLI(t, optsB, "--db", dbB, "list")
	if err != nil || !strings.Contains(listB, "CLI synced task") || !strings.Contains(listB, "2026-12-20") {
		t.Fatalf("expected synced task on B, got:\n%s err=%v", listB, err)
	}
	checkB, err := execCLI(t, optsB, "--db", dbB, "checklist", "list", "INBOX-1")
	if err != nil || !strings.Contains(checkB, "Confirm sync") {
		t.Fatalf("expected synced checklist on B, got:\n%s err=%v", checkB, err)
	}
	goalB, err := execCLI(t, optsB, "--db", dbB, "goal", "--json")
	if err != nil || !strings.Contains(goalB, `"daily_goal_minutes": 120`) || !strings.Contains(goalB, `"break_every_minutes": 45`) {
		t.Fatalf("expected synced focus goals on B, got:\n%s err=%v", goalB, err)
	}

	// B adds INBOX-2 and runs `t3 sync`, A runs `t3 sync pull`.
	now = now.Add(5 * time.Minute)
	if _, err := execCLI(t, optsB, "--db", dbB, "add", "From CLI B"); err != nil {
		t.Fatalf("add on B: %v", err)
	}
	if out, err := execCLI(t, optsB, "--db", dbB, "sync", "--json"); err != nil || !strings.Contains(out, `"pushed": true`) {
		t.Fatalf("t3 sync on B: out=%q err=%v", out, err)
	}
	if out, err := execCLI(t, optsA, "--db", dbA, "sync", "pull"); err != nil || !strings.Contains(out, "+1 tasks") {
		t.Fatalf("t3 sync pull on A: out=%q err=%v", out, err)
	}
	listA, err := execCLI(t, optsA, "--db", dbA, "list")
	if err != nil || !strings.Contains(listA, "From CLI B") {
		t.Fatalf("expected From CLI B on A after pull, got:\n%s err=%v", listA, err)
	}
}

func TestCLINoteAddListAndDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "t3.db")
	now := time.Date(2026, 12, 16, 14, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Work log target"); err != nil {
		t.Fatalf("add task: %v", err)
	}

	out, err := execCLI(t, opts, "--db", dbPath, "note", "add", "INBOX-1", "Decided", "to", "use", "Body", "--kind", "decision", "--author", "antigravity")
	if err != nil {
		t.Fatalf("note add: %v", err)
	}
	if !strings.Contains(out, "[decision]") || !strings.Contains(out, "INBOX-1") || !strings.Contains(out, "antigravity") {
		t.Fatalf("unexpected note add output: %q", out)
	}

	jsonOut, err := execCLI(t, opts, "--db", dbPath, "note", "list", "INBOX-1", "--json")
	if err != nil {
		t.Fatalf("note list --json: %v", err)
	}
	var notes []struct {
		ID     int64  `json:"id"`
		Kind   string `json:"kind"`
		Author string `json:"author"`
		Body   string `json:"body"`
	}
	if err := json.Unmarshal([]byte(jsonOut), &notes); err != nil {
		t.Fatalf("parse note list json: %v\n%s", err, jsonOut)
	}
	if len(notes) != 1 || notes[0].Kind != "decision" || notes[0].Author != "antigravity" || notes[0].Body != "Decided to use Body" {
		t.Fatalf("unexpected notes json: %+v", notes)
	}

	textOut, err := execCLI(t, opts, "--db", dbPath, "note", "list", "INBOX-1")
	if err != nil {
		t.Fatalf("note list text: %v", err)
	}
	if strings.Contains(textOut, "\x1b[") || !strings.Contains(textOut, "INBOX-1 Notes (1)") || !strings.Contains(textOut, "Decided to use Body") {
		t.Fatalf("unexpected text note list output: %q", textOut)
	}

	delOut, err := execCLI(t, opts, "--db", dbPath, "note", "delete", fmt.Sprintf("#%d", notes[0].ID))
	if err != nil || !strings.Contains(delOut, "Deleted note #") {
		t.Fatalf("note delete: out=%q err=%v", delOut, err)
	}

	emptyOut, err := execCLI(t, opts, "--db", dbPath, "note", "list", "INBOX-1")
	if err != nil || !strings.Contains(emptyOut, "No notes for INBOX-1.") {
		t.Fatalf("expected empty notes message, got %q err=%v", emptyOut, err)
	}
}
