package sqlite_test

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"
	"time"

	_ "modernc.org/sqlite"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestMigration008BackfillsExistingV081Rows(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "v081.db")

	// Simulate an existing v0.8.1 database (migrations 001-007 applied, pre-populated rows).
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	pre008Schema := `
CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL);
INSERT INTO schema_migrations VALUES ('001_init.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('002_cycles_and_indexes.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('003_task_due_dates.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('004_labels.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('005_task_checklists.sql', '2026-12-15T00:00:00Z');
INSERT INTO schema_migrations VALUES ('006_task_recurrence.sql', '2026-12-15T00:00:00Z');
INSERT INTO schema_migrations VALUES ('007_focus_goals.sql', '2026-12-15T00:00:00Z');

CREATE TABLE projects (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE cycles (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, start_date TEXT NOT NULL, end_date TEXT NOT NULL, status TEXT NOT NULL);
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL, cycle_id INTEGER NULL,
    code TEXT NOT NULL UNIQUE, title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'todo', priority INTEGER NOT NULL DEFAULT 0,
    estimate_minutes INTEGER NOT NULL DEFAULT 0, due_date TEXT NULL, recurrence TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT NULL
);
CREATE TABLE time_entries (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, started_at TEXT NOT NULL, ended_at TEXT NULL, note TEXT NOT NULL DEFAULT '');
CREATE TABLE labels (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE);
CREATE TABLE task_labels (task_id INTEGER NOT NULL, label_id INTEGER NOT NULL, PRIMARY KEY (task_id, label_id));
CREATE TABLE task_checklists (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, title TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, position INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL);
CREATE TABLE focus_settings (id INTEGER PRIMARY KEY CHECK (id = 1), daily_goal_minutes INTEGER NOT NULL DEFAULT 0, weekly_goal_minutes INTEGER NOT NULL DEFAULT 0, break_every_minutes INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL);

INSERT INTO projects (id, key, name, created_at) VALUES (1, 'CORE', 'Default', '2026-12-14T08:00:00Z');
INSERT INTO cycles (id, name, start_date, end_date, status) VALUES (1, 'Sprint 1', '2026-12-01', '2026-12-14', 'active');
INSERT INTO tasks (id, project_id, cycle_id, code, title, status, recurrence, created_at, updated_at)
VALUES (1, 1, 1, 'CORE-1', 'Legacy v081 task', 'todo', 'weekly', '2026-12-14T08:00:00Z', '2026-12-14T08:00:00Z');
INSERT INTO task_checklists (id, task_id, title, done, position, created_at)
VALUES (1, 1, 'Step 1', 1, 1, '2026-12-14T08:05:00Z');
INSERT INTO time_entries (id, task_id, started_at, ended_at, note)
VALUES (1, 1, '2026-12-14T08:00:00Z', '2026-12-14T08:30:00Z', 'legacy work');
INSERT INTO focus_settings (id, daily_goal_minutes, weekly_goal_minutes, break_every_minutes, updated_at)
VALUES (1, 180, 900, 50, '2026-12-15T10:00:00Z');
`
	if _, err := rawDB.ExecContext(ctx, pre008Schema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed v081 db: %v", err)
	}
	_ = rawDB.Close()

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open migrated store: %v", err)
	}
	defer store.Close()

	cycle, err := store.GetCycleByID(ctx, 1)
	if err != nil || cycle.SyncID == "" {
		t.Fatalf("expected backfilled cycle sync_id, got %+v err=%v", cycle, err)
	}
	task, err := store.GetTaskByCode(ctx, "CORE-1")
	if err != nil || task.SyncID == "" || task.Recurrence != "weekly" || task.Checklist.Total != 1 || task.Checklist.Done != 1 {
		t.Fatalf("expected backfilled task sync_id with recurrence & checklist, got %+v err=%v", task, err)
	}
	bySync, err := store.GetTaskBySyncID(ctx, task.SyncID)
	if err != nil || bySync.Recurrence != "weekly" || bySync.Checklist.Total != 1 || bySync.Checklist.Done != 1 {
		t.Fatalf("expected GetTaskBySyncID to preserve recurrence & checklist, got %+v err=%v", bySync, err)
	}
	entries, err := store.ListTimeEntriesByTask(ctx, task.ID)
	if err != nil || len(entries) != 1 || entries[0].SyncID == "" {
		t.Fatalf("expected backfilled time entry sync_id, got %+v err=%v", entries, err)
	}
	goals, err := store.GetFocusSettings(ctx)
	if err != nil || goals.DailyGoalMinutes != 180 || goals.BreakEveryMinutes != 50 {
		t.Fatalf("expected focus settings preserved, got %+v err=%v", goals, err)
	}
	inbox, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil || inbox.Name != "Inbox" {
		t.Fatalf("expected legacy CORE renamed to INBOX, got %+v err=%v", inbox, err)
	}
	if _, err := store.GetProjectByKey(ctx, "CORE"); err == nil {
		t.Fatalf("expected CORE key replaced by INBOX after migration 009")
	}
}

func TestSyncRepositoryUpsertUniquenessAndTombstones(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	proj, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}

	cycleSyncID := domain.NewSyncID()
	cycle, err := store.UpsertCycleBySyncID(ctx, domain.Cycle{
		SyncID:    cycleSyncID,
		Name:      "Sprint Sync",
		StartDate: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusActive,
	})
	if err != nil {
		t.Fatalf("upsert cycle insert: %v", err)
	}
	cycle.Name = "Sprint Sync Renamed"
	updatedCycle, err := store.UpsertCycleBySyncID(ctx, cycle)
	if err != nil || updatedCycle.ID != cycle.ID || updatedCycle.Name != "Sprint Sync Renamed" {
		t.Fatalf("upsert cycle update: got %+v err=%v", updatedCycle, err)
	}

	taskSyncID := domain.NewSyncID()
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	task, err := store.UpsertTaskBySyncID(ctx, domain.Task{
		SyncID:          taskSyncID,
		ProjectID:       proj.ID,
		CycleID:         &cycle.ID,
		Title:           "Synced task",
		Description:     "First version",
		Status:          domain.StatusTodo,
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 45,
		DueDate:         &due,
	})
	if err != nil || task.Code != "INBOX-1" || task.SyncID != taskSyncID {
		t.Fatalf("upsert task insert: got %+v err=%v", task, err)
	}
	if err := store.SetTaskLabels(ctx, task.ID, []string{"sync", "backend"}); err != nil {
		t.Fatalf("set labels: %v", err)
	}

	task.Title = "Synced task v2"
	task.Status = domain.StatusInProgress
	updatedTask, err := store.UpsertTaskBySyncID(ctx, task)
	if err != nil || updatedTask.ID != task.ID || updatedTask.Title != "Synced task v2" || len(updatedTask.Labels) != 2 {
		t.Fatalf("upsert task update: got %+v err=%v", updatedTask, err)
	}

	// Duplicate code with different sync_id is rejected by unique constraint.
	if _, err := store.UpsertTaskBySyncID(ctx, domain.Task{
		SyncID:    domain.NewSyncID(),
		ProjectID: proj.ID,
		Code:      "INBOX-1",
		Title:     "Colliding code",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityNone,
	}); !errors.Is(err, domain.ErrDuplicateKey) {
		t.Fatalf("expected ErrDuplicateKey on colliding code, got %v", err)
	}

	entrySyncID := domain.NewSyncID()
	start := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	end := start.Add(20 * time.Minute)
	entry, err := store.UpsertTimeEntryBySyncID(ctx, domain.TimeEntry{
		SyncID:    entrySyncID,
		DeviceID:  "laptop-1",
		TaskID:    task.ID,
		StartedAt: start,
		EndedAt:   &end,
		Note:      "first pass",
	})
	if err != nil || entry.DeviceID != "laptop-1" {
		t.Fatalf("upsert time entry insert: got %+v err=%v", entry, err)
	}

	// Deleting entities records tombstones automatically.
	if err := store.DeleteTimeEntry(ctx, entry.ID); err != nil {
		t.Fatalf("delete time entry: %v", err)
	}
	if err := store.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if err := store.DeleteCycle(ctx, cycle.ID); err != nil {
		t.Fatalf("delete cycle: %v", err)
	}
	if err := store.DeleteLabel(ctx, "sync"); err != nil {
		t.Fatalf("delete label: %v", err)
	}
	emptyProj, err := store.CreateProject(ctx, domain.Project{
		Key:       "TMP",
		Name:      "Temporary",
		CreatedAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatalf("create TMP project: %v", err)
	}
	if err := store.DeleteProject(ctx, emptyProj.ID); err != nil {
		t.Fatalf("delete empty project: %v", err)
	}

	tombstones, err := store.ListTombstones(ctx)
	if err != nil {
		t.Fatalf("list tombstones: %v", err)
	}
	if len(tombstones) != 5 {
		t.Fatalf("expected 5 tombstones (cycle, label, project, task, time_entry), got %d: %+v", len(tombstones), tombstones)
	}

	// ApplyTombstone deletes an empty non-INBOX project, while preserving projects that still have tasks.
	tmp2, err := store.CreateProject(ctx, domain.Project{Key: "TMP2", Name: "Temp2", CreatedAt: time.Now().UTC()})
	if err != nil {
		t.Fatalf("create TMP2: %v", err)
	}
	if err := store.ApplyTombstone(ctx, domain.Tombstone{
		EntityType: domain.SyncEntityProject,
		SyncID:     tmp2.Key,
		DeletedAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("apply project tombstone: %v", err)
	}
	if _, err := store.GetProjectByKey(ctx, "TMP2"); err == nil {
		t.Fatalf("expected TMP2 deleted by project tombstone")
	}

	// Recording an older tombstone must not overwrite a newer deleted_at.
	older := time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)
	if err := store.RecordTombstone(ctx, domain.Tombstone{
		EntityType: domain.SyncEntityTask,
		SyncID:     taskSyncID,
		DeletedAt:  older,
		DeviceID:   "old-device",
	}); err != nil {
		t.Fatalf("record older tombstone: %v", err)
	}
	tombstonesAfter, err := store.ListTombstones(ctx)
	if err != nil {
		t.Fatalf("list tombstones after: %v", err)
	}
	for _, ts := range tombstonesAfter {
		if ts.EntityType == domain.SyncEntityTask && ts.SyncID == taskSyncID && ts.DeletedAt.Equal(older) {
			t.Fatalf("older tombstone should not overwrite newer deletion timestamp")
		}
	}
}

func TestChecklistMutationsBumpTaskUpdatedAtAndReplacePreservesIt(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open store: %v", err)
	}
	defer store.Close()

	proj, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	baseTime := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	task, err := store.UpsertTaskBySyncID(ctx, domain.Task{
		SyncID:     domain.NewSyncID(),
		ProjectID:  proj.ID,
		Title:      "Checklist sync task",
		Status:     domain.StatusTodo,
		Recurrence: "daily",
		CreatedAt:  baseTime,
		UpdatedAt:  baseTime,
	})
	if err != nil {
		t.Fatalf("upsert task: %v", err)
	}
	if task.Recurrence != "daily" {
		t.Fatalf("expected recurrence preserved in UpsertTaskBySyncID, got %q", task.Recurrence)
	}

	item, err := store.AddChecklistItem(ctx, domain.ChecklistItem{
		TaskID:    task.ID,
		Title:     "Step A",
		CreatedAt: baseTime.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("add checklist: %v", err)
	}
	afterAdd, _ := store.GetTaskByID(ctx, task.ID)
	if !afterAdd.UpdatedAt.After(task.UpdatedAt) {
		t.Fatalf("expected AddChecklistItem to bump task updated_at: before=%v after=%v", task.UpdatedAt, afterAdd.UpdatedAt)
	}

	if _, err := store.ToggleChecklistItem(ctx, item.ID); err != nil {
		t.Fatalf("toggle checklist: %v", err)
	}
	afterToggle, _ := store.GetTaskByID(ctx, task.ID)
	if !afterToggle.UpdatedAt.After(afterAdd.UpdatedAt) {
		t.Fatalf("expected ToggleChecklistItem to bump task updated_at: before=%v after=%v", afterAdd.UpdatedAt, afterToggle.UpdatedAt)
	}

	if _, err := store.UpdateChecklistItem(ctx, item.ID, "Step A renamed", true); err != nil {
		t.Fatalf("update checklist: %v", err)
	}
	afterUpdate, _ := store.GetTaskByID(ctx, task.ID)
	if !afterUpdate.UpdatedAt.After(afterToggle.UpdatedAt) {
		t.Fatalf("expected UpdateChecklistItem to bump task updated_at: before=%v after=%v", afterToggle.UpdatedAt, afterUpdate.UpdatedAt)
	}

	if err := store.DeleteChecklistItem(ctx, item.ID); err != nil {
		t.Fatalf("delete checklist: %v", err)
	}
	afterDelete, _ := store.GetTaskByID(ctx, task.ID)
	if !afterDelete.UpdatedAt.After(afterUpdate.UpdatedAt) {
		t.Fatalf("expected DeleteChecklistItem to bump task updated_at: before=%v after=%v", afterUpdate.UpdatedAt, afterDelete.UpdatedAt)
	}

	// ReplaceTaskChecklist must replace items without touching tasks.updated_at.
	if err := store.ReplaceTaskChecklist(ctx, task.ID, []domain.ChecklistItem{
		{Title: "Imported 1", Done: true, Position: 1, CreatedAt: baseTime},
		{Title: "Imported 2", Done: false, Position: 2, CreatedAt: baseTime.Add(time.Second)},
	}); err != nil {
		t.Fatalf("replace checklist: %v", err)
	}
	afterReplace, _ := store.GetTaskByID(ctx, task.ID)
	if !afterReplace.UpdatedAt.Equal(afterDelete.UpdatedAt) {
		t.Fatalf("expected ReplaceTaskChecklist to preserve task updated_at: want=%v got=%v", afterDelete.UpdatedAt, afterReplace.UpdatedAt)
	}
	if afterReplace.Checklist.Total != 2 || afterReplace.Checklist.Done != 1 {
		t.Fatalf("unexpected checklist progress after replace: %+v", afterReplace.Checklist)
	}
}

func TestMigration009DefaultProjectInbox(t *testing.T) {
	ctx := context.Background()

	seedPre009 := func(dbPath, projectSQL string) {
		rawDB, err := sql.Open("sqlite", dbPath)
		if err != nil {
			t.Fatalf("open raw db: %v", err)
		}
		schema := `
CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL);
INSERT INTO schema_migrations VALUES ('001_init.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('002_cycles_and_indexes.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('003_task_due_dates.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('004_labels.sql', '2026-12-14T00:00:00Z');
INSERT INTO schema_migrations VALUES ('005_task_checklists.sql', '2026-12-15T00:00:00Z');
INSERT INTO schema_migrations VALUES ('006_task_recurrence.sql', '2026-12-15T00:00:00Z');
INSERT INTO schema_migrations VALUES ('007_focus_goals.sql', '2026-12-15T00:00:00Z');
INSERT INTO schema_migrations VALUES ('008_sync_identity.sql', '2026-12-16T00:00:00Z');

CREATE TABLE projects (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE cycles (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, start_date TEXT NOT NULL, end_date TEXT NOT NULL, status TEXT NOT NULL, sync_id TEXT);
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL, cycle_id INTEGER NULL,
    code TEXT NOT NULL UNIQUE, title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'todo', priority INTEGER NOT NULL DEFAULT 0,
    estimate_minutes INTEGER NOT NULL DEFAULT 0, due_date TEXT NULL, recurrence TEXT NOT NULL DEFAULT '',
    created_at TEXT NOT NULL, updated_at TEXT NOT NULL, completed_at TEXT NULL, sync_id TEXT
);
CREATE TABLE time_entries (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, started_at TEXT NOT NULL, ended_at TEXT NULL, note TEXT NOT NULL DEFAULT '', sync_id TEXT, device_id TEXT NOT NULL DEFAULT '');
CREATE TABLE labels (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE);
CREATE TABLE task_labels (task_id INTEGER NOT NULL, label_id INTEGER NOT NULL, PRIMARY KEY (task_id, label_id));
CREATE TABLE task_checklists (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, title TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, position INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL);
CREATE TABLE focus_settings (id INTEGER PRIMARY KEY CHECK (id = 1), daily_goal_minutes INTEGER NOT NULL DEFAULT 0, weekly_goal_minutes INTEGER NOT NULL DEFAULT 0, break_every_minutes INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL);
CREATE TABLE sync_tombstones (entity_type TEXT NOT NULL, sync_id TEXT NOT NULL, deleted_at TEXT NOT NULL, device_id TEXT NOT NULL DEFAULT '', PRIMARY KEY (entity_type, sync_id));
` + projectSQL
		if _, err := rawDB.ExecContext(ctx, schema); err != nil {
			_ = rawDB.Close()
			t.Fatalf("seed pre009: %v", err)
		}
		_ = rawDB.Close()
	}

	// Case 1: User already created INBOX and CORE is empty -> CORE deleted + tombstoned, INBOX kept.
	db1 := filepath.Join(t.TempDir(), "existing_inbox.db")
	seedPre009(db1, `
INSERT INTO projects (id, key, name, created_at) VALUES (1, 'CORE', 'Default', '2026-12-14T08:00:00Z');
INSERT INTO projects (id, key, name, created_at) VALUES (2, 'INBOX', 'Mi Bandeja', '2026-12-15T08:00:00Z');
INSERT INTO tasks (id, project_id, code, title, status, created_at, updated_at, sync_id)
VALUES (1, 2, 'INBOX-1', 'Existing inbox task', 'todo', '2026-12-15T09:00:00Z', '2026-12-15T09:00:00Z', 'sync-inbox-1');
`)
	s1, err := sqlite.Open(ctx, db1)
	if err != nil {
		t.Fatalf("open db1: %v", err)
	}
	defer s1.Close()

	if _, err := s1.GetProjectByKey(ctx, "CORE"); err == nil {
		t.Fatalf("expected empty CORE deleted when INBOX exists")
	}
	inbox1, err := s1.GetProjectByKey(ctx, "INBOX")
	if err != nil || inbox1.Name != "Mi Bandeja" {
		t.Fatalf("expected existing INBOX preserved, got %+v err=%v", inbox1, err)
	}
	tombs1, err := s1.ListTombstones(ctx)
	if err != nil || len(tombs1) != 1 || tombs1[0].EntityType != domain.SyncEntityProject || tombs1[0].SyncID != "CORE" {
		t.Fatalf("expected project/CORE tombstone recorded, got %+v err=%v", tombs1, err)
	}

	// Case 2: Both INBOX and CORE exist and CORE still has a task -> preserve both without tombstone.
	db2 := filepath.Join(t.TempDir(), "both_nonempty.db")
	seedPre009(db2, `
INSERT INTO projects (id, key, name, created_at) VALUES (1, 'CORE', 'Default', '2026-12-14T08:00:00Z');
INSERT INTO projects (id, key, name, created_at) VALUES (2, 'INBOX', 'Inbox', '2026-12-15T08:00:00Z');
INSERT INTO tasks (id, project_id, code, title, status, created_at, updated_at, sync_id)
VALUES (1, 1, 'CORE-1', 'Non-empty core task', 'todo', '2026-12-15T09:00:00Z', '2026-12-15T09:00:00Z', 'sync-core-1');
`)
	s2, err := sqlite.Open(ctx, db2)
	if err != nil {
		t.Fatalf("open db2: %v", err)
	}
	defer s2.Close()

	if _, err := s2.GetProjectByKey(ctx, "CORE"); err != nil {
		t.Fatalf("expected non-empty CORE preserved, got %v", err)
	}
	if _, err := s2.GetProjectByKey(ctx, "INBOX"); err != nil {
		t.Fatalf("expected INBOX preserved, got %v", err)
	}
	tombs2, err := s2.ListTombstones(ctx)
	if err != nil || len(tombs2) != 0 {
		t.Fatalf("expected no tombstone when CORE still has tasks, got %+v err=%v", tombs2, err)
	}
}

func TestStoreDataVersionDetectsExternalProcessWrite(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "live.db")

	tuiStore, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open tui store: %v", err)
	}
	defer tuiStore.Close()

	mcpStore, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open mcp store: %v", err)
	}
	defer mcpStore.Close()

	v1, err := tuiStore.DataVersion(ctx)
	if err != nil {
		t.Fatalf("read initial data_version: %v", err)
	}
	inbox, err := mcpStore.GetProjectByKey(ctx, domain.DefaultProjectKey)
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	if _, err := mcpStore.CreateTask(ctx, domain.Task{
		ProjectID: inbox.ID,
		Title:     "Created by MCP process",
		Status:    domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create task via second connection: %v", err)
	}

	v2, err := tuiStore.DataVersion(ctx)
	if err != nil {
		t.Fatalf("read updated data_version: %v", err)
	}
	if v2 <= v1 {
		t.Fatalf("expected PRAGMA data_version to increment on external commit: before=%d after=%d", v1, v2)
	}
}

func TestMigration008IdempotentWhenLegacy005SyncIdentityApplied(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "legacy_sync005.db")

	// Reproduce a database that applied v0.8.1 (001-007) AND the earlier
	// feat-git-sync migration ("005_sync_identity.sql") before upgrading to v0.10.0+.
	rawDB, err := sql.Open("sqlite", dbPath)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	legacySchema := `
CREATE TABLE schema_migrations (version TEXT PRIMARY KEY, applied_at TEXT NOT NULL);
INSERT INTO schema_migrations VALUES ('001_init.sql', '2026-12-14T21:30:42Z');
INSERT INTO schema_migrations VALUES ('002_cycles_and_indexes.sql', '2026-12-14T21:30:42Z');
INSERT INTO schema_migrations VALUES ('003_task_due_dates.sql', '2026-12-14T23:54:13Z');
INSERT INTO schema_migrations VALUES ('004_labels.sql', '2026-12-14T23:54:13Z');
INSERT INTO schema_migrations VALUES ('005_sync_identity.sql', '2026-12-16T02:43:59Z');
INSERT INTO schema_migrations VALUES ('005_task_checklists.sql', '2026-12-15T23:38:13Z');
INSERT INTO schema_migrations VALUES ('006_task_recurrence.sql', '2026-12-15T23:38:13Z');
INSERT INTO schema_migrations VALUES ('007_focus_goals.sql', '2026-12-15T23:38:13Z');

CREATE TABLE projects (id INTEGER PRIMARY KEY AUTOINCREMENT, key TEXT NOT NULL UNIQUE, name TEXT NOT NULL, created_at TEXT NOT NULL);
CREATE TABLE cycles (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL, start_date TEXT NOT NULL, end_date TEXT NOT NULL, status TEXT NOT NULL, sync_id TEXT);
CREATE UNIQUE INDEX idx_cycles_sync_id ON cycles(sync_id) WHERE sync_id IS NOT NULL;
CREATE TABLE tasks (
    id INTEGER PRIMARY KEY AUTOINCREMENT, project_id INTEGER NOT NULL, cycle_id INTEGER NULL,
    code TEXT NOT NULL UNIQUE, title TEXT NOT NULL, description TEXT NOT NULL DEFAULT '',
    status TEXT NOT NULL DEFAULT 'todo', priority INTEGER NOT NULL DEFAULT 0,
    estimate_minutes INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL, updated_at TEXT NOT NULL,
    completed_at TEXT NULL, due_date TEXT NULL, recurrence TEXT NOT NULL DEFAULT '', sync_id TEXT
);
CREATE UNIQUE INDEX idx_tasks_sync_id ON tasks(sync_id) WHERE sync_id IS NOT NULL;
CREATE TABLE time_entries (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, started_at TEXT NOT NULL, ended_at TEXT NULL, note TEXT NOT NULL DEFAULT '', sync_id TEXT, device_id TEXT NOT NULL DEFAULT '');
CREATE UNIQUE INDEX idx_time_entries_sync_id ON time_entries(sync_id) WHERE sync_id IS NOT NULL;
CREATE TABLE labels (id INTEGER PRIMARY KEY AUTOINCREMENT, name TEXT NOT NULL UNIQUE);
CREATE TABLE task_labels (task_id INTEGER NOT NULL, label_id INTEGER NOT NULL, PRIMARY KEY (task_id, label_id));
CREATE TABLE task_checklists (id INTEGER PRIMARY KEY AUTOINCREMENT, task_id INTEGER NOT NULL, title TEXT NOT NULL, done INTEGER NOT NULL DEFAULT 0, position INTEGER NOT NULL DEFAULT 0, created_at TEXT NOT NULL);
CREATE TABLE focus_settings (id INTEGER PRIMARY KEY CHECK (id = 1), daily_goal_minutes INTEGER NOT NULL DEFAULT 0, weekly_goal_minutes INTEGER NOT NULL DEFAULT 0, break_every_minutes INTEGER NOT NULL DEFAULT 0, updated_at TEXT NOT NULL);
CREATE TABLE sync_tombstones (entity_type TEXT NOT NULL, sync_id TEXT NOT NULL, deleted_at TEXT NOT NULL, device_id TEXT NOT NULL DEFAULT '', PRIMARY KEY (entity_type, sync_id));

INSERT INTO projects (id, key, name, created_at) VALUES (1, 'CORE', 'Default', '2026-12-14T21:30:42Z');
INSERT INTO projects (id, key, name, created_at) VALUES (2, 'OPS', 'Ops', '2026-12-15T00:00:00Z');
INSERT INTO tasks (id, project_id, code, title, status, created_at, updated_at, sync_id)
VALUES (1, 2, 'OPS-1', 'Existing synced task', 'todo', '2026-12-15T00:00:00Z', '2026-12-15T00:00:00Z', 'existing-task-sync-id');
`
	if _, err := rawDB.ExecContext(ctx, legacySchema); err != nil {
		_ = rawDB.Close()
		t.Fatalf("seed legacy_sync005 db: %v", err)
	}
	_ = rawDB.Close()

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open upgraded store: %v", err)
	}
	defer store.Close()

	task, err := store.GetTaskBySyncID(ctx, "existing-task-sync-id")
	if err != nil || task.Code != "OPS-1" || task.Title != "Existing synced task" {
		t.Fatalf("expected existing task preserved, got %+v err=%v", task, err)
	}
	inbox, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil || inbox.Name != "Inbox" {
		t.Fatalf("expected migration 009 to run after 008 and rename CORE -> INBOX, got %+v err=%v", inbox, err)
	}
	var mig008Count int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '008_sync_identity.sql'`).Scan(&mig008Count); err != nil || mig008Count != 1 {
		t.Fatalf("expected 008_sync_identity.sql recorded in schema_migrations, count=%d err=%v", mig008Count, err)
	}
}

func TestSetTaskLabelsBumpsUpdatedAtAndActiveTimerTombstoneProtection(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	inbox, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	oldTime := time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC)
	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: inbox.ID,
		Title:     "Label bump task",
		Status:    domain.StatusTodo,
		CreatedAt: oldTime,
		UpdatedAt: oldTime,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	// ReplaceTaskLabels preserves updated_at.
	if err := store.ReplaceTaskLabels(ctx, task.ID, []string{"sync"}); err != nil {
		t.Fatalf("ReplaceTaskLabels: %v", err)
	}
	afterReplace, err := store.GetTaskByID(ctx, task.ID)
	if err != nil || !afterReplace.UpdatedAt.Equal(oldTime) {
		t.Fatalf("expected ReplaceTaskLabels to preserve updated_at %v, got %v err=%v", oldTime, afterReplace.UpdatedAt, err)
	}

	// SetTaskLabels bumps updated_at.
	if err := store.SetTaskLabels(ctx, task.ID, []string{"sync", "urgent"}); err != nil {
		t.Fatalf("SetTaskLabels: %v", err)
	}
	afterSet, err := store.GetTaskByID(ctx, task.ID)
	if err != nil || !afterSet.UpdatedAt.After(oldTime) {
		t.Fatalf("expected SetTaskLabels to bump updated_at past %v, got %v err=%v", oldTime, afterSet.UpdatedAt, err)
	}

	// ApplyTombstone on task with active local timer must preserve task and timer.
	if _, err := store.StartTimer(ctx, task.ID, "active", time.Now().UTC()); err != nil {
		t.Fatalf("StartTimer: %v", err)
	}
	if err := store.ApplyTombstone(ctx, domain.Tombstone{
		EntityType: domain.SyncEntityTask,
		SyncID:     task.SyncID,
		DeletedAt:  time.Now().UTC().Add(time.Minute),
	}); err != nil {
		t.Fatalf("ApplyTombstone task: %v", err)
	}
	if _, err := store.GetTaskByID(ctx, task.ID); err != nil {
		t.Fatalf("expected task with active timer preserved: %v", err)
	}
	if active, err := store.GetActiveTimer(ctx); err != nil || active.Task.ID != task.ID {
		t.Fatalf("expected active timer preserved: %+v err=%v", active, err)
	}

	// ApplyTombstone for default project INBOX must not persist a tombstone.
	if err := store.ApplyTombstone(ctx, domain.Tombstone{
		EntityType: domain.SyncEntityProject,
		SyncID:     domain.DefaultProjectKey,
		DeletedAt:  time.Now().UTC(),
	}); err != nil {
		t.Fatalf("ApplyTombstone INBOX: %v", err)
	}
	tombs, err := store.ListTombstones(ctx)
	if err != nil {
		t.Fatalf("ListTombstones: %v", err)
	}
	for _, tb := range tombs {
		if tb.EntityType == domain.SyncEntityProject && tb.SyncID == domain.DefaultProjectKey {
			t.Fatalf("unexpected tombstone recorded for default project INBOX: %+v", tb)
		}
	}
}
