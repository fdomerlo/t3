package service_test

import (
	"context"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func TestReportServiceTimezoneOverlapFiltersAndCompliance(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	// Argentina (UTC-3) to test midnight boundary between local time and UTC storage.
	loc := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC) // 2026-12-14 12:00:00 -03:00
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store))
	projectSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock))
	reportSvc := service.NewReportService(store, service.WithReportClock(clock), service.WithReportLocation(loc))

	if _, err := projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	c1, err := cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint 1", Active: true})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}

	coreTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "API endpoints",
		Status:          domain.StatusTodo,
		EstimateMinutes: 120,
	})
	if err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	opsTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "OPS",
		Title:           "Terraform setup",
		EstimateMinutes: 60,
		NoCycle:         true,
	})
	if err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}

	// Entry 1 on INBOX-1 crosses local midnight (2026-12-13 23:00 -03:00 .. 2026-12-14 01:00 -03:00).
	// Stored in UTC as 2026-12-14T02:00:00Z .. 2026-12-14T04:00:00Z (2h total: 1h yesterday, 1h today).
	if _, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    coreTask.ID,
		StartedAt: time.Date(2026, 12, 14, 2, 0, 0, 0, time.UTC),
		EndedAt:   ptrTime(time.Date(2026, 12, 14, 4, 0, 0, 0, time.UTC)),
		Note:      "midnight span",
	}); err != nil {
		t.Fatalf("create entry 1: %v", err)
	}

	// Entry 2 on OPS-1 today local (2026-12-14 10:00 -03:00 .. 10:30 -03:00 -> 13:00Z..13:30Z, 30m).
	if _, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    opsTask.ID,
		StartedAt: time.Date(2026, 12, 14, 13, 0, 0, 0, time.UTC),
		EndedAt:   ptrTime(time.Date(2026, 12, 14, 13, 30, 0, 0, time.UTC)),
		Note:      "morning ops",
	}); err != nil {
		t.Fatalf("create entry 2: %v", err)
	}

	// Complete INBOX-1 today (15:00Z = 12:00 local).
	if _, err := taskSvc.CompleteTask(ctx, coreTask.Code); err != nil {
		t.Fatalf("complete INBOX-1: %v", err)
	}

	// Active timer on OPS-1 started 15m before `now` (14:45Z .. 15:00Z = 15m).
	if _, err := store.StartTimer(ctx, opsTask.ID, "active work", now.Add(-15*time.Minute)); err != nil {
		t.Fatalf("start active timer: %v", err)
	}

	// Today report: INBOX-1 = 1h (50.0% of 120m), OPS-1 = 45m (75.0% of 60m), Total = 1h45m, Completed = 1.
	todayRep, err := reportSvc.Generate(ctx, service.ReportInput{Period: service.PeriodToday})
	if err != nil {
		t.Fatalf("generate today report: %v", err)
	}
	if todayRep.TotalDuration != 105*time.Minute {
		t.Fatalf("today total = %v, want 1h45m", todayRep.TotalDuration)
	}
	if len(todayRep.CompletedTasks) != 1 || todayRep.CompletedTasks[0].Code != "INBOX-1" {
		t.Fatalf("unexpected completed tasks today: %+v", todayRep.CompletedTasks)
	}
	if len(todayRep.ByProject) != 2 {
		t.Fatalf("expected 2 projects in today report, got %d", len(todayRep.ByProject))
	}
	if len(todayRep.ByTask) != 2 {
		t.Fatalf("expected 2 tasks in today report, got %d", len(todayRep.ByTask))
	}
	// Sorted by duration desc: INBOX-1 (60m), OPS-1 (45m).
	if todayRep.ByTask[0].Task.Code != "INBOX-1" || todayRep.ByTask[0].CompliancePercent != 50.0 {
		t.Fatalf("unexpected INBOX-1 task report item: %+v", todayRep.ByTask[0])
	}
	if todayRep.ByTask[1].Task.Code != "OPS-1" || todayRep.ByTask[1].CompliancePercent != 75.0 {
		t.Fatalf("unexpected OPS-1 task report item: %+v", todayRep.ByTask[1])
	}

	// Yesterday report: only the 1h slice before local midnight (02:00Z..03:00Z).
	yestRep, err := reportSvc.Generate(ctx, service.ReportInput{Period: service.PeriodYesterday})
	if err != nil {
		t.Fatalf("generate yesterday report: %v", err)
	}
	if yestRep.TotalDuration != time.Hour {
		t.Fatalf("yesterday total = %v, want 1h", yestRep.TotalDuration)
	}
	if len(yestRep.CompletedTasks) != 0 {
		t.Fatalf("expected 0 completed tasks yesterday, got %d", len(yestRep.CompletedTasks))
	}

	// Week report (2026-12-14 is Monday, so ISO week starts 2026-12-14 00:00 ART): 1h on Monday.
	weekCycleRep, err := reportSvc.Generate(ctx, service.ReportInput{
		Period:  service.PeriodWeek,
		CycleID: &c1.ID,
	})
	if err != nil {
		t.Fatalf("generate week cycle report: %v", err)
	}
	if weekCycleRep.TotalDuration != time.Hour {
		t.Fatalf("week cycle total = %v, want 1h", weekCycleRep.TotalDuration)
	}

	// Custom --from 2026-12-13 --to 2026-12-14 + cycle filter captures both 1h slices (2h total).
	spanCycleRep, err := reportSvc.Generate(ctx, service.ReportInput{
		From:    "2026-12-13",
		To:      "2026-12-14",
		CycleID: &c1.ID,
	})
	if err != nil {
		t.Fatalf("generate span cycle report: %v", err)
	}
	if spanCycleRep.TotalDuration != 2*time.Hour {
		t.Fatalf("span cycle total = %v, want 2h", spanCycleRep.TotalDuration)
	}

	// Custom --from / --to + project filter.
	customRep, err := reportSvc.Generate(ctx, service.ReportInput{
		From:       "2026-12-14",
		To:         "2026-12-14",
		ProjectKey: "ops",
	})
	if err != nil {
		t.Fatalf("generate custom OPS report: %v", err)
	}
	if customRep.TotalDuration != 45*time.Minute || len(customRep.ByProject) != 1 || customRep.ByProject[0].ProjectKey != "OPS" {
		t.Fatalf("unexpected custom OPS report: %+v", customRep)
	}
}

func ptrTime(t time.Time) *time.Time {
	return &t
}
