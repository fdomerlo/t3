package cli_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fdomerlo/t3/internal/cli"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestCLIDoctorHealthyCorruptPendingAndRedaction(t *testing.T) {
	// 1. Healthy DB with credentials inside sync.json remote URL (must be redacted).
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "healthy.db")
	syncCfgPath := filepath.Join(dir, "sync.json")
	secret := "ghp_super_secret_token_12345"
	cfgJSON := `{"backend":"git","remote":"https://user:` + secret + `@github.com/example/t3-sync.git","branch":"main","local_dir":"` + filepath.Join(dir, "repo") + `"}`
	if err := os.WriteFile(syncCfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatalf("write sync.json: %v", err)
	}

	opts := cli.Options{SyncConfigPath: syncCfgPath}
	if _, err := execCLI(t, opts, "--db", dbPath, "list"); err != nil {
		t.Fatalf("init db: %v", err)
	}

	out, err := execCLI(t, opts, "--db", dbPath, "doctor", "--json")
	if err != nil {
		t.Fatalf("doctor healthy failed: %v\n%s", err, out)
	}
	if strings.Contains(out, secret) {
		t.Fatalf("doctor leaked secret in JSON output:\n%s", out)
	}
	if !strings.Contains(out, "***@github.com") {
		t.Fatalf("expected redacted URL in doctor output:\n%s", out)
	}
	var healthy struct {
		FailedCount int `json:"failed_count"`
		Checks      []struct {
			Name   string `json:"name"`
			Status string `json:"status"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &healthy); err != nil {
		t.Fatalf("decode healthy doctor json: %v", err)
	}
	if healthy.FailedCount != 0 {
		t.Fatalf("expected 0 failures on healthy DB, got %+v", healthy)
	}

	// 2. Corrupt DB returns non-zero exit error AND emits valid JSON with failed_count > 0.
	corruptPath := filepath.Join(dir, "corrupt.db")
	if err := os.WriteFile(corruptPath, []byte("not a valid sqlite database"), 0o600); err != nil {
		t.Fatalf("write corrupt db: %v", err)
	}
	corruptOut, err := execCLI(t, opts, "--db", corruptPath, "doctor", "--json")
	if err == nil {
		t.Fatalf("expected non-zero error for corrupt DB")
	}
	var corrupt struct {
		Status      string `json:"status"`
		FailedCount int    `json:"failed_count"`
	}
	if uerr := json.Unmarshal([]byte(corruptOut), &corrupt); uerr != nil {
		t.Fatalf("expected valid JSON even on failure, got err=%v out=%s", uerr, corruptOut)
	}
	if corrupt.Status != "fail" || corrupt.FailedCount == 0 {
		t.Fatalf("unexpected corrupt report: %+v", corrupt)
	}

	// 3. Pending migration reported as warn (not fail).
	pendingPath := filepath.Join(dir, "pending.db")
	st, err := sqlite.Open(context.Background(), pendingPath)
	if err != nil {
		t.Fatalf("open pending db: %v", err)
	}
	if err := st.Close(); err != nil {
		t.Fatalf("close pending db: %v", err)
	}
	rawDB, err := sql.Open("sqlite", pendingPath)
	if err != nil {
		t.Fatalf("open raw sqlite: %v", err)
	}
	if _, err := rawDB.Exec(`DELETE FROM schema_migrations WHERE version = '011_time_budgets.sql'`); err != nil {
		t.Fatalf("delete migration row: %v", err)
	}
	_ = rawDB.Close()

	pendingOut, err := execCLI(t, opts, "--db", pendingPath, "doctor", "--json")
	if err != nil {
		t.Fatalf("doctor pending should exit 0 (warn), got %v\n%s", err, pendingOut)
	}
	if !strings.Contains(pendingOut, "011_time_budgets.sql") || !strings.Contains(pendingOut, `"status": "warn"`) {
		t.Fatalf("expected pending migration warning, got:\n%s", pendingOut)
	}
}

func TestCLISyncStatusRedactsCredentials(t *testing.T) {
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "sync.db")
	syncCfgPath := filepath.Join(dir, "sync.json")
	secret := "ghp_cli_sync_secret_98765"
	cfgJSON := `{"backend":"git","remote":"https://alice:` + secret + `@github.com/example/t3-sync.git","branch":"main","local_dir":"` + filepath.Join(dir, "repo") + `"}`
	if err := os.WriteFile(syncCfgPath, []byte(cfgJSON), 0o600); err != nil {
		t.Fatalf("write sync.json: %v", err)
	}

	opts := cli.Options{SyncConfigPath: syncCfgPath}
	out, err := execCLI(t, opts, "--db", dbPath, "sync", "status", "--json")
	if err != nil {
		t.Fatalf("sync status --json failed: %v\n%s", err, out)
	}
	if strings.Contains(out, secret) {
		t.Fatalf("sync status leaked secret:\n%s", out)
	}
	if !strings.Contains(out, "***@github.com") {
		t.Fatalf("expected redacted remote in sync status output:\n%s", out)
	}
}
