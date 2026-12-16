package service_test

import (
	"bytes"
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func newTestSnapshotHarness(t *testing.T, now time.Time) (
	*sqlite.Store,
	*service.ProjectService,
	*service.CycleService,
	*service.TaskService,
	*service.TimerService,
	*service.SyncSnapshotStore,
) {
	return newTestSnapshotHarnessClock(t, func() time.Time { return now })
}

func newTestSnapshotHarnessClock(t *testing.T, clock service.Clock) (
	*sqlite.Store,
	*service.ProjectService,
	*service.CycleService,
	*service.TaskService,
	*service.TimerService,
	*service.SyncSnapshotStore,
) {
	t.Helper()
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	projSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock))
	taskSvc := service.NewTaskService(
		store,
		store,
		store,
		service.WithTaskClock(clock),
		service.WithCycleRepository(store),
		service.WithLabelRepository(store),
	)
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	snap := service.NewSyncSnapshotStore(store, store, store, store, store, store, clock)
	return store, projSvc, cycleSvc, taskSvc, timerSvc, snap
}

func snapshotDirBytes(t *testing.T, root string) map[string][]byte {
	t.Helper()
	out := make(map[string][]byte)
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		out[filepath.ToSlash(rel)] = data
		return nil
	})
	if err != nil {
		t.Fatalf("walk snapshot dir: %v", err)
	}
	return out
}

func TestSyncSnapshotDeterministicExportAndRoundTrip(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 10, 0, 0, 0, time.UTC)

	storeA, projA, cycleA, taskA, timerA, snapA := newTestSnapshotHarness(t, now)
	if _, err := projA.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	c1, err := cycleA.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 1",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	t1, err := taskA.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "OPS",
		Title:           "Deploy sync",
		Description:     "Multi-device",
		Status:          domain.StatusInProgress,
		Priority:        domain.PriorityHigh,
		EstimateMinutes: 60,
		CycleID:         &c1.ID,
		DueDate:         &due,
		Labels:          []string{"infra", "sync"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := timerA.CreateManualTimeEntry(ctx, t1.Code, 30*time.Minute, "initial"); err != nil {
		t.Fatalf("manual entry: %v", err)
	}
	// Active timer must be excluded from export with a warning.
	if _, err := timerA.StartTimer(ctx, t1.Code, "active work"); err != nil {
		t.Fatalf("start active timer: %v", err)
	}
	if _, err := storeA.GetOrCreateLabel(ctx, "unused-label"); err != nil {
		t.Fatalf("create label: %v", err)
	}

	syncDir := filepath.Join(t.TempDir(), "repo")
	viewsA := filepath.Join(t.TempDir(), "views-a.json")
	if err := os.WriteFile(viewsA, []byte(`[{"name":"Zebra","filter_mode":0},{"name":"Alpha","filter_mode":1,"label":"sync"}]`), 0o644); err != nil {
		t.Fatalf("write views: %v", err)
	}

	warnings1, err := snapA.ExportToDir(ctx, service.ExportDirOptions{
		Dir:          syncDir,
		DeviceID:     "pc-1",
		ViewsPath:    viewsA,
		IncludeViews: true,
	})
	if err != nil {
		t.Fatalf("export 1: %v", err)
	}
	if len(warnings1) != 1 || !strings.Contains(warnings1[0], "active timer on OPS-1 excluded") {
		t.Fatalf("expected active timer exclusion warning, got %#v", warnings1)
	}
	tree1 := snapshotDirBytes(t, syncDir)

	// Re-exporting unchanged state must produce byte-for-byte identical files.
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{
		Dir:          syncDir,
		DeviceID:     "pc-1",
		ViewsPath:    viewsA,
		IncludeViews: true,
	}); err != nil {
		t.Fatalf("export 2: %v", err)
	}
	tree2 := snapshotDirBytes(t, syncDir)
	if len(tree1) != len(tree2) {
		t.Fatalf("snapshot file count changed: %d vs %d", len(tree1), len(tree2))
	}
	for k, b1 := range tree1 {
		b2, ok := tree2[k]
		if !ok || !bytes.Equal(b1, b2) {
			t.Fatalf("non-deterministic content in %s:\n%s\nvs\n%s", k, string(b1), string(b2))
		}
	}

	// Import into fresh Store B (which even has its own active timer running!).
	storeB, _, _, taskB, timerB, snapB := newTestSnapshotHarness(t, now)
	localBTask, err := taskB.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "Local active work",
	})
	if err != nil {
		t.Fatalf("create localBTask: %v", err)
	}
	if _, err := timerB.StartTimer(ctx, localBTask.Code, "do not touch"); err != nil {
		t.Fatalf("start B active timer: %v", err)
	}

	viewsB := filepath.Join(t.TempDir(), "views-b.json")
	summary, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{
		Dir:          syncDir,
		ViewsPath:    viewsB,
		IncludeViews: true,
	})
	if err != nil {
		t.Fatalf("import into B: %v", err)
	}
	if summary.ProjectsCreated != 1 || summary.CyclesUpserted != 1 || summary.TasksCreated != 1 || summary.TimeEntriesCreated != 1 || summary.ViewsMerged != 2 {
		t.Fatalf("unexpected import summary: %+v", summary)
	}

	gotOPS1, err := storeB.GetTaskBySyncID(ctx, t1.SyncID)
	if err != nil {
		t.Fatalf("get OPS-1 in B: %v", err)
	}
	if gotOPS1.Code != "OPS-1" || gotOPS1.DueDate == nil || domain.FormatDueDate(gotOPS1.DueDate) != "2026-12-20" {
		t.Fatalf("unexpected imported task in B: %+v", gotOPS1)
	}
	if !reflect.DeepEqual(gotOPS1.Labels, []string{"infra", "sync"}) {
		t.Fatalf("unexpected imported labels in B: %#v", gotOPS1.Labels)
	}

	// Local active timer in B must remain intact.
	activeB, err := storeB.GetActiveTimer(ctx)
	if err != nil || activeB.Task.SyncID != localBTask.SyncID {
		t.Fatalf("expected active timer in B preserved, got %+v err=%v", activeB, err)
	}
}

func TestSyncSnapshotCodeCollisionTombstonesAndActiveCycleResolution(t *testing.T) {
	ctx := context.Background()
	tEarly := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	tLater := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)

	// Device A (earlier) creates INBOX-1 and active Cycle A.
	storeA, _, cycleA, taskA, _, snapA := newTestSnapshotHarness(t, tEarly)
	cA, err := cycleA.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint A",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 10, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create cycle A: %v", err)
	}
	tA1, err := taskA.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Created earlier on A"})
	if err != nil {
		t.Fatalf("create tA1: %v", err)
	}
	tA2, err := taskA.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Will be deleted on A"})
	if err != nil {
		t.Fatalf("create tA2: %v", err)
	}

	// Device B (later) also creates INBOX-1 offline, plus active Cycle B (later start_date -> wins).
	storeB, _, cycleB, taskB, _, snapB := newTestSnapshotHarness(t, tLater)
	cB, err := cycleB.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint B",
		StartDate: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create cycle B: %v", err)
	}
	tB1, err := taskB.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Created later on B"})
	if err != nil {
		t.Fatalf("create tB1: %v", err)
	}

	// Export A to shared syncDir, import A into B -> collision on INBOX-1 + dual active cycle!
	syncDir := filepath.Join(t.TempDir(), "shared")
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("export A: %v", err)
	}

	sumB, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir})
	if err != nil {
		t.Fatalf("import A into B: %v", err)
	}
	if sumB.TasksRenumbered != 1 {
		t.Fatalf("expected 1 renumbered task on INBOX-1 collision, got %+v", sumB)
	}

	// Earlier task (tA1) keeps INBOX-1; later task (tB1) moves to INBOX-3 (since INBOX-2 was tA2).
	gotA1InB, err := storeB.GetTaskBySyncID(ctx, tA1.SyncID)
	if err != nil || gotA1InB.Code != "INBOX-1" {
		t.Fatalf("expected earlier task to keep INBOX-1, got %+v err=%v", gotA1InB, err)
	}
	gotB1InB, err := storeB.GetTaskBySyncID(ctx, tB1.SyncID)
	if err != nil || gotB1InB.Code == "INBOX-1" {
		t.Fatalf("expected later task renumbered off INBOX-1, got %+v err=%v", gotB1InB, err)
	}

	// Cycle B has later start_date (Dec 14 > Dec 1), so Cycle B stays active and Cycle A is closed (ended Dec 10 < Dec 15).
	activeInB, err := storeB.GetActiveCycle(ctx)
	if err != nil || activeInB.SyncID != cB.SyncID {
		t.Fatalf("expected Sprint B active, got %+v err=%v", activeInB, err)
	}
	gotCAInB, err := storeB.GetCycleBySyncID(ctx, cA.SyncID)
	if err != nil || gotCAInB.Status != domain.CycleStatusClosed {
		t.Fatalf("expected Sprint A closed, got %+v err=%v", gotCAInB, err)
	}

	// Now A deletes tA2 (tombstone created after tA2's CreatedAt) and exports; B must delete tA2.
	if err := storeA.DeleteTask(ctx, tA2.ID); err != nil {
		t.Fatalf("delete tA2 on A: %v", err)
	}
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("re-export A after delete: %v", err)
	}
	sumB2, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir})
	if err != nil {
		t.Fatalf("import tombstone into B: %v", err)
	}
	if sumB2.TasksDeleted != 1 {
		t.Fatalf("expected 1 deleted task from tombstone, got %+v", sumB2)
	}
	if _, err := storeB.GetTaskBySyncID(ctx, tA2.SyncID); err == nil {
		t.Fatalf("expected tA2 deleted in B")
	}
}

func TestSyncSnapshotRecurrenceChecklistFocusSettingsAndProjectMove(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	storeA, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	defer storeA.Close()
	storeB, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer storeB.Close()

	snapA := service.NewSyncSnapshotStore(storeA, storeA, storeA, storeA, storeA, storeA, clock,
		service.WithSyncSnapshotChecklists(storeA),
		service.WithSyncSnapshotGoals(storeA),
	)
	snapB := service.NewSyncSnapshotStore(storeB, storeB, storeB, storeB, storeB, storeB, clock,
		service.WithSyncSnapshotChecklists(storeB),
		service.WithSyncSnapshotGoals(storeB),
	)

	coreA, _ := storeA.GetProjectByKey(ctx, "INBOX")
	opsA, err := storeA.CreateProject(ctx, domain.Project{Key: "OPS", Name: "Operations", CreatedAt: now})
	if err != nil {
		t.Fatalf("create OPS: %v", err)
	}

	taskA, err := storeA.CreateTask(ctx, domain.Task{
		ProjectID:  coreA.ID,
		Title:      "Weekly checklist task",
		Status:     domain.StatusTodo,
		Recurrence: "weekly",
		CreatedAt:  now,
		UpdatedAt:  now,
	})
	if err != nil {
		t.Fatalf("create task A: %v", err)
	}
	step1, err := storeA.AddChecklistItem(ctx, domain.ChecklistItem{
		TaskID:    taskA.ID,
		Title:     "Verify backups",
		CreatedAt: now.Add(time.Minute),
	})
	if err != nil {
		t.Fatalf("add checklist 1: %v", err)
	}
	if _, err := storeA.AddChecklistItem(ctx, domain.ChecklistItem{
		TaskID:    taskA.ID,
		Title:     "Rotate keys",
		CreatedAt: now.Add(2 * time.Minute),
	}); err != nil {
		t.Fatalf("add checklist 2: %v", err)
	}
	if _, err := storeA.SaveFocusSettings(ctx, domain.FocusSettings{
		DailyGoalMinutes:  180,
		WeeklyGoalMinutes: 900,
		BreakEveryMinutes: 50,
		UpdatedAt:         now.Add(3 * time.Minute),
	}); err != nil {
		t.Fatalf("save focus A: %v", err)
	}

	// Device B has an older focus_settings that should lose LWW against A.
	if _, err := storeB.SaveFocusSettings(ctx, domain.FocusSettings{
		DailyGoalMinutes:  60,
		WeeklyGoalMinutes: 300,
		BreakEveryMinutes: 25,
		UpdatedAt:         now,
	}); err != nil {
		t.Fatalf("save focus B: %v", err)
	}

	syncDir := filepath.Join(t.TempDir(), "sync-v081")
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("export A: %v", err)
	}

	sumB, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir})
	if err != nil {
		t.Fatalf("import into B: %v", err)
	}
	if sumB.TasksCreated != 1 || !sumB.FocusSettingsUpdated {
		t.Fatalf("expected 1 task created & focus updated in B, got %+v", sumB)
	}

	gotTaskB, err := storeB.GetTaskBySyncID(ctx, taskA.SyncID)
	if err != nil || gotTaskB.Recurrence != "weekly" || gotTaskB.Checklist.Total != 2 || gotTaskB.Checklist.Done != 0 {
		t.Fatalf("unexpected imported task in B: %+v err=%v", gotTaskB, err)
	}
	gotFocusB, err := storeB.GetFocusSettings(ctx)
	if err != nil || gotFocusB.DailyGoalMinutes != 180 || gotFocusB.WeeklyGoalMinutes != 900 || gotFocusB.BreakEveryMinutes != 50 {
		t.Fatalf("expected A's focus settings to win LWW in B, got %+v err=%v", gotFocusB, err)
	}

	// Device A toggles step1 (bumps tasks.updated_at) and moves task to OPS (INBOX-1 -> OPS-1).
	if _, err := storeA.ToggleChecklistItem(ctx, step1.ID); err != nil {
		t.Fatalf("toggle step1 in A: %v", err)
	}
	movedA, err := storeA.AssignTaskToProject(ctx, taskA.ID, opsA.ID, time.Now().UTC().Add(time.Minute))
	if err != nil || movedA.Code != "OPS-1" {
		t.Fatalf("move task to OPS in A: got %+v err=%v", movedA, err)
	}
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("re-export A: %v", err)
	}

	sumB2, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir})
	if err != nil {
		t.Fatalf("re-import into B: %v", err)
	}
	if sumB2.TasksUpdated != 1 {
		t.Fatalf("expected task updated in B after checklist toggle + project move, got %+v", sumB2)
	}
	gotTaskB2, err := storeB.GetTaskBySyncID(ctx, taskA.SyncID)
	if err != nil || gotTaskB2.Code != "OPS-1" || gotTaskB2.Checklist.Total != 2 || gotTaskB2.Checklist.Done != 1 {
		t.Fatalf("expected OPS-1 with checklist 1/2 in B, got %+v err=%v", gotTaskB2, err)
	}
}

func TestSyncSnapshotProjectDeletionTombstone(t *testing.T) {
	ctx := context.Background()
	created := time.Date(2026, 1, 1, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return created }

	storeA, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	defer storeA.Close()
	storeB, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer storeB.Close()

	snapA := service.NewSyncSnapshotStore(storeA, storeA, storeA, storeA, storeA, storeA, clock)
	snapB := service.NewSyncSnapshotStore(storeB, storeB, storeB, storeB, storeB, storeB, clock)

	tmpA, err := storeA.CreateProject(ctx, domain.Project{Key: "TMP", Name: "Temp", CreatedAt: created})
	if err != nil {
		t.Fatalf("create TMP in A: %v", err)
	}
	syncDir := t.TempDir()
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("export A: %v", err)
	}
	if _, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir}); err != nil {
		t.Fatalf("import into B: %v", err)
	}
	if _, err := storeB.GetProjectByKey(ctx, "TMP"); err != nil {
		t.Fatalf("expected TMP synced to B: %v", err)
	}

	// Delete empty TMP in A -> tombstone deletes TMP in B cleanly on sync.
	if err := storeA.DeleteProject(ctx, tmpA.ID); err != nil {
		t.Fatalf("delete TMP in A: %v", err)
	}
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("re-export A after project delete: %v", err)
	}
	sumB, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir})
	if err != nil {
		t.Fatalf("import delete tombstone into B: %v", err)
	}
	if sumB.ProjectsDeleted != 1 {
		t.Fatalf("expected 1 deleted project in B, got %+v", sumB)
	}
	if _, err := storeB.GetProjectByKey(ctx, "TMP"); err == nil {
		t.Fatalf("expected TMP removed from B by tombstone")
	}
}

func TestSyncSnapshotTaskNotesRoundTripAndBackwardCompatibility(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 16, 11, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	storeA, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	defer storeA.Close()
	storeB, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	defer storeB.Close()

	snapA := service.NewSyncSnapshotStore(storeA, storeA, storeA, storeA, storeA, storeA, clock,
		service.WithSyncSnapshotChecklists(storeA),
		service.WithSyncSnapshotNotes(storeA),
	)
	snapB := service.NewSyncSnapshotStore(storeB, storeB, storeB, storeB, storeB, storeB, clock,
		service.WithSyncSnapshotChecklists(storeB),
		service.WithSyncSnapshotNotes(storeB),
	)

	inboxA, _ := storeA.GetProjectByKey(ctx, "INBOX")
	taskA, err := storeA.CreateTask(ctx, domain.Task{
		ProjectID: inboxA.ID,
		Title:     "Task with work log",
		Status:    domain.StatusInProgress,
		CreatedAt: now,
		UpdatedAt: now,
	})
	if err != nil {
		t.Fatalf("create task A: %v", err)
	}

	noteSvcA := service.NewNoteService(storeA, storeA, service.WithNoteClock(clock))
	n1, err := noteSvcA.Add(ctx, taskA.Code, domain.NoteKindDecision, "antigravity", "Use Body in sync snapshot")
	if err != nil {
		t.Fatalf("add note 1: %v", err)
	}
	now = now.Add(time.Minute)
	n2, err := noteSvcA.Add(ctx, taskA.Code, domain.NoteKindHandoff, "opencode", "Ready for CLI wiring")
	if err != nil {
		t.Fatalf("add note 2: %v", err)
	}

	syncDir := t.TempDir()
	if _, err := snapA.ExportToDir(ctx, service.ExportDirOptions{Dir: syncDir, DeviceID: "dev-a"}); err != nil {
		t.Fatalf("export A: %v", err)
	}
	if _, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir}); err != nil {
		t.Fatalf("import B: %v", err)
	}

	gotTaskB, err := storeB.GetTaskBySyncID(ctx, taskA.SyncID)
	if err != nil {
		t.Fatalf("get synced task B: %v", err)
	}
	gotNotesB, err := storeB.ListNotesByTask(ctx, gotTaskB.ID)
	if err != nil || len(gotNotesB) != 2 {
		t.Fatalf("expected 2 synced notes in B, got %+v err=%v", gotNotesB, err)
	}
	if gotNotesB[0].SyncID != n1.SyncID || gotNotesB[0].Kind != domain.NoteKindDecision || gotNotesB[0].Body != n1.Body {
		t.Fatalf("unexpected first synced note: %+v", gotNotesB[0])
	}
	if gotNotesB[1].SyncID != n2.SyncID || gotNotesB[1].Kind != domain.NoteKindHandoff || gotNotesB[1].Author != "opencode" {
		t.Fatalf("unexpected second synced note: %+v", gotNotesB[1])
	}

	// Backward compatibility: snapshot JSON without a "notes" key must import cleanly.
	legacyJSON := `{
  "sync_id": "11111111-1111-4111-8111-111111111111",
  "code": "INBOX-99",
  "project_key": "INBOX",
  "title": "Legacy snapshot task",
  "status": "todo",
  "priority": 1,
  "estimate_minutes": 10,
  "created_at": "2026-12-16T10:00:00Z",
  "updated_at": "2026-12-16T10:00:00Z"
}`
	if err := os.WriteFile(filepath.Join(syncDir, "tasks", "11111111-1111-4111-8111-111111111111.json"), []byte(legacyJSON), 0o644); err != nil {
		t.Fatalf("write legacy task snapshot: %v", err)
	}
	legacySum, err := snapB.ImportFromDir(ctx, service.ImportDirOptions{Dir: syncDir})
	if err != nil || legacySum.TasksCreated != 1 {
		t.Fatalf("expected legacy snapshot import success, sum=%+v err=%v", legacySum, err)
	}
	legacyTask, err := storeB.GetTaskBySyncID(ctx, "11111111-1111-4111-8111-111111111111")
	if err != nil || legacyTask.Title != "Legacy snapshot task" {
		t.Fatalf("expected imported legacy task, got %+v err=%v", legacyTask, err)
	}
}
