package config

import (
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	BackendGit    = "git"
	BackendRclone = "rclone"

	DefaultBranch       = "main"
	DefaultRcloneRemote = "gdrive:apps/t3/data.db"

	EnvBackend      = "T3_SYNC_BACKEND"
	EnvRemote       = "T3_SYNC_REMOTE"
	EnvBranch       = "T3_SYNC_BRANCH"
	EnvRepoDir      = "T3_SYNC_DIR"
	EnvRcloneRemote = "T3_RCLONE_REMOTE"

	EnvXDGConfig = "XDG_CONFIG_HOME"
	EnvXDGData   = "XDG_DATA_HOME"

	appDirName       = "t3"
	legacyAppDirName = "tui-task-traker"
	configFileName   = "sync.json"
	defaultRepoName  = "sync-repo"
)

func resolveWithLegacyFallback(base, name string) string {
	newPath := filepath.Join(base, appDirName, name)
	if _, err := os.Stat(newPath); err == nil {
		return newPath
	}
	legacyPath := filepath.Join(base, legacyAppDirName, name)
	if _, err := os.Stat(legacyPath); err == nil {
		return legacyPath
	}
	return newPath
}

var ErrNotConfigured = errors.New("sync is not configured")

// Config stores the persistent multi-device synchronization settings in XDG config.
type Config struct {
	Backend      string `json:"backend"`
	Remote       string `json:"remote"`
	Branch       string `json:"branch,omitempty"`
	LocalDir     string `json:"local_dir,omitempty"`
	DeviceID     string `json:"device_id,omitempty"`
	IncludeViews bool   `json:"include_views"`
}

// Overrides captures per-invocation CLI flags that take precedence over env and sync.json.
type Overrides struct {
	Backend      string
	Remote       string
	Branch       string
	LocalDir     string
	IncludeViews *bool
}

// Resolved holds the effective configuration after applying precedence:
// flags > env > sync.json > defaults.
type Resolved struct {
	Config
	ConfigPath string
	Configured bool
}

// DefaultConfigPath returns $XDG_CONFIG_HOME/t3/sync.json (falling back to
// legacy tui-task-traker/sync.json if only the legacy file exists).
func DefaultConfigPath() (string, error) {
	return defaultConfigPath(os.Getenv, os.UserHomeDir)
}

func defaultConfigPath(getenv func(string) string, homeDir func() (string, error)) (string, error) {
	var base string
	if getenv != nil {
		if xdg := strings.TrimSpace(getenv(EnvXDGConfig)); xdg != "" {
			base = xdg
		}
	}
	if base == "" {
		home, err := homeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home directory: %w", err)
		}
		if strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("user home directory is empty")
		}
		base = filepath.Join(home, ".config")
	}
	return resolveWithLegacyFallback(base, configFileName), nil
}

// DefaultRepoDir returns $XDG_DATA_HOME/t3/sync-repo (falling back to legacy
// tui-task-traker/sync-repo if only the legacy directory exists).
func DefaultRepoDir() (string, error) {
	return defaultRepoDir(os.Getenv, os.UserHomeDir)
}

func defaultRepoDir(getenv func(string) string, homeDir func() (string, error)) (string, error) {
	var base string
	if getenv != nil {
		if xdg := strings.TrimSpace(getenv(EnvXDGData)); xdg != "" {
			base = xdg
		}
	}
	if base == "" {
		home, err := homeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home directory: %w", err)
		}
		if strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("user home directory is empty")
		}
		base = filepath.Join(home, ".local", "share")
	}
	return resolveWithLegacyFallback(base, defaultRepoName), nil
}

// DefaultViewsPath returns $XDG_CONFIG_HOME/t3/views.json (falling back to
// legacy tui-task-traker/views.json if only the legacy file exists).
func DefaultViewsPath() (string, error) {
	return defaultViewsPath(os.Getenv, os.UserHomeDir)
}

func defaultViewsPath(getenv func(string) string, homeDir func() (string, error)) (string, error) {
	var base string
	if getenv != nil {
		if xdg := strings.TrimSpace(getenv(EnvXDGConfig)); xdg != "" {
			base = xdg
		}
	}
	if base == "" {
		home, err := homeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home directory: %w", err)
		}
		if strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("user home directory is empty")
		}
		base = filepath.Join(home, ".config")
	}
	return resolveWithLegacyFallback(base, "views.json"), nil
}

// Load reads sync.json from path. When the file does not exist, configured is false and err is nil.
func Load(path string) (cfg Config, configured bool, err error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return Config{}, false, fmt.Errorf("sync config path cannot be empty")
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return Config{}, false, nil
	}
	if err != nil {
		return Config{}, false, fmt.Errorf("read sync config %q: %w", path, err)
	}
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return Config{}, false, fmt.Errorf("parse sync config %q: %w", path, err)
	}
	cfg.Backend = NormalizeBackend(cfg.Backend)
	cfg.Remote = strings.TrimSpace(cfg.Remote)
	cfg.Branch = strings.TrimSpace(cfg.Branch)
	cfg.LocalDir = strings.TrimSpace(cfg.LocalDir)
	cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)
	return cfg, true, nil
}

// Save writes cfg atomically to path with 0600 permissions.
func Save(path string, cfg Config) error {
	path = strings.TrimSpace(path)
	if path == "" {
		return fmt.Errorf("sync config path cannot be empty")
	}
	cfg.Backend = NormalizeBackend(cfg.Backend)
	if cfg.Backend == "" {
		cfg.Backend = BackendGit
	}
	cfg.Remote = strings.TrimSpace(cfg.Remote)
	cfg.Branch = strings.TrimSpace(cfg.Branch)
	if cfg.Backend == BackendGit && cfg.Branch == "" {
		cfg.Branch = DefaultBranch
	}
	cfg.LocalDir = strings.TrimSpace(cfg.LocalDir)
	cfg.DeviceID = strings.TrimSpace(cfg.DeviceID)

	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("create sync config directory %q: %w", dir, err)
	}

	encoded, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return fmt.Errorf("encode sync config: %w", err)
	}
	encoded = append(encoded, '\n')

	tmpFile, err := os.CreateTemp(dir, ".sync-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp sync config: %w", err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()

	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write temp sync config: %w", err)
	}
	if err := tmpFile.Chmod(0o600); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("chmod temp sync config: %w", err)
	}
	if err := tmpFile.Sync(); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("sync temp sync config: %w", err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close temp sync config: %w", err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace sync config %q: %w", path, err)
	}
	cleanup = false
	return nil
}

// Resolve computes the effective sync configuration with precedence:
// flags (overrides) > environment variables > sync.json > defaults.
func Resolve(configPath string, overrides Overrides) (Resolved, error) {
	return resolve(configPath, overrides, os.Getenv, os.UserHomeDir)
}

func resolve(
	configPath string,
	overrides Overrides,
	getenv func(string) string,
	homeDir func() (string, error),
) (Resolved, error) {
	var err error
	if strings.TrimSpace(configPath) == "" {
		configPath, err = defaultConfigPath(getenv, homeDir)
		if err != nil {
			return Resolved{}, err
		}
	}

	fileCfg, configured, err := Load(configPath)
	if err != nil {
		return Resolved{}, err
	}

	env := func(key string) string {
		if getenv == nil {
			return ""
		}
		return strings.TrimSpace(getenv(key))
	}

	cfg := fileCfg
	if !configured {
		cfg.IncludeViews = true
	}

	// Backend precedence: flag > T3_SYNC_BACKEND > file > default.
	backend := NormalizeBackend(overrides.Backend)
	if backend == "" {
		backend = NormalizeBackend(env(EnvBackend))
	}
	if backend == "" {
		backend = cfg.Backend
	}
	if backend == "" {
		if !configured {
			backend = BackendRclone
		} else {
			backend = BackendGit
		}
	}
	if backend != BackendGit && backend != BackendRclone {
		return Resolved{}, fmt.Errorf("invalid sync backend %q (expected %q or %q)", backend, BackendGit, BackendRclone)
	}
	cfg.Backend = backend

	// Remote precedence: flag > T3_SYNC_REMOTE (> T3_RCLONE_REMOTE if rclone) > file > default.
	remote := strings.TrimSpace(overrides.Remote)
	if remote == "" {
		remote = env(EnvRemote)
	}
	if remote == "" && backend == BackendRclone {
		remote = env(EnvRcloneRemote)
	}
	if remote == "" {
		remote = cfg.Remote
	}
	if remote == "" && backend == BackendRclone {
		remote = DefaultRcloneRemote
	}
	cfg.Remote = remote

	// Branch precedence: flag > T3_SYNC_BRANCH > file > DefaultBranch.
	branch := strings.TrimSpace(overrides.Branch)
	if branch == "" {
		branch = env(EnvBranch)
	}
	if branch == "" {
		branch = cfg.Branch
	}
	if branch == "" {
		branch = DefaultBranch
	}
	cfg.Branch = branch

	// LocalDir precedence: flag > T3_SYNC_DIR > file > DefaultRepoDir.
	localDir := strings.TrimSpace(overrides.LocalDir)
	if localDir == "" {
		localDir = env(EnvRepoDir)
	}
	if localDir == "" {
		localDir = cfg.LocalDir
	}
	if localDir == "" {
		localDir, err = defaultRepoDir(getenv, homeDir)
		if err != nil {
			return Resolved{}, err
		}
	}
	localDir, err = expandTilde(localDir, homeDir)
	if err != nil {
		return Resolved{}, err
	}
	cfg.LocalDir = localDir

	if overrides.IncludeViews != nil {
		cfg.IncludeViews = *overrides.IncludeViews
	}

	return Resolved{
		Config:     cfg,
		ConfigPath: configPath,
		Configured: configured,
	}, nil
}

func NormalizeBackend(raw string) string {
	return strings.ToLower(strings.TrimSpace(raw))
}

// GenerateDeviceID builds a stable, filesystem-safe identifier like "workstation-a1b2c3d4".
func GenerateDeviceID() string {
	host, _ := os.Hostname()
	return generateDeviceID(host)
}

func generateDeviceID(hostname string) string {
	var b strings.Builder
	prevDash := false
	for _, r := range strings.ToLower(strings.TrimSpace(hostname)) {
		if (r >= 'a' && r <= 'z') || (r >= '0' && r <= '9') {
			b.WriteRune(r)
			prevDash = false
		} else if !prevDash && b.Len() > 0 {
			b.WriteByte('-')
			prevDash = true
		}
		if b.Len() >= 24 {
			break
		}
	}
	prefix := strings.Trim(b.String(), "-")
	if prefix == "" {
		prefix = "device"
	}

	var rnd [4]byte
	_, _ = rand.Read(rnd[:])
	return fmt.Sprintf("%s-%08x", prefix, rnd[:])
}

func expandTilde(p string, homeDir func() (string, error)) (string, error) {
	if p != "~" && !strings.HasPrefix(p, "~/") {
		return p, nil
	}
	home, err := homeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("user home directory is empty")
	}
	if p == "~" {
		return home, nil
	}
	return filepath.Join(home, p[2:]), nil
}
