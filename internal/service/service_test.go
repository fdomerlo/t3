package service_test

import (
	"context"
	"errors"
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

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	projectSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock))
	return taskSvc, timerSvc, projectSvc, cycleSvc, &now
}

func TestTaskServiceCreateAndStatusTransitions(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, _, _, now := newTestServices(t, start)

	// Invalid inputs.
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "   "}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty title, got %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Bad project", ProjectKey: "NOPE"}); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}

	// Correlative code generation in default CORE project.
	t1, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Design domain models",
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
	if t1.Code != "CORE-1" || t1.Status != domain.StatusTodo {
		t.Fatalf("unexpected t1: %+v", t1)
	}
	if t2.Code != "CORE-2" || t2.Status != domain.StatusBacklog {
		t.Fatalf("unexpected t2: %+v", t2)
	}

	// Lookup by lowercase code and numeric ID.
	byCode, err := taskSvc.GetTask(ctx, "core-1")
	if err != nil || byCode.ID != t1.ID {
		t.Fatalf("GetTask by code failed: %+v, err=%v", byCode, err)
	}
	byID, err := taskSvc.GetTask(ctx, "2")
	if err != nil || byID.Code != "CORE-2" {
		t.Fatalf("GetTask by id failed: %+v, err=%v", byID, err)
	}

	// Start timer on CORE-1, then complete CORE-2 -> should NOT stop CORE-1's timer.
	if _, err := timerSvc.StartTimer(ctx, "core-1", ""); err != nil {
		t.Fatalf("start timer on CORE-1: %v", err)
	}
	*now = now.Add(10 * time.Minute)
	doneT2, err := taskSvc.CompleteTask(ctx, "2")
	if err != nil {
		t.Fatalf("complete CORE-2: %v", err)
	}
	if doneT2.Status != domain.StatusDone || doneT2.CompletedAt == nil {
		t.Fatalf("expected CORE-2 done with completed_at, got %+v", doneT2)
	}

	status, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("timer status: %v", err)
	}
	if !status.Active || status.Task.Code != "CORE-1" {
		t.Fatalf("expected CORE-1 timer still active, got %+v", status)
	}

	// Completing CORE-1 DOES stop CORE-1's active timer.
	*now = now.Add(5 * time.Minute)
	doneT1, err := taskSvc.CompleteTask(ctx, "CORE-1")
	if err != nil {
		t.Fatalf("complete CORE-1: %v", err)
	}
	if doneT1.Status != domain.StatusDone {
		t.Fatalf("expected CORE-1 done, got %q", doneT1.Status)
	}

	idle, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("timer status after completing CORE-1: %v", err)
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
		t.Fatalf("create CORE-1: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Second task", Status: domain.StatusBacklog}); err != nil {
		t.Fatalf("create CORE-2: %v", err)
	}

	// Idle initially.
	st, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("initial status: %v", err)
	}
	if st.Active {
		t.Fatalf("expected idle initially, got %+v", st)
	}

	// Start CORE-1 and advance 24m15s.
	out1, err := timerSvc.StartTimer(ctx, "CORE-1", "deep work")
	if err != nil {
		t.Fatalf("start CORE-1: %v", err)
	}
	if out1.Task.Status != domain.StatusInProgress {
		t.Fatalf("expected CORE-1 in_progress, got %q", out1.Task.Status)
	}

	*now = now.Add(24*time.Minute + 15*time.Second)
	st, err = timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("active status: %v", err)
	}
	if !st.Active || st.Task.Code != "CORE-1" || st.Elapsed != 24*time.Minute+15*time.Second {
		t.Fatalf("unexpected active status: %+v", st)
	}

	// Switch to CORE-2 by numeric ID -> closes CORE-1 at exact timestamp.
	out2, err := timerSvc.StartTimer(ctx, "2", "")
	if err != nil {
		t.Fatalf("start CORE-2: %v", err)
	}
	if out2.PreviousEntry == nil || out2.PreviousEntry.EndedAt == nil || !out2.PreviousEntry.EndedAt.Equal(*now) {
		t.Fatalf("expected previous entry closed at %v, got %+v", *now, out2.PreviousEntry)
	}
	if out2.Task.Status != domain.StatusInProgress {
		t.Fatalf("expected CORE-2 in_progress, got %q", out2.Task.Status)
	}

	total1, err := timerSvc.TotalDuration(ctx, "CORE-1")
	if err != nil {
		t.Fatalf("total duration CORE-1: %v", err)
	}
	if total1 != 24*time.Minute+15*time.Second {
		t.Fatalf("got CORE-1 total %v, want 24m15s", total1)
	}

	// Stop active timer.
	*now = now.Add(10 * time.Minute)
	stopped, err := timerSvc.StopTimer(ctx)
	if err != nil {
		t.Fatalf("stop timer: %v", err)
	}
	if stopped.Task.Code != "CORE-2" || stopped.Entry.Duration(*now) != 10*time.Minute {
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
	if !res1.Started || res1.Task.Code != "CORE-1" {
		t.Fatalf("unexpected toggle start t1: %+v", res1)
	}

	// Toggle same task stops t1.
	*now = now.Add(5 * time.Minute)
	res2, err := timerSvc.ToggleTimer(ctx, t1.Code)
	if err != nil {
		t.Fatalf("toggle stop t1: %v", err)
	}
	if res2.Started || res2.Task.Code != "CORE-1" {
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
	if !res3.Started || res3.Task.Code != "CORE-2" || res3.PreviousEntry == nil {
		t.Fatalf("expected switch to CORE-2 with previous entry, got %+v", res3)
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
