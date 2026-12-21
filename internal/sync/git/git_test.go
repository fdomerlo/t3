package git

import (
	"context"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func initBareRemote(t *testing.T, dir string) {
	t.Helper()
	cmd := exec.Command("git", "init", "--bare", "-b", "main", dir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, string(out))
	}
}

func isolatedClient(t *testing.T) *Client {
	t.Helper()
	emptyHome := t.TempDir()
	return NewClient(WithEnv([]string{
		"HOME=" + emptyHome,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))
}

func TestClientInitCommitPullConflictAndPush(t *testing.T) {
	ctx := context.Background()
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	initBareRemote(t, remoteDir)

	client := isolatedClient(t)
	if err := client.CheckInstalled(); err != nil {
		t.Fatalf("CheckInstalled: %v", err)
	}
	if err := client.VerifyRemote(ctx, remoteDir); err != nil {
		t.Fatalf("VerifyRemote: %v", err)
	}
	if err := client.VerifyRemote(ctx, filepath.Join(t.TempDir(), "missing.git")); !errors.Is(err, ErrRemoteUnreachable) {
		t.Fatalf("expected ErrRemoteUnreachable, got %v", err)
	}

	dirA := filepath.Join(t.TempDir(), "dev-a")
	clonedA, err := client.InitOrClone(ctx, remoteDir, dirA, "main")
	if err != nil {
		t.Fatalf("InitOrClone A: %v", err)
	}
	if clonedA {
		t.Fatalf("expected clonedA=false on empty bare remote")
	}

	// Empty commit should be a no-op.
	committed, _, err := client.CommitAll(ctx, dirA, "empty")
	if err != nil || committed {
		t.Fatalf("expected no commit on clean dir, committed=%v err=%v", committed, err)
	}

	if err := os.WriteFile(filepath.Join(dirA, "shared.json"), []byte("v1\n"), 0o644); err != nil {
		t.Fatalf("write shared.json: %v", err)
	}
	committed, sha, err := client.CommitAll(ctx, dirA, "initial commit")
	if err != nil || !committed || sha == "" {
		t.Fatalf("CommitAll A: committed=%v sha=%q err=%v", committed, sha, err)
	}
	if err := client.Push(ctx, dirA, "main"); err != nil {
		t.Fatalf("Push A: %v", err)
	}

	// Device B clones from bare remote.
	dirB := filepath.Join(t.TempDir(), "dev-b")
	clonedB, err := client.InitOrClone(ctx, remoteDir, dirB, "main")
	if err != nil || !clonedB {
		t.Fatalf("InitOrClone B: cloned=%v err=%v", clonedB, err)
	}

	stB, err := client.Status(ctx, dirB, "main", true)
	if err != nil || stB.State != StateSynced || stB.LastCommitAt == nil {
		t.Fatalf("unexpected status B: %+v err=%v", stB, err)
	}

	// Concurrent modification on shared.json on both A (pushed) and B (local).
	if err := os.WriteFile(filepath.Join(dirA, "shared.json"), []byte("from-A\n"), 0o644); err != nil {
		t.Fatalf("write A: %v", err)
	}
	if _, _, err := client.CommitAll(ctx, dirA, "update A"); err != nil {
		t.Fatalf("commit A: %v", err)
	}
	if err := client.Push(ctx, dirA, "main"); err != nil {
		t.Fatalf("push A2: %v", err)
	}

	if err := os.WriteFile(filepath.Join(dirB, "shared.json"), []byte("from-B\n"), 0o644); err != nil {
		t.Fatalf("write B: %v", err)
	}
	if _, _, err := client.CommitAll(ctx, dirB, "update B"); err != nil {
		t.Fatalf("commit B: %v", err)
	}

	// Push from B before pull fails with ErrConflict.
	if err := client.Push(ctx, dirB, "main"); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict pushing stale B, got %v", err)
	}

	stBDiverged, err := client.Status(ctx, dirB, "main", true)
	if err != nil || stBDiverged.State != StateDiverged || stBDiverged.Ahead != 1 || stBDiverged.Behind != 1 {
		t.Fatalf("expected diverged status on B, got %+v err=%v", stBDiverged, err)
	}

	// PullRebase without resolver aborts cleanly and returns ErrConflict.
	if _, err := client.PullRebase(ctx, dirB, "main", nil); !errors.Is(err, ErrConflict) {
		t.Fatalf("expected ErrConflict without resolver, got %v", err)
	}
	if client.isRebaseInProgress(dirB) {
		t.Fatalf("expected rebase aborted cleanly after ErrConflict")
	}

	// PullRebase with custom resolver resolves conflict and lets Push succeed.
	pullRes, err := client.PullRebase(ctx, dirB, "main", func(ctx context.Context, in ConflictInput) (ConflictResolution, error) {
		if !in.HasOurs || !in.HasTheirs {
			t.Fatalf("expected both conflict blobs, got ours=%v theirs=%v", in.HasOurs, in.HasTheirs)
		}
		return ConflictResolution{Content: []byte("merged:" + strings.TrimSpace(string(in.Ours)) + "+" + strings.TrimSpace(string(in.Theirs)) + "\n")}, nil
	})
	if err != nil || !pullRes.Updated || len(pullRes.ResolvedConflicts) != 1 {
		t.Fatalf("expected resolved PullRebase, got %+v err=%v", pullRes, err)
	}
	if err := client.Push(ctx, dirB, "main"); err != nil {
		t.Fatalf("push B after resolved rebase: %v", err)
	}

	// Pull back onto A and verify merged content.
	pullA, err := client.PullRebase(ctx, dirA, "main", nil)
	if err != nil || !pullA.Updated {
		t.Fatalf("pull A: %+v err=%v", pullA, err)
	}
	gotA, err := os.ReadFile(filepath.Join(dirA, "shared.json"))
	if err != nil || !strings.Contains(string(gotA), "merged:") {
		t.Fatalf("expected merged content in A, got %q err=%v", string(gotA), err)
	}
}

func TestHasRemoteBranchExactMatchAndInitOrClone(t *testing.T) {
	heads := "abc123\trefs/heads/main-v2\ndef456\trefs/heads/maintenance\n"
	if hasRemoteBranch(heads, "main") {
		t.Fatalf("expected main not to match main-v2 or maintenance")
	}
	if !hasRemoteBranch(heads, "main-v2") {
		t.Fatalf("expected exact match for main-v2")
	}

	// Verify InitOrClone succeeds when remote only has main-v2 and caller requests main.
	ctx := context.Background()
	remoteDir := filepath.Join(t.TempDir(), "remote-prefix.git")
	cmd := exec.Command("git", "init", "--bare", "-b", "main-v2", remoteDir)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, string(out))
	}
	client := isolatedClient(t)
	seedDir := filepath.Join(t.TempDir(), "seed")
	if _, err := client.InitOrClone(ctx, remoteDir, seedDir, "main-v2"); err != nil {
		t.Fatalf("InitOrClone seed: %v", err)
	}
	if err := os.WriteFile(filepath.Join(seedDir, "a.txt"), []byte("hi\n"), 0o644); err != nil {
		t.Fatalf("write a.txt: %v", err)
	}
	if _, _, err := client.CommitAll(ctx, seedDir, "seed"); err != nil {
		t.Fatalf("CommitAll seed: %v", err)
	}
	if err := client.Push(ctx, seedDir, "main-v2"); err != nil {
		t.Fatalf("Push seed: %v", err)
	}

	cloneDir := filepath.Join(t.TempDir(), "clone-main")
	cloned, err := client.InitOrClone(ctx, remoteDir, cloneDir, "main")
	if err != nil || !cloned {
		t.Fatalf("expected InitOrClone(main) to fall back cleanly when only main-v2 exists, cloned=%v err=%v", cloned, err)
	}
}

func TestVerifyRemoteRedactsCredentialsInError(t *testing.T) {
	client := isolatedClient(t)
	secret := "s3cret_git_tok"
	err := client.VerifyRemote(context.Background(), "https://user:"+secret+"@127.0.0.1:1/org/repo.git")
	if err == nil {
		t.Fatalf("expected VerifyRemote error")
	}
	if strings.Contains(err.Error(), secret) {
		t.Fatalf("VerifyRemote leaked secret: %v", err)
	}
}
