package doctor

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"

	"github.com/fdomerlo/t3/internal/calendar"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/sync/config"
)

type Status string

const (
	StatusOK   Status = "ok"
	StatusWarn Status = "warn"
	StatusFail Status = "fail"
)

type Check struct {
	Name    string `json:"name"`
	Status  Status `json:"status"`
	Message string `json:"message"`
	Detail  string `json:"detail,omitempty"`
}

type Report struct {
	Status      Status  `json:"status"`
	DBPath      string  `json:"db_path"`
	Version     string  `json:"version,omitempty"`
	Commit      string  `json:"commit,omitempty"`
	FailedCount int     `json:"failed_count"`
	WarnCount   int     `json:"warn_count"`
	Checks      []Check `json:"checks"`
}

type Options struct {
	DBFlag           string
	DBPath           string
	SyncConfigPath   string
	CalDAVConfigPath string
	Version          string
	Commit           string
}

// Run executes read-only health diagnostics for database path, permissions,
// integrity, migrations, sync config (with credentials redacted), and optional
// external binaries.
func Run(ctx context.Context, opts Options) Report {
	var checks []Check

	dbPath := strings.TrimSpace(opts.DBPath)
	if dbPath == "" {
		var err error
		dbPath, err = sqlite.ResolveDBPath(opts.DBFlag)
		if err != nil {
			checks = append(checks, Check{
				Name:    "db_path",
				Status:  StatusFail,
				Message: "failed to resolve database path",
				Detail:  err.Error(),
			})
			return buildReport("", opts.Version, opts.Commit, checks)
		}
	}

	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if isMemory {
		checks = append(checks, Check{
			Name:    "db_path",
			Status:  StatusWarn,
			Message: "using in-memory database",
			Detail:  dbPath,
		})
	} else {
		info, statErr := os.Stat(dbPath)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			parent := filepath.Dir(dbPath)
			parentStatus := StatusOK
			parentMsg := "database not created yet (parent directory will be created or is ready)"
			if pInfo, perr := os.Stat(parent); perr == nil && !pInfo.IsDir() {
				parentStatus = StatusFail
				parentMsg = fmt.Sprintf("parent path %q is not a directory", parent)
			}
			checks = append(checks, Check{
				Name:    "db_path",
				Status:  StatusWarn,
				Message: parentMsg,
				Detail:  dbPath,
			})
			checks = append(checks, Check{
				Name:    "db_permissions",
				Status:  parentStatus,
				Message: "skipped until database file exists",
			})
			checks = append(checks, Check{
				Name:    "db_integrity",
				Status:  StatusOK,
				Message: "skipped until database file exists",
			})
			checks = append(checks, Check{
				Name:    "migrations",
				Status:  StatusOK,
				Message: "will apply embedded migrations on first open",
			})
		case statErr != nil:
			checks = append(checks, Check{
				Name:    "db_path",
				Status:  StatusFail,
				Message: "cannot stat database file",
				Detail:  statErr.Error(),
			})
		case info.IsDir():
			checks = append(checks, Check{
				Name:    "db_path",
				Status:  StatusFail,
				Message: "database path is a directory",
				Detail:  dbPath,
			})
		default:
			checks = append(checks, Check{
				Name:    "db_path",
				Status:  StatusOK,
				Message: fmt.Sprintf("found (%d bytes)", info.Size()),
				Detail:  dbPath,
			})
			checks = append(checks, checkDBPermissions(dbPath, info))
			checks = append(checks, checkDBIntegrity(ctx, dbPath))
			checks = append(checks, checkDBMigrations(ctx, dbPath))
		}
	}

	checks = append(checks, checkSyncConfig(opts.SyncConfigPath))
	checks = append(checks, checkCalDAVConfig(opts.CalDAVConfigPath))
	checks = append(checks, checkOptionalBinary("tool_git", "git", "needed for Git multi-device sync"))
	checks = append(checks, checkOptionalBinary("tool_rclone", "rclone", "optional legacy rclone snapshot sync"))
	checks = append(checks, checkNotifierBinary())

	return buildReport(dbPath, opts.Version, opts.Commit, checks)
}

func checkDBPermissions(dbPath string, info os.FileInfo) Check {
	perm := info.Mode().Perm()
	if runtime.GOOS != "windows" && perm&0o002 != 0 {
		return Check{
			Name:    "db_permissions",
			Status:  StatusWarn,
			Message: fmt.Sprintf("database is world-writable (%04o)", perm),
			Detail:  fmt.Sprintf("consider chmod 600 %s", dbPath),
		}
	}
	f, err := os.OpenFile(dbPath, os.O_RDWR, 0)
	if err != nil {
		return Check{
			Name:    "db_permissions",
			Status:  StatusFail,
			Message: fmt.Sprintf("database is not writable (%04o)", perm),
			Detail:  err.Error(),
		}
	}
	_ = f.Close()
	return Check{
		Name:    "db_permissions",
		Status:  StatusOK,
		Message: fmt.Sprintf("readable and writable (%04o)", perm),
	}
}

func checkDBIntegrity(ctx context.Context, dbPath string) Check {
	if err := sqlite.VerifyDatabaseIntegrity(ctx, dbPath); err != nil {
		return Check{
			Name:    "db_integrity",
			Status:  StatusFail,
			Message: "SQLite integrity check failed",
			Detail:  err.Error(),
		}
	}
	return Check{
		Name:    "db_integrity",
		Status:  StatusOK,
		Message: "PRAGMA integrity_check ok and base tables present",
	}
}

func checkDBMigrations(ctx context.Context, dbPath string) Check {
	st, err := sqlite.InspectMigrations(ctx, dbPath)
	if err != nil {
		return Check{
			Name:    "migrations",
			Status:  StatusFail,
			Message: "failed to inspect schema migrations",
			Detail:  err.Error(),
		}
	}
	if len(st.Pending) > 0 {
		return Check{
			Name:    "migrations",
			Status:  StatusWarn,
			Message: fmt.Sprintf("%d applied, %d pending (automatic backup will run on next write/open)", len(st.Applied), len(st.Pending)),
			Detail:  strings.Join(st.Pending, ", "),
		}
	}
	return Check{
		Name:    "migrations",
		Status:  StatusOK,
		Message: fmt.Sprintf("up to date (%d applied, 0 pending)", len(st.Applied)),
	}
}

func checkSyncConfig(configPath string) Check {
	resolved, err := config.Resolve(configPath, config.Overrides{})
	if err != nil {
		return Check{
			Name:    "sync_config",
			Status:  StatusFail,
			Message: "invalid sync configuration",
			Detail:  RedactSecrets(err.Error()),
		}
	}
	if !resolved.Configured {
		return Check{
			Name:    "sync_config",
			Status:  StatusOK,
			Message: "not configured (optional)",
			Detail:  resolved.ConfigPath,
		}
	}
	safeRemote := RedactURLCredentials(resolved.Remote)
	msg := fmt.Sprintf("backend=%s branch=%s remote=%s", resolved.Backend, resolved.Branch, safeRemote)
	if strings.TrimSpace(resolved.LocalDir) != "" {
		msg += fmt.Sprintf(" local_dir=%s", resolved.LocalDir)
	}
	return Check{
		Name:    "sync_config",
		Status:  StatusOK,
		Message: msg,
		Detail:  resolved.ConfigPath,
	}
}

func checkOptionalBinary(checkName, bin, purpose string) Check {
	p, err := exec.LookPath(bin)
	if err != nil {
		return Check{
			Name:    checkName,
			Status:  StatusWarn,
			Message: fmt.Sprintf("%s not found in PATH (%s)", bin, purpose),
		}
	}
	return Check{
		Name:    checkName,
		Status:  StatusOK,
		Message: p,
	}
}

func checkCalDAVConfig(cfgPath string) Check {
	path := strings.TrimSpace(cfgPath)
	if path == "" {
		p, err := calendar.DefaultConfigPath()
		if err != nil {
			return Check{
				Name:    "caldav_config",
				Status:  StatusWarn,
				Message: "could not resolve default caldav config path",
				Detail:  err.Error(),
			}
		}
		path = p
	}
	cfg, err := calendar.LoadConfig(path)
	if errors.Is(err, calendar.ErrNotConfigured) {
		return Check{
			Name:    "caldav_config",
			Status:  StatusOK,
			Message: "not configured (optional read-only agenda calendar)",
			Detail:  path,
		}
	}
	if err != nil {
		return Check{
			Name:    "caldav_config",
			Status:  StatusFail,
			Message: "invalid caldav config",
			Detail:  RedactSecrets(err.Error()),
		}
	}
	if runtime.GOOS != "windows" && strings.TrimSpace(cfg.Password) != "" {
		if info, statErr := os.Stat(path); statErr == nil && info.Mode().Perm()&0o077 != 0 {
			return Check{
				Name:    "caldav_config",
				Status:  StatusWarn,
				Message: fmt.Sprintf("caldav config has plaintext password with permissive mode %04o (recommend 0600 or T3_CALDAV_PASSWORD)", info.Mode().Perm()),
				Detail:  cfg.RedactedURL(),
			}
		}
	}
	return Check{
		Name:    "caldav_config",
		Status:  StatusOK,
		Message: "configured",
		Detail:  cfg.RedactedURL(),
	}
}

func checkNotifierBinary() Check {
	switch runtime.GOOS {
	case "darwin":
		return checkOptionalBinary("tool_notifier", "osascript", "optional desktop notifications")
	case "windows":
		return Check{
			Name:    "tool_notifier",
			Status:  StatusOK,
			Message: "uses platform fallback on Windows (optional)",
		}
	default:
		return checkOptionalBinary("tool_notifier", "notify-send", "optional desktop notifications")
	}
}

func RedactURLCredentials(raw string) string {
	return RedactSecrets(strings.TrimSpace(raw))
}

func RedactSecrets(s string) string {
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

func buildReport(dbPath, ver, commit string, checks []Check) Report {
	rep := Report{
		Status:  StatusOK,
		DBPath:  dbPath,
		Version: strings.TrimSpace(ver),
		Commit:  strings.TrimSpace(commit),
		Checks:  checks,
	}
	for _, c := range checks {
		switch c.Status {
		case StatusFail:
			rep.FailedCount++
		case StatusWarn:
			rep.WarnCount++
		}
	}
	switch {
	case rep.FailedCount > 0:
		rep.Status = StatusFail
	case rep.WarnCount > 0:
		rep.Status = StatusWarn
	}
	return rep
}
