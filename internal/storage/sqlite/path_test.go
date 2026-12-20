package sqlite

import (
	"os"
	"path/filepath"
	"testing"
)

func TestResolveDBPathPriority(t *testing.T) {
	homeFn := func() (string, error) { return "/home/tester", nil }

	t.Run("flag wins over env and xdg", func(t *testing.T) {
		env := map[string]string{
			EnvDBPath:  "/from/env.db",
			EnvXDGData: "/xdg/data",
		}
		got, err := resolveDBPath("/from/flag.db", func(k string) string { return env[k] }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "/from/flag.db" {
			t.Fatalf("got %q, want %q", got, "/from/flag.db")
		}
	})

	t.Run("T3_DB_PATH wins over XDG_DATA_HOME", func(t *testing.T) {
		env := map[string]string{
			EnvDBPath:  "/from/env.db",
			EnvXDGData: "/xdg/data",
		}
		got, err := resolveDBPath("", func(k string) string { return env[k] }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != "/from/env.db" {
			t.Fatalf("got %q, want %q", got, "/from/env.db")
		}
	})

	t.Run("XDG_DATA_HOME defaults to t3/data.db on fresh install", func(t *testing.T) {
		env := map[string]string{
			EnvXDGData: t.TempDir(),
		}
		got, err := resolveDBPath("   ", func(k string) string { return env[k] }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join(env[EnvXDGData], "t3", "data.db")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("falls back to legacy tui-task-traker/data.db when only legacy exists", func(t *testing.T) {
		xdg := t.TempDir()
		legacy := filepath.Join(xdg, "tui-task-traker", "data.db")
		if err := os.MkdirAll(filepath.Dir(legacy), 0o755); err != nil {
			t.Fatalf("mkdir legacy: %v", err)
		}
		if err := os.WriteFile(legacy, []byte("legacy"), 0o600); err != nil {
			t.Fatalf("write legacy: %v", err)
		}
		env := map[string]string{EnvXDGData: xdg}
		got, err := resolveDBPath("", func(k string) string { return env[k] }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != legacy {
			t.Fatalf("got %q, want legacy %q", got, legacy)
		}
	})

	t.Run("new t3/data.db takes precedence when both new and legacy exist", func(t *testing.T) {
		xdg := t.TempDir()
		legacy := filepath.Join(xdg, "tui-task-traker", "data.db")
		newPath := filepath.Join(xdg, "t3", "data.db")
		for _, p := range []string{legacy, newPath} {
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				t.Fatalf("mkdir: %v", err)
			}
			if err := os.WriteFile(p, []byte("db"), 0o600); err != nil {
				t.Fatalf("write: %v", err)
			}
		}
		env := map[string]string{EnvXDGData: xdg}
		got, err := resolveDBPath("", func(k string) string { return env[k] }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		if got != newPath {
			t.Fatalf("got %q, want new path %q", got, newPath)
		}
	})

	t.Run("default ~/.local/share/t3/data.db", func(t *testing.T) {
		got, err := resolveDBPath("", func(string) string { return "" }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join("/home/tester", ".local", "share", "t3", "data.db")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("tilde expansion for flag and env", func(t *testing.T) {
		got, err := resolveDBPath("~/custom/t3.db", func(string) string { return "" }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join("/home/tester", "custom", "t3.db")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})
}
