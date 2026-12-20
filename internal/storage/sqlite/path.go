package sqlite

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvDBPath        = "T3_DB_PATH"
	EnvXDGData       = "XDG_DATA_HOME"
	appDirName       = "t3"
	legacyAppDirName = "tui-task-traker"
	defaultDBFile    = "data.db"
)

// ResolveDBPath resolves the SQLite database path with priority:
// 1. --db flag
// 2. T3_DB_PATH environment variable
// 3. $XDG_DATA_HOME/t3/data.db (falling back to legacy tui-task-traker/data.db if present)
// 4. ~/.local/share/t3/data.db (falling back to legacy tui-task-traker/data.db if present)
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
	var base string
	if xdg := strings.TrimSpace(getenv(EnvXDGData)); xdg != "" {
		base = xdg
	} else {
		home, err := homeDir()
		if err != nil {
			return "", fmt.Errorf("resolve user home directory: %w", err)
		}
		if strings.TrimSpace(home) == "" {
			return "", fmt.Errorf("user home directory is empty")
		}
		base = filepath.Join(home, ".local", "share")
	}

	return resolveWithLegacyFallback(base, defaultDBFile), nil
}

// resolveWithLegacyFallback prefers <base>/t3/<name> when it exists, falls back
// to <base>/tui-task-traker/<name> if only the legacy file exists (without
// deleting or moving it automatically), and defaults to <base>/t3/<name> for
// fresh installations.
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
