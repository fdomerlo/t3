package sqlite

import (
	"context"
	"database/sql"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

func createFixtureDB(t *testing.T, dbPath string, maxMigration string) *sql.DB {
	t.Helper()
	ctx := context.Background()
	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open fixture db: %v", err)
	}
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)
	if _, err := db.ExecContext(ctx, `PRAGMA foreign_keys = ON;`); err != nil {
		t.Fatalf("pragma fk: %v", err)
	}

	files, err := listMigrationFiles()
	if err != nil {
		t.Fatalf("listMigrationFiles: %v", err)
	}
	var subset []string
	for _, name := range files {
		subset = append(subset, name)
		if name == maxMigration {
			break
		}
	}
	if err := runMigrationFiles(ctx, db, subset, nil); err != nil {
		t.Fatalf("runMigrationFiles(%s): %v", maxMigration, err)
	}
	return db
}

func TestFreshDBDoesNotCreatePreMigrationBackup(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fresh.db")

	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open fresh: %v", err)
	}
	defer store.Close()

	if store.LastMigrationBackupPath() != "" {
		t.Fatalf("expected no backup for fresh DB, got %q", store.LastMigrationBackupPath())
	}
	matches, _ := filepath.Glob(dbPath + ".pre-migration.*.bak")
	if len(matches) != 0 {
		t.Fatalf("unexpected backup files for fresh DB: %v", matches)
	}
}

func TestPreMigrationBackupPreservedOnMigrationFailure(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	dbPath := filepath.Join(dir, "fail.db")

	db := createFixtureDB(t, dbPath, "010_task_notes.sql")
	if _, err := db.ExecContext(ctx, `INSERT INTO projects (key, name, created_at) VALUES ('API', 'API', '2026-12-01T00:00:00Z')`); err != nil {
		t.Fatalf("seed project: %v", err)
	}
	now := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	backupPath, err := createPreMigrationBackup(ctx, db, dbPath, now)
	if err != nil {
		t.Fatalf("createPreMigrationBackup: %v", err)
	}

	// Simulate a failing migration; transaction rolls back and backup stays intact.
	files, _ := listMigrationFiles()
	err = runMigrationFiles(ctx, db, files, []migrationSource{
		{name: "999_broken.sql", content: "THIS IS NOT VALID SQL;"},
	})
	if err == nil {
		t.Fatalf("expected failing migration error")
	}
	_ = db.Close()

	if err := VerifyDatabaseIntegrity(ctx, backupPath); err != nil {
		t.Fatalf("backup integrity failed: %v", err)
	}

	// Original DB must still have the project and not have recorded 999_broken.sql.
	checkDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("reopen db: %v", err)
	}
	defer checkDB.Close()
	var count int
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE key = 'API'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("expected API project preserved, count=%d err=%v", count, err)
	}
	if err := checkDB.QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '999_broken.sql'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("expected broken migration rolled back, count=%d err=%v", count, err)
	}
}

func TestUpgradeFromHistoricalFixtures(t *testing.T) {
	cases := []struct {
		name         string
		maxMigration string
		seed         func(t *testing.T, db *sql.DB)
		verify       func(t *testing.T, store *Store)
	}{
		{
			name:         "v0.8",
			maxMigration: "007_focus_goals.sql",
			seed: func(t *testing.T, db *sql.DB) {
				stmts := []string{
					`INSERT INTO projects (id, key, name, created_at) VALUES (1, 'LEGACY', 'Legacy Project', '2026-10-01T00:00:00Z')`,
					`INSERT INTO cycles (id, name, start_date, end_date, status) VALUES (1, 'Sprint 8', '2026-10-01', '2026-10-14', 'active')`,
					`INSERT INTO tasks (id, project_id, cycle_id, code, title, description, status, priority, estimate_minutes, due_date, recurrence, created_at, updated_at)
					 VALUES (1, 1, 1, 'LEGACY-1', 'Migrate me', 'from v0.8', 'in_progress', 3, 60, '2026-10-10', 'weekly', '2026-10-01T08:00:00Z', '2026-10-01T09:00:00Z')`,
					`INSERT INTO labels (id, name) VALUES (1, 'core')`,
					`INSERT INTO task_labels (task_id, label_id) VALUES (1, 1)`,
					`INSERT INTO task_checklists (id, task_id, title, done, position, created_at) VALUES (1, 1, 'Step 1', 1, 1, '2026-10-01T08:00:00Z')`,
					`INSERT INTO time_entries (id, task_id, started_at, ended_at, note) VALUES (1, 1, '2026-10-01T10:00:00Z', '2026-10-01T11:00:00Z', 'work')`,
					`INSERT INTO focus_settings (id, daily_goal_minutes, weekly_goal_minutes, break_every_minutes, updated_at) VALUES (1, 240, 1200, 50, '2026-10-01T00:00:00Z')`,
				}
				for _, q := range stmts {
					if _, err := db.Exec(q); err != nil {
						t.Fatalf("seed v0.8 (%s): %v", q, err)
					}
				}
			},
			verify: func(t *testing.T, store *Store) {
				ctx := context.Background()
				task, err := store.GetTaskByCode(ctx, "LEGACY-1")
				if err != nil {
					t.Fatalf("GetTaskByCode: %v", err)
				}
				if task.SyncID == "" || task.Title != "Migrate me" || task.Recurrence != "weekly" || len(task.Labels) != 1 || task.Labels[0] != "core" {
					t.Fatalf("unexpected upgraded task: %+v", task)
				}
				if task.Checklist.Total != 1 || task.Checklist.Done != 1 {
					t.Fatalf("unexpected checklist progress: %+v", task.Checklist)
				}
				entries, err := store.ListTimeEntriesByTask(ctx, task.ID)
				if err != nil || len(entries) != 1 || entries[0].SyncID == "" {
					t.Fatalf("unexpected upgraded entries: %+v err=%v", entries, err)
				}
				goals, err := store.GetFocusSettings(ctx)
				if err != nil || goals.DailyGoalMinutes != 240 {
					t.Fatalf("unexpected goals: %+v err=%v", goals, err)
				}
			},
		},
		{
			name:         "v0.10",
			maxMigration: "009_default_project_inbox.sql",
			seed: func(t *testing.T, db *sql.DB) {
				stmts := []string{
					`INSERT INTO projects (id, key, name, created_at) VALUES (1, 'INBOX', 'Inbox', '2026-11-01T00:00:00Z')`,
					`INSERT INTO cycles (id, sync_id, name, start_date, end_date, status) VALUES (1, 'cyc-v10', 'Sprint 10', '2026-11-01', '2026-11-14', 'active')`,
					`INSERT INTO tasks (id, sync_id, project_id, cycle_id, code, title, description, status, priority, estimate_minutes, created_at, updated_at)
					 VALUES (1, 'task-v10', 1, 1, 'INBOX-1', 'Keep sync id', 'from v0.10', 'todo', 2, 45, '2026-11-01T08:00:00Z', '2026-11-01T09:00:00Z')`,
					`INSERT INTO time_entries (id, sync_id, device_id, task_id, started_at, ended_at, note)
					 VALUES (1, 'te-v10', 'laptop', 1, '2026-11-01T10:00:00Z', '2026-11-01T10:30:00Z', 'sync entry')`,
				}
				for _, q := range stmts {
					if _, err := db.Exec(q); err != nil {
						t.Fatalf("seed v0.10 (%s): %v", q, err)
					}
				}
			},
			verify: func(t *testing.T, store *Store) {
				ctx := context.Background()
				task, err := store.GetTaskByCode(ctx, "INBOX-1")
				if err != nil {
					t.Fatalf("GetTaskByCode: %v", err)
				}
				if task.SyncID != "task-v10" {
					t.Fatalf("expected preserved sync_id task-v10, got %q", task.SyncID)
				}
				entries, err := store.ListTimeEntriesByTask(ctx, task.ID)
				if err != nil || len(entries) != 1 || entries[0].SyncID != "te-v10" || entries[0].DeviceID != "laptop" {
					t.Fatalf("expected preserved entry sync metadata, got %+v err=%v", entries, err)
				}
			},
		},
		{
			name:         "v0.13",
			maxMigration: "010_task_notes.sql",
			seed: func(t *testing.T, db *sql.DB) {
				stmts := []string{
					`INSERT INTO projects (id, key, name, created_at) VALUES (1, 'T3', 'T3', '2026-12-01T00:00:00Z')`,
					`INSERT INTO cycles (id, sync_id, name, start_date, end_date, status) VALUES (1, 'cyc-v13', 'Sprint 13', '2026-12-01', '2026-12-14', 'active')`,
					`INSERT INTO tasks (id, sync_id, project_id, cycle_id, code, title, description, status, priority, estimate_minutes, created_at, updated_at)
					 VALUES (1, 'task-v13', 1, 1, 'T3-1', 'Preserve notes', 'from v0.13', 'done', 3, 30, '2026-12-01T08:00:00Z', '2026-12-01T09:00:00Z')`,
					`INSERT INTO task_notes (id, sync_id, task_id, kind, author, body, created_at)
					 VALUES (1, 'note-v13', 1, 'decision', 'opencode', 'Keep this decision', '2026-12-01T09:30:00Z')`,
				}
				for _, q := range stmts {
					if _, err := db.Exec(q); err != nil {
						t.Fatalf("seed v0.13 (%s): %v", q, err)
					}
				}
			},
			verify: func(t *testing.T, store *Store) {
				ctx := context.Background()
				task, err := store.GetTaskByCode(ctx, "T3-1")
				if err != nil {
					t.Fatalf("GetTaskByCode: %v", err)
				}
				if task.SyncID != "task-v13" {
					t.Fatalf("expected preserved task sync_id, got %q", task.SyncID)
				}
				notes, err := store.ListNotesByTask(ctx, task.ID)
				if err != nil || len(notes) != 1 || notes[0].SyncID != "note-v13" || notes[0].Body != "Keep this decision" {
					t.Fatalf("expected preserved task note, got %+v err=%v", notes, err)
				}
			},
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := context.Background()
			dbPath := filepath.Join(t.TempDir(), tc.name+".db")
			fixtureDB := createFixtureDB(t, dbPath, tc.maxMigration)
			tc.seed(t, fixtureDB)
			if err := fixtureDB.Close(); err != nil {
				t.Fatalf("close fixture: %v", err)
			}

			// First Open must detect pending migrations and create a valid pre-migration backup.
			var hookCalled bool
			store, err := OpenWithOptions(ctx, dbPath, OpenOptions{
				Now: func() time.Time { return time.Date(2026, 12, 20, 15, 0, 0, 0, time.UTC) },
				OnPreMigrationBackup: func(path string, pending []string) {
					hookCalled = true
					if len(pending) == 0 || !strings.Contains(path, ".pre-migration.") {
						t.Errorf("unexpected backup callback: path=%q pending=%v", path, pending)
					}
				},
			})
			if err != nil {
				t.Fatalf("Open upgrade %s: %v", tc.name, err)
			}
			if !hookCalled {
				t.Fatalf("expected pre-migration backup callback for %s", tc.name)
			}
			backupPath := store.LastMigrationBackupPath()
			if backupPath == "" {
				t.Fatalf("expected non-empty LastMigrationBackupPath for %s", tc.name)
			}
			if _, err := os.Stat(backupPath); err != nil {
				t.Fatalf("backup file missing: %v", err)
			}
			if err := VerifyDatabaseIntegrity(ctx, backupPath); err != nil {
				t.Fatalf("backup integrity check failed: %v", err)
			}

			tc.verify(t, store)
			if err := store.Close(); err != nil {
				t.Fatalf("close upgraded store: %v", err)
			}
			if err := VerifyDatabaseIntegrity(ctx, dbPath); err != nil {
				t.Fatalf("upgraded DB integrity check failed: %v", err)
			}

			// Reopening an already-migrated DB must be idempotent and skip backup.
			reopened, err := Open(ctx, dbPath)
			if err != nil {
				t.Fatalf("reopen %s: %v", tc.name, err)
			}
			defer reopened.Close()
			if reopened.LastMigrationBackupPath() != "" {
				t.Fatalf("expected no backup on idempotent reopen, got %q", reopened.LastMigrationBackupPath())
			}
			tc.verify(t, reopened)
		})
	}
}

func TestConcurrentOpenFreshDB(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "concurrent.db")

	const workers = 4
	var wg sync.WaitGroup
	errs := make(chan error, workers)
	for i := 0; i < workers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			st, err := Open(ctx, dbPath)
			if err != nil {
				errs <- err
				return
			}
			if err := st.Close(); err != nil {
				errs <- err
			}
		}()
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		t.Fatalf("concurrent Open failed: %v", err)
	}
}
