package service_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestBuildAndEncodeWorkReportMarkdownAndJSON(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	loc := time.FixedZone("ART", -3*3600)
	now := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC) // Monday 12:00 ART
	clock := func() time.Time { return now }

	projSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock), service.WithCycleLocation(loc))
	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store), service.WithLabelRepository(store), service.WithTaskLocation(loc))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	reportSvc := service.NewReportService(store, service.WithReportClock(clock), service.WithReportLocation(loc))
	budgetSvc := service.NewBudgetService(store, store, store, store, store, service.WithBudgetClock(clock), service.WithBudgetLocation(loc))

	if _, err := projSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create project OPS: %v", err)
	}
	cycle, err := cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 10",
		StartDate: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}

	doneTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "OPS",
		Title:           "Deploy API gateway",
		EstimateMinutes: 60,
		CycleID:         &cycle.ID,
		Labels:          []string{"infra"},
	})
	if err != nil {
		t.Fatalf("create done task: %v", err)
	}
	if _, err := timerSvc.CreateManualTimeEntry(ctx, doneTask.Code, 45*time.Minute, "deploy"); err != nil {
		t.Fatalf("log time on done task: %v", err)
	}
	if _, err := taskSvc.CompleteTask(ctx, doneTask.Code); err != nil {
		t.Fatalf("complete task: %v", err)
	}

	inProgTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "OPS",
		Title:           "Tune alerts",
		Status:          domain.StatusInProgress,
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 90,
		CycleID:         &cycle.ID,
	})
	if err != nil {
		t.Fatalf("create in_progress task: %v", err)
	}
	if _, err := timerSvc.CreateManualTimeEntry(ctx, inProgTask.Code, 30*time.Minute, "rules"); err != nil {
		t.Fatalf("log time on in_progress task: %v", err)
	}

	todoTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Write runbook",
		Status:          domain.StatusTodo,
		Priority:        domain.PriorityMedium,
		EstimateMinutes: 30,
		NoCycle:         true,
	})
	if err != nil {
		t.Fatalf("create todo task: %v", err)
	}
	canceledTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "OPS",
		Title:      "Canceled cleanup",
		Status:     domain.StatusCanceled,
		CycleID:    &cycle.ID,
	})
	if err != nil {
		t.Fatalf("create canceled task: %v", err)
	}

	if _, err := budgetSvc.Set(ctx, service.SetBudgetInput{
		ProjectKey:    "OPS",
		TargetMinutes: 60,
	}); err != nil {
		t.Fatalf("set OPS budget: %v", err)
	}
	if _, err := budgetSvc.Set(ctx, service.SetBudgetInput{
		CycleID:       &cycle.ID,
		TargetMinutes: 180,
	}); err != nil {
		t.Fatalf("set cycle budget: %v", err)
	}

	deps := service.WorkReportDeps{
		Report:   reportSvc,
		Tasks:    taskSvc,
		Timers:   timerSvc,
		Projects: projSvc,
		Cycles:   cycleSvc,
		Budget:   budgetSvc,
		Now:      clock,
	}

	// Unscoped week report includes completed, pending (in_progress + todo, excluding canceled), times, and all budgets.
	wr, err := service.BuildWorkReport(ctx, deps, service.ReportInput{
		Period:   service.PeriodWeek,
		Location: loc,
	})
	if err != nil {
		t.Fatalf("BuildWorkReport: %v", err)
	}
	if wr.Report.TotalDuration != 75*time.Minute {
		t.Fatalf("total duration = %v, want 1h15m", wr.Report.TotalDuration)
	}
	if len(wr.Report.CompletedTasks) != 1 || wr.Report.CompletedTasks[0].Code != doneTask.Code {
		t.Fatalf("unexpected completed tasks: %+v", wr.Report.CompletedTasks)
	}
	if len(wr.PendingTasks) != 2 {
		t.Fatalf("expected 2 pending tasks (excluding done/canceled), got %+v", wr.PendingTasks)
	}
	if wr.PendingTasks[0].Task.Code != inProgTask.Code || wr.PendingTasks[0].Tracked != 30*time.Minute {
		t.Fatalf("expected in_progress task first with 30m tracked, got %+v", wr.PendingTasks[0])
	}
	if wr.PendingTasks[1].Task.Code != todoTask.Code {
		t.Fatalf("expected todo task second, got %+v", wr.PendingTasks[1])
	}
	if len(wr.Budgets) != 2 {
		t.Fatalf("expected 2 configured budgets, got %d", len(wr.Budgets))
	}

	// Verify Markdown rendering contains every section and key item.
	mdBytes, err := service.EncodeWorkReport(wr, service.FormatMarkdown)
	if err != nil {
		t.Fatalf("EncodeWorkReport md: %v", err)
	}
	md := string(mdBytes)
	for _, want := range []string{
		"# Informe de trabajo (week)",
		"## Resumen",
		"01:15:00",
		"## Presupuestos y burn-down",
		"EXCEDIDO",
		"project:OPS",
		"cycle:Sprint 10",
		"### Burn-down: cycle:Sprint 10",
		"## Tiempos registrados",
		"## Tareas completadas (1)",
		doneTask.Code,
		"## Tareas por hacer / pendientes (2)",
		inProgTask.Code,
		todoTask.Code,
	} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected markdown to contain %q:\n%s", want, md)
		}
	}
	if strings.Contains(md, canceledTask.Code) {
		t.Fatalf("canceled task %s should not appear in pending tasks:\n%s", canceledTask.Code, md)
	}

	// Verify JSON rendering schema and values.
	jsonBytes, err := service.EncodeWorkReport(wr, service.FormatJSON)
	if err != nil {
		t.Fatalf("EncodeWorkReport json: %v", err)
	}
	var parsed service.WorkReportJSON
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		t.Fatalf("unmarshal work report json: %v\n%s", err, string(jsonBytes))
	}
	if parsed.Summary.TotalSeconds != 4500 || parsed.Summary.CompletedCount != 1 || parsed.Summary.PendingCount != 2 {
		t.Fatalf("unexpected summary: %+v", parsed.Summary)
	}
	if parsed.Summary.InProgressCount != 1 || parsed.Summary.TodoCount != 1 || parsed.Summary.BudgetCount != 2 {
		t.Fatalf("unexpected breakdown counters: %+v", parsed.Summary)
	}

	// Scoped report (OPS + Sprint 10) filters pending tasks and budget.
	scopedWR, err := service.BuildWorkReport(ctx, deps, service.ReportInput{
		Period:     service.PeriodWeek,
		ProjectKey: "OPS",
		CycleID:    &cycle.ID,
		Location:   loc,
	})
	if err != nil {
		t.Fatalf("BuildWorkReport scoped: %v", err)
	}
	if len(scopedWR.PendingTasks) != 1 || scopedWR.PendingTasks[0].Task.Code != inProgTask.Code {
		t.Fatalf("expected only OPS/Sprint10 pending task, got %+v", scopedWR.PendingTasks)
	}
	if !strings.Contains(scopedWR.ScopeLabel, "OPS") || !strings.Contains(scopedWR.ScopeLabel, "Sprint 10") {
		t.Fatalf("unexpected scope label: %q", scopedWR.ScopeLabel)
	}
	if len(scopedWR.Budgets) != 1 || scopedWR.Budgets[0].ScopeLabel != "project:OPS + cycle:Sprint 10" {
		t.Fatalf("unexpected scoped budgets: %+v", scopedWR.Budgets)
	}
}
