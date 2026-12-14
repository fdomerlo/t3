package sqlite_test

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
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

	// Replace CORE with OPS to verify reopening does NOT re-seed CORE when projects table is non-empty.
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
		t.Fatalf("expected existing project preserved without re-seeding CORE, got %+v", projectsAfter)
	}
}

func TestCreateTaskCorrelativeCodesAndMultiProject(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "core")
	if err != nil {
		t.Fatalf("get CORE project: %v", err)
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
			t.Fatalf("create CORE task %d: %v", i, err)
		}
		wantCode := "CORE-" + string(rune('0'+i))
		if i == 10 {
			wantCode = "CORE-10"
		} else if i == 11 {
			wantCode = "CORE-11"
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
	fetched, err := store.GetTaskByCode(ctx, "core-10")
	if err != nil {
		t.Fatalf("get CORE-10: %v", err)
	}
	if fetched.Code != "CORE-10" {
		t.Fatalf("got %q, want CORE-10", fetched.Code)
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

	core, err := store.GetProjectByKey(ctx, "CORE")
	if err != nil {
		t.Fatalf("get CORE: %v", err)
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

	core, err := store.GetProjectByKey(ctx, "CORE")
	if err != nil {
		t.Fatalf("get CORE: %v", err)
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

	core, err := store.GetProjectByKey(ctx, "CORE")
	if err != nil {
		t.Fatalf("get CORE: %v", err)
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
