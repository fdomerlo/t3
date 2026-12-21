package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type memViewStore struct {
	views []SavedView
}

func (s *memViewStore) Load() ([]SavedView, error) {
	return append([]SavedView(nil), s.views...), nil
}

func (s *memViewStore) Save(views []SavedView) error {
	s.views = append([]SavedView(nil), views...)
	return nil
}

func TestTUICycleManagerEditActivateCloseAndDelete(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	c1, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 1",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create c1: %v", err)
	}
	c2, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 2",
		StartDate: time.Date(2026, 12, 15, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC),
	})
	if err != nil {
		t.Fatalf("create c2: %v", err)
	}
	task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:   "Carry me",
		Status:  domain.StatusTodo,
		CycleID: &c1.ID,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Open Cycle Manager via palette action.
	m.openCycleManager()
	if m.mode != modeCycleManager {
		t.Fatalf("expected modeCycleManager, got %v", m.mode)
	}
	view := m.View()
	if !strings.Contains(view, "Sprint 1") || !strings.Contains(view, "Sprint 2") {
		t.Fatalf("expected both cycles in manager view:\n%s", view)
	}

	// Edit c1 (name + end date).
	var cmd tea.Cmd
	m, _ = sendKey(t, m, tea.KeyRunes, 'e')
	if m.mode != modeEditCycle {
		t.Fatalf("expected modeEditCycle, got %v", m.mode)
	}
	m.cycleNameInput.SetValue("Sprint 1 Renamed")
	m.cycleEndInput.SetValue("2026-12-20")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeCycleManager {
		t.Fatalf("expected return to modeCycleManager after edit, got %v", m.mode)
	}
	gotC1, err := env.cycleSvc.GetByID(ctx, c1.ID)
	if err != nil || gotC1.Name != "Sprint 1 Renamed" || gotC1.EndDate.Format("2006-01-02") != "2026-12-20" {
		t.Fatalf("unexpected updated c1: %+v err=%v", gotC1, err)
	}

	// Close c1 migrating open tasks to c2 ('c' -> '→' -> 'y').
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	m, _ = sendKey(t, m, tea.KeyRight)
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)
	gotTask, err := env.taskSvc.GetTask(ctx, task.Code)
	if err != nil || gotTask.CycleID == nil || *gotTask.CycleID != c2.ID {
		t.Fatalf("expected task migrated to c2 (%d), got %+v err=%v", c2.ID, gotTask.CycleID, err)
	}

	// Activate c2.
	for i, c := range m.cycles {
		if c.ID == c2.ID {
			m.cycleManagerCursor = i
		}
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, 'a')
	m = runModelCmd(t, m, cmd)
	if m.activeCycle == nil || m.activeCycle.ID != c2.ID {
		t.Fatalf("expected activeCycle c2 (%d), got %+v", c2.ID, m.activeCycle)
	}

	// Delete closed c1 ('x' -> 'y').
	for i, c := range m.cycles {
		if c.ID == c1.ID {
			m.cycleManagerCursor = i
		}
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)
	if len(m.cycles) != 1 || m.cycles[0].ID != c2.ID {
		t.Fatalf("expected only c2 remaining after delete, got %+v", m.cycles)
	}

	// 'q' closes cycle manager without quitting the app.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'q')
	if m.mode != modeNormal || cmd != nil {
		t.Fatalf("expected 'q' to close manager cleanly, mode=%v cmd=%v", m.mode, cmd)
	}
}

func TestTUIDeleteLabelAndDeleteSavedViewModals(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	t1, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:  "Labeled task",
		Status: domain.StatusTodo,
		Labels: []string{"legacy", "keep"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	vs := &memViewStore{views: []SavedView{{Name: "OldView"}, {Name: "KeepView"}}}
	m := env.model
	m.viewStore = vs
	m.savedViews = append([]SavedView(nil), vs.views...)
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// 1. Delete global label "legacy" (cancel first, then confirm).
	m.openDeleteLabelModal()
	if m.mode != modeDeleteLabel {
		t.Fatalf("expected modeDeleteLabel, got %v", m.mode)
	}
	// Sorted: [keep, legacy] -> move down to legacy.
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	if len(m.labels) != 2 {
		t.Fatalf("expected label preserved after cancel, got %+v", m.labels)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)

	gotTask, _ := env.taskSvc.GetTask(ctx, t1.Code)
	if strings.Join(gotTask.Labels, ",") != "keep" {
		t.Fatalf("expected only 'keep' label left on task, got %v", gotTask.Labels)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'q')

	// 2. Delete saved view "OldView" and verify persistence.
	m.openDeleteViewModal()
	if m.mode != modeDeleteView {
		t.Fatalf("expected modeDeleteView, got %v", m.mode)
	}
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if len(m.savedViews) != 1 || m.savedViews[0].Name != "KeepView" {
		t.Fatalf("expected only KeepView remaining, got %+v", m.savedViews)
	}
	if len(vs.views) != 1 || vs.views[0].Name != "KeepView" {
		t.Fatalf("expected savedViews persisted to viewStore, got %+v", vs.views)
	}
}
