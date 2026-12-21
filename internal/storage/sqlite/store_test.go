package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func openTestStore(t *testing.T) *sqlite.Store {
	t.Helper()
	dbPath := filepath.Join(t.TempDir(), "nested", "t3.db")
	store, err := sqlite.Open(context.Background(), dbPath)
	if err != nil {
		t.Fatalf("open test store: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})
	return store
}

func TestOpenSeedsDefaultProjectAndIsIdempotent(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "sub", "data.db")

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open store: %v", err)
	}

	projects, err := store.ListProjects(ctx)
	if err != nil {
		t.Fatalf("list projects: %v", err)
	}
	if len(projects) != 1 {
		t.Fatalf("expected 1 default project, got %d", len(projects))
	}
	if projects[0].Key != domain.DefaultProjectKey || projects[0].Name != domain.DefaultProjectName {
		t.Fatalf("unexpected default project: %+v", projects[0])
	}

	// Replace INBOX with OPS to verify reopening does NOT re-seed INBOX when projects table is non-empty.
	if _, err := store.DB().ExecContext(ctx, `UPDATE projects SET key = 'OPS', name = 'Operations' WHERE id = ?`, projects[0].ID); err != nil {
		t.Fatalf("update default project: %v", err)
	}
	if err := store.Close(); err != nil {
		t.Fatalf("close store: %v", err)
	}

	reopened, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen store: %v", err)
	}
	defer func() { _ = reopened.Close() }()

	projectsAfter, err := reopened.ListProjects(ctx)
	if err != nil {
		t.Fatalf("list projects after reopen: %v", err)
	}
	if len(projectsAfter) != 1 || projectsAfter[0].Key != "OPS" {
		t.Fatalf("expected existing project preserved without re-seeding INBOX, got %+v", projectsAfter)
	}
}

func TestCreateTaskCorrelativeCodesAndMultiProject(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "inbox")
	if err != nil {
		t.Fatalf("get INBOX project: %v", err)
	}
	ops, err := store.CreateProject(ctx, domain.Project{Key: "OPS", Name: "Operations"})
	if err != nil {
		t.Fatalf("create OPS project: %v", err)
	}

	for i := 1; i <= 11; i++ {
		task, err := store.CreateTask(ctx, domain.Task{
			ProjectID: core.ID,
			Title:     "Core task",
			Status:    domain.StatusTodo,
			Priority:  domain.PriorityMedium,
		})
		if err != nil {
			t.Fatalf("create INBOX task %d: %v", i, err)
		}
		wantCode := "INBOX-" + string(rune('0'+i))
		if i == 10 {
			wantCode = "INBOX-10"
		} else if i == 11 {
			wantCode = "INBOX-11"
		}
		if task.Code != wantCode {
			t.Fatalf("task %d: got code %q, want %q", i, task.Code, wantCode)
		}
	}

	ops1, err := store.CreateTask(ctx, domain.Task{
		ProjectID: ops.ID,
		Title:     "Deploy server",
		Status:    domain.StatusBacklog,
		Priority:  domain.PriorityHigh,
	})
	if err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}
	ops2, err := store.CreateTask(ctx, domain.Task{
		ProjectID: ops.ID,
		Title:     "Configure backups",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityUrgent,
	})
	if err != nil {
		t.Fatalf("create OPS-2: %v", err)
	}
	if ops1.Code != "OPS-1" || ops2.Code != "OPS-2" {
		t.Fatalf("unexpected OPS codes: %q, %q", ops1.Code, ops2.Code)
	}

	// Verify case-insensitive GetTaskByCode and filtering.
	fetched, err := store.GetTaskByCode(ctx, "inbox-10")
	if err != nil {
		t.Fatalf("get INBOX-10: %v", err)
	}
	if fetched.Code != "INBOX-10" {
		t.Fatalf("got %q, want INBOX-10", fetched.Code)
	}

	statusFilter := domain.StatusBacklog
	filtered, err := store.ListTasks(ctx, domain.TaskFilter{ProjectKey: "ops", Status: &statusFilter})
	if err != nil {
		t.Fatalf("list filtered tasks: %v", err)
	}
	if len(filtered) != 1 || filtered[0].Code != "OPS-1" {
		t.Fatalf("unexpected filtered tasks: %+v", filtered)
	}
}

func TestUpdateTaskStatus(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	createdAt := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Write tests",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityHigh,
		CreatedAt: createdAt,
		UpdatedAt: createdAt,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	doneAt := createdAt.Add(30 * time.Minute)
	doneTask, err := store.UpdateTaskStatus(ctx, task.ID, domain.StatusDone, doneAt, &doneAt)
	if err != nil {
		t.Fatalf("mark done: %v", err)
	}
	if doneTask.Status != domain.StatusDone {
		t.Fatalf("got status %q, want done", doneTask.Status)
	}
	if doneTask.CompletedAt == nil || !doneTask.CompletedAt.Equal(doneAt) {
		t.Fatalf("got completed_at %v, want %v", doneTask.CompletedAt, doneAt)
	}

	reopenAt := doneAt.Add(5 * time.Minute)
	reopened, err := store.UpdateTaskStatus(ctx, task.ID, domain.StatusInProgress, reopenAt, nil)
	if err != nil {
		t.Fatalf("reopen task: %v", err)
	}
	if reopened.Status != domain.StatusInProgress || reopened.CompletedAt != nil {
		t.Fatalf("expected in_progress with nil completed_at, got %+v", reopened)
	}
}

func TestStartTimerExclusivityAutoTransitionAndRollback(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}

	t1, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Backlog task",
		Status:    domain.StatusBacklog,
		Priority:  domain.PriorityLow,
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Todo task",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityMedium,
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}
	doneAt := time.Date(2026, 12, 14, 8, 0, 0, 0, time.UTC)
	t3, err := store.CreateTask(ctx, domain.Task{
		ProjectID:   core.ID,
		Title:       "Already done task",
		Status:      domain.StatusDone,
		Priority:    domain.PriorityNone,
		CompletedAt: &doneAt,
	})
	if err != nil {
		t.Fatalf("create t3: %v", err)
	}

	// Start timer on backlog task -> auto-transitions to in_progress.
	start1 := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	out1, err := store.StartTimer(ctx, t1.ID, "first session", start1)
	if err != nil {
		t.Fatalf("start timer 1: %v", err)
	}
	if out1.PreviousEntry != nil {
		t.Fatalf("expected no previous entry, got %+v", out1.PreviousEntry)
	}
	if out1.Task.Status != domain.StatusInProgress {
		t.Fatalf("expected backlog task to move to in_progress, got %q", out1.Task.Status)
	}

	// Start timer on todo task -> closes first entry with EXACT same UTC timestamp, moves t2 to in_progress.
	start2 := start1.Add(15 * time.Minute)
	out2, err := store.StartTimer(ctx, t2.ID, "second session", start2)
	if err != nil {
		t.Fatalf("start timer 2: %v", err)
	}
	if out2.PreviousEntry == nil || out2.PreviousEntry.ID != out1.Entry.ID {
		t.Fatalf("expected previous entry %d, got %+v", out1.Entry.ID, out2.PreviousEntry)
	}
	if out2.PreviousEntry.EndedAt == nil || !out2.PreviousEntry.EndedAt.Equal(out2.Entry.StartedAt) {
		t.Fatalf("expected previous ended_at (%v) == new started_at (%v)", out2.PreviousEntry.EndedAt, out2.Entry.StartedAt)
	}
	if out2.Task.Status != domain.StatusInProgress {
		t.Fatalf("expected todo task to move to in_progress, got %q", out2.Task.Status)
	}

	// Verify DB invariant: exactly 1 row has ended_at IS NULL.
	var activeCount int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM time_entries WHERE ended_at IS NULL`).Scan(&activeCount); err != nil {
		t.Fatalf("count active entries: %v", err)
	}
	if activeCount != 1 {
		t.Fatalf("expected exactly 1 active entry, got %d", activeCount)
	}

	// Verify partial unique index rejects a second active row at SQL level.
	if _, err := store.DB().ExecContext(
		ctx,
		`INSERT INTO time_entries (task_id, started_at, ended_at, note) VALUES (?, ?, NULL, '')`,
		t1.ID,
		start2.Add(time.Minute).Format(time.RFC3339Nano),
	); err == nil {
		t.Fatal("expected unique index violation when inserting second active time_entry")
	}

	// Verify rollback safety: starting timer on non-existent task returns ErrTaskNotFound and preserves active timer on t2.
	if _, err := store.StartTimer(ctx, 999999, "invalid", start2.Add(2*time.Minute)); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}
	active, err := store.GetActiveTimer(ctx)
	if err != nil {
		t.Fatalf("get active timer after failed start: %v", err)
	}
	if active.Task.ID != t2.ID {
		t.Fatalf("expected active timer still on t2 (%d), got %d", t2.ID, active.Task.ID)
	}

	// Starting timer on a done task does NOT regress its status.
	start3 := start2.Add(20 * time.Minute)
	out3, err := store.StartTimer(ctx, t3.ID, "review", start3)
	if err != nil {
		t.Fatalf("start timer 3: %v", err)
	}
	if out3.Task.Status != domain.StatusDone {
		t.Fatalf("expected done task status preserved, got %q", out3.Task.Status)
	}

	// Stop active timer and verify ErrNoActiveTimer on subsequent stop.
	stopAt := start3.Add(5 * time.Minute)
	stopped, err := store.StopActiveTimer(ctx, stopAt)
	if err != nil {
		t.Fatalf("stop active timer: %v", err)
	}
	if stopped.Task.ID != t3.ID || stopped.Entry.Duration(stopAt) != 5*time.Minute {
		t.Fatalf("unexpected stopped timer: %+v", stopped)
	}
	if _, err := store.StopActiveTimer(ctx, stopAt); !errors.Is(err, domain.ErrNoActiveTimer) {
		t.Fatalf("expected ErrNoActiveTimer, got %v", err)
	}
}

func TestUpdateTaskPriorityAndTotalDurationsByTask(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}

	t1, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Task 1",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityNone,
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Task 2",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityLow,
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}

	updAt := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	updated, err := store.UpdateTaskPriority(ctx, t1.ID, domain.PriorityUrgent, updAt)
	if err != nil {
		t.Fatalf("update priority: %v", err)
	}
	if updated.Priority != domain.PriorityUrgent {
		t.Fatalf("got priority %v, want urgent", updated.Priority)
	}
	if _, err := store.UpdateTaskPriority(ctx, 999999, domain.PriorityHigh, updAt); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}

	if _, err := store.StartTimer(ctx, t1.ID, "", updAt); err != nil {
		t.Fatalf("start t1: %v", err)
	}
	if _, err := store.StartTimer(ctx, t2.ID, "", updAt.Add(10*time.Minute)); err != nil {
		t.Fatalf("start t2: %v", err)
	}

	totals, err := store.TotalDurationsByTask(ctx, updAt.Add(15*time.Minute))
	if err != nil {
		t.Fatalf("total durations by task: %v", err)
	}
	if totals[t1.ID] != 10*time.Minute {
		t.Fatalf("t1 total = %v, want 10m", totals[t1.ID])
	}
	if totals[t2.ID] != 5*time.Minute {
		t.Fatalf("t2 total = %v, want 5m", totals[t2.ID])
	}
}

func TestCyclesSingleActiveAndCloseMigration(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	// Verify migration 002 was applied.
	var migCount int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '002_cycles_and_indexes.sql'`).Scan(&migCount); err != nil {
		t.Fatalf("query schema_migrations: %v", err)
	}
	if migCount != 1 {
		t.Fatalf("expected 002_cycles_and_indexes.sql applied once, got %d", migCount)
	}

	c1, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Sprint 1",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusActive,
	})
	if err != nil {
		t.Fatalf("create active cycle c1: %v", err)
	}

	// Second active cycle must be rejected by idx_cycles_single_active.
	if _, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Sprint 2 Bad",
		StartDate: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusActive,
	}); !errors.Is(err, domain.ErrActiveCycleExists) {
		t.Fatalf("expected ErrActiveCycleExists creating second active cycle, got %v", err)
	}

	c2, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Sprint 2",
		StartDate: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusUpcoming,
	})
	if err != nil {
		t.Fatalf("create upcoming cycle c2: %v", err)
	}

	// Activating c2 while c1 is active must also fail.
	if _, err := store.UpdateCycleStatus(ctx, c2.ID, domain.CycleStatusActive); !errors.Is(err, domain.ErrActiveCycleExists) {
		t.Fatalf("expected ErrActiveCycleExists activating c2, got %v", err)
	}

	active, err := store.GetActiveCycle(ctx)
	if err != nil || active.ID != c1.ID {
		t.Fatalf("expected c1 active, got %+v err=%v", active, err)
	}

	// Create tasks across all 5 statuses in c1.
	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	doneAt := time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	createInC1 := func(title string, st domain.TaskStatus) domain.Task {
		var comp *time.Time
		if st == domain.StatusDone {
			comp = &doneAt
		}
		tsk, err := store.CreateTask(ctx, domain.Task{
			ProjectID:   core.ID,
			CycleID:     &c1.ID,
			Title:       title,
			Status:      st,
			CompletedAt: comp,
		})
		if err != nil {
			t.Fatalf("create %s: %v", title, err)
		}
		return tsk
	}

	tBacklog := createInC1("Backlog item", domain.StatusBacklog)
	tTodo := createInC1("Todo item", domain.StatusTodo)
	tInProg := createInC1("In progress item", domain.StatusInProgress)
	tDone := createInC1("Done item", domain.StatusDone)
	tCanceled := createInC1("Canceled item", domain.StatusCanceled)

	// Close c1 and migrate pending tasks to c2.
	closeAt := time.Date(2026, 12, 14, 18, 0, 0, 0, time.UTC)
	outcome, err := store.CloseCycle(ctx, c1.ID, &c2.ID, closeAt)
	if err != nil {
		t.Fatalf("close cycle c1: %v", err)
	}
	if outcome.Cycle.Status != domain.CycleStatusClosed {
		t.Fatalf("expected c1 closed, got %q", outcome.Cycle.Status)
	}
	if outcome.MigratedTasks != 3 {
		t.Fatalf("expected 3 migrated pending tasks, got %d", outcome.MigratedTasks)
	}

	// Verify backlog/todo/in_progress moved to c2, while done/canceled stayed in c1.
	for _, id := range []int64{tBacklog.ID, tTodo.ID, tInProg.ID} {
		got, err := store.GetTaskByID(ctx, id)
		if err != nil {
			t.Fatalf("get migrated task %d: %v", id, err)
		}
		if got.CycleID == nil || *got.CycleID != c2.ID {
			t.Fatalf("expected task %d migrated to c2 (%d), got %v", id, c2.ID, got.CycleID)
		}
	}
	for _, id := range []int64{tDone.ID, tCanceled.ID} {
		got, err := store.GetTaskByID(ctx, id)
		if err != nil {
			t.Fatalf("get historical task %d: %v", id, err)
		}
		if got.CycleID == nil || *got.CycleID != c1.ID {
			t.Fatalf("expected historical task %d to remain in c1 (%d), got %v", id, c1.ID, got.CycleID)
		}
	}

	// Now c2 can be activated cleanly.
	activated, err := store.UpdateCycleStatus(ctx, c2.ID, domain.CycleStatusActive)
	if err != nil || activated.Status != domain.CycleStatusActive {
		t.Fatalf("expected c2 activated, got %+v err=%v", activated, err)
	}
}

func TestUpdateTaskAndTimeEntryCRUD(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	c1, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Sprint 1",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusActive,
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}

	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Original title",
		Status:    domain.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	updated, err := store.UpdateTask(ctx, domain.Task{
		ID:              task.ID,
		Title:           "Updated title",
		Description:     "Detailed description",
		EstimateMinutes: 90,
		CycleID:         &c1.ID,
		UpdatedAt:       time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.Title != "Updated title" || updated.Description != "Detailed description" || updated.EstimateMinutes != 90 || updated.CycleID == nil || *updated.CycleID != c1.ID {
		t.Fatalf("unexpected updated task: %+v", updated)
	}

	// Manual TimeEntry CRUD.
	s1 := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	e1 := s1.Add(45 * time.Minute)
	manual, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    task.ID,
		StartedAt: s1,
		EndedAt:   &e1,
		Note:      "initial log",
	})
	if err != nil {
		t.Fatalf("create manual time entry: %v", err)
	}

	// Reject ended_at < started_at on create and update.
	badEnd := s1.Add(-5 * time.Minute)
	if _, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    task.ID,
		StartedAt: s1,
		EndedAt:   &badEnd,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ended_at < started_at on create, got %v", err)
	}
	if _, err := store.UpdateTimeEntry(ctx, domain.TimeEntry{
		ID:        manual.ID,
		StartedAt: s1,
		EndedAt:   &badEnd,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for ended_at < started_at on update, got %v", err)
	}

	// Valid update.
	newEnd := s1.Add(time.Hour)
	edited, err := store.UpdateTimeEntry(ctx, domain.TimeEntry{
		ID:        manual.ID,
		StartedAt: s1,
		EndedAt:   &newEnd,
		Note:      "revised log",
	})
	if err != nil {
		t.Fatalf("update time entry: %v", err)
	}
	if edited.Duration(s1) != time.Hour || edited.Note != "revised log" {
		t.Fatalf("unexpected edited entry: %+v", edited)
	}

	// Active timer entry cannot be modified or deleted directly.
	activeOut, err := store.StartTimer(ctx, task.ID, "running", s1.Add(2*time.Hour))
	if err != nil {
		t.Fatalf("start timer: %v", err)
	}
	activeEnd := activeOut.Entry.StartedAt.Add(10 * time.Minute)
	if _, err := store.UpdateTimeEntry(ctx, domain.TimeEntry{
		ID:        activeOut.Entry.ID,
		StartedAt: activeOut.Entry.StartedAt,
		EndedAt:   &activeEnd,
	}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput modifying active entry, got %v", err)
	}
	if err := store.DeleteTimeEntry(ctx, activeOut.Entry.ID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput deleting active entry, got %v", err)
	}

	// Entry with corrupted invalid timestamps in DB cannot be modified or deleted.
	if _, err := store.DB().ExecContext(
		ctx,
		`INSERT INTO time_entries (task_id, started_at, ended_at, note) VALUES (?, ?, ?, ?)`,
		task.ID,
		s1.Add(time.Hour).Format(time.RFC3339Nano),
		s1.Format(time.RFC3339Nano),
		"corrupt",
	); err != nil {
		t.Fatalf("insert corrupt row: %v", err)
	}
	var corruptID int64
	if err := store.DB().QueryRowContext(ctx, `SELECT id FROM time_entries WHERE note = 'corrupt'`).Scan(&corruptID); err != nil {
		t.Fatalf("find corrupt row: %v", err)
	}
	if err := store.DeleteTimeEntry(ctx, corruptID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput deleting corrupt timestamp row, got %v", err)
	}

	// Delete valid manual entry.
	if err := store.DeleteTimeEntry(ctx, manual.ID); err != nil {
		t.Fatalf("delete manual entry: %v", err)
	}
	if _, err := store.GetTimeEntryByID(ctx, manual.ID); !errors.Is(err, domain.ErrTimeEntryNotFound) {
		t.Fatalf("expected ErrTimeEntryNotFound after delete, got %v", err)
	}
}

func TestProjectCycleAndTaskUpdateDelete(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	// Project update and delete rules.
	ops, err := store.CreateProject(ctx, domain.Project{Key: "OPS", Name: "Ops Old"})
	if err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	ops.Name = "Operations Team"
	updatedOps, err := store.UpdateProject(ctx, ops)
	if err != nil || updatedOps.Name != "Operations Team" {
		t.Fatalf("update OPS failed: %+v err=%v", updatedOps, err)
	}

	// Cannot delete INBOX.
	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	if err := store.DeleteProject(ctx, core.ID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput deleting INBOX, got %v", err)
	}

	// Cycle update & delete.
	c1, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Cycle Old",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusUpcoming,
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	c1.Name = "Cycle Renamed"
	c1.EndDate = time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	updatedC1, err := store.UpdateCycle(ctx, c1)
	if err != nil || updatedC1.Name != "Cycle Renamed" || updatedC1.EndDate.Day() != 21 {
		t.Fatalf("update cycle failed: %+v err=%v", updatedC1, err)
	}

	// Task in OPS + c1 prevents DeleteProject until task is deleted.
	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: ops.ID,
		CycleID:   &c1.ID,
		Title:     "Temporary task",
		Status:    domain.StatusTodo,
	})
	if err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}
	if err := store.DeleteProject(ctx, ops.ID); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput deleting non-empty project, got %v", err)
	}

	// Deleting cycle sets task cycle_id to NULL.
	if err := store.DeleteCycle(ctx, c1.ID); err != nil {
		t.Fatalf("delete cycle: %v", err)
	}
	reloadedTask, err := store.GetTaskByID(ctx, task.ID)
	if err != nil || reloadedTask.CycleID != nil {
		t.Fatalf("expected task cycle_id=nil after cycle delete, got %+v err=%v", reloadedTask, err)
	}

	// Deleting task allows deleting empty OPS project.
	if err := store.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if _, err := store.GetTaskByID(ctx, task.ID); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound after DeleteTask, got %v", err)
	}
	if err := store.DeleteProject(ctx, ops.ID); err != nil {
		t.Fatalf("delete empty OPS project: %v", err)
	}
	if _, err := store.GetProjectByKey(ctx, "OPS"); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound after DeleteProject, got %v", err)
	}
}

func TestCycleDatesPreserveLocalCalendarDayAndTimerClamp(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	// 1. Cycle midnight in UTC+2 must stay on the same calendar date (not shift to previous day in UTC).
	plus2 := time.FixedZone("UTC+2", 2*3600)
	start := time.Date(2026, 12, 21, 0, 0, 0, 0, plus2)
	end := time.Date(2026, 12, 28, 0, 0, 0, 0, plus2)
	cyc, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "TZ Sprint",
		StartDate: start,
		EndDate:   end,
		Status:    domain.CycleStatusUpcoming,
	})
	if err != nil {
		t.Fatalf("CreateCycle: %v", err)
	}
	got, err := store.GetCycleByID(ctx, cyc.ID)
	if err != nil {
		t.Fatalf("GetCycleByID: %v", err)
	}
	if got.StartDate.Format(time.DateOnly) != "2026-12-21" || got.EndDate.Format(time.DateOnly) != "2026-12-28" {
		t.Fatalf("cycle dates shifted: start=%s end=%s", got.StartDate.Format(time.DateOnly), got.EndDate.Format(time.DateOnly))
	}

	got.StartDate = time.Date(2026, 12, 22, 0, 0, 0, 0, plus2)
	if _, err := store.UpdateCycle(ctx, got); err != nil {
		t.Fatalf("UpdateCycle: %v", err)
	}
	updated, err := store.GetCycleByID(ctx, cyc.ID)
	if err != nil || updated.StartDate.Format(time.DateOnly) != "2026-12-22" {
		t.Fatalf("updated cycle date shifted: %v err=%v", updated.StartDate, err)
	}

	// 2. Stopping/switching timers with now < started_at clamps ended_at to started_at.
	inbox, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	t1, err := store.CreateTask(ctx, domain.Task{ProjectID: inbox.ID, Title: "T1", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create T1: %v", err)
	}
	t2, err := store.CreateTask(ctx, domain.Task{ProjectID: inbox.ID, Title: "T2", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create T2: %v", err)
	}
	base := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	if _, err := store.StartTimer(ctx, t1.ID, "", base); err != nil {
		t.Fatalf("StartTimer T1: %v", err)
	}
	switched, err := store.StartTimer(ctx, t2.ID, "", base.Add(-time.Minute))
	if err != nil {
		t.Fatalf("StartTimer T2 with skewed clock: %v", err)
	}
	if switched.PreviousEntry == nil || switched.PreviousEntry.EndedAt == nil || switched.PreviousEntry.EndedAt.Before(base) {
		t.Fatalf("expected previous entry clamped >= started_at (%v), got %+v", base, switched.PreviousEntry)
	}
	stopped, err := store.StopActiveTimer(ctx, base.Add(-2*time.Minute))
	if err != nil {
		t.Fatalf("StopActiveTimer with skewed clock: %v", err)
	}
	if stopped.Entry.EndedAt == nil || stopped.Entry.EndedAt.Before(stopped.Entry.StartedAt) {
		t.Fatalf("expected stopped ended_at >= started_at, got %+v", stopped.Entry)
	}
	if _, err := store.StartTimer(ctx, t1.ID, "", base.Add(time.Minute)); err != nil {
		t.Fatalf("StartTimer T1 again: %v", err)
	}
	stoppedTask, err := store.StopActiveTimerForTask(ctx, t1.ID, base)
	if err != nil || stoppedTask == nil || stoppedTask.EndedAt == nil || stoppedTask.EndedAt.Before(stoppedTask.StartedAt) {
		t.Fatalf("expected StopActiveTimerForTask clamped >= started_at, got %+v err=%v", stoppedTask, err)
	}

	// 3. nextTaskCodeTx avoids colliding with legacy CORE-1 after CORE->INBOX rename.
	if _, err := store.DB().ExecContext(ctx, `UPDATE tasks SET code = 'CORE-1' WHERE id = ?`, t1.ID); err != nil {
		t.Fatalf("seed legacy CORE-1: %v", err)
	}
	coreProj, err := store.CreateProject(ctx, domain.Project{Key: "CORE", Name: "New Core"})
	if err != nil {
		t.Fatalf("create CORE project: %v", err)
	}
	coreTask, err := store.CreateTask(ctx, domain.Task{ProjectID: coreProj.ID, Title: "After rename", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create task under new CORE project: %v", err)
	}
	if coreTask.Code != "CORE-2" {
		t.Fatalf("expected CORE-2 avoiding CORE-1 collision, got %q", coreTask.Code)
	}
}

func TestSubsecondTimestampOrderingAndIndexes(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	inbox, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	task, err := store.CreateTask(ctx, domain.Task{ProjectID: inbox.ID, Title: "Ordering", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	tZero := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	tHalf := time.Date(2026, 12, 21, 10, 0, 0, 500_000_000, time.UTC)

	// RecordTombstone with legacy "...Z" vs "...5Z" must keep newer tHalf.
	if err := store.DB().QueryRowContext(ctx, `SELECT 1`).Scan(new(int)); err != nil {
		t.Fatalf("ping: %v", err)
	}
	if err := store.RecordTombstone(ctx, domain.Tombstone{
		EntityType: domain.SyncEntityTask,
		SyncID:     "subsec-tomb",
		DeletedAt:  tZero,
	}); err != nil {
		t.Fatalf("record tZero: %v", err)
	}
	if err := store.RecordTombstone(ctx, domain.Tombstone{
		EntityType: domain.SyncEntityTask,
		SyncID:     "subsec-tomb",
		DeletedAt:  tHalf,
	}); err != nil {
		t.Fatalf("record tHalf: %v", err)
	}
	tombs, err := store.ListTombstones(ctx)
	if err != nil {
		t.Fatalf("ListTombstones: %v", err)
	}
	var gotTomb time.Time
	for _, tb := range tombs {
		if tb.SyncID == "subsec-tomb" {
			gotTomb = tb.DeletedAt
		}
	}
	if !gotTomb.Equal(tHalf) {
		t.Fatalf("expected tombstone at %v, got %v", tHalf, gotTomb)
	}

	// Insert legacy RFC3339Nano note & time entry strings directly to test julianday ordering.
	if _, err := store.DB().ExecContext(ctx,
		`INSERT INTO task_notes (sync_id, task_id, kind, author, body, created_at) VALUES ('n1', ?, 'note', 'human', 'older', ?), ('n2', ?, 'note', 'human', 'newer', ?)`,
		task.ID, tZero.Format(time.RFC3339Nano),
		task.ID, tHalf.Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert notes: %v", err)
	}
	notes, err := store.ListNotesByTask(ctx, task.ID)
	if err != nil || len(notes) != 2 || notes[0].Body != "older" || notes[1].Body != "newer" {
		t.Fatalf("unexpected subsecond note order: %+v err=%v", notes, err)
	}

	if _, err := store.DB().ExecContext(ctx,
		`INSERT INTO time_entries (sync_id, device_id, task_id, started_at, ended_at, note) VALUES ('te1', '', ?, ?, ?, 'older'), ('te2', '', ?, ?, ?, 'newer')`,
		task.ID, tZero.Format(time.RFC3339Nano), tZero.Format(time.RFC3339Nano),
		task.ID, tHalf.Format(time.RFC3339Nano), tHalf.Format(time.RFC3339Nano),
	); err != nil {
		t.Fatalf("insert entries: %v", err)
	}
	latest, err := store.GetLatestTimeEntry(ctx)
	if err != nil || latest.Note != "newer" {
		t.Fatalf("expected latest entry 'newer', got %+v err=%v", latest, err)
	}

	// Verify 013_indexes.sql indexes exist.
	for _, idx := range []string{"idx_tasks_completed_at", "idx_time_budgets_cycle_id"} {
		var count int
		if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM sqlite_master WHERE type = 'index' AND name = ?`, idx).Scan(&count); err != nil || count != 1 {
			t.Fatalf("expected index %s to exist, count=%d err=%v", idx, count, err)
		}
	}
}
