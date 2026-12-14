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

func newTestServices(t *testing.T, initialNow time.Time) (*service.TaskService, *service.TimerService, *time.Time) {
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

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	return taskSvc, timerSvc, &now
}

func TestTaskServiceCreateAndStatusTransitions(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	taskSvc, timerSvc, now := newTestServices(t, start)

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
	taskSvc, timerSvc, now := newTestServices(t, start)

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
	taskSvc, timerSvc, now := newTestServices(t, start)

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
