package cli

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
	"github.com/fdomerlo/tui-task-traker/internal/sync/config"
)

var errDoctorFailed = errors.New("doctor checks failed")

type doctorStatus string

const (
	doctorOK   doctorStatus = "ok"
	doctorWarn doctorStatus = "warn"
	doctorFail doctorStatus = "fail"
)

type doctorCheck struct {
	Name    string       `json:"name"`
	Status  doctorStatus `json:"status"`
	Message string       `json:"message"`
	Detail  string       `json:"detail,omitempty"`
}

type doctorReport struct {
	Status      doctorStatus  `json:"status"`
	DBPath      string        `json:"db_path"`
	FailedCount int           `json:"failed_count"`
	WarnCount   int           `json:"warn_count"`
	Checks      []doctorCheck `json:"checks"`
}

func newDoctorCmd(rt *appRuntime) *cobra.Command {
	var asJSON bool

	cmd := &cobra.Command{
		Use:   "doctor",
		Short: "Diagnose database integrity, migrations, sync config, and optional dependencies",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			rep := runDoctorChecks(cmd.Context(), rt)
			var err error
			if asJSON {
				err = writeJSON(cmd.OutOrStdout(), rep)
			} else {
				err = writeDoctorTable(cmd.OutOrStdout(), rep)
			}
			if err != nil {
				return err
			}
			if rep.FailedCount > 0 {
				return fmt.Errorf("%w: %d check(s) failed", errDoctorFailed, rep.FailedCount)
			}
			return nil
		},
	}

	cmd.Flags().BoolVar(&asJSON, "json", false, "Output diagnostic report as JSON")
	return cmd
}

func runDoctorChecks(ctx context.Context, rt *appRuntime) doctorReport {
	var checks []doctorCheck

	dbPath, err := sqlite.ResolveDBPath(rt.dbFlag)
	if err != nil {
		checks = append(checks, doctorCheck{
			Name:    "db_path",
			Status:  doctorFail,
			Message: "failed to resolve database path",
			Detail:  err.Error(),
		})
		return buildDoctorReport("", checks)
	}

	isMemory := dbPath == ":memory:" || strings.HasPrefix(dbPath, "file::memory:")
	if isMemory {
		checks = append(checks, doctorCheck{
			Name:    "db_path",
			Status:  doctorWarn,
			Message: "using in-memory database",
			Detail:  dbPath,
		})
	} else {
		info, statErr := os.Stat(dbPath)
		switch {
		case errors.Is(statErr, os.ErrNotExist):
			parent := filepath.Dir(dbPath)
			parentStatus := doctorOK
			parentMsg := "database not created yet (parent directory will be created or is ready)"
			if pInfo, perr := os.Stat(parent); perr == nil && !pInfo.IsDir() {
				parentStatus = doctorFail
				parentMsg = fmt.Sprintf("parent path %q is not a directory", parent)
			}
			checks = append(checks, doctorCheck{
				Name:    "db_path",
				Status:  doctorWarn,
				Message: parentMsg,
				Detail:  dbPath,
			})
			checks = append(checks, doctorCheck{
				Name:    "db_permissions",
				Status:  parentStatus,
				Message: "skipped until database file exists",
			})
			checks = append(checks, doctorCheck{
				Name:    "db_integrity",
				Status:  doctorOK,
				Message: "skipped until database file exists",
			})
			checks = append(checks, doctorCheck{
				Name:    "migrations",
				Status:  doctorOK,
				Message: "will apply embedded migrations on first open",
			})
		case statErr != nil:
			checks = append(checks, doctorCheck{
				Name:    "db_path",
				Status:  doctorFail,
				Message: "cannot stat database file",
				Detail:  statErr.Error(),
			})
		case info.IsDir():
			checks = append(checks, doctorCheck{
				Name:    "db_path",
				Status:  doctorFail,
				Message: "database path is a directory",
				Detail:  dbPath,
			})
		default:
			checks = append(checks, doctorCheck{
				Name:    "db_path",
				Status:  doctorOK,
				Message: fmt.Sprintf("found (%d bytes)", info.Size()),
				Detail:  dbPath,
			})
			checks = append(checks, checkDBPermissions(dbPath, info))
			checks = append(checks, checkDBIntegrity(ctx, dbPath))
			checks = append(checks, checkDBMigrations(ctx, dbPath))
		}
	}

	checks = append(checks, checkSyncConfig(rt.syncConfigPath))
	checks = append(checks, checkOptionalBinary("tool_git", "git", "needed for Git multi-device sync"))
	checks = append(checks, checkOptionalBinary("tool_rclone", "rclone", "optional legacy rclone snapshot sync"))
	checks = append(checks, checkNotifierBinary())

	return buildDoctorReport(dbPath, checks)
}

func checkDBPermissions(dbPath string, info os.FileInfo) doctorCheck {
	perm := info.Mode().Perm()
	if runtime.GOOS != "windows" && perm&0o002 != 0 {
		return doctorCheck{
			Name:    "db_permissions",
			Status:  doctorWarn,
			Message: fmt.Sprintf("database is world-writable (%04o)", perm),
			Detail:  fmt.Sprintf("consider chmod 600 %s", dbPath),
		}
	}
	f, err := os.OpenFile(dbPath, os.O_RDWR, 0)
	if err != nil {
		return doctorCheck{
			Name:    "db_permissions",
			Status:  doctorFail,
			Message: fmt.Sprintf("database is not writable (%04o)", perm),
			Detail:  err.Error(),
		}
	}
	_ = f.Close()
	return doctorCheck{
		Name:    "db_permissions",
		Status:  doctorOK,
		Message: fmt.Sprintf("readable and writable (%04o)", perm),
	}
}

func checkDBIntegrity(ctx context.Context, dbPath string) doctorCheck {
	if err := sqlite.VerifyDatabaseIntegrity(ctx, dbPath); err != nil {
		return doctorCheck{
			Name:    "db_integrity",
			Status:  doctorFail,
			Message: "SQLite integrity check failed",
			Detail:  err.Error(),
		}
	}
	return doctorCheck{
		Name:    "db_integrity",
		Status:  doctorOK,
		Message: "PRAGMA integrity_check ok and base tables present",
	}
}

func checkDBMigrations(ctx context.Context, dbPath string) doctorCheck {
	st, err := sqlite.InspectMigrations(ctx, dbPath)
	if err != nil {
		return doctorCheck{
			Name:    "migrations",
			Status:  doctorFail,
			Message: "failed to inspect schema migrations",
			Detail:  err.Error(),
		}
	}
	if len(st.Pending) > 0 {
		return doctorCheck{
			Name:    "migrations",
			Status:  doctorWarn,
			Message: fmt.Sprintf("%d applied, %d pending (automatic backup will run on next write/open)", len(st.Applied), len(st.Pending)),
			Detail:  strings.Join(st.Pending, ", "),
		}
	}
	return doctorCheck{
		Name:    "migrations",
		Status:  doctorOK,
		Message: fmt.Sprintf("up to date (%d applied, 0 pending)", len(st.Applied)),
	}
}

func checkSyncConfig(configPath string) doctorCheck {
	resolved, err := config.Resolve(configPath, config.Overrides{})
	if err != nil {
		return doctorCheck{
			Name:    "sync_config",
			Status:  doctorFail,
			Message: "invalid sync configuration",
			Detail:  redactSecrets(err.Error()),
		}
	}
	if !resolved.Configured {
		return doctorCheck{
			Name:    "sync_config",
			Status:  doctorOK,
			Message: "not configured (optional)",
			Detail:  resolved.ConfigPath,
		}
	}
	safeRemote := redactURLCredentials(resolved.Remote)
	msg := fmt.Sprintf("backend=%s branch=%s remote=%s", resolved.Backend, resolved.Branch, safeRemote)
	if strings.TrimSpace(resolved.LocalDir) != "" {
		msg += fmt.Sprintf(" local_dir=%s", resolved.LocalDir)
	}
	return doctorCheck{
		Name:    "sync_config",
		Status:  doctorOK,
		Message: msg,
		Detail:  resolved.ConfigPath,
	}
}

func checkOptionalBinary(checkName, bin, purpose string) doctorCheck {
	p, err := exec.LookPath(bin)
	if err != nil {
		return doctorCheck{
			Name:    checkName,
			Status:  doctorWarn,
			Message: fmt.Sprintf("%s not found in PATH (%s)", bin, purpose),
		}
	}
	return doctorCheck{
		Name:    checkName,
		Status:  doctorOK,
		Message: p,
	}
}

func checkNotifierBinary() doctorCheck {
	switch runtime.GOOS {
	case "darwin":
		return checkOptionalBinary("tool_notifier", "osascript", "optional desktop notifications")
	case "windows":
		return doctorCheck{
			Name:    "tool_notifier",
			Status:  doctorOK,
			Message: "uses platform fallback on Windows (optional)",
		}
	default:
		return checkOptionalBinary("tool_notifier", "notify-send", "optional desktop notifications")
	}
}

func redactURLCredentials(raw string) string {
	return redactSecrets(strings.TrimSpace(raw))
}

func redactSecrets(s string) string {
	// Redact basic auth user:pass@ segments inside non-parsed strings too.
	out := s
	for {
		schemeIdx := strings.Index(out, "://")
		if schemeIdx < 0 {
			break
		}
		rest := out[schemeIdx+3:]
		atIdx := strings.Index(rest, "@")
		slashIdx := strings.IndexAny(rest, "/?# ")
		if atIdx < 0 || (slashIdx >= 0 && slashIdx < atIdx) {
			break
		}
		userInfo := rest[:atIdx]
		if userInfo == "***" {
			break
		}
		out = out[:schemeIdx+3] + "***" + rest[atIdx:]
	}
	return out
}

func buildDoctorReport(dbPath string, checks []doctorCheck) doctorReport {
	rep := doctorReport{
		Status: doctorOK,
		DBPath: dbPath,
		Checks: checks,
	}
	for _, c := range checks {
		switch c.Status {
		case doctorFail:
			rep.FailedCount++
		case doctorWarn:
			rep.WarnCount++
		}
	}
	switch {
	case rep.FailedCount > 0:
		rep.Status = doctorFail
	case rep.WarnCount > 0:
		rep.Status = doctorWarn
	}
	return rep
}

func writeDoctorTable(w io.Writer, rep doctorReport) error {
	if _, err := fmt.Fprintf(w, "t3 doctor — status: %s (fail=%d, warn=%d)\nDB: %s\n\n", strings.ToUpper(string(rep.Status)), rep.FailedCount, rep.WarnCount, rep.DBPath); err != nil {
		return err
	}
	tw := tabwriter.NewWriter(w, 0, 2, 2, ' ', 0)
	for _, c := range rep.Checks {
		badge := fmt.Sprintf("[%s]", strings.ToUpper(string(c.Status)))
		line := c.Message
		if c.Detail != "" {
			line += " (" + c.Detail + ")"
		}
		_, _ = fmt.Fprintf(tw, "%s\t%s\t%s\n", badge, c.Name, line)
	}
	if err := tw.Flush(); err != nil {
		return err
	}
	if rep.FailedCount > 0 {
		_, err := fmt.Fprintln(w, "\nRecovery guide: restore from a snapshot, .pre-migration.*.bak, or .pre-sync.*.bak file (see README 'Backup, Restore & Recovery' and docs/ARCHITECTURE.md 'Sync Guarantees, Limits & Recovery Runbook').")
		return err
	}
	return nil
}
