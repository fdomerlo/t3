package tui

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

// SavedView captures the current filter combination so it can be restored later.
type SavedView struct {
	Name        string `json:"name"`
	FilterMode  int    `json:"filter_mode"`
	DueFilter   int    `json:"due_filter"`
	ProjectKey  string `json:"project_key,omitempty"`
	ActiveCycle bool   `json:"active_cycle,omitempty"`
	Label       string `json:"label,omitempty"`
	Search      string `json:"search,omitempty"`
}

// ViewStore persists saved views between TUI sessions.
type ViewStore interface {
	Load() ([]SavedView, error)
	Save(views []SavedView) error
}

type memoryViewStore struct {
	views []SavedView
}

func newMemoryViewStore(initial []SavedView) *memoryViewStore {
	out := make([]SavedView, len(initial))
	copy(out, initial)
	return &memoryViewStore{views: out}
}

func (s *memoryViewStore) Load() ([]SavedView, error) {
	out := make([]SavedView, len(s.views))
	copy(out, s.views)
	return out, nil
}

func (s *memoryViewStore) Save(views []SavedView) error {
	s.views = make([]SavedView, len(views))
	copy(s.views, views)
	return nil
}

type fileViewStore struct {
	path string
}

// DefaultViewStore persists saved views in $XDG_CONFIG_HOME/t3/views.json
// (falling back to legacy tui-task-traker/views.json if only the legacy file exists).
func DefaultViewStore() ViewStore {
	return &fileViewStore{path: defaultViewsPath()}
}

func defaultViewsPath() string {
	base := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME"))
	if base == "" {
		home, err := os.UserHomeDir()
		if err != nil || home == "" {
			return ""
		}
		base = filepath.Join(home, ".config")
	}
	newPath := filepath.Join(base, "t3", "views.json")
	if _, err := os.Stat(newPath); err == nil {
		return newPath
	}
	legacyPath := filepath.Join(base, "tui-task-traker", "views.json")
	if _, err := os.Stat(legacyPath); err == nil {
		return legacyPath
	}
	return newPath
}

func (s *fileViewStore) Load() ([]SavedView, error) {
	if s == nil || s.path == "" {
		return nil, nil
	}
	content, err := os.ReadFile(s.path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read saved views: %w", err)
	}
	var views []SavedView
	if err := json.Unmarshal(content, &views); err != nil {
		return nil, fmt.Errorf("parse saved views: %w", err)
	}
	sort.Slice(views, func(i, j int) bool {
		return strings.ToLower(views[i].Name) < strings.ToLower(views[j].Name)
	})
	return views, nil
}

func (s *fileViewStore) Save(views []SavedView) error {
	if s == nil || s.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(s.path), 0o755); err != nil {
		return fmt.Errorf("create saved views directory: %w", err)
	}
	content, err := json.MarshalIndent(views, "", "  ")
	if err != nil {
		return fmt.Errorf("encode saved views: %w", err)
	}
	tmp := s.path + ".tmp"
	if err := os.WriteFile(tmp, content, 0o644); err != nil {
		return fmt.Errorf("write saved views: %w", err)
	}
	if err := os.Rename(tmp, s.path); err != nil {
		return fmt.Errorf("replace saved views: %w", err)
	}
	return nil
}
