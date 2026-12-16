package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func TestReviewServiceGetDailyReviewAndCloseDay(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC) // 12:00 local
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	reportSvc := service.NewReportService(store, service.WithReportClock(clock), service.WithReportLocation(loc))
	reviewSvc := service.NewReviewService(reportSvc, store, store, store, service.WithReviewClock(clock), service.WithReviewLocation(loc))

	// Create 4 tasks across statuses.
	t1, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Active timer task", Status: domain.StatusTodo, Priority: domain.PriorityHigh})
	if err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	t2, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Defer to backlog", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}
	t3, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Finish at EOD", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create INBOX-3: %v", err)
	}
	t4, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Already done today", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create INBOX-4: %v", err)
	}

	if _, err := timerSvc.CreateManualTimeEntry(ctx, t4.Code, 30*time.Minute, "finished"); err != nil {
		t.Fatalf("log INBOX-4: %v", err)
	}
	if _, err := taskSvc.CompleteTask(ctx, t4.Code); err != nil {
		t.Fatalf("complete INBOX-4: %v", err)
	}

	// Start timer on INBOX-1 -> transitions to in_progress. Advance 20m.
	if _, err := timerSvc.StartTimer(ctx, t1.Code, "deep work"); err != nil {
		t.Fatalf("start timer INBOX-1: %v", err)
	}
	now = now.Add(20 * time.Minute)

	rev, err := reviewSvc.GetDailyReview(ctx, service.DailyReviewInput{Location: loc})
	if err != nil {
		t.Fatalf("get daily review: %v", err)
	}
	if rev.Report.TotalDuration != 50*time.Minute {
		t.Fatalf("expected 50m total duration, got %v", rev.Report.TotalDuration)
	}
	if len(rev.Report.CompletedTasks) != 1 || rev.Report.CompletedTasks[0].Code != t4.Code {
		t.Fatalf("expected 1 completed task INBOX-4, got %+v", rev.Report.CompletedTasks)
	}
	if !rev.ActiveTimer.Active || rev.ActiveTimer.Task.Code != t1.Code {
		t.Fatalf("expected active timer on INBOX-1, got %+v", rev.ActiveTimer)
	}
	if len(rev.PendingTasks) != 3 || rev.PendingTasks[0].Task.Code != t1.Code {
		t.Fatalf("expected 3 pending tasks with INBOX-1 (in_progress) first, got %+v", rev.PendingTasks)
	}

	// Close day: INBOX-2 -> backlog, INBOX-3 -> done, remaining (INBOX-1) carried over, stop active timer.
	outcome, err := reviewSvc.CloseDay(ctx, service.CloseDayInput{
		Decisions: []service.TaskCloseDecision{
			{Ref: t2.Code, Action: service.ActionBacklog},
			{Ref: t3.Code, Action: service.ActionDone},
		},
		CarryAllPending: true,
		StopActiveTimer: true,
		Location:        loc,
	})
	if err != nil {
		t.Fatalf("close day: %v", err)
	}
	if outcome.StoppedTimerTask == nil || outcome.StoppedTimerTask.Code != t1.Code {
		t.Fatalf("expected active timer on INBOX-1 stopped, got %+v", outcome.StoppedTimerTask)
	}
	if len(outcome.CarriedOver) != 1 || outcome.CarriedOver[0].Code != t1.Code || outcome.CarriedOver[0].Status != domain.StatusTodo {
		t.Fatalf("expected INBOX-1 carried over to todo, got %+v", outcome.CarriedOver)
	}
	if len(outcome.MovedToBacklog) != 1 || outcome.MovedToBacklog[0].Code != t2.Code || outcome.MovedToBacklog[0].Status != domain.StatusBacklog {
		t.Fatalf("expected INBOX-2 moved to backlog, got %+v", outcome.MovedToBacklog)
	}
	if len(outcome.Completed) != 1 || outcome.Completed[0].Code != t3.Code || outcome.Completed[0].Status != domain.StatusDone {
		t.Fatalf("expected INBOX-3 completed, got %+v", outcome.Completed)
	}
	if outcome.PostCloseSummary.ActiveTimer.Active {
		t.Fatalf("expected no active timer after CloseDay")
	}
	if len(outcome.PostCloseSummary.PendingTasks) != 1 || outcome.PostCloseSummary.PendingTasks[0].Task.Code != t1.Code {
		t.Fatalf("expected only carried-over INBOX-1 pending after CloseDay, got %+v", outcome.PostCloseSummary.PendingTasks)
	}
	if len(outcome.PostCloseSummary.Report.CompletedTasks) != 2 {
		t.Fatalf("expected 2 completed tasks after CloseDay, got %d", len(outcome.PostCloseSummary.Report.CompletedTasks))
	}
}
