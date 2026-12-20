package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/cli"
)

func assertJSONKeysAndNoANSI(t *testing.T, label, out string, requiredKeys []string) map[string]any {
	t.Helper()
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("%s emitted ANSI escape sequence: %q", label, out)
	}
	var obj map[string]any
	if err := json.Unmarshal([]byte(out), &obj); err != nil {
		t.Fatalf("%s invalid JSON object: %v\n%s", label, err, out)
	}
	for _, k := range requiredKeys {
		if _, ok := obj[k]; !ok {
			t.Fatalf("%s missing contract key %q in: %s", label, k, out)
		}
	}
	return obj
}

func assertJSONArrayItemKeys(t *testing.T, label, out string, requiredKeys []string) []map[string]any {
	t.Helper()
	if strings.Contains(out, "\x1b[") {
		t.Fatalf("%s emitted ANSI escape sequence: %q", label, out)
	}
	var arr []map[string]any
	if err := json.Unmarshal([]byte(out), &arr); err != nil {
		t.Fatalf("%s invalid JSON array: %v\n%s", label, err, out)
	}
	if len(arr) == 0 {
		t.Fatalf("%s expected non-empty JSON array", label)
	}
	for _, k := range requiredKeys {
		if _, ok := arr[0][k]; !ok {
			t.Fatalf("%s item[0] missing contract key %q in: %s", label, k, out)
		}
	}
	return arr
}

func TestCLIJSONReadContracts(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "contracts.db")
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	// Seed representative entities.
	if _, err := execCLI(t, opts, "--db", dbPath, "project", "add", "OPS", "Operations"); err != nil {
		t.Fatalf("project add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint 1", "--start", "2026-12-01", "--end", "2026-12-05", "--active"); err != nil {
		t.Fatalf("cycle add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Contract check", "-p", "OPS", "-e", "1h", "--due", "today", "-l", "api"); err != nil {
		t.Fatalf("add task: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "move", "OPS-1", "--cycle", "active"); err != nil {
		t.Fatalf("move task: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "OPS-1", "--duration", "30m", "-n", "spec"); err != nil {
		t.Fatalf("log add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "budget", "set", "2h", "--cycle", "active"); err != nil {
		t.Fatalf("budget set: %v", err)
	}

	// Object contracts.
	out, err := execCLI(t, opts, "--db", dbPath, "status", "--json")
	if err != nil {
		t.Fatalf("status --json: %v", err)
	}
	assertJSONKeysAndNoANSI(t, "status", out, []string{"active", "task_code", "elapsed_seconds", "elapsed_formatted", "overdue", "pending_count"})

	out, err = execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "--cycle", "active", "--json")
	if err != nil {
		t.Fatalf("report --json: %v", err)
	}
	assertJSONKeysAndNoANSI(t, "report", out, []string{"period", "from", "to", "timezone", "total_seconds", "total_hms", "completed_count", "by_project", "by_task", "completed_tasks", "budget"})

	out, err = execCLI(t, opts, "--db", dbPath, "agenda", "--json")
	if err != nil {
		t.Fatalf("agenda --json: %v", err)
	}
	assertJSONKeysAndNoANSI(t, "agenda", out, []string{"date", "is_today", "planned_minutes", "overdue_minutes", "tracked_day_seconds", "tracked_day_formatted", "overdue_tasks", "planned_tasks", "completed_codes", "timeline"})

	out, err = execCLI(t, opts, "--db", dbPath, "doctor", "--json")
	if err != nil {
		t.Fatalf("doctor --json: %v", err)
	}
	assertJSONKeysAndNoANSI(t, "doctor", out, []string{"status", "db_path", "failed_count", "warn_count", "checks"})

	out, err = execCLI(t, opts, "--db", dbPath, "budget", "show", "--cycle", "active", "--json")
	if err != nil {
		t.Fatalf("budget show --json: %v", err)
	}
	assertJSONKeysAndNoANSI(t, "budget show", out, []string{"scope", "has_target", "target_minutes", "estimated_minutes", "tracked_seconds", "percent_used", "over_budget", "burndown"})

	// Array contracts.
	out, err = execCLI(t, opts, "--db", dbPath, "list", "--json")
	if err != nil {
		t.Fatalf("list --json: %v", err)
	}
	assertJSONArrayItemKeys(t, "list", out, []string{"id", "code", "project_key", "title", "status", "priority", "estimate_minutes", "tracked_seconds"})

	out, err = execCLI(t, opts, "--db", dbPath, "project", "list", "--json")
	if err != nil {
		t.Fatalf("project list --json: %v", err)
	}
	assertJSONArrayItemKeys(t, "project list", out, []string{"id", "key", "name", "created_at"})

	out, err = execCLI(t, opts, "--db", dbPath, "cycle", "list", "--json")
	if err != nil {
		t.Fatalf("cycle list --json: %v", err)
	}
	assertJSONArrayItemKeys(t, "cycle list", out, []string{"id", "name", "status", "start_date", "end_date"})

	out, err = execCLI(t, opts, "--db", dbPath, "label", "list", "--json")
	if err != nil {
		t.Fatalf("label list --json: %v", err)
	}
	assertJSONArrayItemKeys(t, "label list", out, []string{"id", "name"})

	out, err = execCLI(t, opts, "--db", dbPath, "log", "list", "OPS-1", "--json")
	if err != nil {
		t.Fatalf("log list --json: %v", err)
	}
	assertJSONArrayItemKeys(t, "log list", out, []string{"id", "task_code", "started_at", "duration_seconds", "duration_hms"})
}
