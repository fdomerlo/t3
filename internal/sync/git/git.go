package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

var (
	ErrGitNotFound       = errors.New("git not found in PATH")
	ErrRemoteUnreachable = errors.New("git remote unreachable")
	ErrConflict          = errors.New("git sync conflict")
)

// RepoState describes the synchronization state of the local Git repository.
type RepoState string

const (
	StateUnconfigured RepoState = "unconfigured"
	StateSynced       RepoState = "synced"
	StateAhead        RepoState = "ahead"
	StateBehind       RepoState = "behind"
	StateDiverged     RepoState = "diverged"
)

// RepoStatus summarizes local vs remote Git repository state.
type RepoStatus struct {
	Branch       string     `json:"branch"`
	Remote       string     `json:"remote,omitempty"`
	State        RepoState  `json:"state"`
	Ahead        int        `json:"ahead"`
	Behind       int        `json:"behind"`
	Dirty        bool       `json:"dirty"`
	LastCommitAt *time.Time `json:"last_commit_at,omitempty"`
	LastSHA      string     `json:"last_sha,omitempty"`
}

// ConflictInput carries both sides of a conflicted file during git pull --rebase.
type ConflictInput struct {
	Path      string
	Ours      []byte
	HasOurs   bool
	Theirs    []byte
	HasTheirs bool
}

// ConflictResolution instructs PullRebase how to resolve a conflicted path.
type ConflictResolution struct {
	Content []byte
	Delete  bool
}

// ConflictResolver resolves a single conflicted relative path.
type ConflictResolver func(ctx context.Context, in ConflictInput) (ConflictResolution, error)

// PullResult reports the outcome of PullRebase.
type PullResult struct {
	Updated           bool     `json:"updated"`
	ResolvedConflicts []string `json:"resolved_conflicts,omitempty"`
}

// Client wraps invocations to the system git binary.
type Client struct {
	gitBin string
	env    []string
}

type Option func(*Client)

// WithGitBinary overrides the git executable path (useful in tests).
func WithGitBinary(path string) Option {
	return func(c *Client) {
		if strings.TrimSpace(path) != "" {
			c.gitBin = strings.TrimSpace(path)
		}
	}
}

// WithEnv overrides extra environment variables passed to git subprocesses.
func WithEnv(env []string) Option {
	return func(c *Client) {
		if len(env) > 0 {
			c.env = append([]string(nil), env...)
		}
	}
}

func NewClient(opts ...Option) *Client {
	c := &Client{}
	for _, opt := range opts {
		if opt != nil {
			opt(c)
		}
	}
	return c
}

func (c *Client) resolveBin() (string, error) {
	if c != nil && strings.TrimSpace(c.gitBin) != "" {
		return c.gitBin, nil
	}
	bin, err := exec.LookPath("git")
	if err != nil {
		return "", fmt.Errorf("%w: install git and ensure SSH or Git credentials are configured", ErrGitNotFound)
	}
	return bin, nil
}

// CheckInstalled verifies that git is available in PATH.
func (c *Client) CheckInstalled() error {
	_, err := c.resolveBin()
	return err
}

// IsRepo reports whether dir exists and contains a .git directory or file.
func IsRepo(dir string) bool {
	if strings.TrimSpace(dir) == "" {
		return false
	}
	_, err := os.Stat(filepath.Join(dir, ".git"))
	return err == nil
}

// VerifyRemote checks connectivity and authentication to remoteURL without mutating local state.
func (c *Client) VerifyRemote(ctx context.Context, remoteURL string) error {
	remoteURL = strings.TrimSpace(remoteURL)
	if remoteURL == "" {
		return fmt.Errorf("%w: remote URL cannot be empty", ErrRemoteUnreachable)
	}
	if _, _, err := c.run(ctx, "", "ls-remote", "--heads", "--", remoteURL); err != nil {
		return fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
	}
	return nil
}

// InitOrClone initializes or clones remoteURL into localDir on branch.
// It returns cloned=true when the remote already had refs/commits.
func (c *Client) InitOrClone(ctx context.Context, remoteURL, localDir, branch string) (bool, error) {
	remoteURL = strings.TrimSpace(remoteURL)
	localDir = strings.TrimSpace(localDir)
	branch = strings.TrimSpace(branch)
	if branch == "" {
		branch = "main"
	}
	if remoteURL == "" {
		return false, fmt.Errorf("%w: remote URL cannot be empty", ErrRemoteUnreachable)
	}
	if localDir == "" {
		return false, fmt.Errorf("local sync directory cannot be empty")
	}

	headsOut, _, err := c.run(ctx, "", "ls-remote", "--heads", "--", remoteURL)
	if err != nil {
		return false, fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
	}
	hasRemoteHeads := strings.TrimSpace(headsOut) != ""

	if IsRepo(localDir) {
		if _, _, err := c.run(ctx, localDir, "remote", "set-url", "--", "origin", remoteURL); err != nil {
			if _, _, addErr := c.run(ctx, localDir, "remote", "add", "--", "origin", remoteURL); addErr != nil {
				return false, fmt.Errorf("configure git origin: %w", err)
			}
		}
		if err := c.ensureIdentity(ctx, localDir); err != nil {
			return false, err
		}
		if hasRemoteHeads {
			if _, _, err := c.run(ctx, localDir, "fetch", "origin"); err != nil {
				return false, fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
			}
			return true, nil
		}
		return false, nil
	}

	if entries, err := os.ReadDir(localDir); err == nil && len(entries) > 0 {
		return false, fmt.Errorf("sync directory %q already exists and is not a git repository", localDir)
	} else if err == nil {
		_ = os.Remove(localDir)
	}

	parentDir := filepath.Dir(localDir)
	if err := os.MkdirAll(parentDir, 0o755); err != nil {
		return false, fmt.Errorf("create sync parent directory %q: %w", parentDir, err)
	}

	if hasRemoteHeads {
		if hasRemoteBranch(headsOut, branch) {
			if _, _, err := c.run(ctx, "", "clone", "--branch", branch, "--single-branch", "--", remoteURL, localDir); err != nil {
				return false, fmt.Errorf("clone sync repository: %w", err)
			}
		} else {
			if _, _, err := c.run(ctx, "", "clone", "--", remoteURL, localDir); err != nil {
				return false, fmt.Errorf("clone sync repository: %w", err)
			}
			if _, _, err := c.run(ctx, localDir, "checkout", "-B", branch); err != nil {
				return false, fmt.Errorf("switch to branch %q: %w", branch, err)
			}
		}
		if err := c.ensureIdentity(ctx, localDir); err != nil {
			return false, err
		}
		return true, nil
	}

	if err := os.MkdirAll(localDir, 0o755); err != nil {
		return false, fmt.Errorf("create sync directory %q: %w", localDir, err)
	}
	if _, _, err := c.run(ctx, localDir, "init", "-b", branch); err != nil {
		return false, fmt.Errorf("init git repository: %w", err)
	}
	if _, _, err := c.run(ctx, localDir, "remote", "add", "--", "origin", remoteURL); err != nil {
		return false, fmt.Errorf("add origin remote: %w", err)
	}
	if err := c.ensureIdentity(ctx, localDir); err != nil {
		return false, err
	}
	return false, nil
}

func (c *Client) ensureIdentity(ctx context.Context, localDir string) error {
	nameOut, _, err := c.run(ctx, localDir, "config", "--get", "user.name")
	if err != nil || strings.TrimSpace(nameOut) == "" {
		if _, _, setErr := c.run(ctx, localDir, "config", "--local", "user.name", "t3-sync"); setErr != nil {
			return fmt.Errorf("configure local git user.name: %w", setErr)
		}
	}
	emailOut, _, err := c.run(ctx, localDir, "config", "--get", "user.email")
	if err != nil || strings.TrimSpace(emailOut) == "" {
		if _, _, setErr := c.run(ctx, localDir, "config", "--local", "user.email", "t3-sync@local"); setErr != nil {
			return fmt.Errorf("configure local git user.email: %w", setErr)
		}
	}
	return nil
}

// Status inspects local working tree state and ahead/behind counts against origin/<branch>.
func (c *Client) Status(ctx context.Context, localDir, branch string, fetch bool) (RepoStatus, error) {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !IsRepo(localDir) {
		return RepoStatus{Branch: branch, State: StateUnconfigured}, nil
	}

	st := RepoStatus{
		Branch: branch,
		State:  StateSynced,
	}
	if remoteOut, _, err := c.run(ctx, localDir, "remote", "get-url", "origin"); err == nil {
		st.Remote = strings.TrimSpace(remoteOut)
	}

	if fetch {
		if _, _, err := c.run(ctx, localDir, "fetch", "origin"); err != nil {
			return st, fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
		}
	}

	porcelain, _, err := c.run(ctx, localDir, "status", "--porcelain")
	if err != nil {
		return st, fmt.Errorf("git status: %w", err)
	}
	st.Dirty = strings.TrimSpace(porcelain) != ""

	hasHead := false
	if shaOut, _, err := c.run(ctx, localDir, "rev-parse", "--verify", "HEAD"); err == nil {
		hasHead = true
		st.LastSHA = strings.TrimSpace(shaOut)
		if tsOut, _, err := c.run(ctx, localDir, "log", "-1", "--format=%cI"); err == nil {
			if parsed, parseErr := time.Parse(time.RFC3339, strings.TrimSpace(tsOut)); parseErr == nil {
				utc := parsed.UTC()
				st.LastCommitAt = &utc
			}
		}
	}

	remoteRef := "origin/" + branch
	hasRemoteRef := false
	if _, _, err := c.run(ctx, localDir, "rev-parse", "--verify", remoteRef); err == nil {
		hasRemoteRef = true
	}

	switch {
	case hasHead && hasRemoteRef:
		countsOut, _, err := c.run(ctx, localDir, "rev-list", "--left-right", "--count", "HEAD..."+remoteRef)
		if err != nil {
			return st, fmt.Errorf("compute ahead/behind: %w", err)
		}
		fields := strings.Fields(countsOut)
		if len(fields) == 2 {
			st.Ahead, _ = strconv.Atoi(fields[0])
			st.Behind, _ = strconv.Atoi(fields[1])
		}
	case hasHead && !hasRemoteRef:
		countOut, _, err := c.run(ctx, localDir, "rev-list", "--count", "HEAD")
		if err == nil {
			st.Ahead, _ = strconv.Atoi(strings.TrimSpace(countOut))
		}
	case !hasHead && hasRemoteRef:
		countOut, _, err := c.run(ctx, localDir, "rev-list", "--count", remoteRef)
		if err == nil {
			st.Behind, _ = strconv.Atoi(strings.TrimSpace(countOut))
		}
	}

	switch {
	case st.Ahead > 0 && st.Behind > 0:
		st.State = StateDiverged
	case st.Behind > 0 && st.Dirty:
		st.State = StateDiverged
	case st.Behind > 0:
		st.State = StateBehind
	case st.Ahead > 0 || st.Dirty:
		st.State = StateAhead
	default:
		st.State = StateSynced
	}

	return st, nil
}

// CommitAll stages all changes in localDir and creates a commit when the working tree is dirty.
func (c *Client) CommitAll(ctx context.Context, localDir, message string) (bool, string, error) {
	if !IsRepo(localDir) {
		return false, "", fmt.Errorf("sync directory %q is not a git repository", localDir)
	}
	porcelain, _, err := c.run(ctx, localDir, "status", "--porcelain")
	if err != nil {
		return false, "", fmt.Errorf("check git status: %w", err)
	}
	if strings.TrimSpace(porcelain) == "" {
		return false, "", nil
	}

	if err := c.ensureIdentity(ctx, localDir); err != nil {
		return false, "", err
	}
	if _, _, err := c.run(ctx, localDir, "add", "-A"); err != nil {
		return false, "", fmt.Errorf("stage changes: %w", err)
	}
	if strings.TrimSpace(message) == "" {
		message = "t3 sync"
	}
	if _, _, err := c.run(ctx, localDir, "commit", "-m", message); err != nil {
		return false, "", fmt.Errorf("commit sync snapshot: %w", err)
	}
	shaOut, _, err := c.run(ctx, localDir, "rev-parse", "--short", "HEAD")
	if err != nil {
		return true, "", nil
	}
	return true, strings.TrimSpace(shaOut), nil
}

// PullRebase fetches origin/<branch> and rebases local commits onto it.
// When resolver is provided, merge conflicts are resolved per-file; on any failure,
// any in-progress rebase is aborted so the repository stays clean.
func (c *Client) PullRebase(ctx context.Context, localDir, branch string, resolver ConflictResolver) (PullResult, error) {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !IsRepo(localDir) {
		return PullResult{}, fmt.Errorf("sync directory %q is not a git repository", localDir)
	}

	headsOut, _, err := c.run(ctx, localDir, "ls-remote", "--heads", "origin", branch)
	if err != nil {
		return PullResult{}, fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
	}
	if strings.TrimSpace(headsOut) == "" {
		// Remote branch does not exist yet (fresh remote repo).
		return PullResult{}, nil
	}

	if _, _, err := c.run(ctx, localDir, "fetch", "origin", branch); err != nil {
		return PullResult{}, fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
	}

	// If local repo has no commits yet (unborn HEAD), fast-forward by checking out origin/<branch>.
	if _, _, err := c.run(ctx, localDir, "rev-parse", "--verify", "HEAD"); err != nil {
		if _, _, coErr := c.run(ctx, localDir, "checkout", "-B", branch, "origin/"+branch); coErr != nil {
			return PullResult{}, fmt.Errorf("checkout remote branch %q: %w", branch, coErr)
		}
		return PullResult{Updated: true}, nil
	}

	beforeSHA, _, _ := c.run(ctx, localDir, "rev-parse", "HEAD")
	beforeSHA = strings.TrimSpace(beforeSHA)

	var result PullResult
	_, _, pullErr := c.run(ctx, localDir, "rebase", "origin/"+branch)
	if pullErr != nil {
		if !c.isRebaseInProgress(localDir) {
			return result, fmt.Errorf("git rebase origin/%s: %w", branch, pullErr)
		}

		for c.isRebaseInProgress(localDir) {
			conflicts, err := c.conflictedFiles(ctx, localDir)
			if err != nil {
				c.abortRebase(ctx, localDir)
				return result, err
			}
			if len(conflicts) == 0 {
				c.abortRebase(ctx, localDir)
				return result, fmt.Errorf("git rebase failed without resolvable conflicts: %w", pullErr)
			}
			if resolver == nil {
				c.abortRebase(ctx, localDir)
				return result, fmt.Errorf("%w: conflicts in %s", ErrConflict, strings.Join(conflicts, ", "))
			}

			for _, relPath := range conflicts {
				oursBytes, hasOurs := c.readStageBlob(ctx, localDir, 2, relPath)
				theirsBytes, hasTheirs := c.readStageBlob(ctx, localDir, 3, relPath)
				res, resErr := resolver(ctx, ConflictInput{
					Path:      relPath,
					Ours:      oursBytes,
					HasOurs:   hasOurs,
					Theirs:    theirsBytes,
					HasTheirs: hasTheirs,
				})
				if resErr != nil {
					c.abortRebase(ctx, localDir)
					return result, resErr
				}

				absPath := filepath.Join(localDir, filepath.FromSlash(relPath))
				if res.Delete {
					_ = os.Remove(absPath)
					if _, _, rmErr := c.run(ctx, localDir, "rm", "--ignore-unmatch", "--", relPath); rmErr != nil {
						c.abortRebase(ctx, localDir)
						return result, fmt.Errorf("stage conflict removal %s: %w", relPath, rmErr)
					}
				} else {
					if mkErr := os.MkdirAll(filepath.Dir(absPath), 0o755); mkErr != nil {
						c.abortRebase(ctx, localDir)
						return result, fmt.Errorf("create dir for resolved %s: %w", relPath, mkErr)
					}
					if wErr := os.WriteFile(absPath, res.Content, 0o644); wErr != nil {
						c.abortRebase(ctx, localDir)
						return result, fmt.Errorf("write resolved %s: %w", relPath, wErr)
					}
					if _, _, addErr := c.run(ctx, localDir, "add", "--", relPath); addErr != nil {
						c.abortRebase(ctx, localDir)
						return result, fmt.Errorf("stage resolved %s: %w", relPath, addErr)
					}
				}
				result.ResolvedConflicts = append(result.ResolvedConflicts, relPath)
			}

			if _, _, contErr := c.runWithEnv(ctx, localDir, []string{"GIT_EDITOR=true"}, "rebase", "--continue"); contErr != nil {
				if c.isRebaseInProgress(localDir) {
					// Next commit in the rebase queue may also have conflicts; check on next iteration.
					moreConflicts, _ := c.conflictedFiles(ctx, localDir)
					if len(moreConflicts) > 0 {
						continue
					}
				}
				c.abortRebase(ctx, localDir)
				return result, fmt.Errorf("continue git rebase: %w", contErr)
			}
		}
	}

	afterSHA, _, _ := c.run(ctx, localDir, "rev-parse", "HEAD")
	result.Updated = strings.TrimSpace(afterSHA) != beforeSHA || len(result.ResolvedConflicts) > 0
	return result, nil
}

// Push pushes the local branch to origin.
func (c *Client) Push(ctx context.Context, localDir, branch string) error {
	if strings.TrimSpace(branch) == "" {
		branch = "main"
	}
	if !IsRepo(localDir) {
		return fmt.Errorf("sync directory %q is not a git repository", localDir)
	}
	if _, _, err := c.run(ctx, localDir, "rev-parse", "--verify", "HEAD"); err != nil {
		// Nothing committed yet.
		return nil
	}
	if _, combined, err := c.run(ctx, localDir, "push", "-u", "origin", branch); err != nil {
		lower := strings.ToLower(combined)
		if strings.Contains(lower, "non-fast-forward") || strings.Contains(lower, "fetch first") || strings.Contains(lower, "rejected") {
			return fmt.Errorf("%w: remote has newer commits; run pull or sync first", ErrConflict)
		}
		return fmt.Errorf("%w: %v", ErrRemoteUnreachable, err)
	}
	return nil
}

func (c *Client) isRebaseInProgress(localDir string) bool {
	for _, sub := range []string{".git/rebase-merge", ".git/rebase-apply"} {
		if _, err := os.Stat(filepath.Join(localDir, filepath.FromSlash(sub))); err == nil {
			return true
		}
	}
	return false
}

func (c *Client) abortRebase(ctx context.Context, localDir string) {
	if c.isRebaseInProgress(localDir) {
		_, _, _ = c.run(ctx, localDir, "rebase", "--abort")
	}
}

func (c *Client) conflictedFiles(ctx context.Context, localDir string) ([]string, error) {
	out, _, err := c.run(ctx, localDir, "diff", "--name-only", "--diff-filter=U")
	if err != nil {
		return nil, fmt.Errorf("list conflicted files: %w", err)
	}
	var files []string
	for _, line := range strings.Split(out, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed != "" {
			files = append(files, trimmed)
		}
	}
	return files, nil
}

func (c *Client) readStageBlob(ctx context.Context, localDir string, stage int, relPath string) ([]byte, bool) {
	bin, err := c.resolveBin()
	if err != nil {
		return nil, false
	}
	spec := fmt.Sprintf(":%d:%s", stage, relPath)
	cmd := exec.CommandContext(ctx, bin, "-C", localDir, "show", spec)
	cmd.Env = c.subprocessEnv(nil)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return nil, false
	}
	return stdout.Bytes(), true
}

func (c *Client) run(ctx context.Context, dir string, args ...string) (string, string, error) {
	return c.runWithEnv(ctx, dir, nil, args...)
}

func (c *Client) runWithEnv(ctx context.Context, dir string, extraEnv []string, args ...string) (string, string, error) {
	bin, err := c.resolveBin()
	if err != nil {
		return "", "", err
	}
	cmdArgs := args
	if strings.TrimSpace(dir) != "" {
		cmdArgs = append([]string{"-C", dir}, args...)
	}
	cmd := exec.CommandContext(ctx, bin, cmdArgs...)
	cmd.Env = c.subprocessEnv(extraEnv)

	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		combined := strings.TrimSpace(stdout.String() + "\n" + stderr.String())
		safeArgs := redactGitText(strings.Join(args, " "))
		if combined != "" {
			return stdout.String(), redactGitText(combined), fmt.Errorf("git %s: %w: %s", safeArgs, err, redactGitText(combined))
		}
		return stdout.String(), combined, fmt.Errorf("git %s: %w", safeArgs, err)
	}
	return stdout.String(), strings.TrimSpace(stdout.String() + "\n" + stderr.String()), nil
}

func hasRemoteBranch(headsOut, branch string) bool {
	want := "\trefs/heads/" + strings.TrimSpace(branch)
	for _, line := range strings.Split(headsOut, "\n") {
		if strings.HasSuffix(strings.TrimSpace(line), want) {
			return true
		}
	}
	return false
}

func redactGitText(s string) string {
	out := s
	offset := 0
	for {
		rel := strings.Index(out[offset:], "://")
		if rel < 0 {
			break
		}
		schemeEnd := offset + rel + 3
		rest := out[schemeEnd:]
		authEnd := strings.IndexAny(rest, "/?# \t\r\n\"'<>")
		if authEnd < 0 {
			authEnd = len(rest)
		}
		authority := rest[:authEnd]
		atIdx := strings.LastIndex(authority, "@")
		if atIdx < 0 {
			offset = schemeEnd + authEnd
			continue
		}
		out = out[:schemeEnd] + "***" + rest[atIdx:]
		offset = schemeEnd + len("***") + (authEnd - atIdx)
	}
	return out
}

func (c *Client) subprocessEnv(extra []string) []string {
	env := os.Environ()
	env = append(env, "GIT_TERMINAL_PROMPT=0")
	if c != nil && len(c.env) > 0 {
		env = append(env, c.env...)
	}
	if len(extra) > 0 {
		env = append(env, extra...)
	}
	return env
}
