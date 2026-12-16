package service_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func newTestServices(t *testing.T, initialNow time.Time) (*service.TaskService, *service.TimerService, *service.ProjectService, *service.CycleService, *time.Time) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	now := initialNow.UTC()
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store), service.WithLabelRepository(store))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	projectSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock))
	return taskSvc, timerSvc, projectSvc, cycleSvc, &now
}

func TestTaskServiceCreateAndStatusTransitions(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, _, cycleSvc, now := newTestServices(t, start)

	// Invalid inputs.
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "   "}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty title, got %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Bad project", ProjectKey: "NOPE"}); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}

	// Default creation in INBOX without due date or cycle lands in Backlog without polluting active cycle.
	if _, err := cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:   "Active Sprint",
		Active: true,
	}); err != nil {
		t.Fatalf("create active sprint: %v", err)
	}
	inboxBacklog, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Unscheduled inbox idea",
		EstimateMinutes: 15,
	})
	if err != nil {
		t.Fatalf("create inboxBacklog: %v", err)
	}
	if inboxBacklog.Code != "INBOX-1" || inboxBacklog.Status != domain.StatusBacklog || inboxBacklog.CycleID != nil {
		t.Fatalf("expected unscheduled INBOX task in backlog with no cycle, got %+v", inboxBacklog)
	}

	// Assigning a backlog task to a cycle promotes it to todo so it appears in Activas.
	activeCycle, err := cycleSvc.GetActive(ctx)
	if err != nil {
		t.Fatalf("get active cycle: %v", err)
	}
	promoted, err := taskSvc.MoveTask(ctx, service.MoveTaskInput{
		Ref:     inboxBacklog.Code,
		CycleID: &activeCycle.ID,
	})
	if err != nil {
		t.Fatalf("promote inboxBacklog via cycle assign: %v", err)
	}
	if promoted.Status != domain.StatusTodo || promoted.CycleID == nil || *promoted.CycleID != activeCycle.ID {
		t.Fatalf("expected backlog task promoted to todo in active cycle, got %+v", promoted)
	}
	if err := taskSvc.DeleteTask(ctx, promoted.Code); err != nil {
		t.Fatalf("cleanup promoted inbox task: %v", err)
	}

	// Explicit todo or due date in INBOX starts in todo and joins active cycle.
	t1, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Design domain models",
		Status:          domain.StatusTodo,
		EstimateMinutes: 45,
		Priority:        domain.PriorityHigh,
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:  "Build SQLite migrations",
		Status: domain.StatusBacklog,
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}
	if t1.Code != "INBOX-1" || t1.Status != domain.StatusTodo || t1.CycleID == nil {
		t.Fatalf("unexpected t1: %+v", t1)
	}
	if t2.Code != "INBOX-2" || t2.Status != domain.StatusBacklog || t2.CycleID != nil {
		t.Fatalf("unexpected t2: %+v", t2)
	}

	// Lookup by lowercase code and numeric ID.
	byCode, err := taskSvc.GetTask(ctx, "inbox-1")
	if err != nil || byCode.ID != t1.ID {
		t.Fatalf("GetTask by code failed: %+v, err=%v", byCode, err)
	}
	byID, err := taskSvc.GetTask(ctx, strconv.FormatInt(t2.ID, 10))
	if err != nil || byID.Code != "INBOX-2" {
		t.Fatalf("GetTask by id failed: %+v, err=%v", byID, err)
	}

	// Start timer on t1, then complete t2 -> should NOT stop t1's timer.
	if _, err := timerSvc.StartTimer(ctx, "inbox-1", ""); err != nil {
		t.Fatalf("start timer on INBOX-1: %v", err)
	}
	*now = now.Add(10 * time.Minute)
	doneT2, err := taskSvc.CompleteTask(ctx, strconv.FormatInt(t2.ID, 10))
	if err != nil {
		t.Fatalf("complete INBOX-2: %v", err)
	}
	if doneT2.Status != domain.StatusDone || doneT2.CompletedAt == nil {
		t.Fatalf("expected INBOX-2 done with completed_at, got %+v", doneT2)
	}

	status, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("timer status: %v", err)
	}
	if !status.Active || status.Task.Code != "INBOX-1" {
		t.Fatalf("expected INBOX-1 timer still active, got %+v", status)
	}

	// Completing INBOX-1 DOES stop INBOX-1's active timer.
	*now = now.Add(5 * time.Minute)
	doneT1, err := taskSvc.CompleteTask(ctx, "INBOX-1")
	if err != nil {
		t.Fatalf("complete INBOX-1: %v", err)
	}
	if doneT1.Status != domain.StatusDone {
		t.Fatalf("expected INBOX-1 done, got %q", doneT1.Status)
	}

	idle, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("timer status after completing INBOX-1: %v", err)
	}
	if idle.Active {
		t.Fatalf("expected idle timer after completing active task, got %+v", idle)
	}
}

func TestTimerServiceLifecycleAndExclusivity(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, _, _, now := newTestServices(t, start)

	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "First task"}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Second task", Status: domain.StatusBacklog}); err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}

	// Idle initially.
	st, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("initial status: %v", err)
	}
	if st.Active {
		t.Fatalf("expected idle initially, got %+v", st)
	}

	// Start INBOX-1 and advance 24m15s.
	out1, err := timerSvc.StartTimer(ctx, "INBOX-1", "deep work")
	if err != nil {
		t.Fatalf("start INBOX-1: %v", err)
	}
	if out1.Task.Status != domain.StatusInProgress {
		t.Fatalf("expected INBOX-1 in_progress, got %q", out1.Task.Status)
	}

	*now = now.Add(24*time.Minute + 15*time.Second)
	st, err = timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("active status: %v", err)
	}
	if !st.Active || st.Task.Code != "INBOX-1" || st.Elapsed != 24*time.Minute+15*time.Second {
		t.Fatalf("unexpected active status: %+v", st)
	}

	// Switch to INBOX-2 by numeric ID -> closes INBOX-1 at exact timestamp.
	out2, err := timerSvc.StartTimer(ctx, "2", "")
	if err != nil {
		t.Fatalf("start INBOX-2: %v", err)
	}
	if out2.PreviousEntry == nil || out2.PreviousEntry.EndedAt == nil || !out2.PreviousEntry.EndedAt.Equal(*now) {
		t.Fatalf("expected previous entry closed at %v, got %+v", *now, out2.PreviousEntry)
	}
	if out2.Task.Status != domain.StatusInProgress {
		t.Fatalf("expected INBOX-2 in_progress, got %q", out2.Task.Status)
	}

	total1, err := timerSvc.TotalDuration(ctx, "INBOX-1")
	if err != nil {
		t.Fatalf("total duration INBOX-1: %v", err)
	}
	if total1 != 24*time.Minute+15*time.Second {
		t.Fatalf("got INBOX-1 total %v, want 24m15s", total1)
	}

	// Stop active timer.
	*now = now.Add(10 * time.Minute)
	stopped, err := timerSvc.StopTimer(ctx)
	if err != nil {
		t.Fatalf("stop timer: %v", err)
	}
	if stopped.Task.Code != "INBOX-2" || stopped.Entry.Duration(*now) != 10*time.Minute {
		t.Fatalf("unexpected stopped outcome: %+v", stopped)
	}

	// Idle again.
	st, err = timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("final status: %v", err)
	}
	if st.Active {
		t.Fatalf("expected idle after stop, got %+v", st)
	}
}

func TestTaskPriorityAndToggleTimer(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, _, _, now := newTestServices(t, start)

	t1, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "First"})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Second"})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}

	updated, err := taskSvc.UpdateTaskPriority(ctx, t1.Code, domain.PriorityHigh)
	if err != nil {
		t.Fatalf("update priority: %v", err)
	}
	if updated.Priority != domain.PriorityHigh {
		t.Fatalf("got priority %v, want high", updated.Priority)
	}

	// Toggle starts t1.
	res1, err := timerSvc.ToggleTimer(ctx, t1.Code)
	if err != nil {
		t.Fatalf("toggle start t1: %v", err)
	}
	if !res1.Started || res1.Task.Code != "INBOX-1" {
		t.Fatalf("unexpected toggle start t1: %+v", res1)
	}

	// Toggle same task stops t1.
	*now = now.Add(5 * time.Minute)
	res2, err := timerSvc.ToggleTimer(ctx, t1.Code)
	if err != nil {
		t.Fatalf("toggle stop t1: %v", err)
	}
	if res2.Started || res2.Task.Code != "INBOX-1" {
		t.Fatalf("unexpected toggle stop t1: %+v", res2)
	}

	// Toggle t1 again starts it, then toggling t2 switches to t2.
	*now = now.Add(1 * time.Minute)
	if _, err := timerSvc.ToggleTimer(ctx, t1.Code); err != nil {
		t.Fatalf("toggle restart t1: %v", err)
	}
	*now = now.Add(3 * time.Minute)
	res3, err := timerSvc.ToggleTimer(ctx, t2.Code)
	if err != nil {
		t.Fatalf("toggle switch to t2: %v", err)
	}
	if !res3.Started || res3.Task.Code != "INBOX-2" || res3.PreviousEntry == nil {
		t.Fatalf("expected switch to INBOX-2 with previous entry, got %+v", res3)
	}

	*now = now.Add(2 * time.Minute)
	totals, err := timerSvc.TotalDurations(ctx)
	if err != nil {
		t.Fatalf("total durations: %v", err)
	}
	if totals[t1.ID] != 8*time.Minute {
		t.Fatalf("t1 total = %v, want 8m", totals[t1.ID])
	}
	if totals[t2.ID] != 2*time.Minute {
		t.Fatalf("t2 total = %v, want 2m", totals[t2.ID])
	}
}

func TestProjectCycleAutoAssignAndManualLogs(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 16, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, projectSvc, cycleSvc, _ := newTestServices(t, start)

	ops, err := projectSvc.Create(ctx, "ops", "Operations")
	if err != nil {
		t.Fatalf("create OPS project: %v", err)
	}
	if ops.Key != "OPS" {
		t.Fatalf("expected OPS key, got %q", ops.Key)
	}

	c1, err := cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Cycle 1", Active: true})
	if err != nil {
		t.Fatalf("create active Cycle 1: %v", err)
	}
	c2, err := cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Cycle 2", Active: false})
	if err != nil {
		t.Fatalf("create upcoming Cycle 2: %v", err)
	}

	// Non-backlog task auto-associates with active cycle.
	todoTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "OPS",
		Title:      "Deploy cluster",
	})
	if err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}
	if todoTask.CycleID == nil || *todoTask.CycleID != c1.ID {
		t.Fatalf("expected OPS-1 auto-assigned to Cycle 1 (%d), got %v", c1.ID, todoTask.CycleID)
	}

	// Backlog task stays out of active cycle by default.
	backlogTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "OPS",
		Title:      "Future idea",
		Status:     domain.StatusBacklog,
	})
	if err != nil {
		t.Fatalf("create OPS-2: %v", err)
	}
	if backlogTask.CycleID != nil {
		t.Fatalf("expected backlog task to have nil cycle_id, got %v", backlogTask.CycleID)
	}

	// Assign backlog task to Cycle 1, then close Cycle 1 migrating to Cycle 2.
	if _, err := cycleSvc.AssignTask(ctx, backlogTask.Code, &c1.ID); err != nil {
		t.Fatalf("assign OPS-2 to Cycle 1: %v", err)
	}
	outcome, err := cycleSvc.Close(ctx, c1.ID, &c2.ID)
	if err != nil {
		t.Fatalf("close Cycle 1: %v", err)
	}
	if outcome.MigratedTasks != 2 {
		t.Fatalf("expected 2 migrated tasks, got %d", outcome.MigratedTasks)
	}
	if _, err := cycleSvc.Activate(ctx, c2.ID); err != nil {
		t.Fatalf("activate Cycle 2: %v", err)
	}

	// UpdateTask edits title, description, estimate, and cycle.
	editedTask, err := taskSvc.UpdateTask(ctx, service.UpdateTaskInput{
		Ref:             todoTask.Code,
		Title:           "Deploy k8s cluster",
		Description:     "With monitoring",
		EstimateMinutes: 120,
		CycleID:         &c2.ID,
	})
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if editedTask.Title != "Deploy k8s cluster" || editedTask.EstimateMinutes != 120 {
		t.Fatalf("unexpected edited task: %+v", editedTask)
	}

	// Manual TimeEntry create, edit, and delete.
	entry, err := timerSvc.CreateManualTimeEntry(ctx, todoTask.Code, 45*time.Minute, "setup")
	if err != nil {
		t.Fatalf("create manual time entry: %v", err)
	}
	updatedEntry, err := timerSvc.UpdateTimeEntry(ctx, entry.ID, time.Hour, "setup + verify")
	if err != nil {
		t.Fatalf("update time entry: %v", err)
	}
	if updatedEntry.Duration(start) != time.Hour || updatedEntry.Note != "setup + verify" {
		t.Fatalf("unexpected updated entry: %+v", updatedEntry)
	}
	if err := timerSvc.DeleteTimeEntry(ctx, entry.ID); err != nil {
		t.Fatalf("delete time entry: %v", err)
	}
	entries, err := timerSvc.ListTimeEntries(ctx, todoTask.Code)
	if err != nil || len(entries) != 0 {
		t.Fatalf("expected 0 entries after delete, got %+v err=%v", entries, err)
	}
}

func TestMoveTaskAndCRUDServices(t *testing.T) {
	ctx := context.Background()
	taskSvc, timerSvc, projSvc, cycleSvc, nowPtr := newTestServices(t, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))

	if _, err := projSvc.Create(ctx, "WEB", "Web v1"); err != nil {
		t.Fatalf("create WEB: %v", err)
	}
	updatedProj, err := projSvc.Update(ctx, "web", "Web Platform")
	if err != nil || updatedProj.Name != "Web Platform" {
		t.Fatalf("update WEB: %+v err=%v", updatedProj, err)
	}

	c1, err := cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint A", Active: true})
	if err != nil {
		t.Fatalf("create Sprint A: %v", err)
	}
	updatedC1, err := cycleSvc.Update(ctx, service.UpdateCycleInput{ID: c1.ID, Name: "Sprint Alpha"})
	if err != nil || updatedC1.Name != "Sprint Alpha" {
		t.Fatalf("update Sprint A: %+v err=%v", updatedC1, err)
	}

	task, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "WEB",
		Title:      "Move me",
		Status:     domain.StatusBacklog,
		NoCycle:    true,
	})
	if err != nil {
		t.Fatalf("create WEB-1: %v", err)
	}

	// Start timer then move task to done -> stops active timer too.
	if _, err := timerSvc.StartTimer(ctx, task.Code, "working"); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	*nowPtr = nowPtr.Add(15 * time.Minute)
	doneStatus := domain.StatusDone
	moved, err := taskSvc.MoveTask(ctx, service.MoveTaskInput{
		Ref:     task.Code,
		Status:  &doneStatus,
		CycleID: &c1.ID,
	})
	if err != nil {
		t.Fatalf("move task: %v", err)
	}
	if moved.Status != domain.StatusDone || moved.CycleID == nil || *moved.CycleID != c1.ID || moved.CompletedAt == nil {
		t.Fatalf("unexpected moved task: %+v", moved)
	}
	if st, err := timerSvc.Status(ctx); err != nil || st.Active {
		t.Fatalf("expected active timer stopped after moving to done, got %+v err=%v", st, err)
	}

	// Clear cycle and move back to todo.
	todoStatus := domain.StatusTodo
	movedBack, err := taskSvc.MoveTask(ctx, service.MoveTaskInput{
		Ref:        task.Code,
		Status:     &todoStatus,
		ClearCycle: true,
	})
	if err != nil || movedBack.CycleID != nil || movedBack.Status != domain.StatusTodo {
		t.Fatalf("unexpected move back: %+v err=%v", movedBack, err)
	}

	// Delete task -> then delete project and cycle cleanly.
	if err := taskSvc.DeleteTask(ctx, task.Code); err != nil {
		t.Fatalf("delete task: %v", err)
	}
	if err := projSvc.Delete(ctx, "WEB"); err != nil {
		t.Fatalf("delete project: %v", err)
	}
	if err := cycleSvc.Delete(ctx, c1.ID); err != nil {
		t.Fatalf("delete cycle: %v", err)
	}
}

func TestTaskServiceBatchUpdateAndBatchDelete(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, _, cycleSvc, _ := newTestServices(t, start)

	c1, err := cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint A", Active: true})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	t1, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Batch One", Status: domain.StatusTodo, Labels: []string{"api"}})
	if err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	t2, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Batch Two", Status: domain.StatusBacklog})
	if err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}

	// Start active timer on INBOX-1 so we verify batch StatusDone stops it.
	if _, err := timerSvc.StartTimer(ctx, t1.Code, ""); err != nil {
		t.Fatalf("start timer: %v", err)
	}

	// Invalid ref in batch aborts upfront without mutating INBOX-1.
	high := domain.PriorityHigh
	if _, err := taskSvc.BatchUpdate(ctx, service.BatchUpdateInput{
		Refs:     []string{t1.Code, "INBOX-999"},
		Priority: &high,
	}); err == nil {
		t.Fatal("expected error when one ref is missing")
	}
	got1, _ := taskSvc.GetTask(ctx, t1.Code)
	if got1.Priority != domain.PriorityNone {
		t.Fatalf("expected INBOX-1 untouched on aborted batch, got priority %s", got1.Priority)
	}

	// Valid BatchUpdate applies status=done, priority=high, cycle=c1, and merges labels.
	done := domain.StatusDone
	updated, err := taskSvc.BatchUpdate(ctx, service.BatchUpdateInput{
		Refs:      []string{t1.Code, t2.Code, t1.Code}, // duplicate ref ignored
		Status:    &done,
		Priority:  &high,
		CycleID:   &c1.ID,
		AddLabels: []string{"urgent", "api"},
	})
	if err != nil {
		t.Fatalf("BatchUpdate: %v", err)
	}
	if len(updated) != 2 {
		t.Fatalf("got %d updated tasks, want 2", len(updated))
	}
	for _, u := range updated {
		if u.Status != domain.StatusDone || u.Priority != domain.PriorityHigh || u.CycleID == nil || *u.CycleID != c1.ID {
			t.Fatalf("unexpected batch updated task: %+v", u)
		}
	}
	if len(updated[0].Labels) != 2 || updated[0].Labels[0] != "api" || updated[0].Labels[1] != "urgent" {
		t.Fatalf("expected merged labels [api urgent] on INBOX-1, got %v", updated[0].Labels)
	}
	if st, err := timerSvc.Status(ctx); err != nil || st.Active {
		t.Fatalf("expected active timer stopped by batch done, got %+v err=%v", st, err)
	}

	// BatchDelete with unknown ref deletes nothing.
	if _, err := taskSvc.BatchDelete(ctx, []string{t1.Code, "NOPE-1"}); err == nil {
		t.Fatal("expected BatchDelete error for missing ref")
	}
	if _, err := taskSvc.GetTask(ctx, t1.Code); err != nil {
		t.Fatalf("expected INBOX-1 preserved on failed BatchDelete: %v", err)
	}

	// Valid BatchDelete deletes both.
	deleted, err := taskSvc.BatchDelete(ctx, []string{t1.Code, t2.Code})
	if err != nil || len(deleted) != 2 {
		t.Fatalf("BatchDelete failed: deleted=%+v err=%v", deleted, err)
	}
	if remaining, _ := taskSvc.ListTasks(ctx, domain.TaskFilter{}); len(remaining) != 0 {
		t.Fatalf("expected 0 remaining tasks, got %+v", remaining)
	}
}

func TestChecklistServiceLifecycleAndRollup(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock))
	chkSvc := service.NewChecklistService(store, store, service.WithChecklistClock(clock))

	task, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Parent Task"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	i1, err := chkSvc.Add(ctx, task.Code, "Step 1")
	if err != nil {
		t.Fatalf("add step 1: %v", err)
	}
	i2, err := chkSvc.Add(ctx, task.Code, "Step 2")
	if err != nil {
		t.Fatalf("add step 2: %v", err)
	}

	if _, err := chkSvc.Toggle(ctx, i1.ID); err != nil {
		t.Fatalf("toggle step 1: %v", err)
	}
	if _, err := chkSvc.Rename(ctx, i2.ID, "Step 2 renamed"); err != nil {
		t.Fatalf("rename step 2: %v", err)
	}

	gotTask, items, err := chkSvc.List(ctx, task.Code)
	if err != nil {
		t.Fatalf("list checklist: %v", err)
	}
	if len(items) != 2 || !items[0].Done || items[1].Title != "Step 2 renamed" {
		t.Fatalf("unexpected checklist items: %+v", items)
	}
	if gotTask.Checklist.Total != 2 || gotTask.Checklist.Done != 1 {
		t.Fatalf("unexpected roll-up progress: %+v", gotTask.Checklist)
	}

	if err := chkSvc.Delete(ctx, i2.ID); err != nil {
		t.Fatalf("delete step 2: %v", err)
	}
	updated, err := taskSvc.GetTask(ctx, task.Code)
	if err != nil || updated.Checklist.Total != 1 || updated.Checklist.Done != 1 {
		t.Fatalf("unexpected roll-up after delete: %+v err=%v", updated.Checklist, err)
	}
}

func TestTaskServiceRecurrenceSpawnsNextOnComplete(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	taskSvc := service.NewTaskService(
		store, store, store,
		service.WithTaskClock(clock),
		service.WithCycleRepository(store),
		service.WithLabelRepository(store),
		service.WithTaskChecklistRepository(store),
		service.WithTaskLocation(time.UTC),
	)
	chkSvc := service.NewChecklistService(store, store, service.WithChecklistClock(clock))

	dueToday := domain.DateOnly(now)
	habit, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Daily triage",
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 15,
		DueDate:         &dueToday,
		Recurrence:      "daily",
		Labels:          []string{"routine"},
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}
	step, err := chkSvc.Add(ctx, habit.Code, "Check alerts")
	if err != nil {
		t.Fatalf("add checklist item: %v", err)
	}
	if _, err := chkSvc.Toggle(ctx, step.ID); err != nil {
		t.Fatalf("toggle checklist item: %v", err)
	}

	doneTask, err := taskSvc.CompleteTask(ctx, habit.Code)
	if err != nil {
		t.Fatalf("complete recurring task: %v", err)
	}
	if doneTask.Status != domain.StatusDone {
		t.Fatalf("expected status done, got %s", doneTask.Status)
	}

	all, err := taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if err != nil || len(all) != 2 {
		t.Fatalf("expected 2 tasks (next occurrence + completed), got %d err=%v", len(all), err)
	}
	next := all[0]
	if next.Code != "INBOX-2" || next.Status != domain.StatusTodo || next.Recurrence != "daily" ||
		domain.FormatDueDate(next.DueDate) != "2026-12-16" || len(next.Labels) != 1 || next.Labels[0] != "routine" ||
		next.Checklist.Total != 1 || next.Checklist.Done != 0 {
		t.Fatalf("unexpected spawned recurrence task: %+v", next)
	}
	if all[1].Code != "INBOX-1" || all[1].Status != domain.StatusDone {
		t.Fatalf("expected completed INBOX-1 ordered after todo INBOX-2, got %+v", all[1])
	}

	// Re-completing an already done task must NOT spawn duplicates.
	if _, err := taskSvc.CompleteTask(ctx, habit.Code); err != nil {
		t.Fatalf("re-complete done task: %v", err)
	}
	allAfter, _ := taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if len(allAfter) != 2 {
		t.Fatalf("expected still 2 tasks, got %d", len(allAfter))
	}
}

func TestTaskServiceMoveAndBatchReassignProject(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	taskSvc, _, projSvc, _, _ := newTestServices(t, start)

	if _, err := projSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}

	t1, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Task 1", Labels: []string{"api"}})
	if err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	t2, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Task 2"})
	if err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}

	// Unknown project fails upfront before mutating any task.
	if _, err := taskSvc.BatchUpdate(ctx, service.BatchUpdateInput{
		Refs:       []string{t1.Code, t2.Code},
		ProjectKey: "MISSING",
	}); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}

	moved, err := taskSvc.BatchUpdate(ctx, service.BatchUpdateInput{
		Refs:       []string{t1.Code, t2.Code},
		ProjectKey: "OPS",
	})
	if err != nil {
		t.Fatalf("BatchUpdate project: %v", err)
	}
	if len(moved) != 2 || moved[0].Code != "OPS-1" || moved[1].Code != "OPS-2" || len(moved[0].Labels) != 1 {
		t.Fatalf("unexpected moved tasks: %+v", moved)
	}
}
