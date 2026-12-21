package service

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
)

func TestBudgetServiceSummaryAndBurnDown(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "budget.db"))
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 3, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	svc := NewBudgetService(store, store, store, store, store, WithBudgetClock(clock), WithBudgetLocation(time.UTC))

	proj, err := store.CreateProject(ctx, domain.Project{Key: "CORE", Name: "Core"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	cycle, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Sprint 10",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusActive,
	})
	if err != nil {
		t.Fatalf("CreateCycle: %v", err)
	}

	// Task 1: estimated 120m, tracked 60m on day 1.
	t1, err := store.CreateTask(ctx, domain.Task{
		ProjectID:       proj.ID,
		CycleID:         &cycle.ID,
		Title:           "API schema",
		Status:          domain.StatusDone,
		EstimateMinutes: 120,
		CreatedAt:       now,
		UpdatedAt:       now,
	})
	if err != nil {
		t.Fatalf("CreateTask t1: %v", err)
	}
	d1End := time.Date(2026, 12, 1, 11, 0, 0, 0, time.UTC)
	if _, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    t1.ID,
		StartedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		EndedAt:   &d1End,
	}); err != nil {
		t.Fatalf("CreateManualTimeEntry d1: %v", err)
	}

	// Task 2: unestimated, tracked 30m on day 3 (still open).
	t2, err := store.CreateTask(ctx, domain.Task{
		ProjectID: proj.ID,
		CycleID:   &cycle.ID,
		Title:     "Docs",
		Status:    domain.StatusInProgress,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("CreateTask t2: %v", err)
	}
	d3End := time.Date(2026, 12, 3, 10, 30, 0, 0, time.UTC)
	if _, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    t2.ID,
		StartedAt: time.Date(2026, 12, 3, 10, 0, 0, 0, time.UTC),
		EndedAt:   &d3End,
	}); err != nil {
		t.Fatalf("CreateManualTimeEntry d3: %v", err)
	}

	// Task 3: canceled, estimate should be excluded.
	if _, err := store.CreateTask(ctx, domain.Task{
		ProjectID:       proj.ID,
		CycleID:         &cycle.ID,
		Title:           "Dropped",
		Status:          domain.StatusCanceled,
		EstimateMinutes: 999,
		CreatedAt:       now,
		UpdatedAt:       now,
	}); err != nil {
		t.Fatalf("CreateTask t3: %v", err)
	}

	// 1. Without explicit target, falls back to estimate baseline for burn-down.
	sum, err := svc.Summary(ctx, BudgetScopeInput{CycleID: &cycle.ID}, time.UTC)
	if err != nil {
		t.Fatalf("Summary no target: %v", err)
	}
	if sum.HasTarget {
		t.Fatalf("expected HasTarget=false")
	}
	if sum.EstimatedMinutes != 120 || sum.TaskCount != 2 || sum.EstimatedTaskCount != 1 || sum.UnestimatedTaskCount != 1 || sum.CompletedTaskCount != 1 {
		t.Fatalf("unexpected task stats: %+v", sum)
	}
	if sum.Tracked != 90*time.Minute {
		t.Fatalf("expected 90m tracked, got %v", sum.Tracked)
	}
	if sum.BurnDownSource != "estimate" || len(sum.BurnDown) != 5 {
		t.Fatalf("unexpected burn-down: source=%q len=%d", sum.BurnDownSource, len(sum.BurnDown))
	}
	if sum.BurnDown[0].IdealMinutes != 120 || sum.BurnDown[4].IdealMinutes != 0 {
		t.Fatalf("unexpected ideal endpoints: %+v .. %+v", sum.BurnDown[0], sum.BurnDown[4])
	}
	if sum.BurnDown[0].RemainingMinutes == nil || *sum.BurnDown[0].RemainingMinutes != 60 {
		t.Fatalf("expected day 1 remaining 60m, got %+v", sum.BurnDown[0])
	}
	if sum.BurnDown[2].RemainingMinutes == nil || *sum.BurnDown[2].RemainingMinutes != 30 {
		t.Fatalf("expected day 3 remaining 30m, got %+v", sum.BurnDown[2])
	}
	if !sum.BurnDown[3].IsFuture || sum.BurnDown[3].RemainingMinutes != nil {
		t.Fatalf("expected day 4 future with nil remaining, got %+v", sum.BurnDown[3])
	}

	// 2. With explicit target smaller than tracked -> OverBudget.
	sum, err = svc.Set(ctx, SetBudgetInput{CycleID: &cycle.ID, TargetMinutes: 60})
	if err != nil {
		t.Fatalf("Set over-budget: %v", err)
	}
	if !sum.HasTarget || !sum.OverBudget || sum.PercentUsed != 150 || sum.Remaining != -30*time.Minute {
		t.Fatalf("unexpected over-budget summary: %+v", sum)
	}
	if sum.BurnDownSource != "target" || sum.BurnDownBaselineMin != 60 {
		t.Fatalf("expected burn-down to use target baseline 60m, got %+v", sum)
	}
	if sum.BurnDown[2].RemainingMinutes == nil || *sum.BurnDown[2].RemainingMinutes != -30 {
		t.Fatalf("expected negative remaining -30 on over-budget day 3, got %+v", sum.BurnDown[2])
	}

	// 3. Project budget shows in List.
	if _, err := svc.Set(ctx, SetBudgetInput{ProjectKey: "CORE", TargetMinutes: 600}); err != nil {
		t.Fatalf("Set project budget: %v", err)
	}
	list, err := svc.List(ctx, time.UTC)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("expected 2 budgets, got %d", len(list))
	}

	// 4. Setting 0 clears budget.
	cleared, err := svc.Set(ctx, SetBudgetInput{ProjectKey: "CORE", TargetMinutes: 0})
	if err != nil {
		t.Fatalf("Set 0 clear: %v", err)
	}
	if cleared.HasTarget {
		t.Fatalf("expected cleared budget HasTarget=false")
	}

	// 5. Closed cycle has no future days once past EndDate.
	if _, err := store.UpdateCycleStatus(ctx, cycle.ID, domain.CycleStatusClosed); err != nil {
		t.Fatalf("UpdateCycleStatus: %v", err)
	}
	now = time.Date(2026, 12, 10, 12, 0, 0, 0, time.UTC)
	closedSum, err := svc.Summary(ctx, BudgetScopeInput{CycleID: &cycle.ID}, time.UTC)
	if err != nil {
		t.Fatalf("Summary closed cycle: %v", err)
	}
	for _, pt := range closedSum.BurnDown {
		if pt.IsFuture || pt.RemainingMinutes == nil {
			t.Fatalf("expected no future days after cycle ended, got %+v", pt)
		}
	}

	// 6. Transfer round-trip preserves budgets.
	transfer := NewTransferService(store, store, store, store, WithTransferClock(clock))
	_, data, err := transfer.Export(ctx, ExportInput{Format: FormatJSON})
	if err != nil {
		t.Fatalf("Export: %v", err)
	}
	store2, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "budget-import.db"))
	if err != nil {
		t.Fatalf("Open store2: %v", err)
	}
	defer store2.Close()
	transfer2 := NewTransferService(store2, store2, store2, store2, WithTransferClock(clock))
	if _, err := transfer2.Import(ctx, ImportInput{Format: FormatJSON, Data: data}); err != nil {
		t.Fatalf("Import: %v", err)
	}
	importedBudgets, err := store2.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets store2: %v", err)
	}
	if len(importedBudgets) != 1 || importedBudgets[0].TargetMinutes != 60 {
		t.Fatalf("expected 1 imported budget of 60m, got %+v", importedBudgets)
	}
}

func TestBudgetBurnDownDSTClosedCycleAndCanceledTasks(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	ny, err := time.LoadLocation("America/New_York")
	if err != nil {
		t.Skipf("timezone America/New_York unavailable: %v", err)
	}
	// Cycle crosses spring-forward DST (2026-03-08 in America/New_York): 2026-03-07..2026-03-10 = 4 calendar days.
	cycle, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "DST Sprint",
		StartDate: time.Date(2026, 3, 7, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 3, 10, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusClosed,
	})
	if err != nil {
		t.Fatalf("CreateCycle: %v", err)
	}
	inbox, _ := store.GetProjectByKey(ctx, "INBOX")
	canceled, err := store.CreateTask(ctx, domain.Task{
		ProjectID:       inbox.ID,
		CycleID:         &cycle.ID,
		Title:           "Canceled work",
		Status:          domain.StatusCanceled,
		EstimateMinutes: 60,
	})
	if err != nil {
		t.Fatalf("create canceled task: %v", err)
	}
	end := time.Date(2026, 3, 7, 15, 0, 0, 0, time.UTC)
	if _, err := store.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    canceled.ID,
		StartedAt: end.Add(-30 * time.Minute),
		EndedAt:   &end,
	}); err != nil {
		t.Fatalf("log canceled entry: %v", err)
	}

	now := time.Date(2026, 3, 8, 12, 0, 0, 0, time.UTC)
	svc := NewBudgetService(store, store, store, store, store, WithBudgetClock(func() time.Time { return now }), WithBudgetLocation(ny))
	if _, err := svc.Set(ctx, SetBudgetInput{CycleID: &cycle.ID, TargetMinutes: 120}); err != nil {
		t.Fatalf("Set budget: %v", err)
	}
	sum, err := svc.Summary(ctx, BudgetScopeInput{CycleID: &cycle.ID}, ny)
	if err != nil {
		t.Fatalf("Summary: %v", err)
	}
	if len(sum.BurnDown) != 4 {
		t.Fatalf("expected 4 calendar days across DST, got %d: %+v", len(sum.BurnDown), sum.BurnDown)
	}
	for _, pt := range sum.BurnDown {
		if pt.IsFuture || pt.RemainingMinutes == nil {
			t.Fatalf("closed cycle should have no future points, got %+v", pt)
		}
	}
	if sum.Tracked != 0 {
		t.Fatalf("expected canceled task time excluded from budget tracked, got %v", sum.Tracked)
	}
}
