package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func TestGoalServiceSettingsAndProgress(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithTaskLocation(loc))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	reportSvc := service.NewReportService(store, service.WithReportClock(clock), service.WithReportLocation(loc))
	goalSvc := service.NewGoalService(store, reportSvc, service.WithGoalClock(clock), service.WithGoalLocation(loc))

	daily := 60
	weekly := 300
	brk := 25
	saved, err := goalSvc.SetGoals(ctx, service.SetGoalsInput{
		DailyGoalMinutes:  &daily,
		WeeklyGoalMinutes: &weekly,
		BreakEveryMinutes: &brk,
	})
	if err != nil {
		t.Fatalf("SetGoals: %v", err)
	}
	if saved.DailyGoalMinutes != 60 || saved.WeeklyGoalMinutes != 300 || saved.BreakEveryMinutes != 25 {
		t.Fatalf("unexpected saved goals: %+v", saved)
	}

	task, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Deep work"})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := timerSvc.CreateManualTimeEntry(ctx, task.Code, 90*time.Minute, "focus block"); err != nil {
		t.Fatalf("log time: %v", err)
	}

	prog, err := goalSvc.Progress(ctx, loc)
	if err != nil {
		t.Fatalf("Progress: %v", err)
	}
	if prog.TodayTracked != 90*time.Minute || prog.WeekTracked != 90*time.Minute {
		t.Fatalf("unexpected tracked durations: %+v", prog)
	}
	if !prog.DailyMet || prog.DailyPercent != 150.0 {
		t.Fatalf("expected daily goal met (150%%), got met=%v pct=%.1f", prog.DailyMet, prog.DailyPercent)
	}
	if prog.WeeklyMet || prog.WeeklyPercent != 30.0 {
		t.Fatalf("expected weekly 30%% not met, got met=%v pct=%.1f", prog.WeeklyMet, prog.WeeklyPercent)
	}
}
