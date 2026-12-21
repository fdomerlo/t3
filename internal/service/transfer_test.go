package service_test

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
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
		ProjectKey: "INBOX",
		Title:      "Write docs",
		Status:     domain.StatusDone,
		Priority:   domain.PriorityMedium,
		NoCycle:    true,
	}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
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
		!strings.Contains(mdStr, "- [x] **INBOX-1** Write docs") {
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

func TestTransferServiceGlobalLabelsV2AndV1Compat(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	srcStore, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	t.Cleanup(func() { _ = srcStore.Close() })

	srcTasks := service.NewTaskService(srcStore, srcStore, srcStore,
		service.WithTaskClock(clock),
		service.WithCycleRepository(srcStore),
		service.WithLabelRepository(srcStore),
		service.WithTaskChecklistRepository(srcStore),
	)
	srcChecklists := service.NewChecklistService(srcStore, srcStore, service.WithChecklistClock(clock))
	srcTransfer := service.NewTransferService(srcStore, srcStore, srcStore, srcStore,
		service.WithTransferClock(clock),
		service.WithTransferLabelRepository(srcStore),
		service.WithTransferChecklistRepository(srcStore),
	)

	// Create an unused global label and a recurring task with checklist + due date.
	if _, err := srcStore.GetOrCreateLabel(ctx, "orphaned-tag"); err != nil {
		t.Fatalf("create unused label: %v", err)
	}
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	task, err := srcTasks.CreateTask(ctx, service.CreateTaskInput{
		Title:      "Weekly audit",
		DueDate:    &due,
		Recurrence: "weekly",
		Labels:     []string{"ops"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := srcChecklists.Add(ctx, task.Code, "Verify logs"); err != nil {
		t.Fatalf("add checklist: %v", err)
	}

	bundle, rawJSON, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatJSON})
	if err != nil {
		t.Fatalf("export v2: %v", err)
	}
	if bundle.Version != 2 {
		t.Fatalf("expected bundle version 2, got %d", bundle.Version)
	}
	if len(bundle.Labels) != 2 || bundle.Labels[0] != "ops" || bundle.Labels[1] != "orphaned-tag" {
		t.Fatalf("expected global labels [ops orphaned-tag], got %v", bundle.Labels)
	}

	// Import into clean destination and verify unused label, recurrence and checklist are preserved.
	dstStore, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	t.Cleanup(func() { _ = dstStore.Close() })
	dstTransfer := service.NewTransferService(dstStore, dstStore, dstStore, dstStore,
		service.WithTransferClock(clock),
		service.WithTransferLabelRepository(dstStore),
		service.WithTransferChecklistRepository(dstStore),
	)
	if _, err := dstTransfer.Import(ctx, service.ImportInput{
		Format:     service.FormatJSON,
		Data:       rawJSON,
		OnConflict: service.ConflictSkip,
	}); err != nil {
		t.Fatalf("import v2: %v", err)
	}
	gotLabels, err := dstStore.ListLabels(ctx)
	if err != nil || len(gotLabels) != 2 || gotLabels[0].Name != "ops" || gotLabels[1].Name != "orphaned-tag" {
		t.Fatalf("expected unused global label preserved, got %+v err=%v", gotLabels, err)
	}
	gotTask, err := dstStore.GetTaskByCode(ctx, task.Code)
	if err != nil || gotTask.Recurrence != "weekly" || gotTask.Checklist.Total != 1 {
		t.Fatalf("expected recurrence and checklist preserved, got %+v err=%v", gotTask, err)
	}

	// Verify backward compatibility with Version 1 JSON bundle (no top-level labels field).
	v1Raw := []byte(`{
  "version": 1,
  "exported_at": "2026-12-16T10:00:00Z",
  "projects": [{"key": "CORE", "name": "Default", "created_at": "2026-12-16T09:00:00Z"}],
  "cycles": [],
  "tasks": [{
    "code": "CORE-2",
    "project_key": "CORE",
    "title": "Legacy v1 task",
    "status": "todo",
    "priority": 2,
    "estimate_minutes": 15,
    "created_at": "2026-12-16T09:00:00Z",
    "updated_at": "2026-12-16T09:00:00Z"
  }],
  "time_entries": []
}`)
	v1Res, err := dstTransfer.Import(ctx, service.ImportInput{
		Format:     service.FormatJSON,
		Data:       v1Raw,
		OnConflict: service.ConflictSkip,
	})
	if err != nil || v1Res.TasksCreated != 1 {
		t.Fatalf("expected v1 bundle import success, res=%+v err=%v", v1Res, err)
	}

	// Verify TaskNotes survive JSON and Markdown export/import round-trips.
	srcNotes := service.NewNoteService(srcStore, srcStore, service.WithNoteClock(clock))
	if _, err := srcNotes.Add(ctx, task.Code, domain.NoteKindDecision, "antigravity", "Persist notes in TransferService"); err != nil {
		t.Fatalf("add note for transfer test: %v", err)
	}
	_, withNotesJSON, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatJSON})
	if err != nil {
		t.Fatalf("export json with notes: %v", err)
	}
	_, withNotesMD, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatMarkdown})
	if err != nil {
		t.Fatalf("export md with notes: %v", err)
	}
	if !strings.Contains(string(withNotesMD), "note:") || !strings.Contains(string(withNotesMD), "[decision] (antigravity)") {
		t.Fatalf("expected note line in markdown export:\n%s", string(withNotesMD))
	}

	mdDst, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open md dst: %v", err)
	}
	t.Cleanup(func() { _ = mdDst.Close() })
	mdTransfer := service.NewTransferService(mdDst, mdDst, mdDst, mdDst, service.WithTransferClock(clock))
	if _, err := mdTransfer.Import(ctx, service.ImportInput{Format: service.FormatMarkdown, Data: withNotesMD, OnConflict: service.ConflictSkip}); err != nil {
		t.Fatalf("import md with notes: %v", err)
	}
	mdTask, err := mdDst.GetTaskByCode(ctx, task.Code)
	if err != nil {
		t.Fatalf("get imported md task: %v", err)
	}
	mdNotes, err := mdDst.ListNotesByTask(ctx, mdTask.ID)
	if err != nil || len(mdNotes) != 1 || mdNotes[0].Kind != domain.NoteKindDecision || mdNotes[0].Body != "Persist notes in TransferService" {
		t.Fatalf("unexpected notes after md import: %+v err=%v", mdNotes, err)
	}

	jsonDst, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open json dst: %v", err)
	}
	t.Cleanup(func() { _ = jsonDst.Close() })
	jsonTransfer := service.NewTransferService(jsonDst, jsonDst, jsonDst, jsonDst, service.WithTransferClock(clock))
	if _, err := jsonTransfer.Import(ctx, service.ImportInput{Format: service.FormatJSON, Data: withNotesJSON, OnConflict: service.ConflictSkip}); err != nil {
		t.Fatalf("import json with notes: %v", err)
	}
	jsonTask, err := jsonDst.GetTaskByCode(ctx, task.Code)
	if err != nil {
		t.Fatalf("get imported json task: %v", err)
	}
	jsonNotes, err := jsonDst.ListNotesByTask(ctx, jsonTask.ID)
	if err != nil || len(jsonNotes) != 1 || jsonNotes[0].Author != "antigravity" {
		t.Fatalf("unexpected notes after json import: %+v err=%v", jsonNotes, err)
	}
}

func TestTransferServiceAuditFixes(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	src, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open src: %v", err)
	}
	t.Cleanup(func() { _ = src.Close() })

	// No WithTransferRelationRepository passed: must auto-detect from store.
	srcTransfer := service.NewTransferService(src, src, src, src, service.WithTransferClock(clock))
	tasks := service.NewTaskService(src, src, src, service.WithTaskClock(clock), service.WithLabelRepository(src), service.WithTaskChecklistRepository(src))
	cls := service.NewChecklistService(src, src, service.WithChecklistClock(clock))
	rels := service.NewRelationService(src, src, service.WithRelationClock(clock))

	t1, err := tasks.CreateTask(ctx, service.CreateTaskInput{Title: "Daily standup", Recurrence: "daily"})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	if _, err := cls.Add(ctx, t1.Code, "Step A"); err != nil {
		t.Fatalf("add checklist: %v", err)
	}
	t2, err := tasks.CreateTask(ctx, service.CreateTaskInput{Title: "Follow-up"})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}
	if _, err := rels.Add(ctx, t2.Code, string(domain.RelationBlockedBy), t1.Code); err != nil {
		t.Fatalf("add relation: %v", err)
	}

	// 1. Export nonexistent project must return ErrProjectNotFound.
	if _, _, err := srcTransfer.Export(ctx, service.ExportInput{ProjectKey: "MISSING"}); !errors.Is(err, domain.ErrProjectNotFound) {
		t.Fatalf("expected ErrProjectNotFound, got %v", err)
	}

	// 2. Markdown round-trip preserves recurrence without leaving [recur:daily] in title.
	_, mdBytes, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatMarkdown})
	if err != nil {
		t.Fatalf("export md: %v", err)
	}
	mdDst, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open mdDst: %v", err)
	}
	t.Cleanup(func() { _ = mdDst.Close() })
	mdTransfer := service.NewTransferService(mdDst, mdDst, mdDst, mdDst, service.WithTransferClock(clock))
	if _, err := mdTransfer.Import(ctx, service.ImportInput{Format: service.FormatMarkdown, Data: mdBytes, OnConflict: service.ConflictSkip}); err != nil {
		t.Fatalf("import md: %v", err)
	}
	gotMD, err := mdDst.GetTaskByCode(ctx, t1.Code)
	if err != nil {
		t.Fatalf("get md task: %v", err)
	}
	if gotMD.Title != "Daily standup" || gotMD.Recurrence != "daily" {
		t.Fatalf("expected clean title + daily recurrence after MD import, got title=%q recur=%q", gotMD.Title, gotMD.Recurrence)
	}

	// 3. JSON export/import: auto-detected relations + ConflictNew links newly created tasks + zero budget skipped.
	_, jsonBytes, err := srcTransfer.Export(ctx, service.ExportInput{Format: service.FormatJSON})
	if err != nil {
		t.Fatalf("export json: %v", err)
	}
	dst, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open dst: %v", err)
	}
	t.Cleanup(func() { _ = dst.Close() })
	dstTasks := service.NewTaskService(dst, dst, dst, service.WithTaskClock(clock))
	dstRels := service.NewRelationService(dst, dst, service.WithRelationClock(clock))
	dstTransfer := service.NewTransferService(dst, dst, dst, dst, service.WithTransferClock(clock))

	// Pre-populate conflicting INBOX-1 & INBOX-2.
	if _, err := dstTasks.CreateTask(ctx, service.CreateTaskInput{Title: "Existing 1"}); err != nil {
		t.Fatalf("seed dst 1: %v", err)
	}
	if _, err := dstTasks.CreateTask(ctx, service.CreateTaskInput{Title: "Existing 2"}); err != nil {
		t.Fatalf("seed dst 2: %v", err)
	}
	// Under ConflictNew, imported tasks become INBOX-3 and INBOX-4 and relation must link INBOX-4 -> INBOX-3.
	if _, err := dstTransfer.Import(ctx, service.ImportInput{Format: service.FormatJSON, Data: jsonBytes, OnConflict: service.ConflictNew}); err != nil {
		t.Fatalf("import ConflictNew: %v", err)
	}
	existingRels, err := dstRels.List(ctx, "INBOX-2")
	if err != nil || len(existingRels) != 0 {
		t.Fatalf("expected existing INBOX-2 untouched under ConflictNew, got %+v err=%v", existingRels, err)
	}
	newRels, err := dstRels.List(ctx, "INBOX-4")
	if err != nil || len(newRels) != 1 || newRels[0].TargetCode != "INBOX-3" {
		t.Fatalf("expected new relation INBOX-4 -> INBOX-3 under ConflictNew, got %+v err=%v", newRels, err)
	}

	// 4. ConflictUpdate updates checklists and zero target_minutes budget is skipped.
	updateJSON := []byte(`{
		"version": 2,
		"exported_at": "2026-12-21T10:00:00Z",
		"projects": [{"key": "INBOX", "name": "Inbox", "created_at": "2026-12-21T10:00:00Z"}],
		"tasks": [{
			"code": "INBOX-1",
			"project_key": "INBOX",
			"title": "Existing 1 updated",
			"status": "todo",
			"checklist": [{"title": "Updated step", "done": true}],
			"created_at": "2026-12-21T10:00:00Z",
			"updated_at": "2026-12-21T10:00:00Z"
		}],
		"budgets": [{"project_key": "INBOX", "target_minutes": 0, "updated_at": "2026-12-21T10:00:00Z"}]
	}`)
	updRes, err := dstTransfer.Import(ctx, service.ImportInput{Format: service.FormatJSON, Data: updateJSON, OnConflict: service.ConflictUpdate})
	if err != nil {
		t.Fatalf("import ConflictUpdate: %v", err)
	}
	clItems, err := dst.ListChecklistItems(ctx, 1)
	if err != nil || len(clItems) != 1 || clItems[0].Title != "Updated step" || !clItems[0].Done {
		t.Fatalf("expected checklist updated under ConflictUpdate, got %+v err=%v", clItems, err)
	}
	buds, err := dst.ListBudgets(ctx)
	if err != nil || len(buds) != 0 {
		t.Fatalf("expected zero target_minutes budget skipped, got %+v err=%v", buds, err)
	}
	if len(updRes.Warnings) == 0 {
		t.Fatalf("expected warning for skipped non-positive budget")
	}
}
