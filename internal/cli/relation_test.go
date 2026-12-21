package cli_test

import (
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/fdomerlo/t3/internal/cli"
)

func TestCLIRelationAddListDelete(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "rel.db")
	opts := cli.Options{}
	for _, title := range []string{"first", "second"} {
		if _, err := execCLI(t, opts, "--db", dbPath, "add", title); err != nil {
			t.Fatalf("add %s: %v", title, err)
		}
	}

	if out, err := execCLI(t, opts, "--db", dbPath, "relation", "add", "INBOX-1", "blocked_by", "INBOX-2"); err != nil || !strings.Contains(out, "INBOX-1 blocked_by INBOX-2") {
		t.Fatalf("relation add: %v\n%s", err, out)
	}
	if _, err := execCLI(t, opts, "--db", dbPath, "relation", "add", "INBOX-2", "blocked_by", "INBOX-1"); err == nil {
		t.Fatalf("expected cycle rejection")
	}

	out, err := execCLI(t, opts, "--db", dbPath, "relation", "list", "INBOX-1", "--json")
	if err != nil {
		t.Fatalf("relation list: %v", err)
	}
	var payload struct {
		Relations []struct {
			Direction  string `json:"direction"`
			OtherCode  string `json:"other_code"`
			IsBlocking bool   `json:"is_blocking"`
		} `json:"relations"`
	}
	if err := json.Unmarshal([]byte(out), &payload); err != nil || len(payload.Relations) != 1 ||
		payload.Relations[0].Direction != "blocked_by" || payload.Relations[0].OtherCode != "INBOX-2" || !payload.Relations[0].IsBlocking {
		t.Fatalf("unexpected relations payload: %s err=%v", out, err)
	}

	if _, err := execCLI(t, opts, "--db", dbPath, "relation", "delete", "INBOX-1", "blocked_by", "INBOX-2"); err != nil {
		t.Fatalf("relation delete: %v", err)
	}
	if out, _ := execCLI(t, opts, "--db", dbPath, "relation", "list", "INBOX-1"); !strings.Contains(out, "No relations") {
		t.Fatalf("expected empty list, got %q", out)
	}
}
