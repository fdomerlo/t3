package service

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/sync/config"
	"github.com/fdomerlo/t3/internal/sync/git"
)

// RcloneBackend abstracts rclone push/pull so service does not depend on storage/sqlite directly.
type RcloneBackend interface {
	Push(ctx context.Context, dbPath string, remote string) (string, error)
	Pull(ctx context.Context, dbPath string, remote string) (backupPath string, err error)
}

// InitSyncInput configures `t3 sync init` / TUI repo setup.
type InitSyncInput struct {
	Backend      string
	Remote       string
	Branch       string
	LocalDir     string
	IncludeViews *bool
}

// SyncOptions configures Pull, Push, and Sync operations.
type SyncOptions struct {
	Overrides     config.Overrides
	NoAutoResolve bool
}

// SyncStatus describes the effective sync configuration and repo state.
type SyncStatus struct {
	Configured   bool           `json:"configured"`
	Backend      string         `json:"backend"`
	Remote       string         `json:"remote"`
	Branch       string         `json:"branch,omitempty"`
	LocalDir     string         `json:"local_dir,omitempty"`
	DeviceID     string         `json:"device_id,omitempty"`
	IncludeViews bool           `json:"include_views"`
	ConfigPath   string         `json:"config_path,omitempty"`
	Git          git.RepoStatus `json:"git,omitempty"`
}

// SyncResult reports the outcome of Init, Pull, Push, or Sync.
type SyncResult struct {
	Action            string           `json:"action"`
	Backend           string           `json:"backend"`
	Remote            string           `json:"remote"`
	Branch            string           `json:"branch,omitempty"`
	CommitSHA         string           `json:"commit_sha,omitempty"`
	Committed         bool             `json:"committed,omitempty"`
	Pushed            bool             `json:"pushed,omitempty"`
	Pulled            bool             `json:"pulled,omitempty"`
	Cloned            bool             `json:"cloned,omitempty"`
	BackupPath        string           `json:"backup_path,omitempty"`
	Message           string           `json:"message,omitempty"`
	ResolvedConflicts []string         `json:"resolved_conflicts,omitempty"`
	Summary           SyncApplySummary `json:"summary,omitempty"`
	Warnings          []string         `json:"warnings,omitempty"`
}

// SyncBackupFunc creates a local SQLite safety backup before importing remote sync changes.
type SyncBackupFunc func(ctx context.Context, dbPath string) (string, error)

// SyncService orchestrates Git and rclone multi-device synchronization for CLI and TUI.
type SyncService struct {
	snapshot   *SyncSnapshotStore
	git        *git.Client
	rclone     RcloneBackend
	backupFunc SyncBackupFunc
	configPath string
	viewsPath  string
	dbPath     string
	inProcess  bool
	now        Clock
}

type SyncOption func(*SyncService)

func WithSyncGitClient(client *git.Client) SyncOption {
	return func(s *SyncService) {
		if client != nil {
			s.git = client
		}
	}
}

func WithSyncConfigPath(path string) SyncOption {
	return func(s *SyncService) {
		if strings.TrimSpace(path) != "" {
			s.configPath = strings.TrimSpace(path)
		}
	}
}

func WithSyncViewsPath(path string) SyncOption {
	return func(s *SyncService) {
		if strings.TrimSpace(path) != "" {
			s.viewsPath = strings.TrimSpace(path)
		}
	}
}

func WithSyncDBPath(path string) SyncOption {
	return func(s *SyncService) {
		if strings.TrimSpace(path) != "" {
			s.dbPath = strings.TrimSpace(path)
		}
	}
}

func WithSyncRcloneBackend(backend RcloneBackend) SyncOption {
	return func(s *SyncService) {
		if backend != nil {
			s.rclone = backend
		}
	}
}

// WithSyncInProcessDB marks that SQLite is actively open in the current process (e.g. TUI),
// preventing unsafe rclone file replacement while allowing live transactional Git sync.
func WithSyncInProcessDB(inProcess bool) SyncOption {
	return func(s *SyncService) {
		s.inProcess = inProcess
	}
}

func WithSyncClock(clock Clock) SyncOption {
	return func(s *SyncService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithSyncBackupFunc(fn SyncBackupFunc) SyncOption {
	return func(s *SyncService) {
		if fn != nil {
			s.backupFunc = fn
		}
	}
}

func (s *SyncService) runSafetyBackup(ctx context.Context) (string, error) {
	if s.backupFunc == nil {
		return "", nil
	}
	return s.backupFunc(ctx, s.dbPath)
}

func (s *SyncService) validateAndImport(ctx context.Context, dir string, includeViews bool) (SyncApplySummary, string, error) {
	if _, err := ValidateSyncSnapshotMeta(dir); err != nil {
		backupPath, _ := s.runSafetyBackup(ctx)
		if backupPath != "" {
			return SyncApplySummary{}, backupPath, fmt.Errorf("%w (local backup saved at %s)", err, backupPath)
		}
		return SyncApplySummary{}, "", err
	}
	backupPath, err := s.runSafetyBackup(ctx)
	if err != nil {
		return SyncApplySummary{}, "", fmt.Errorf("create pre-sync backup: %w", err)
	}
	summary, err := s.snapshot.ImportFromDir(ctx, ImportDirOptions{
		Dir:          dir,
		ViewsPath:    s.viewsPath,
		IncludeViews: includeViews,
	})
	if err != nil {
		if backupPath != "" {
			return summary, backupPath, fmt.Errorf("%w (local backup saved at %s)", err, backupPath)
		}
		return summary, "", err
	}
	return summary, backupPath, nil
}

func NewSyncService(snapshot *SyncSnapshotStore, opts ...SyncOption) *SyncService {
	svc := &SyncService{
		snapshot: snapshot,
		git:      git.NewClient(),
		now:      defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	if svc.viewsPath == "" {
		if p, err := config.DefaultViewsPath(); err == nil {
			svc.viewsPath = p
		}
	}
	return svc
}

func (s *SyncService) Snapshot() *SyncSnapshotStore {
	return s.snapshot
}

func (s *SyncService) Init(ctx context.Context, input InitSyncInput) (SyncResult, error) {
	backend := config.NormalizeBackend(input.Backend)
	if backend == "" {
		backend = config.BackendGit
	}
	if backend != config.BackendGit && backend != config.BackendRclone {
		return SyncResult{}, fmt.Errorf("%w: invalid sync backend %q (use git or rclone)", domain.ErrInvalidInput, backend)
	}

	remote := strings.TrimSpace(input.Remote)
	if remote == "" {
		if backend == config.BackendRclone {
			remote = config.DefaultRcloneRemote
		} else {
			return SyncResult{}, fmt.Errorf("%w: remote repository URL is required", domain.ErrInvalidInput)
		}
	}

	res, err := config.Resolve(s.configPath, config.Overrides{
		Backend:      backend,
		Remote:       remote,
		Branch:       input.Branch,
		LocalDir:     input.LocalDir,
		IncludeViews: input.IncludeViews,
	})
	if err != nil {
		return SyncResult{}, err
	}

	deviceID := strings.TrimSpace(res.DeviceID)
	if deviceID == "" {
		deviceID = config.GenerateDeviceID()
	}

	cfg := config.Config{
		Backend:      res.Backend,
		Remote:       res.Remote,
		Branch:       res.Branch,
		LocalDir:     res.LocalDir,
		DeviceID:     deviceID,
		IncludeViews: res.IncludeViews,
	}

	if backend == config.BackendRclone {
		if err := config.Save(res.ConfigPath, cfg); err != nil {
			return SyncResult{}, err
		}
		return SyncResult{
			Action:  "init",
			Backend: cfg.Backend,
			Remote:  cfg.Remote,
			Message: "Configured rclone sync target " + cfg.Remote,
		}, nil
	}

	if err := s.git.CheckInstalled(); err != nil {
		return SyncResult{}, err
	}
	if err := s.git.VerifyRemote(ctx, cfg.Remote); err != nil {
		return SyncResult{}, err
	}

	cloned, err := s.git.InitOrClone(ctx, cfg.Remote, cfg.LocalDir, cfg.Branch)
	if err != nil {
		return SyncResult{}, err
	}

	result := SyncResult{
		Action:  "init",
		Backend: cfg.Backend,
		Remote:  cfg.Remote,
		Branch:  cfg.Branch,
		Cloned:  cloned,
	}

	if cloned {
		summary, backupPath, err := s.validateAndImport(ctx, cfg.LocalDir, cfg.IncludeViews)
		if err != nil {
			return SyncResult{BackupPath: backupPath}, err
		}
		result.Pulled = true
		result.BackupPath = backupPath
		result.Summary = summary
		result.Warnings = append(result.Warnings, summary.Warnings...)
	}

	// Export local state (no-op if cloned and local DB was empty; merges/pushes pre-existing local tasks otherwise).
	exportWarnings, err := s.snapshot.ExportToDir(ctx, ExportDirOptions{
		Dir:          cfg.LocalDir,
		DeviceID:     cfg.DeviceID,
		ViewsPath:    s.viewsPath,
		IncludeViews: cfg.IncludeViews,
	})
	if err != nil {
		return SyncResult{BackupPath: result.BackupPath}, err
	}
	result.Warnings = append(result.Warnings, exportWarnings...)

	committed, sha, err := s.git.CommitAll(ctx, cfg.LocalDir, formatSyncCommitMsg(cfg.DeviceID, "init", s.now()))
	if err != nil {
		return SyncResult{BackupPath: result.BackupPath}, err
	}
	if committed {
		if err := s.git.Push(ctx, cfg.LocalDir, cfg.Branch); err != nil {
			return SyncResult{BackupPath: result.BackupPath}, err
		}
		result.Committed = true
		result.CommitSHA = sha
		result.Pushed = true
	}

	if err := config.Save(res.ConfigPath, cfg); err != nil {
		return SyncResult{BackupPath: result.BackupPath}, err
	}

	return result, nil
}

func (s *SyncService) Status(ctx context.Context, overrides config.Overrides, fetch bool) (SyncStatus, error) {
	res, err := config.Resolve(s.configPath, overrides)
	if err != nil {
		return SyncStatus{}, err
	}

	status := SyncStatus{
		Configured:   res.Configured,
		Backend:      res.Backend,
		Remote:       res.Remote,
		Branch:       res.Branch,
		LocalDir:     res.LocalDir,
		DeviceID:     res.DeviceID,
		IncludeViews: res.IncludeViews,
		ConfigPath:   res.ConfigPath,
	}

	if res.Backend == config.BackendGit {
		if err := s.git.CheckInstalled(); err != nil {
			return status, err
		}
		repoSt, err := s.git.Status(ctx, res.LocalDir, res.Branch, fetch)
		status.Git = repoSt
		if err != nil {
			return status, err
		}
	}

	return status, nil
}

func (s *SyncService) Pull(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	res, err := config.Resolve(s.configPath, opts.Overrides)
	if err != nil {
		return SyncResult{}, err
	}

	if res.Backend == config.BackendRclone {
		if s.inProcess {
			return SyncResult{}, fmt.Errorf("%w: rclone pull replaces the SQLite file on disk; close the TUI and run 't3 sync pull' from CLI, or switch to git sync", domain.ErrInvalidInput)
		}
		if s.rclone == nil {
			return SyncResult{}, fmt.Errorf("rclone backend not configured")
		}
		backup, err := s.rclone.Pull(ctx, s.dbPath, res.Remote)
		if err != nil {
			return SyncResult{}, err
		}
		return SyncResult{
			Action:     "pull",
			Backend:    res.Backend,
			Remote:     res.Remote,
			Pulled:     true,
			BackupPath: backup,
		}, nil
	}

	if !res.Configured || strings.TrimSpace(res.Remote) == "" {
		return SyncResult{}, config.ErrNotConfigured
	}
	if err := s.git.CheckInstalled(); err != nil {
		return SyncResult{}, err
	}
	if !git.IsRepo(res.LocalDir) {
		if _, err := s.git.InitOrClone(ctx, res.Remote, res.LocalDir, res.Branch); err != nil {
			return SyncResult{}, err
		}
	}

	deviceID, err := ensureDeviceID(res)
	if err != nil {
		return SyncResult{}, err
	}
	exportWarnings, err := s.snapshot.ExportToDir(ctx, ExportDirOptions{
		Dir:          res.LocalDir,
		DeviceID:     deviceID,
		ViewsPath:    s.viewsPath,
		IncludeViews: res.IncludeViews,
	})
	if err != nil {
		return SyncResult{}, err
	}
	if _, _, err := s.git.CommitAll(ctx, res.LocalDir, formatSyncCommitMsg(deviceID, "local snapshot", s.now())); err != nil {
		return SyncResult{}, err
	}

	var resolver git.ConflictResolver
	if !opts.NoAutoResolve {
		resolver = resolveSyncConflict
	}
	pullRes, err := s.git.PullRebase(ctx, res.LocalDir, res.Branch, resolver)
	if err != nil {
		return SyncResult{}, err
	}

	summary, backupPath, err := s.validateAndImport(ctx, res.LocalDir, res.IncludeViews)
	if err != nil {
		return SyncResult{BackupPath: backupPath}, err
	}

	warnings := append([]string(nil), exportWarnings...)
	warnings = append(warnings, summary.Warnings...)

	return SyncResult{
		Action:            "pull",
		Backend:           res.Backend,
		Remote:            res.Remote,
		Branch:            res.Branch,
		Pulled:            pullRes.Updated,
		BackupPath:        backupPath,
		ResolvedConflicts: pullRes.ResolvedConflicts,
		Summary:           summary,
		Warnings:          warnings,
	}, nil
}

func (s *SyncService) Push(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	res, err := config.Resolve(s.configPath, opts.Overrides)
	if err != nil {
		return SyncResult{}, err
	}

	if res.Backend == config.BackendRclone {
		if s.rclone == nil {
			return SyncResult{}, fmt.Errorf("rclone backend not configured")
		}
		msg, err := s.rclone.Push(ctx, s.dbPath, res.Remote)
		if err != nil {
			return SyncResult{}, err
		}
		return SyncResult{
			Action:  "push",
			Backend: res.Backend,
			Remote:  res.Remote,
			Pushed:  true,
			Message: msg,
		}, nil
	}

	if !res.Configured || strings.TrimSpace(res.Remote) == "" {
		return SyncResult{}, config.ErrNotConfigured
	}
	if err := s.git.CheckInstalled(); err != nil {
		return SyncResult{}, err
	}
	if !git.IsRepo(res.LocalDir) {
		if _, err := s.git.InitOrClone(ctx, res.Remote, res.LocalDir, res.Branch); err != nil {
			return SyncResult{}, err
		}
	}

	deviceID, err := ensureDeviceID(res)
	if err != nil {
		return SyncResult{}, err
	}
	warnings, err := s.snapshot.ExportToDir(ctx, ExportDirOptions{
		Dir:          res.LocalDir,
		DeviceID:     deviceID,
		ViewsPath:    s.viewsPath,
		IncludeViews: res.IncludeViews,
	})
	if err != nil {
		return SyncResult{}, err
	}

	committed, sha, err := s.git.CommitAll(ctx, res.LocalDir, formatSyncCommitMsg(deviceID, "push", s.now()))
	if err != nil {
		return SyncResult{}, err
	}
	if err := s.git.Push(ctx, res.LocalDir, res.Branch); err != nil {
		return SyncResult{}, err
	}

	return SyncResult{
		Action:    "push",
		Backend:   res.Backend,
		Remote:    res.Remote,
		Branch:    res.Branch,
		Committed: committed,
		CommitSHA: sha,
		Pushed:    true,
		Warnings:  warnings,
	}, nil
}

// Sync performs the full deterministic Git cycle:
// ExportToDir -> CommitAll -> PullRebase (with LWW) -> ImportFromDir -> re-Export/Commit (if merged) -> Push.
func (s *SyncService) Sync(ctx context.Context, opts SyncOptions) (SyncResult, error) {
	res, err := config.Resolve(s.configPath, opts.Overrides)
	if err != nil {
		return SyncResult{}, err
	}
	if res.Backend == config.BackendRclone {
		return SyncResult{}, fmt.Errorf("%w: 't3 sync' full cycle requires git backend; use 't3 sync push' or 't3 sync pull' with rclone", domain.ErrInvalidInput)
	}
	if !res.Configured || strings.TrimSpace(res.Remote) == "" {
		return SyncResult{}, config.ErrNotConfigured
	}
	if err := s.git.CheckInstalled(); err != nil {
		return SyncResult{}, err
	}
	if !git.IsRepo(res.LocalDir) {
		if _, err := s.git.InitOrClone(ctx, res.Remote, res.LocalDir, res.Branch); err != nil {
			return SyncResult{}, err
		}
	}

	deviceID, err := ensureDeviceID(res)
	if err != nil {
		return SyncResult{}, err
	}

	exportWarnings, err := s.snapshot.ExportToDir(ctx, ExportDirOptions{
		Dir:          res.LocalDir,
		DeviceID:     deviceID,
		ViewsPath:    s.viewsPath,
		IncludeViews: res.IncludeViews,
	})
	if err != nil {
		return SyncResult{}, err
	}
	committed1, sha1, err := s.git.CommitAll(ctx, res.LocalDir, formatSyncCommitMsg(deviceID, "snapshot", s.now()))
	if err != nil {
		return SyncResult{}, err
	}

	var resolver git.ConflictResolver
	if !opts.NoAutoResolve {
		resolver = resolveSyncConflict
	}
	pullRes, err := s.git.PullRebase(ctx, res.LocalDir, res.Branch, resolver)
	if err != nil {
		return SyncResult{}, err
	}

	summary, backupPath, err := s.validateAndImport(ctx, res.LocalDir, res.IncludeViews)
	if err != nil {
		return SyncResult{BackupPath: backupPath}, err
	}

	reExportWarnings, err := s.snapshot.ExportToDir(ctx, ExportDirOptions{
		Dir:          res.LocalDir,
		DeviceID:     deviceID,
		ViewsPath:    s.viewsPath,
		IncludeViews: res.IncludeViews,
	})
	if err != nil {
		return SyncResult{BackupPath: backupPath}, err
	}
	committed2, sha2, err := s.git.CommitAll(ctx, res.LocalDir, formatSyncCommitMsg(deviceID, "merge", s.now()))
	if err != nil {
		return SyncResult{BackupPath: backupPath}, err
	}

	if err := s.git.Push(ctx, res.LocalDir, res.Branch); err != nil {
		return SyncResult{BackupPath: backupPath}, err
	}

	finalSHA := sha1
	if committed2 && sha2 != "" {
		finalSHA = sha2
	}

	warnings := append([]string(nil), exportWarnings...)
	warnings = append(warnings, summary.Warnings...)
	for _, w := range reExportWarnings {
		if !containsString(warnings, w) {
			warnings = append(warnings, w)
		}
	}

	return SyncResult{
		Action:            "sync",
		Backend:           res.Backend,
		Remote:            res.Remote,
		Branch:            res.Branch,
		Committed:         committed1 || committed2,
		CommitSHA:         finalSHA,
		Pulled:            pullRes.Updated,
		Pushed:            committed1 || committed2 || pullRes.Updated,
		BackupPath:        backupPath,
		ResolvedConflicts: pullRes.ResolvedConflicts,
		Summary:           summary,
		Warnings:          warnings,
	}, nil
}

func ensureDeviceID(res config.Resolved) (string, error) {
	if id := strings.TrimSpace(res.DeviceID); id != "" {
		return id, nil
	}
	id := config.GenerateDeviceID()
	if res.Configured && res.ConfigPath != "" {
		cfg := res.Config
		cfg.DeviceID = id
		if err := config.Save(res.ConfigPath, cfg); err != nil {
			return "", fmt.Errorf("persist generated device_id: %w", err)
		}
	}
	return id, nil
}

func formatSyncCommitMsg(deviceID, stage string, now time.Time) string {
	if strings.TrimSpace(deviceID) == "" {
		return fmt.Sprintf("sync: %s (%s)", stage, now.UTC().Format("2006-01-02T15:04Z"))
	}
	return fmt.Sprintf("sync(%s): %s", deviceID, stage)
}

func containsString(items []string, target string) bool {
	for _, item := range items {
		if item == target {
			return true
		}
	}
	return false
}
