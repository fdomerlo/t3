package sqlite

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvDBPath     = "T3_DB_PATH"
	EnvXDGData    = "XDG_DATA_HOME"
	appDirName    = "tui-task-traker"
	defaultDBFile = "data.db"
)

// ResolveDBPath resolves the SQLite database path with priority:
// 1. --db flag
// 2. T3_DB_PATH environment variable
// 3. $XDG_DATA_HOME/tui-task-traker/data.db
// 4. ~/.local/share/tui-task-traker/data.db
func ResolveDBPath(flagPath string) (string, error) {
	return resolveDBPath(flagPath, os.Getenv, os.UserHomeDir)
}

func resolveDBPath(flagPath string, getenv func(string) string, homeDir func() (string, error)) (string, error) {
	if p := strings.TrimSpace(flagPath); p != "" {
		return expandTilde(p, homeDir)
	}
	if p := strings.TrimSpace(getenv(EnvDBPath)); p != "" {
		return expandTilde(p, homeDir)
	}
	if xdg := strings.TrimSpace(getenv(EnvXDGData)); xdg != "" {
		return filepath.Join(xdg, appDirName, defaultDBFile), nil
	}

	home, err := homeDir()
	if err != nil {
		return "", fmt.Errorf("resolve user home directory: %w", err)
	}
	if strings.TrimSpace(home) == "" {
		return "", fmt.Errorf("user home directory is empty")
	}

	return filepath.Join(home, ".local", "share", appDirName, defaultDBFile), nil
}

func expandTilde(p string, homeDir func() (string, error)) (string, error) {
	if p == ":memory:" || strings.HasPrefix(p, "file:") {
		return p, nil
	}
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
