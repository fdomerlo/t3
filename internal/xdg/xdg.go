package xdg

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const (
	EnvConfigHome = "XDG_CONFIG_HOME"
	EnvDataHome   = "XDG_DATA_HOME"
	AppDirName    = "t3"
)

// ConfigPath returns $XDG_CONFIG_HOME/t3/<name> (or ~/.config/t3/<name>).
func ConfigPath(name string) (string, error) {
	return ConfigPathWith(os.Getenv, os.UserHomeDir, name)
}

// ConfigPathWith resolves an XDG config file path using injected env/home resolvers.
func ConfigPathWith(getenv func(string) string, homeDir func() (string, error), name string) (string, error) {
	return resolvePath(getenv, homeDir, EnvConfigHome, ".config", name)
}

// DataPath returns $XDG_DATA_HOME/t3/<name> (or ~/.local/share/t3/<name>).
func DataPath(name string) (string, error) {
	return DataPathWith(os.Getenv, os.UserHomeDir, name)
}

// DataPathWith resolves an XDG data path using injected env/home resolvers.
func DataPathWith(getenv func(string) string, homeDir func() (string, error), name string) (string, error) {
	return resolvePath(getenv, homeDir, EnvDataHome, filepath.Join(".local", "share"), name)
}

func resolvePath(getenv func(string) string, homeDir func() (string, error), envKey, fallbackRel, name string) (string, error) {
	var base string
	if getenv != nil {
		if xdg := strings.TrimSpace(getenv(envKey)); xdg != "" {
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
		base = filepath.Join(home, fallbackRel)
	}
	return filepath.Join(base, AppDirName, name), nil
}
