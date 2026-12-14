package sqlite

import (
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

	t.Run("XDG_DATA_HOME used when flag and T3_DB_PATH empty", func(t *testing.T) {
		env := map[string]string{
			EnvXDGData: "/xdg/data",
		}
		got, err := resolveDBPath("   ", func(k string) string { return env[k] }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join("/xdg/data", "tui-task-traker", "data.db")
		if got != want {
			t.Fatalf("got %q, want %q", got, want)
		}
	})

	t.Run("default ~/.local/share/tui-task-traker/data.db", func(t *testing.T) {
		got, err := resolveDBPath("", func(string) string { return "" }, homeFn)
		if err != nil {
			t.Fatalf("unexpected error: %v", err)
		}
		want := filepath.Join("/home/tester", ".local", "share", "tui-task-traker", "data.db")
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
