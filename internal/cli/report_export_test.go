package cli_test

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/cli"
)

func TestCLIReportExportMarkdownAndJSON(t *testing.T) {
	tmpDir := t.TempDir()
	dbPath := filepath.Join(tmpDir, "report-export.db")
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	opts := cli.Options{
		Clock:    func() time.Time { return now },
		Location: time.UTC,
	}

	for _, cmdArgs := range [][]string{
		{"--db", dbPath, "project", "add", "OPS", "Operations"},
		{"--db", dbPath, "cycle", "add", "Sprint 1", "--start", "2026-12-14", "--end", "2026-12-18", "--active"},
		{"--db", dbPath, "add", "Finished task", "-p", "OPS", "-e", "1h"},
		{"--db", dbPath, "add", "Pending task", "-p", "OPS", "-e", "2h", "--priority", "high"},
		{"--db", dbPath, "move", "OPS-1", "--cycle", "active"},
		{"--db", dbPath, "move", "OPS-2", "--cycle", "active"},
		{"--db", dbPath, "log", "add", "OPS-1", "--duration", "45m", "-n", "work"},
		{"--db", dbPath, "done", "OPS-1"},
		{"--db", dbPath, "budget", "set", "3h", "--cycle", "active"},
	} {
		if _, err := execCLI(t, opts, cmdArgs...); err != nil {
			t.Fatalf("exec %v: %v", cmdArgs, err)
		}
	}

	mdPath := filepath.Join(tmpDir, "reports", "informe.md")
	out, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "-o", mdPath)
	if err != nil {
		t.Fatalf("report export md: %v", err)
	}
	if !strings.Contains(out, "Exported work report (md") {
		t.Fatalf("unexpected export summary output: %q", out)
	}
	mdBytes, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read exported md: %v", err)
	}
	md := string(mdBytes)
	for _, want := range []string{"# Informe de trabajo", "OPS-1", "OPS-2", "00:45:00", "cycle:Sprint 1", "Tareas completadas", "Tareas por hacer"} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected %q in exported markdown:\n%s", want, md)
		}
	}

	jsonPath := filepath.Join(tmpDir, "informe.json")
	if _, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "-o", jsonPath); err != nil {
		t.Fatalf("report export json: %v", err)
	}
	jsonBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read exported json: %v", err)
	}
	var payload map[string]any
	if err := json.Unmarshal(jsonBytes, &payload); err != nil {
		t.Fatalf("invalid json: %v\n%s", err, string(jsonBytes))
	}
	for _, key := range []string{"summary", "budgets", "by_project", "by_task", "completed_tasks", "pending_tasks"} {
		if _, ok := payload[key]; !ok {
			t.Fatalf("missing key %q in exported report json: %s", key, string(jsonBytes))
		}
	}

	// Stdout streaming with -f md -o -
	streamOut, err := execCLI(t, opts, "--db", dbPath, "report", "--period", "week", "-f", "md", "-o", "-")
	if err != nil {
		t.Fatalf("report export stdout: %v", err)
	}
	if !strings.Contains(streamOut, "# Informe de trabajo (week)") {
		t.Fatalf("expected streamed markdown report, got:\n%s", streamOut)
	}
}
