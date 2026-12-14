package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func TestTaskServiceDueDatesAndLabels(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	taskSvc := service.NewTaskService(store, store, store,
		service.WithTaskClock(clock),
		service.WithCycleRepository(store),
		service.WithLabelRepository(store),
	)
	labelSvc := service.NewLabelService(store)

	due := time.Date(2026, 12, 18, 17, 42, 0, 0, time.UTC)
	created, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:   "Ship due dates",
		DueDate: &due,
		Labels:  []string{"Backend", "feature", "backend"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if created.DueDate == nil || !created.DueDate.Equal(time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC)) {
		t.Fatalf("expected due date normalized to midnight, got %v", created.DueDate)
	}
	if len(created.Labels) != 2 || created.Labels[0] != "backend" || created.Labels[1] != "feature" {
		t.Fatalf("unexpected created labels: %#v", created.Labels)
	}

	labels, err := labelSvc.List(ctx)
	if err != nil {
		t.Fatalf("list labels: %v", err)
	}
	if len(labels) != 2 {
		t.Fatalf("expected 2 labels, got %+v", labels)
	}

	filtered, err := taskSvc.ListTasks(ctx, domain.TaskFilter{Label: "feature"})
	if err != nil {
		t.Fatalf("list by label: %v", err)
	}
	if len(filtered) != 1 || filtered[0].ID != created.ID {
		t.Fatalf("expected one filtered task, got %+v", filtered)
	}

	updated, err := taskSvc.UpdateTask(ctx, service.UpdateTaskInput{
		Ref:       created.Code,
		Title:     created.Title,
		DueDate:   nil,
		Labels:    []string{"urgent"},
		SetLabels: true,
	})
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.DueDate != nil {
		t.Fatalf("expected due date cleared, got %v", updated.DueDate)
	}
	if len(updated.Labels) != 1 || updated.Labels[0] != "urgent" {
		t.Fatalf("expected labels replaced, got %#v", updated.Labels)
	}

	// UpdateTask without SetLabels keeps the existing labels.
	kept, err := taskSvc.UpdateTask(ctx, service.UpdateTaskInput{
		Ref:   created.Code,
		Title: "Renamed",
	})
	if err != nil {
		t.Fatalf("update title only: %v", err)
	}
	if len(kept.Labels) != 1 || kept.Labels[0] != "urgent" {
		t.Fatalf("expected labels preserved, got %#v", kept.Labels)
	}

	if err := labelSvc.Delete(ctx, "urgent"); err != nil {
		t.Fatalf("delete label: %v", err)
	}
	reloaded, err := taskSvc.GetTask(ctx, created.Code)
	if err != nil {
		t.Fatalf("get task: %v", err)
	}
	if len(reloaded.Labels) != 0 {
		t.Fatalf("expected labels detached after delete, got %#v", reloaded.Labels)
	}
}

func TestTimerServiceResumeLastAndTrim(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))

	task, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Resume me"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	if _, err := timerSvc.ResumeLast(ctx); err == nil {
		t.Fatal("expected error when resuming without previous entries")
	}

	if _, err := timerSvc.StartTimer(ctx, task.Code, ""); err != nil {
		t.Fatalf("start timer: %v", err)
	}
	newNow := now.Add(40 * time.Minute)
	clock = func() time.Time { return newNow }
	timerSvc = service.NewTimerService(store, store, service.WithTimerClock(clock))

	trimAt := now.Add(10 * time.Minute)
	stopped, err := timerSvc.TrimActiveTimer(ctx, trimAt)
	if err != nil {
		t.Fatalf("trim timer: %v", err)
	}
	if stopped.Entry.EndedAt == nil || !stopped.Entry.EndedAt.Equal(trimAt) {
		t.Fatalf("expected trim at %v, got %+v", trimAt, stopped.Entry.EndedAt)
	}
	if got := stopped.Entry.Duration(time.Time{}); got != 10*time.Minute {
		t.Fatalf("expected 10m trimmed duration, got %v", got)
	}

	status, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if status.Active {
		t.Fatal("expected idle timer after trim")
	}

	// Resume starts a new entry on the same task.
	outcome, err := timerSvc.ResumeLast(ctx)
	if err != nil {
		t.Fatalf("resume last: %v", err)
	}
	if outcome.Task.ID != task.ID || outcome.Entry.EndedAt != nil {
		t.Fatalf("unexpected resume outcome: %+v", outcome)
	}
	status, err = timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("status after resume: %v", err)
	}
	if !status.Active || status.Task.ID != task.ID {
		t.Fatalf("expected active timer on resumed task, got %+v", status)
	}
}
