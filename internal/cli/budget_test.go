package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/cli"
)

func TestCLIBudgetAndReportJSON(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "budget.db")
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	// Setup project, active cycle, task, and logged time.
	if _, err := execCLI(t, opts, "--db", dbPath, "project", "add", "API", "API Service"); err != nil {
		t.Fatalf("project add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "cycle", "add", "Sprint 1", "--start", "2026-12-01", "--end", "2026-12-05", "--active"); err != nil {
		t.Fatalf("cycle add: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "add", "Endpoint", "-p", "API", "-e", "2h"); err != nil {
		t.Fatalf("add task: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "move", "API-1", "--cycle", "active"); err != nil {
		t.Fatalf("move task to cycle: %v", err)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "log", "add", "API-1", "--duration", "90m"); err != nil {
		t.Fatalf("log add: %v", err)
	}

	// Empty list message.
	out, err := execCLI(t, opts, "--db", dbPath, "budget", "list")
	if err != nil {
		t.Fatalf("budget list empty: %v", err)
	}
	if !strings.Contains(out, "No time budgets configured") {
		t.Fatalf("unexpected empty list: %q", out)
	}

	// Set cycle budget (1h -> over budget because 90m logged).
	out, err = execCLI(t, opts, "--db", dbPath, "budget", "set", "1h", "--cycle", "active")
	if err != nil {
		t.Fatalf("budget set cycle: %v", err)
	}
	if !strings.Contains(out, "150.0%") {
		t.Fatalf("expected 150.0%% in set output, got %q", out)
	}

	// Show JSON with burn-down.
	out, err = execCLI(t, opts, "--db", dbPath, "budget", "show", "--cycle", "active", "--json")
	if err != nil {
		t.Fatalf("budget show --json: %v", err)
	}
	var sum struct {
		HasTarget      bool    `json:"has_target"`
		TargetMinutes  int     `json:"target_minutes"`
		OverBudget     bool    `json:"over_budget"`
		PercentUsed    float64 `json:"percent_used"`
		BurnDownSource string  `json:"burndown_source"`
		BurnDown       []struct {
			Date     string `json:"date"`
			IsFuture bool   `json:"is_future"`
		} `json:"burndown"`
	}
	if err := json.Unmarshal([]byte(out), &sum); err != nil {
		t.Fatalf("decode budget show json: %v\n%s", err, out)
	}
	if !sum.HasTarget || sum.TargetMinutes != 60 || !sum.OverBudget || sum.PercentUsed != 150 || sum.BurnDownSource != "target" || len(sum.BurnDown) != 5 {
		t.Fatalf("unexpected budget json: %+v", sum)
	}

	// t3 report --json WITHOUT filter must preserve keys and omit budget.
	out, err = execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "--json")
	if err != nil {
		t.Fatalf("report --json unfiltered: %v", err)
	}
	var rawUnfiltered map[string]any
	if err := json.Unmarshal([]byte(out), &rawUnfiltered); err != nil {
		t.Fatalf("decode unfiltered report: %v", err)
	}
	if _, hasBudget := rawUnfiltered["budget"]; hasBudget {
		t.Fatalf("expected unfiltered report to omit budget key, got %v", rawUnfiltered["budget"])
	}
	for _, k := range []string{"period", "from", "to", "total_seconds", "by_project", "by_task", "completed_tasks"} {
		if _, ok := rawUnfiltered[k]; !ok {
			t.Fatalf("missing existing report key %q", k)
		}
	}

	// t3 report --cycle active --json MUST include budget with burndown.
	out, err = execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "--cycle", "active", "--json")
	if err != nil {
		t.Fatalf("report --cycle active --json: %v", err)
	}
	var rawFiltered map[string]any
	if err := json.Unmarshal([]byte(out), &rawFiltered); err != nil {
		t.Fatalf("decode filtered report: %v", err)
	}
	if _, ok := rawFiltered["budget"]; !ok {
		t.Fatalf("expected budget key in filtered report json, got:\n%s", out)
	}

	// Set project budget and list.
	if _, err := execCLI(t, opts, "--db", dbPath, "budget", "set", "4h", "-p", "API"); err != nil {
		t.Fatalf("budget set project: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "budget", "list", "--json")
	if err != nil {
		t.Fatalf("budget list --json: %v", err)
	}
	var list []map[string]any
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 2 {
		t.Fatalf("expected 2 budgets in list json, err=%v out=%s", err, out)
	}

	// Delete cycle budget.
	if _, err := execCLI(t, opts, "--db", dbPath, "budget", "delete", "--cycle", "active"); err != nil {
		t.Fatalf("budget delete: %v", err)
	}
	out, err = execCLI(t, opts, "--db", dbPath, "budget", "list", "--json")
	if err != nil {
		t.Fatalf("budget list after delete: %v", err)
	}
	if err := json.Unmarshal([]byte(out), &list); err != nil || len(list) != 1 {
		t.Fatalf("expected 1 budget after delete, err=%v out=%s", err, out)
	}
}
