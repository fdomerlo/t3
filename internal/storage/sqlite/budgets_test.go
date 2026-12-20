package sqlite

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func TestTimeBudgetCRUDAndConstraints(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "budgets.db")
	store, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	defer store.Close()

	proj, err := store.CreateProject(ctx, domain.Project{Key: "API", Name: "API"})
	if err != nil {
		t.Fatalf("CreateProject: %v", err)
	}
	cycle, err := store.CreateCycle(ctx, domain.Cycle{
		Name:      "Sprint 1",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Status:    domain.CycleStatusActive,
	})
	if err != nil {
		t.Fatalf("CreateCycle: %v", err)
	}

	// Empty scope must fail.
	if _, err := store.UpsertBudget(ctx, domain.TimeBudget{TargetMinutes: 60}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for empty scope, got %v", err)
	}
	// Negative target must fail.
	if _, err := store.UpsertBudget(ctx, domain.TimeBudget{ProjectID: &proj.ID, TargetMinutes: -10}); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for negative target, got %v", err)
	}

	// Missing FK must return ErrProjectNotFound / ErrCycleNotFound.
	badID := int64(9999)
	if _, err := store.UpsertBudget(ctx, domain.TimeBudget{ProjectID: &badID, TargetMinutes: 60}); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}
	if _, err := store.UpsertBudget(ctx, domain.TimeBudget{CycleID: &badID, TargetMinutes: 60}); !errors.Is(err, domain.ErrCycleNotFound) {
		t.Fatalf("expected ErrCycleNotFound, got %v", err)
	}

	// Upsert project, cycle, and project+cycle budgets.
	t1 := time.Date(2026, 12, 2, 10, 0, 0, 0, time.UTC)
	bp, err := store.UpsertBudget(ctx, domain.TimeBudget{ProjectID: &proj.ID, TargetMinutes: 300, UpdatedAt: t1})
	if err != nil {
		t.Fatalf("UpsertBudget project: %v", err)
	}
	if bp.SyncID == "" || bp.TargetMinutes != 300 {
		t.Fatalf("unexpected project budget: %+v", bp)
	}

	// Updating preserves sync_id and updates target.
	t2 := t1.Add(time.Hour)
	bp2, err := store.UpsertBudget(ctx, domain.TimeBudget{ProjectID: &proj.ID, TargetMinutes: 420, UpdatedAt: t2})
	if err != nil {
		t.Fatalf("UpsertBudget project update: %v", err)
	}
	if bp2.ID != bp.ID || bp2.SyncID != bp.SyncID || bp2.TargetMinutes != 420 {
		t.Fatalf("expected updated budget preserving sync_id, got %+v (prev %+v)", bp2, bp)
	}

	bc, err := store.UpsertBudget(ctx, domain.TimeBudget{CycleID: &cycle.ID, TargetMinutes: 900, UpdatedAt: t1})
	if err != nil {
		t.Fatalf("UpsertBudget cycle: %v", err)
	}
	bpc, err := store.UpsertBudget(ctx, domain.TimeBudget{ProjectID: &proj.ID, CycleID: &cycle.ID, TargetMinutes: 180, UpdatedAt: t1})
	if err != nil {
		t.Fatalf("UpsertBudget project+cycle: %v", err)
	}

	list, err := store.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets: %v", err)
	}
	if len(list) != 3 {
		t.Fatalf("expected 3 budgets, got %d", len(list))
	}

	got, err := store.GetBudgetByScope(ctx, &proj.ID, &cycle.ID)
	if err != nil {
		t.Fatalf("GetBudgetByScope: %v", err)
	}
	if got.ID != bpc.ID || got.TargetMinutes != 180 {
		t.Fatalf("unexpected fetched budget: %+v", got)
	}

	// Delete cycle budget.
	if err := store.DeleteBudgetByScope(ctx, nil, &cycle.ID); err != nil {
		t.Fatalf("DeleteBudgetByScope: %v", err)
	}
	if _, err := store.GetBudgetByScope(ctx, nil, &cycle.ID); !errors.Is(err, domain.ErrBudgetNotFound) {
		t.Fatalf("expected ErrBudgetNotFound after delete, got %v", err)
	}
	if err := store.DeleteBudgetByScope(ctx, nil, &bc.ID); !errors.Is(err, domain.ErrBudgetNotFound) {
		t.Fatalf("expected ErrBudgetNotFound deleting missing budget, got %v", err)
	}

	// Deleting project cascades its budgets.
	if err := store.DeleteProject(ctx, proj.ID); err != nil {
		t.Fatalf("DeleteProject: %v", err)
	}
	list, err = store.ListBudgets(ctx)
	if err != nil {
		t.Fatalf("ListBudgets after cascade: %v", err)
	}
	if len(list) != 0 {
		t.Fatalf("expected 0 budgets after project cascade delete, got %d", len(list))
	}

	// Integrity check + idempotent reopen.
	if err := store.Close(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	reopened, err := Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("reopen: %v", err)
	}
	defer reopened.Close()

	var integrity string
	if err := reopened.DB().QueryRowContext(ctx, `PRAGMA integrity_check`).Scan(&integrity); err != nil {
		t.Fatalf("integrity_check: %v", err)
	}
	if integrity != "ok" {
		t.Fatalf("integrity_check = %q, want ok", integrity)
	}
}
