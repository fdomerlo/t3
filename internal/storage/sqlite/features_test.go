package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func TestStoreDueDatesAndTemporalFilters(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}

	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)
	dueSoon := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)
	dueLate := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	withDue, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "With due date",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityMedium,
		DueDate:   &dueSoon,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create task with due date: %v", err)
	}
	if withDue.DueDate == nil || !withDue.DueDate.Equal(dueSoon) {
		t.Fatalf("expected due date %v, got %v", dueSoon, withDue.DueDate)
	}

	withoutDue, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "No due date",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityLow,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create task without due date: %v", err)
	}

	later, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Far away",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityLow,
		DueDate:   &dueLate,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create far task: %v", err)
	}

	from := dueSoon
	to := dueSoon.AddDate(0, 0, 7)
	tasks, err := store.ListTasks(ctx, domain.TaskFilter{DueFrom: &from, DueTo: &to})
	if err != nil {
		t.Fatalf("list by due range: %v", err)
	}
	if len(tasks) != 1 || tasks[0].ID != withDue.ID {
		t.Fatalf("expected only %s in range, got %+v", withDue.Code, tasks)
	}

	overdueTo := dueSoon.AddDate(0, 0, -1)
	tasks, err = store.ListTasks(ctx, domain.TaskFilter{DueTo: &overdueTo})
	if err != nil {
		t.Fatalf("list overdue: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("expected no overdue tasks, got %d", len(tasks))
	}

	// Overdue filters skip tasks in a terminal status.
	doneOverdue, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Done but late",
		Status:    domain.StatusDone,
		Priority:  domain.PriorityLow,
		DueDate:   &dueSoon,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create done overdue task: %v", err)
	}
	overdueBound := now.AddDate(0, 0, -1)
	tasks, err = store.ListTasks(ctx, domain.TaskFilter{DueTo: &overdueBound, OnlyOpen: true})
	if err != nil {
		t.Fatalf("list open overdue: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("expected no open overdue tasks, got %d", len(tasks))
	}
	if err := store.DeleteTask(ctx, doneOverdue.ID); err != nil {
		t.Fatalf("delete done task: %v", err)
	}

	// Update the due date and clear it.
	withDue.DueDate = nil
	withDue.Title = "No longer due"
	updated, err := store.UpdateTask(ctx, withDue)
	if err != nil {
		t.Fatalf("update task: %v", err)
	}
	if updated.DueDate != nil {
		t.Fatalf("expected cleared due date, got %v", updated.DueDate)
	}

	tasks, err = store.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	if len(tasks) != 3 {
		t.Fatalf("expected 3 tasks, got %d", len(tasks))
	}
	foundLater := false
	for _, task := range tasks {
		if task.ID == later.ID {
			foundLater = task.DueDate != nil && task.DueDate.Equal(dueLate)
		}
		if task.ID == withoutDue.ID && task.DueDate != nil {
			t.Fatalf("expected nil due date for %s", task.Code)
		}
	}
	if !foundLater {
		t.Fatalf("expected %s to keep its due date", later.Code)
	}
}

func TestStoreLabelsLifecycleAndFilter(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	now := time.Date(2026, 12, 14, 9, 0, 0, 0, time.UTC)

	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Labeled task",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityMedium,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	other, err := store.CreateTask(ctx, domain.Task{
		ProjectID: core.ID,
		Title:     "Other task",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityLow,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create other task: %v", err)
	}

	if err := store.SetTaskLabels(ctx, task.ID, []string{"Bug", "backend", "bug"}); err != nil {
		t.Fatalf("set labels: %v", err)
	}
	loaded, err := store.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("get labeled task: %v", err)
	}
	if len(loaded.Labels) != 2 || loaded.Labels[0] != "backend" || loaded.Labels[1] != "bug" {
		t.Fatalf("unexpected labels: %#v", loaded.Labels)
	}

	byLabel, err := store.ListTasks(ctx, domain.TaskFilter{Label: "BUG"})
	if err != nil {
		t.Fatalf("list by label: %v", err)
	}
	if len(byLabel) != 1 || byLabel[0].ID != task.ID || len(byLabel[0].Labels) != 2 {
		t.Fatalf("expected only labeled task with labels attached, got %+v", byLabel)
	}

	all, err := store.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list all: %v", err)
	}
	for _, item := range all {
		if item.ID == other.ID && len(item.Labels) != 0 {
			t.Fatalf("expected no labels on %s, got %#v", item.Code, item.Labels)
		}
	}

	labels, err := store.ListLabels(ctx)
	if err != nil {
		t.Fatalf("list labels: %v", err)
	}
	if len(labels) != 2 {
		t.Fatalf("expected 2 labels, got %d", len(labels))
	}

	if err := store.SetTaskLabels(ctx, task.ID, nil); err != nil {
		t.Fatalf("clear labels: %v", err)
	}
	cleared, err := store.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("get cleared task: %v", err)
	}
	if len(cleared.Labels) != 0 {
		t.Fatalf("expected labels cleared, got %#v", cleared.Labels)
	}

	if err := store.SetTaskLabels(ctx, 99999, []string{"ghost"}); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound, got %v", err)
	}

	if err := store.DeleteLabel(ctx, "bug"); err != nil {
		t.Fatalf("delete label: %v", err)
	}
	if err := store.DeleteLabel(ctx, "bug"); !errors.Is(err, domain.ErrNotFound) {
		t.Fatalf("expected ErrNotFound on second delete, got %v", err)
	}
}

func TestStoreTaskRecurrencePersistence(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	core, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}
	now := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	created, err := store.CreateTask(ctx, domain.Task{
		ProjectID:  core.ID,
		Title:      "Standup prep",
		Status:     domain.StatusTodo,
		Priority:   domain.PriorityMedium,
		Recurrence: "weekdays",
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	if err != nil {
		t.Fatalf("create recurring task: %v", err)
	}
	if created.Recurrence != "weekdays" {
		t.Fatalf("expected weekdays recurrence, got %q", created.Recurrence)
	}

	got, err := store.GetTaskByCode(ctx, created.Code)
	if err != nil || got.Recurrence != "weekdays" {
		t.Fatalf("get recurring task: %+v err=%v", got, err)
	}

	got.Recurrence = "weekly"
	updated, err := store.UpdateTask(ctx, got)
	if err != nil || updated.Recurrence != "weekly" {
		t.Fatalf("update recurring task: %+v err=%v", updated, err)
	}

	ops, err := store.CreateProject(ctx, domain.Project{
		Key:       "OPS",
		Name:      "Operations",
		CreatedAt: now,
	})
	if err != nil {
		t.Fatalf("create OPS project: %v", err)
	}
	moved, err := store.AssignTaskToProject(ctx, updated.ID, ops.ID, now.Add(time.Minute))
	if err != nil {
		t.Fatalf("AssignTaskToProject: %v", err)
	}
	if moved.ProjectID != ops.ID || moved.Code != "OPS-1" {
		t.Fatalf("expected moved to OPS-1, got %+v", moved)
	}
}

func TestStoreFocusSettingsPersistence(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	initial, err := store.GetFocusSettings(ctx)
	if err != nil {
		t.Fatalf("initial get focus settings: %v", err)
	}
	if initial.DailyGoalMinutes != 0 || initial.WeeklyGoalMinutes != 0 || initial.BreakEveryMinutes != 0 {
		t.Fatalf("expected zero defaults, got %+v", initial)
	}

	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	saved, err := store.SaveFocusSettings(ctx, domain.FocusSettings{
		DailyGoalMinutes:  240,
		WeeklyGoalMinutes: 1200,
		BreakEveryMinutes: 50,
		UpdatedAt:         now,
	})
	if err != nil {
		t.Fatalf("save focus settings: %v", err)
	}
	if saved.DailyGoalMinutes != 240 || saved.WeeklyGoalMinutes != 1200 || saved.BreakEveryMinutes != 50 {
		t.Fatalf("unexpected saved settings: %+v", saved)
	}
}
