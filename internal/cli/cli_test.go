package cli_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/cli"
	"github.com/fdomerlo/tui-task-traker/internal/tui"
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
		t.Fatalf("add CORE-1: %v", err)
	}
	if !strings.Contains(out, "Created CORE-1: Implement CLI (est: 30m)") {
		t.Fatalf("unexpected add output: %q", out)
	}

	out, err = execCLI(t, opts, "--db", dbPath, "add", "Write docs", "-s", "backlog")
	if err != nil {
		t.Fatalf("add CORE-2: %v", err)
	}
	if !strings.Contains(out, "Created CORE-2: Write docs") {
		t.Fatalf("unexpected add output: %q", out)
	}

	// Start timer on CORE-1 and verify script-friendly status format after 24m15s.
	out, err = execCLI(t, opts, "--db", dbPath, "start", "CORE-1")
	if err != nil {
		t.Fatalf("start CORE-1: %v", err)
	}
	if !strings.Contains(out, "Started CORE-1: Implement CLI") {
		t.Fatalf("unexpected start output: %q", out)
	}

	now = now.Add(24*time.Minute + 15*time.Second)
	out, err = execCLI(t, opts, "--db", dbPath, "status")
	if err != nil {
		t.Fatalf("status active: %v", err)
	}
	if out != "CORE-1 [00:24:15]\n" {
		t.Fatalf("got %q, want %q", out, "CORE-1 [00:24:15]\n")
	}

	// Start CORE-2 -> switches active timer cleanly.
	out, err = execCLI(t, opts, "--db", dbPath, "start", "2")
	if err != nil {
		t.Fatalf("start CORE-2: %v", err)
	}
	if !strings.Contains(out, "Started CORE-2: Write docs (previous timer closed)") {
		t.Fatalf("unexpected switch start output: %q", out)
	}

	// List filtered by in_progress.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--status", "in_progress")
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if !strings.Contains(out, "CORE-1") || !strings.Contains(out, "CORE-2") {
		t.Fatalf("expected both tasks in_progress in list output: %q", out)
	}

	// Stop active timer.
	now = now.Add(1*time.Hour + 2*time.Minute + 3*time.Second)
	out, err = execCLI(t, opts, "--db", dbPath, "stop")
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if out != "Stopped CORE-2 [01:02:03]\n" {
		t.Fatalf("got %q, want %q", out, "Stopped CORE-2 [01:02:03]\n")
	}

	// Done command.
	out, err = execCLI(t, opts, "--db", dbPath, "done", "CORE-1")
	if err != nil {
		t.Fatalf("done CORE-1: %v", err)
	}
	if out != "Completed CORE-1: Implement CLI\n" {
		t.Fatalf("got %q, want %q", out, "Completed CORE-1: Implement CLI\n")
	}

	// Verify list filtered by done.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "-s", "done")
	if err != nil {
		t.Fatalf("list done: %v", err)
	}
	if !strings.Contains(out, "CORE-1") || strings.Contains(out, "CORE-2") {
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
	if !strings.Contains(out, "CORE") || !strings.Contains(out, "OPS") {
		t.Fatalf("expected CORE and OPS in project list: %q", out)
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

	// Tasks in OPS and CORE; backlog task should NOT auto-assign to active cycle.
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
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Build report", "-e", "1h"); err != nil {
		t.Fatalf("add CORE-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Deploy", "-p", "OPS", "-e", "30m"); err != nil {
		t.Fatalf("add OPS-1: %v", err)
	}

	// Start CORE-1 at 02:00Z (23:00 Dec 13 local) and stop at 04:00Z (01:00 Dec 14 local): 1h yesterday, 1h today.
	if _, err := execCLI(t, opts, "--db", dbPath, "start", "CORE-1"); err != nil {
		t.Fatalf("start CORE-1: %v", err)
	}
	now = time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)
	if _, err := execCLI(t, opts, "--db", dbPath, "stop"); err != nil {
		t.Fatalf("stop CORE-1: %v", err)
	}

	// Log 15m on OPS-1 at 13:00Z (10:00 Dec 14 local), then complete CORE-1 at 13:00Z.
	now = time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC)
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "OPS-1", "--duration", "15m"); err != nil {
		t.Fatalf("log add OPS-1: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "done", "CORE-1"); err != nil {
		t.Fatalf("done CORE-1: %v", err)
	}

	// Table output for today.
	out, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "today")
	if err != nil {
		t.Fatalf("report table today: %v", err)
	}
	if !strings.Contains(out, "Total: 01:15:00") || !strings.Contains(out, "Completed: 1") ||
		!strings.Contains(out, "CORE-1") || !strings.Contains(out, "100.0%") ||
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

	// Week report (2026-12-14 is Monday) filtered by --project CORE and --cycle active -> 3600s (1h).
	weekJSON, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "--project", "CORE", "--cycle", "active", "--json")
	if err != nil {
		t.Fatalf("report week json: %v", err)
	}
	if err := json.Unmarshal([]byte(weekJSON), &payload); err != nil {
		t.Fatalf("unmarshal week json: %v", err)
	}
	if payload.TotalSeconds != 3600 || payload.CompletedCount != 1 {
		t.Fatalf("expected 3600s and 1 completed for CORE active cycle week, got %+v", payload)
	}

	// Custom --from 2026-12-13 --to 2026-12-14 captures both hours (7200s).
	spanJSON, err := execCLI(t, opts, "--db", dbPath, "report", "--from", "2026-12-13", "--to", "2026-12-14", "--project", "CORE", "--json")
	if err != nil {
		t.Fatalf("report span json: %v", err)
	}
	if err := json.Unmarshal([]byte(spanJSON), &payload); err != nil {
		t.Fatalf("unmarshal span json: %v", err)
	}
	if payload.TotalSeconds != 7200 || payload.CompletedCount != 1 {
		t.Fatalf("expected 7200s and 1 completed for CORE span, got %+v", payload)
	}
}

func TestCLISnapshotAndSyncWorkflow(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "t3.db")
	snapPath := filepath.Join(dir, "snaps", "backup.db")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	opts := cli.Options{Clock: func() time.Time { return now }}

	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Task in snapshot"); err != nil {
		t.Fatalf("add CORE-1: %v", err)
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
		t.Fatalf("add CORE-2: %v", err)
	}

	// t3 snapshot restore
	out, err = execCLI(t, opts, "--db", dbPath, "snapshot", "restore", snapPath)
	if err != nil {
		t.Fatalf("snapshot restore: %v", err)
	}
	if !strings.Contains(out, "Restored snapshot "+snapPath+" -> "+dbPath) || !strings.Contains(out, "backup: "+dbPath+".bak.") {
		t.Fatalf("unexpected snapshot restore output: %q", out)
	}

	// Verify CORE-2 is gone after restore.
	listOut, err := execCLI(t, opts, "--db", dbPath, "list")
	if err != nil {
		t.Fatalf("list after restore: %v", err)
	}
	if !strings.Contains(listOut, "CORE-1") || strings.Contains(listOut, "CORE-2") {
		t.Fatalf("expected only CORE-1 after restore, got:\n%s", listOut)
	}

	// Fake rclone script for t3 sync push & pull.
	binDir := t.TempDir()
	remoteDir := t.TempDir()
	rcloneScript := filepath.Join(binDir, "rclone")
	script := `#!/usr/bin/env bash
set -euo pipefail
cmd="${1:-}"
src="${2:-}"
dst="${3:-}"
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

	// t3 sync push --remote
	out, err = execCLI(t, opts, "--db", dbPath, "sync", "push", "--remote", "gdrive:apps/t3/cli.db")
	if err != nil {
		t.Fatalf("sync push: %v", err)
	}
	if !strings.Contains(out, "Pushed snapshot") || !strings.Contains(out, "gdrive:apps/t3/cli.db") {
		t.Fatalf("unexpected sync push output: %q", out)
	}

	// Add CORE-2 locally again, then t3 sync pull --remote.
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Before pull"); err != nil {
		t.Fatalf("add before pull: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "sync", "pull", "--remote", "gdrive:apps/t3/cli.db")
	if err != nil {
		t.Fatalf("sync pull: %v", err)
	}
	if !strings.Contains(out, "Pulled gdrive:apps/t3/cli.db -> "+dbPath) || !strings.Contains(out, "backup: "+dbPath+".bak.") {
		t.Fatalf("unexpected sync pull output: %q", out)
	}
}
