package service_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func TestTransferServiceJSONAndMarkdownRoundTripAndConflicts(t *testing.T) {
	ctx := context.Background()
	srcStore, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open src store: %v", err)
	}
	t.Cleanup(func() { _ = srcStore.Close() })

	now := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	srcProjSvc := service.NewProjectService(srcStore, service.WithProjectClock(clock))
	srcCycleSvc := service.NewCycleService(srcStore, srcStore, service.WithCycleClock(clock))
	srcTaskSvc := service.NewTaskService(srcStore, srcStore, srcStore, service.WithTaskClock(clock), service.WithCycleRepository(srcStore), service.WithLabelRepository(srcStore))
	srcTimerSvc := service.NewTimerService(srcStore, srcStore, service.WithTimerClock(clock))
	srcChecklistSvc := service.NewChecklistService(srcStore, srcStore, service.WithChecklistClock(clock))
	srcTransfer := service.NewTransferService(srcStore, srcStore, srcStore, srcStore,
		service.WithTransferClock(clock),
		service.WithTransferLabelRepository(srcStore),
		service.WithTransferChecklistRepository(srcStore),
	)

	if _, err := srcProjSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	sprint1, err := srcCycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 1",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create Sprint 1: %v", err)
	}
	dueOPS1 := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	ops1, err := srcTaskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "OPS",
		Title:           "Configure backups",
		Description:     "Nightly snapshots\nAnd off-site sync",
		Status:          domain.StatusInProgress,
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 90,
		CycleID:         &sprint1.ID,
		DueDate:         &dueOPS1,
		Recurrence:      "weekly",
		Labels:          []string{"infra", "backup"},
	})
	if err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}
	if _, err := srcTimerSvc.CreateManualTimeEntry(ctx, ops1.Code, 45*time.Minute, "setup script"); err != nil {
		t.Fatalf("log OPS-1: %v", err)
	}
	step1, err := srcChecklistSvc.Add(ctx, ops1.Code, "Verify disk space")
	if err != nil {
		t.Fatalf("add checklist 1: %v", err)
	}
	if _, err := srcChecklistSvc.Toggle(ctx, step1.ID); err != nil {
		t.Fatalf("toggle checklist 1: %v", err)
	}
	if _, err := srcChecklistSvc.Add(ctx, ops1.Code, "Test restore"); err != nil {
		t.Fatalf("add checklist 2: %v", err)
	}
	if _, err := srcTaskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "CORE",
		Title:      "Write docs",
		Status:     domain.StatusDone,
		Priority:   domain.PriorityMedium,
		NoCycle:    true,
	}); err != nil {
		t.Fatalf("create CORE-1: %v", err)
	}

	// 1. Export JSON & Markdown.
	_, jsonBytes, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatJSON})
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	_, mdBytes, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatMarkdown})
	if err != nil {
		t.Fatalf("export md: %v", err)
	}
	mdStr := string(mdBytes)
	if !strings.Contains(mdStr, "## Project: OPS — Operations") ||
		!strings.Contains(mdStr, "**OPS-1** Configure backups") ||
		!strings.Contains(mdStr, "`[priority:high]`") ||
		!strings.Contains(mdStr, "`[due:2026-12-20]`") ||
		!strings.Contains(mdStr, "`[recur:weekly]`") ||
		!strings.Contains(mdStr, "`[labels:backup,infra]`") ||
		!strings.Contains(mdStr, "  - [x] Verify disk space") ||
		!strings.Contains(mdStr, "  - [ ] Test restore") ||
		!strings.Contains(mdStr, "- [x] **CORE-1** Write docs") {
		t.Fatalf("unexpected exported markdown:\n%s", mdStr)
	}

	// 2. Round-trip JSON import into fresh destination store.
	dstStore, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open dst store: %v", err)
	}
	t.Cleanup(func() { _ = dstStore.Close() })
	dstTransfer := service.NewTransferService(dstStore, dstStore, dstStore, dstStore,
		service.WithTransferClock(clock),
		service.WithTransferChecklistRepository(dstStore),
	)

	res1, err := dstTransfer.Import(ctx, service.ImportInput{
		Format: service.FormatJSON,
		Data:   jsonBytes,
	})
	if err != nil {
		t.Fatalf("import json: %v", err)
	}
	if res1.ProjectsCreated != 1 || res1.CyclesCreated != 1 || res1.TasksCreated != 2 || res1.TimeEntriesCreated != 1 {
		t.Fatalf("unexpected JSON import outcome: %+v", res1)
	}

	gotOPS1, err := dstStore.GetTaskByCode(ctx, "OPS-1")
	if err != nil {
		t.Fatalf("get imported OPS-1: %v", err)
	}
	if gotOPS1.Title != "Configure backups" || !strings.Contains(gotOPS1.Description, "off-site sync") || gotOPS1.EstimateMinutes != 90 || gotOPS1.Priority != domain.PriorityHigh ||
		domain.FormatDueDate(gotOPS1.DueDate) != "2026-12-20" || gotOPS1.Recurrence != "weekly" || len(gotOPS1.Labels) != 2 || gotOPS1.Labels[0] != "backup" || gotOPS1.Labels[1] != "infra" ||
		gotOPS1.Checklist.Total != 2 || gotOPS1.Checklist.Done != 1 {
		t.Fatalf("unexpected imported OPS-1 fields: %+v", gotOPS1)
	}
	dstChecklist, err := dstStore.ListChecklistItems(ctx, gotOPS1.ID)
	if err != nil || len(dstChecklist) != 2 || dstChecklist[0].Title != "Verify disk space" || !dstChecklist[0].Done || dstChecklist[1].Title != "Test restore" || dstChecklist[1].Done {
		t.Fatalf("unexpected imported checklist: %+v err=%v", dstChecklist, err)
	}
	entries, err := dstStore.ListTimeEntriesByTask(ctx, gotOPS1.ID)
	if err != nil || len(entries) != 1 || entries[0].Note != "setup script" {
		t.Fatalf("unexpected imported time entries: %+v err=%v", entries, err)
	}

	// 3. Re-import Markdown idempotently (skip conflicts & no duplicate entries).
	res2, err := dstTransfer.Import(ctx, service.ImportInput{
		Format:     service.FormatMarkdown,
		Data:       mdBytes,
		OnConflict: service.ConflictSkip,
	})
	if err != nil {
		t.Fatalf("re-import md skip: %v", err)
	}
	if res2.TasksCreated != 0 || res2.TasksSkipped != 2 || res2.TimeEntriesCreated != 0 {
		t.Fatalf("expected idempotent skip on MD re-import, got %+v", res2)
	}

	// 4. Import Markdown with freehand checklists + updated existing task via ConflictUpdate & ConflictNew.
	freehandMD := `
## Project: OPS — Operations

- [ ] **OPS-1** Configure backups v2 ` + "`[status:done]` `[priority:urgent]` `[estimate:2h]` `[due:2026-12-25]` `[labels:ops,critical]`" + `
  Updated via Markdown
- [ ] New checklist item from meeting notes
- [x] Finished checklist item
`
	res3, err := dstTransfer.Import(ctx, service.ImportInput{
		Format:     service.FormatMarkdown,
		Data:       []byte(freehandMD),
		OnConflict: service.ConflictUpdate,
	})
	if err != nil {
		t.Fatalf("import freehand md update: %v", err)
	}
	if res3.TasksUpdated != 1 || res3.TasksCreated != 2 {
		t.Fatalf("unexpected freehand MD outcome: %+v", res3)
	}
	updatedOPS1, _ := dstStore.GetTaskByCode(ctx, "OPS-1")
	if updatedOPS1.Title != "Configure backups v2" || updatedOPS1.Status != domain.StatusDone || updatedOPS1.Priority != domain.PriorityUrgent || updatedOPS1.EstimateMinutes != 120 ||
		domain.FormatDueDate(updatedOPS1.DueDate) != "2026-12-25" || len(updatedOPS1.Labels) != 2 || updatedOPS1.Labels[0] != "critical" || updatedOPS1.Labels[1] != "ops" {
		t.Fatalf("unexpected OPS-1 after update conflict: %+v", updatedOPS1)
	}

	// ConflictNew creates a fresh code instead of overwriting OPS-1.
	res4, err := dstTransfer.Import(ctx, service.ImportInput{
		Format:     service.FormatJSON,
		Data:       jsonBytes,
		OnConflict: service.ConflictNew,
	})
	if err != nil {
		t.Fatalf("import ConflictNew: %v", err)
	}
	if res4.TasksCreated != 2 {
		t.Fatalf("expected 2 new tasks created under ConflictNew, got %+v", res4)
	}
}
