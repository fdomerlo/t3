package rclone

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

const (
	EnvRemote     = "T3_RCLONE_REMOTE"
	DefaultRemote = "gdrive:apps/t3/data.db"
)

var ErrRcloneNotFound = errors.New("rclone not found in PATH")

// ResolveRemote resolves the rclone remote target in priority order:
// 1. --remote flag
// 2. T3_RCLONE_REMOTE environment variable
// 3. Default "gdrive:apps/t3/data.db"
func ResolveRemote(flagRemote string) string {
	return resolveRemote(flagRemote, os.Getenv)
}

func resolveRemote(flagRemote string, getenv func(string) string) string {
	if r := strings.TrimSpace(flagRemote); r != "" {
		return r
	}
	if getenv != nil {
		if r := strings.TrimSpace(getenv(EnvRemote)); r != "" {
			return r
		}
	}
	return DefaultRemote
}

func lookPathRclone() (string, error) {
	bin, err := exec.LookPath("rclone")
	if err != nil {
		return "", fmt.Errorf(
			"%w: install rclone (https://rclone.org/install/) and configure a remote with 'rclone config'",
			ErrRcloneNotFound,
		)
	}
	return bin, nil
}

// Push creates a consistent temporary SQLite snapshot of dbPath in os.TempDir(),
// uploads it to remote using `rclone copyto`, always removes the temp file,
// and prints a size/destination summary to stdout.
func Push(ctx context.Context, dbPath string, remote string) error {
	return PushWithOutput(ctx, dbPath, remote, os.Stdout)
}

// PushWithOutput behaves like Push while writing the summary to out.
func PushWithOutput(ctx context.Context, dbPath string, remote string, out io.Writer) error {
	if out == nil {
		out = os.Stdout
	}
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return fmt.Errorf("%w: database path cannot be empty", domain.ErrInvalidInput)
	}

	resolvedRemote := ResolveRemote(remote)
	rcloneBin, err := lookPathRclone()
	if err != nil {
		return err
	}

	info, err := os.Stat(dbPath)
	if err != nil {
		return fmt.Errorf("local database %q not accessible: %w", dbPath, err)
	}
	if info.IsDir() {
		return fmt.Errorf("%w: database path %q is a directory", domain.ErrInvalidInput, dbPath)
	}

	store, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		return fmt.Errorf("open local database for snapshot: %w", err)
	}
	defer func() { _ = store.Close() }()

	tmpFile, err := os.CreateTemp("", "t3-snapshot-*.db")
	if err != nil {
		return fmt.Errorf("create temp snapshot path: %w", err)
	}
	tempSnapshot := tmpFile.Name()
	_ = tmpFile.Close()
	_ = os.Remove(tempSnapshot)
	defer func() { _ = os.Remove(tempSnapshot) }()

	if err := store.CreateSnapshot(ctx, tempSnapshot); err != nil {
		return fmt.Errorf("create temporary snapshot: %w", err)
	}
	_ = store.Close()

	snapInfo, err := os.Stat(tempSnapshot)
	if err != nil {
		return fmt.Errorf("stat temporary snapshot: %w", err)
	}

	if err := runRclone(ctx, rcloneBin, "copyto", tempSnapshot, resolvedRemote); err != nil {
		return err
	}

	_, err = fmt.Fprintf(
		out,
		"Pushed snapshot (%s, %d bytes) to %s\n",
		formatBytes(snapInfo.Size()),
		snapInfo.Size(),
		resolvedRemote,
	)
	return err
}

// Pull downloads the remote SQLite file into a temporary file in os.TempDir(),
// verifies its SQLite integrity and base schema, and atomically restores it
// onto dbPath (creating a .bak backup if dbPath exists).
// Callers must ensure no active Store connection is open on dbPath.
func Pull(ctx context.Context, dbPath string, remote string) (string, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return "", fmt.Errorf("%w: database path cannot be empty", domain.ErrInvalidInput)
	}

	resolvedRemote := ResolveRemote(remote)
	rcloneBin, err := lookPathRclone()
	if err != nil {
		return "", err
	}

	tmpFile, err := os.CreateTemp("", "t3-pull-*.db")
	if err != nil {
		return "", fmt.Errorf("create temp download path: %w", err)
	}
	tempPath := tmpFile.Name()
	_ = tmpFile.Close()
	defer func() { _ = os.Remove(tempPath) }()

	if err := runRclone(ctx, rcloneBin, "copyto", resolvedRemote, tempPath); err != nil {
		return "", err
	}

	if err := sqlite.VerifyDatabaseIntegrity(ctx, tempPath); err != nil {
		return "", fmt.Errorf("remote database integrity check failed: %w", err)
	}

	backupPath, err := sqlite.RestoreSnapshot(ctx, tempPath, dbPath)
	if err != nil {
		return "", err
	}
	return backupPath, nil
}

func runRclone(ctx context.Context, rcloneBin string, args ...string) error {
	cmd := exec.CommandContext(ctx, rcloneBin, args...)
	var combined bytes.Buffer
	cmd.Stdout = &combined
	cmd.Stderr = &combined
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(combined.String())
		if detail != "" {
			return fmt.Errorf("rclone %s failed: %w: %s", strings.Join(args, " "), err, detail)
		}
		return fmt.Errorf("rclone %s failed: %w", strings.Join(args, " "), err)
	}
	return nil
}

func formatBytes(n int64) string {
	const (
		kb = 1024
		mb = 1024 * kb
	)
	switch {
	case n >= mb:
		return fmt.Sprintf("%.2f MiB", float64(n)/float64(mb))
	case n >= kb:
		return fmt.Sprintf("%.1f KiB", float64(n)/float64(kb))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
