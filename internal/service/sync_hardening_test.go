package service_test

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
	"github.com/fdomerlo/tui-task-traker/internal/sync/git"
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
