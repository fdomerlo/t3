package service_test

import (
	"context"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/sync/git"
)

func initBareSyncRemote(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "remote.git")
	cmd := exec.Command("git", "init", "--bare", "-b", "main", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, string(out))
	}
	return dir
}

func newSyncDeviceHarness(t *testing.T, now *time.Time, name string) (
	*service.ProjectService,
	*service.TaskService,
	*service.TimerService,
	*service.SyncService,
	string,
) {
	t.Helper()
	clock := func() time.Time { return *now }
	store, projSvc, _, taskSvc, timerSvc, snap := newTestSnapshotHarnessClock(t, clock)
	_ = store

	root := t.TempDir()
	cfgPath := filepath.Join(root, name+"-sync.json")
	repoDir := filepath.Join(root, name+"-repo")
	viewsPath := filepath.Join(root, name+"-views.json")
	emptyHome := t.TempDir()

	gitClient := git.NewClient(git.WithEnv([]string{
		"HOME=" + emptyHome,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))
	syncSvc := service.NewSyncService(
		snap,
		service.WithSyncGitClient(gitClient),
		service.WithSyncConfigPath(cfgPath),
		service.WithSyncViewsPath(viewsPath),
		service.WithSyncClock(clock),
	)
	return projSvc, taskSvc, timerSvc, syncSvc, repoDir
}

func TestSyncServiceMultiDeviceEndToEnd(t *testing.T) {
	ctx := context.Background()
	remote := initBareSyncRemote(t)

	nowA := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	nowB := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)

	_, taskA, timerA, syncA, repoDirA := newSyncDeviceHarness(t, &nowA, "dev-a")
	_, taskB, timerB, syncB, repoDirB := newSyncDeviceHarness(t, &nowB, "dev-b")

	// 1. Device A creates a shared task and initializes the bare remote.
	sharedTask, err := taskA.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "Shared task v1",
		Labels:     []string{"sync"},
	})
	if err != nil {
		t.Fatalf("create sharedTask on A: %v", err)
	}
	resInitA, err := syncA.Init(ctx, service.InitSyncInput{
		Backend:  "git",
		Remote:   remote,
		Branch:   "main",
		LocalDir: repoDirA,
	})
	if err != nil || !resInitA.Pushed || resInitA.Cloned {
		t.Fatalf("Init A: %+v err=%v", resInitA, err)
	}

	// 2. Device B initializes against the same remote and receives INBOX-1.
	resInitB, err := syncB.Init(ctx, service.InitSyncInput{
		Backend:  "git",
		Remote:   remote,
		Branch:   "main",
		LocalDir: repoDirB,
	})
	if err != nil || !resInitB.Cloned || !resInitB.Pulled {
		t.Fatalf("Init B: %+v err=%v", resInitB, err)
	}
	gotSharedOnB, err := taskB.GetTask(ctx, sharedTask.Code)
	if err != nil || gotSharedOnB.Title != "Shared task v1" {
		t.Fatalf("expected INBOX-1 synced to B, got %+v err=%v", gotSharedOnB, err)
	}

	// 3. Offline concurrent edits on different tasks + simultaneous time tracking + same-task LWW conflict.
	nowA = nowA.Add(10 * time.Minute)
	if _, err := taskA.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Offline from A"}); err != nil {
		t.Fatalf("create offline A: %v", err)
	}
	// A updates sharedTask earlier (09:10).
	if _, err := taskA.UpdateTask(ctx, service.UpdateTaskInput{
		Ref:         sharedTask.Code,
		Title:       "Edited earlier on A",
		Description: "A desc",
	}); err != nil {
		t.Fatalf("update sharedTask on A: %v", err)
	}
	if _, err := timerA.CreateManualTimeEntry(ctx, sharedTask.Code, 20*time.Minute, "session A"); err != nil {
		t.Fatalf("log session A: %v", err)
	}

	// B creates its own offline task (also gets local INBOX-2!), logs time, and updates sharedTask LATER (09:20).
	nowB = nowB.Add(20 * time.Minute)
	taskB2, err := taskB.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Offline from B"})
	if err != nil {
		t.Fatalf("create offline B: %v", err)
	}
	if _, err := taskB.UpdateTask(ctx, service.UpdateTaskInput{
		Ref:         sharedTask.Code,
		Title:       "Edited later on B",
		Description: "B desc wins LWW",
	}); err != nil {
		t.Fatalf("update sharedTask on B: %v", err)
	}
	if _, err := timerB.CreateManualTimeEntry(ctx, sharedTask.Code, 15*time.Minute, "session B"); err != nil {
		t.Fatalf("log session B: %v", err)
	}

	// Device A syncs first.
	syncResA1, err := syncA.Sync(ctx, service.SyncOptions{})
	if err != nil || !syncResA1.Pushed {
		t.Fatalf("sync A1: %+v err=%v", syncResA1, err)
	}

	// Device B syncs: resolves LWW conflict on sharedTask (B wins at 09:20), pulls A's task, renumbers colliding INBOX-2, pushes merged state.
	syncResB1, err := syncB.Sync(ctx, service.SyncOptions{})
	if err != nil || !syncResB1.Pushed || len(syncResB1.ResolvedConflicts) == 0 {
		t.Fatalf("sync B1: %+v err=%v", syncResB1, err)
	}

	// Device A pulls/syncs again -> both A and B must converge completely.
	if _, err := syncA.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("sync A2: %v", err)
	}

	tasksOnA, err := taskA.ListTasks(ctx, domain.TaskFilter{})
	if err != nil || len(tasksOnA) != 3 {
		t.Fatalf("expected 3 tasks on A, got %d err=%v", len(tasksOnA), err)
	}
	tasksOnB, err := taskB.ListTasks(ctx, domain.TaskFilter{})
	if err != nil || len(tasksOnB) != 3 {
		t.Fatalf("expected 3 tasks on B, got %d err=%v", len(tasksOnB), err)
	}

	// Verify LWW winner on sharedTask across both devices.
	finalA, _ := taskA.GetTask(ctx, "INBOX-1")
	finalB, _ := taskB.GetTask(ctx, "INBOX-1")
	if finalA.Title != "Edited later on B" || finalB.Title != "Edited later on B" {
		t.Fatalf("expected LWW winner 'Edited later on B', got A=%q B=%q", finalA.Title, finalB.Title)
	}

	// Verify both time entries (20m + 15m) exist on both devices.
	entriesA, err := timerA.ListTimeEntries(ctx, "INBOX-1")
	if err != nil || len(entriesA) != 2 {
		t.Fatalf("expected 2 merged time entries on A, got %d err=%v", len(entriesA), err)
	}
	entriesB, err := timerB.ListTimeEntries(ctx, "INBOX-1")
	if err != nil || len(entriesB) != 2 {
		t.Fatalf("expected 2 merged time entries on B, got %d err=%v", len(entriesB), err)
	}

	// Verify taskB2 deletion tombstone propagates from B to A.
	nowB = nowB.Add(5 * time.Minute)
	// Find taskB2's code on B after potential renumbering via SyncID.
	var deleteTargetCode string
	for _, tk := range tasksOnB {
		if tk.SyncID == taskB2.SyncID {
			deleteTargetCode = tk.Code
			break
		}
	}
	if deleteTargetCode == "" {
		t.Fatalf("could not locate taskB2 by sync_id after merge")
	}
	if err := taskB.DeleteTask(ctx, deleteTargetCode); err != nil {
		t.Fatalf("delete taskB2 on B: %v", err)
	}
	if _, err := syncB.Push(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("push deletion from B: %v", err)
	}
	pullA2, err := syncA.Pull(ctx, service.SyncOptions{})
	if err != nil || pullA2.Summary.TasksDeleted != 1 {
		t.Fatalf("expected 1 task deleted on A pull, got %+v err=%v", pullA2, err)
	}
	tasksAfterDeleteA, err := taskA.ListTasks(ctx, domain.TaskFilter{})
	if err != nil || len(tasksAfterDeleteA) != 2 {
		t.Fatalf("expected 2 tasks on A after tombstone sync, got %d err=%v", len(tasksAfterDeleteA), err)
	}

	stA, err := syncA.Status(ctx, service.SyncOptions{}.Overrides, true)
	if err != nil || !stA.Configured || stA.Git.State != git.StateSynced {
		t.Fatalf("expected synced status on A, got %+v err=%v", stA, err)
	}
}

func TestSyncServiceTwoDevicesChecklistsRecurrenceAndFocusConflict(t *testing.T) {
	if err := git.NewClient().CheckInstalled(); err != nil {
		t.Skipf("git not available: %v", err)
	}
	ctx := context.Background()
	bareDir := initBareSyncRemote(t)

	nowA := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	nowB := nowA
	clockA := func() time.Time { return nowA }
	clockB := func() time.Time { return nowB }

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

	taskA := service.NewTaskService(storeA, storeA, storeA, service.WithTaskClock(clockA), service.WithLabelRepository(storeA), service.WithTaskChecklistRepository(storeA))
	checkA := service.NewChecklistService(storeA, storeA, service.WithChecklistClock(clockA))
	checkB := service.NewChecklistService(storeB, storeB, service.WithChecklistClock(clockB))

	snapA := service.NewSyncSnapshotStore(storeA, storeA, storeA, storeA, storeA, storeA, clockA,
		service.WithSyncSnapshotChecklists(storeA),
		service.WithSyncSnapshotGoals(storeA),
	)
	snapB := service.NewSyncSnapshotStore(storeB, storeB, storeB, storeB, storeB, storeB, clockB,
		service.WithSyncSnapshotChecklists(storeB),
		service.WithSyncSnapshotGoals(storeB),
	)

	syncA := service.NewSyncService(snapA,
		service.WithSyncConfigPath(filepath.Join(t.TempDir(), "sync-a.json")),
		service.WithSyncViewsPath(filepath.Join(t.TempDir(), "views-a.json")),
		service.WithSyncClock(clockA),
	)
	syncB := service.NewSyncService(snapB,
		service.WithSyncConfigPath(filepath.Join(t.TempDir(), "sync-b.json")),
		service.WithSyncViewsPath(filepath.Join(t.TempDir(), "views-b.json")),
		service.WithSyncClock(clockB),
	)

	if _, err := syncA.Init(ctx, service.InitSyncInput{Backend: "git", Remote: bareDir, Branch: "main", LocalDir: filepath.Join(t.TempDir(), "repo-a")}); err != nil {
		t.Fatalf("init A: %v", err)
	}
	if _, err := syncB.Init(ctx, service.InitSyncInput{Backend: "git", Remote: bareDir, Branch: "main", LocalDir: filepath.Join(t.TempDir(), "repo-b")}); err != nil {
		t.Fatalf("init B: %v", err)
	}

	// Device A creates recurring task + checklist + focus settings and pushes.
	created, err := taskA.CreateTask(ctx, service.CreateTaskInput{Title: "Daily standup", Recurrence: "weekdays"})
	if err != nil {
		t.Fatalf("create task A: %v", err)
	}
	step, err := checkA.Add(ctx, created.Code, "Check blockers")
	if err != nil {
		t.Fatalf("add step A: %v", err)
	}
	if _, err := storeA.SaveFocusSettings(ctx, domain.FocusSettings{
		DailyGoalMinutes:  120,
		WeeklyGoalMinutes: 600,
		BreakEveryMinutes: 45,
		UpdatedAt:         nowA,
	}); err != nil {
		t.Fatalf("save focus A: %v", err)
	}
	if _, err := syncA.Push(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("push A: %v", err)
	}

	// Device B pulls -> receives recurrence, checklist and focus settings.
	if _, err := syncB.Pull(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("pull B: %v", err)
	}
	taskOnB, err := storeB.GetTaskBySyncID(ctx, created.SyncID)
	if err != nil || taskOnB.Recurrence != "weekdays" || taskOnB.Checklist.Total != 1 {
		t.Fatalf("expected weekdays + checklist on B, got %+v err=%v", taskOnB, err)
	}

	// Concurrent offline edits to focus_settings.json (B newer -> B wins rebase conflict) + checklist toggle on A.
	if _, err := storeA.SaveFocusSettings(ctx, domain.FocusSettings{
		DailyGoalMinutes:  150,
		WeeklyGoalMinutes: 750,
		BreakEveryMinutes: 40,
		UpdatedAt:         nowA.Add(5 * time.Minute),
	}); err != nil {
		t.Fatalf("save focus A2: %v", err)
	}
	if _, err := checkA.Toggle(ctx, step.ID); err != nil {
		t.Fatalf("toggle step on A: %v", err)
	}
	if _, err := syncA.Push(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("push A2: %v", err)
	}

	if _, err := storeB.SaveFocusSettings(ctx, domain.FocusSettings{
		DailyGoalMinutes:  240,
		WeeklyGoalMinutes: 1200,
		BreakEveryMinutes: 50,
		UpdatedAt:         nowB.Add(15 * time.Minute),
	}); err != nil {
		t.Fatalf("save focus B2: %v", err)
	}

	// Device B syncs -> auto-resolves focus_settings.json conflict (B wins at +15m) and pulls toggled checklist from A.
	resB, err := syncB.Sync(ctx, service.SyncOptions{})
	if err != nil || !resB.Pushed {
		t.Fatalf("sync B2: %+v err=%v", resB, err)
	}
	if _, err := syncA.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("sync A3: %v", err)
	}

	finalFocusA, _ := storeA.GetFocusSettings(ctx)
	finalFocusB, _ := storeB.GetFocusSettings(ctx)
	if finalFocusA.DailyGoalMinutes != 240 || finalFocusB.DailyGoalMinutes != 240 {
		t.Fatalf("expected focus_settings LWW winner 240 on both devices, got A=%+v B=%+v", finalFocusA, finalFocusB)
	}
	itemsB, _, err := checkB.List(ctx, created.Code)
	if err != nil {
		t.Fatalf("checkB.List: %v", err)
	}
	_ = itemsB
	gotB, _ := storeB.GetTaskBySyncID(ctx, created.SyncID)
	if gotB.Checklist.Done != 1 || gotB.Checklist.Total != 1 {
		t.Fatalf("expected toggled checklist 1/1 converged on B, got %+v", gotB.Checklist)
	}
}
