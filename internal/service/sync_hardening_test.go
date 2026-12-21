package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/sync/git"
)

func TestSyncSnapshotMetaCompatibilityValidation(t *testing.T) {
	ctx := context.Background()
	cases := []struct {
		name    string
		content string
		wantErr string
	}{
		{name: "v1_compatible", content: `{"format":"t3-git-sync","schema_version":1}`},
		{name: "v2_compatible", content: `{"format":"t3-git-sync","schema_version":2,"min_compatible_version":1}`},
		{name: "v3_compatible", content: `{"format":"t3-git-sync","schema_version":3,"min_compatible_version":1}`},
		{name: "wrong_format", content: `{"format":"other-app","schema_version":2}`, wantErr: "unsupported sync format"},
		{name: "newer_schema", content: `{"format":"t3-git-sync","schema_version":99}`, wantErr: "upgrade t3"},
		{name: "newer_min_compat", content: `{"format":"t3-git-sync","schema_version":2,"min_compatible_version":99}`, wantErr: "minimum version"},
		{name: "negative_schema", content: `{"format":"t3-git-sync","schema_version":-1}`, wantErr: "invalid sync schema version"},
		{name: "corrupt_json", content: `{not-json`, wantErr: "invalid sync meta.json"},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			if err := os.WriteFile(filepath.Join(dir, "meta.json"), []byte(tc.content), 0o644); err != nil {
				t.Fatalf("write meta.json: %v", err)
			}
			exists, err := service.ValidateSyncSnapshotMeta(dir)
			if !exists {
				t.Fatalf("expected meta.json exists=true")
			}
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("expected compatible, got %v", err)
				}
				return
			}
			if err == nil || !errors.Is(err, domain.ErrInvalidInput) || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("expected ErrInvalidInput containing %q, got %v", tc.wantErr, err)
			}
		})
	}

	// Empty directory without meta.json is allowed (uninitialized repo).
	exists, err := service.ValidateSyncSnapshotMeta(t.TempDir())
	if exists || err != nil {
		t.Fatalf("expected (false, nil) for missing meta.json, got (%v, %v)", exists, err)
	}

	// Verify incompatible snapshot during Pull triggers backup and leaves local DB intact.
	remote := initBareSyncRemote(t)
	now := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }
	store, _, _, taskSvc, _, snap := newTestSnapshotHarnessClock(t, clock)
	_ = store
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Stay intact"}); err != nil {
		t.Fatalf("CreateTask: %v", err)
	}

	root := t.TempDir()
	cfgPath := filepath.Join(root, "sync.json")
	repoDir := filepath.Join(root, "repo")
	backupFile := filepath.Join(root, "safety.bak")
	var backupCalls int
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
		service.WithSyncClock(clock),
		service.WithSyncBackupFunc(func(ctx context.Context, _ string) (string, error) {
			backupCalls++
			if err := os.WriteFile(backupFile, []byte("backup"), 0o600); err != nil {
				return "", err
			}
			return backupFile, nil
		}),
	)

	if _, err := syncSvc.Init(ctx, service.InitSyncInput{Backend: "git", Remote: remote, Branch: "main", LocalDir: repoDir}); err != nil {
		t.Fatalf("Init: %v", err)
	}
	// Corrupt meta.json on a peer clone and push so Pull fetches an incompatible snapshot.
	peerDir := filepath.Join(root, "peer")
	if _, err := gitClient.InitOrClone(ctx, remote, peerDir, "main"); err != nil {
		t.Fatalf("clone peer: %v", err)
	}
	if err := os.WriteFile(filepath.Join(peerDir, "meta.json"), []byte(`{"format":"t3-git-sync","schema_version":99}`), 0o644); err != nil {
		t.Fatalf("write bad peer meta: %v", err)
	}
	if _, _, err := gitClient.CommitAll(ctx, peerDir, "bump incompatible schema"); err != nil {
		t.Fatalf("commit peer: %v", err)
	}
	if err := gitClient.Push(ctx, peerDir, "main"); err != nil {
		t.Fatalf("push peer: %v", err)
	}

	res, err := syncSvc.Pull(ctx, service.SyncOptions{})
	if err == nil || !strings.Contains(err.Error(), "upgrade t3") {
		t.Fatalf("expected incompatible schema error, got res=%+v err=%v", res, err)
	}
	if backupCalls == 0 || res.BackupPath != backupFile {
		t.Fatalf("expected safety backup recorded, calls=%d backup=%q", backupCalls, res.BackupPath)
	}
	gotTask, err := taskSvc.GetTask(ctx, "INBOX-1")
	if err != nil || gotTask.Title != "Stay intact" {
		t.Fatalf("local task was altered despite incompatible schema: %+v err=%v", gotTask, err)
	}
}

func TestSyncServiceSkewedClocksActiveTimerAndPartialFailureRecovery(t *testing.T) {
	ctx := context.Background()
	remote := initBareSyncRemote(t)

	// Device B's clock is skewed 2 hours ahead of Device A.
	nowA := time.Date(2026, 12, 20, 10, 0, 0, 0, time.UTC)
	nowB := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)

	clockA := func() time.Time { return nowA }
	dbPathA := filepath.Join(t.TempDir(), "dev-a.db")
	storeA, err := sqlite.Open(ctx, dbPathA)
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	t.Cleanup(func() { _ = storeA.Close() })
	taskA := service.NewTaskService(storeA, storeA, storeA, service.WithTaskClock(clockA), service.WithCycleRepository(storeA), service.WithLabelRepository(storeA))
	timerA := service.NewTimerService(storeA, storeA, service.WithTimerClock(clockA))
	snapA := service.NewSyncSnapshotStore(storeA, storeA, storeA, storeA, storeA, storeA, clockA,
		service.WithSyncSnapshotChecklists(storeA),
		service.WithSyncSnapshotNotes(storeA),
		service.WithSyncSnapshotGoals(storeA),
	)
	rootA := t.TempDir()
	homeA := t.TempDir()
	gitA := git.NewClient(git.WithEnv([]string{
		"HOME=" + homeA,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))
	var lastBackupA string
	syncA := service.NewSyncService(
		snapA,
		service.WithSyncGitClient(gitA),
		service.WithSyncConfigPath(filepath.Join(rootA, "sync.json")),
		service.WithSyncViewsPath(filepath.Join(rootA, "views.json")),
		service.WithSyncDBPath(dbPathA),
		service.WithSyncClock(clockA),
		service.WithSyncBackupFunc(func(ctx context.Context, _ string) (string, error) {
			p := filepath.Join(rootA, "pre-sync.bak")
			if err := storeA.CreateSnapshotWithOptions(ctx, p, sqlite.SnapshotOptions{Overwrite: true}); err != nil {
				return "", err
			}
			lastBackupA = p
			return p, nil
		}),
	)

	_, taskB, _, syncB, repoDirB := newSyncDeviceHarness(t, &nowB, "dev-b")
	repoDirA := filepath.Join(rootA, "repo")

	// Seed task on A and init both devices.
	if _, err := taskA.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Initial"}); err != nil {
		t.Fatalf("create task on A: %v", err)
	}
	if _, err := syncA.Init(ctx, service.InitSyncInput{Backend: "git", Remote: remote, Branch: "main", LocalDir: repoDirA}); err != nil {
		t.Fatalf("Init A: %v", err)
	}
	if _, err := syncB.Init(ctx, service.InitSyncInput{Backend: "git", Remote: remote, Branch: "main", LocalDir: repoDirB}); err != nil {
		t.Fatalf("Init B: %v", err)
	}

	// Start an ACTIVE LOCAL TIMER on A (must survive remote pull/sync untouched).
	if _, err := timerA.StartTimer(ctx, "INBOX-1", "active local focus"); err != nil {
		t.Fatalf("start timer A: %v", err)
	}

	// Both devices edit INBOX-1: A at 10:05, B (skewed clock) at 12:05 -> B wins LWW deterministically.
	nowA = nowA.Add(5 * time.Minute)
	if _, err := taskA.UpdateTask(ctx, service.UpdateTaskInput{Ref: "INBOX-1", Title: "Edit from A (10:05)"}); err != nil {
		t.Fatalf("update A: %v", err)
	}
	nowB = nowB.Add(5 * time.Minute)
	if _, err := taskB.UpdateTask(ctx, service.UpdateTaskInput{Ref: "INBOX-1", Title: "Edit from B (12:05)"}); err != nil {
		t.Fatalf("update B: %v", err)
	}
	if _, err := syncB.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("sync B: %v", err)
	}

	// Simulate partial failure: remote unavailable during A's push after pull/import.
	if _, err := syncA.Pull(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("pull A: %v", err)
	}
	// Active local timer on A MUST still be running.
	stA, err := timerA.Status(ctx)
	if err != nil || !stA.Active || stA.Task.Code != "INBOX-1" {
		t.Fatalf("expected active local timer preserved across pull, got %+v err=%v", stA, err)
	}
	// Skewed clock winner B applied cleanly on A.
	gotOnA, err := taskA.GetTask(ctx, "INBOX-1")
	if err != nil || gotOnA.Title != "Edit from B (12:05)" {
		t.Fatalf("expected LWW winner from B, got %+v err=%v", gotOnA, err)
	}
	// Safety backup exists and passes integrity check.
	if lastBackupA == "" {
		t.Fatalf("expected pre-sync backup created on A")
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, lastBackupA); err != nil {
		t.Fatalf("pre-sync backup integrity failed: %v", err)
	}

	// Temporarily break remote to simulate push failure after local commit.
	movedRemote := remote + ".offline"
	if err := os.Rename(remote, movedRemote); err != nil {
		t.Fatalf("move remote offline: %v", err)
	}
	if _, err := syncA.Push(ctx, service.SyncOptions{}); err == nil {
		t.Fatalf("expected push failure while remote is offline")
	}
	if err := sqlite.VerifyDatabaseIntegrity(ctx, dbPathA); err != nil {
		t.Fatalf("local DB integrity failed after partial sync failure: %v", err)
	}

	// Restore remote and retry sync -> converges cleanly!
	if err := os.Rename(movedRemote, remote); err != nil {
		t.Fatalf("restore remote: %v", err)
	}
	if _, err := syncA.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("retry sync A after remote restored: %v", err)
	}
	stA, err = timerA.Status(ctx)
	if err != nil || !stA.Active {
		t.Fatalf("expected active timer still running after recovery sync, got %+v err=%v", stA, err)
	}
}

func TestSyncBudgetsRelationsTombstonesAndDeleteReuse(t *testing.T) {
	ctx := context.Background()
	remote := initBareSyncRemote(t)

	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	emptyHome := t.TempDir()
	gitClient := git.NewClient(git.WithEnv([]string{
		"HOME=" + emptyHome,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))

	dbA, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "a.db"))
	if err != nil {
		t.Fatalf("open A: %v", err)
	}
	t.Cleanup(func() { _ = dbA.Close() })
	dbB, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "b.db"))
	if err != nil {
		t.Fatalf("open B: %v", err)
	}
	t.Cleanup(func() { _ = dbB.Close() })

	newSnap := func(st *sqlite.Store) *service.SyncSnapshotStore {
		return service.NewSyncSnapshotStore(st, st, st, st, st, st, clock,
			service.WithSyncSnapshotChecklists(st),
			service.WithSyncSnapshotNotes(st),
			service.WithSyncSnapshotGoals(st),
			service.WithSyncSnapshotBudgets(st),
			service.WithSyncSnapshotRelations(st),
		)
	}
	syncA := service.NewSyncService(newSnap(dbA), service.WithSyncGitClient(gitClient), service.WithSyncClock(clock), service.WithSyncConfigPath(filepath.Join(t.TempDir(), "a.json")))
	syncB := service.NewSyncService(newSnap(dbB), service.WithSyncGitClient(gitClient), service.WithSyncClock(clock), service.WithSyncConfigPath(filepath.Join(t.TempDir(), "b.json")))
	taskA := service.NewTaskService(dbA, dbA, dbA, service.WithTaskClock(clock))
	budgetA := service.NewBudgetService(dbA, dbA, dbA, dbA, dbA, service.WithBudgetClock(clock))
	relA := service.NewRelationService(dbA, dbA, service.WithRelationClock(clock))
	relB := service.NewRelationService(dbB, dbB, service.WithRelationClock(clock))

	// Init A & B against bare remote.
	if _, err := syncA.Init(ctx, service.InitSyncInput{Backend: "git", Remote: remote, Branch: "main", LocalDir: filepath.Join(t.TempDir(), "repoA")}); err != nil {
		t.Fatalf("init A: %v", err)
	}
	if _, err := syncB.Init(ctx, service.InitSyncInput{Backend: "git", Remote: remote, Branch: "main", LocalDir: filepath.Join(t.TempDir(), "repoB")}); err != nil {
		t.Fatalf("init B: %v", err)
	}

	// Create tasks, project budget, and relation on A -> sync to B.
	t1, err := taskA.CreateTask(ctx, service.CreateTaskInput{Title: "Task 1"})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	t2, err := taskA.CreateTask(ctx, service.CreateTaskInput{Title: "Task 2"})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}
	if _, err := budgetA.Set(ctx, service.SetBudgetInput{ProjectKey: "INBOX", TargetMinutes: 180}); err != nil {
		t.Fatalf("set budget A: %v", err)
	}
	if _, err := relA.Add(ctx, t1.Code, string(domain.RelationRelated), t2.Code); err != nil {
		t.Fatalf("add rel A: %v", err)
	}
	if _, err := syncA.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("sync A1: %v", err)
	}
	if _, err := syncB.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("sync B1: %v", err)
	}

	budsB, err := dbB.ListBudgets(ctx)
	if err != nil || len(budsB) != 1 || budsB[0].TargetMinutes != 180 {
		t.Fatalf("expected budget synced to B, got %+v err=%v", budsB, err)
	}
	relsB, err := dbB.ListAllRelations(ctx)
	if err != nil || len(relsB) != 1 {
		t.Fatalf("expected relation synced to B, got %+v err=%v", relsB, err)
	}

	// Delete budget & relation on A, plus delete INBOX-2 and create new task (reusing INBOX-2).
	now = now.Add(time.Minute)
	if err := budgetA.Delete(ctx, service.BudgetScopeInput{ProjectKey: "INBOX"}); err != nil {
		t.Fatalf("delete budget A: %v", err)
	}
	if err := relA.Remove(ctx, t1.Code, string(domain.RelationRelated), t2.Code); err != nil {
		t.Fatalf("remove rel A: %v", err)
	}
	if err := taskA.DeleteTask(ctx, t2.Code); err != nil {
		t.Fatalf("delete t2 A: %v", err)
	}
	t2New, err := taskA.CreateTask(ctx, service.CreateTaskInput{Title: "Task 2 replacement"})
	if err != nil {
		t.Fatalf("create t2New: %v", err)
	}
	if t2New.Code != "INBOX-2" {
		t.Fatalf("expected reused code INBOX-2, got %q", t2New.Code)
	}
	if _, err := syncA.Sync(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("sync A2: %v", err)
	}
	resB2, err := syncB.Sync(ctx, service.SyncOptions{})
	if err != nil {
		t.Fatalf("sync B2: %v", err)
	}
	if resB2.Summary.TasksRenumbered != 0 {
		t.Fatalf("expected no false code collision renumbering, got summary=%+v", resB2.Summary)
	}
	if budsB, err = dbB.ListBudgets(ctx); err != nil || len(budsB) != 0 {
		t.Fatalf("expected budget deletion synced to B, got %+v err=%v", budsB, err)
	}
	if relsBItems, err := relB.List(ctx, t1.Code); err != nil || len(relsBItems) != 0 {
		t.Fatalf("expected relation deletion synced to B (not resurrected), got %+v err=%v", relsBItems, err)
	}
	gotNewOnB, err := dbB.GetTaskByCode(ctx, "INBOX-2")
	if err != nil || gotNewOnB.Title != "Task 2 replacement" {
		t.Fatalf("expected INBOX-2 replacement on B, got %+v err=%v", gotNewOnB, err)
	}
}

func TestSyncServiceInitDoesNotSaveConfigOnImportFailure(t *testing.T) {
	ctx := context.Background()
	remote := initBareSyncRemote(t)

	// Push an incompatible schema_version=99 snapshot into remote.
	seedDir := filepath.Join(t.TempDir(), "seed")
	emptyHome := t.TempDir()
	client := git.NewClient(git.WithEnv([]string{
		"HOME=" + emptyHome,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))
	if _, err := client.InitOrClone(ctx, remote, seedDir, "main"); err != nil {
		t.Fatalf("init seed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "meta.json"), []byte(`{"format":"t3-git-sync","schema_version":99}`), 0o644); err != nil {
		t.Fatalf("write meta: %v", err)
	}
	if _, _, err := client.CommitAll(ctx, seedDir, "future schema"); err != nil {
		t.Fatalf("commit seed: %v", err)
	}
	if err := client.Push(ctx, seedDir, "main"); err != nil {
		t.Fatalf("push seed: %v", err)
	}

	db, err := sqlite.Open(ctx, filepath.Join(t.TempDir(), "local.db"))
	if err != nil {
		t.Fatalf("open db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	now := time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC)
	snap := service.NewSyncSnapshotStore(db, db, db, db, db, db, func() time.Time { return now })
	cfgPath := filepath.Join(t.TempDir(), "sync.json")
	svc := service.NewSyncService(snap, service.WithSyncGitClient(client), service.WithSyncConfigPath(cfgPath))

	_, err = svc.Init(ctx, service.InitSyncInput{
		Backend:  "git",
		Remote:   remote,
		Branch:   "main",
		LocalDir: filepath.Join(t.TempDir(), "repo"),
	})
	if err == nil {
		t.Fatalf("expected Init error on incompatible schema")
	}
	if _, statErr := os.Stat(cfgPath); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("expected sync.json NOT saved on failed Init, stat err=%v", statErr)
	}
}
