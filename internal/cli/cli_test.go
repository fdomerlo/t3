package cli_test

import (
	"bytes"
	"context"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/cli"
	"github.com/fdomerlo/tui-task-traker/internal/service"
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
		TUIRunner: func(ctx context.Context, taskSvc *service.TaskService, timerSvc *service.TimerService, out io.Writer) error {
			tuiCalled = true
			if taskSvc == nil || timerSvc == nil {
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

	// Passing --db overrides T3_DB_PATH when invoking the root TUI runner.
	tuiFlagCalled := false
	flagOpts := cli.Options{
		TUIRunner: func(ctx context.Context, taskSvc *service.TaskService, timerSvc *service.TimerService, out io.Writer) error {
			tuiFlagCalled = true
			if taskSvc == nil || timerSvc == nil {
				t.Fatal("expected initialized services passed to TUI runner")
			}
			_, err := io.WriteString(out, "flag tui ok\n")
			return err
		},
	}
	out, err = execCLI(t, flagOpts, "--db", flagDB)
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
