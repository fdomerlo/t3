package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func setupTestTUI(t *testing.T, initial time.Time) (Model, *service.TaskService, *service.TimerService, *time.Time) {
	t.Helper()
	store, err := sqlite.Open(context.Background(), ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() {
		_ = store.Close()
	})

	now := initial.UTC()
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	m := NewModel(context.Background(), taskSvc, timerSvc, WithClock(clock))
	return m, taskSvc, timerSvc, &now
}

func runModelCmd(t *testing.T, m Model, cmd tea.Cmd) Model {
	t.Helper()
	if cmd == nil {
		return m
	}
	msg := cmd()
	if msg == nil {
		return m
	}
	if batch, ok := msg.(tea.BatchMsg); ok {
		for _, subCmd := range batch {
			m = runModelCmd(t, m, subCmd)
		}
		return m
	}
	next, followCmd := m.Update(msg)
	nextModel := next.(Model)
	// Avoid recursing into tickCmd()'s 1-second timer during tests.
	if _, isTick := msg.(tickMsg); isTick {
		return nextModel
	}
	if followCmd != nil {
		// Only execute non-tick follow-up commands synchronously.
		if _, isTickMsg := msg.(dataLoadedMsg); !isTickMsg {
			nextModel = runModelCmd(t, nextModel, followCmd)
		}
	}
	return nextModel
}

func sendKey(t *testing.T, m Model, keyType tea.KeyType, runes ...rune) (Model, tea.Cmd) {
	t.Helper()
	var msg tea.KeyMsg
	if len(runes) > 0 {
		msg = tea.KeyMsg{Type: tea.KeyRunes, Runes: runes}
	} else {
		msg = tea.KeyMsg{Type: keyType}
	}
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

func sendRunesAndExec(t *testing.T, m Model, text string) Model {
	t.Helper()
	for _, r := range text {
		var cmd tea.Cmd
		m, cmd = sendKey(t, m, tea.KeyRunes, r)
		_ = cmd
	}
	return m
}

func TestTUIFiltersNavigationAndSearch(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	m, taskSvc, _, _ := setupTestTUI(t, start)

	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Active Alpha", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("create CORE-1: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Active Beta", Status: domain.StatusInProgress}); err != nil {
		t.Fatalf("create CORE-2: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Backlog Gamma", Status: domain.StatusBacklog}); err != nil {
		t.Fatalf("create CORE-3: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Done Delta", Status: domain.StatusDone}); err != nil {
		t.Fatalf("create CORE-4: %v", err)
	}

	m = runModelCmd(t, m, m.RefreshCmd())

	// Default view is FilterActive (todo + in_progress).
	if m.FilterMode() != FilterActive {
		t.Fatalf("expected FilterActive initially, got %v", m.FilterMode())
	}
	if got := len(m.FilteredTasks()); got != 2 {
		t.Fatalf("expected 2 active tasks, got %d", got)
	}

	// Navigation with j/k and G/g.
	sel, ok := m.SelectedTask()
	if !ok || sel.Code != "CORE-1" {
		t.Fatalf("expected CORE-1 selected, got %+v", sel)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	if sel, _ = m.SelectedTask(); sel.Code != "CORE-2" {
		t.Fatalf("after j expected CORE-2, got %s", sel.Code)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'k')
	if sel, _ = m.SelectedTask(); sel.Code != "CORE-1" {
		t.Fatalf("after k expected CORE-1, got %s", sel.Code)
	}
	m, _ = sendKey(t, m, tea.KeyDown)
	if sel, _ = m.SelectedTask(); sel.Code != "CORE-2" {
		t.Fatalf("after down arrow expected CORE-2, got %s", sel.Code)
	}

	// Filter switching: 2 -> All (4), 3 -> Backlog (1), Tab -> Active (2).
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	if m.FilterMode() != FilterAll || len(m.FilteredTasks()) != 4 {
		t.Fatalf("expected FilterAll with 4 tasks, got mode=%v len=%d", m.FilterMode(), len(m.FilteredTasks()))
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'G')
	if sel, _ = m.SelectedTask(); sel.Code != "CORE-4" {
		t.Fatalf("after G expected CORE-4, got %s", sel.Code)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'g')
	if sel, _ = m.SelectedTask(); sel.Code != "CORE-1" {
		t.Fatalf("after g expected CORE-1, got %s", sel.Code)
	}

	m, _ = sendKey(t, m, tea.KeyRunes, '3')
	if m.FilterMode() != FilterBacklog || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "CORE-3" {
		t.Fatalf("expected FilterBacklog with CORE-3, got %+v", m.FilteredTasks())
	}

	m, _ = sendKey(t, m, tea.KeyTab)
	if m.FilterMode() != FilterActive || len(m.FilteredTasks()) != 2 {
		t.Fatalf("after tab expected FilterActive with 2 tasks, got mode=%v len=%d", m.FilterMode(), len(m.FilteredTasks()))
	}

	// Search with '/'.
	m, _ = sendKey(t, m, tea.KeyRunes, '/')
	m = sendRunesAndExec(t, m, "beta")
	if len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "CORE-2" {
		t.Fatalf("expected live search to match CORE-2, got %+v", m.FilteredTasks())
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if len(m.FilteredTasks()) != 1 {
		t.Fatalf("expected Enter to keep search filter, got %d", len(m.FilteredTasks()))
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if len(m.FilteredTasks()) != 2 {
		t.Fatalf("expected Esc to clear search filter, got %d", len(m.FilteredTasks()))
	}
}

func TestTUICreateTaskModal(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	m, taskSvc, _, _ := setupTestTUI(t, start)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Cancel with Esc does not create a task.
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "Cancelled task")
	m, _ = sendKey(t, m, tea.KeyEsc)
	tasks, err := taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 0 {
		t.Fatalf("expected 0 tasks after Esc cancel, got %d", len(tasks))
	}

	// Create task with Enter persists via TaskService and selects it.
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "Implementar Bubble Tea")
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	tasks, err = taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list tasks after create: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Code != "CORE-1" || tasks[0].Title != "Implementar Bubble Tea" {
		t.Fatalf("unexpected persisted task: %+v", tasks)
	}
	if sel, ok := m.SelectedTask(); !ok || sel.Code != "CORE-1" {
		t.Fatalf("expected CORE-1 selected after creation, got %+v", sel)
	}
}

func TestTUITimerToggleTickAndQuitPreservesActiveTimer(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	m, taskSvc, timerSvc, now := setupTestTUI(t, start)

	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:  "Escribir tests TUI",
		Status: domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	if !strings.Contains(m.View(), "○ Sin timer activo") {
		t.Fatalf("expected idle footer in view, got:\n%s", m.View())
	}

	// Toggle timer ON with 't'.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 't')
	m = runModelCmd(t, m, cmd)

	if !m.ActiveTimer().Active || m.ActiveTimer().Task.Code != "CORE-1" {
		t.Fatalf("expected CORE-1 active timer, got %+v", m.ActiveTimer())
	}
	if sel, _ := m.SelectedTask(); sel.Status != domain.StatusInProgress {
		t.Fatalf("expected CORE-1 auto-transitioned to in_progress, got %q", sel.Status)
	}

	// Simulate 12m34s passing via tickMsg.
	*now = now.Add(12*time.Minute + 34*time.Second)
	next, _ := m.Update(tickMsg(*now))
	m = next.(Model)

	view := m.View()
	if !strings.Contains(view, "● CORE-1 — Escribir tests TUI [00:12:34]") {
		t.Fatalf("expected live ticking footer in view, got:\n%s", view)
	}

	// Quit with 'q' must NOT stop the active timer in SQLite.
	_, quitCmd := sendKey(t, m, tea.KeyRunes, 'q')
	if quitCmd == nil {
		t.Fatal("expected tea.Quit command on 'q'")
	}
	if _, isQuit := quitCmd().(tea.QuitMsg); !isQuit {
		t.Fatalf("expected tea.QuitMsg, got %T", quitCmd())
	}

	persistedStatus, err := timerSvc.Status(ctx)
	if err != nil {
		t.Fatalf("timer status after quit: %v", err)
	}
	if !persistedStatus.Active || persistedStatus.Task.Code != "CORE-1" {
		t.Fatalf("expected active timer persisted in SQLite after quit, got %+v", persistedStatus)
	}

	// Toggle timer OFF with spacebar.
	*now = now.Add(26 * time.Second) // total 13m00s
	m, cmd = sendKey(t, m, tea.KeySpace)
	m = runModelCmd(t, m, cmd)

	if m.ActiveTimer().Active {
		t.Fatalf("expected timer stopped on space toggle, got %+v", m.ActiveTimer())
	}
	if got := m.TaskDuration(1); got != 13*time.Minute {
		t.Fatalf("expected accumulated duration 13m, got %v", got)
	}
	if !strings.Contains(m.View(), "○ Sin timer activo") {
		t.Fatalf("expected idle footer after stop, got:\n%s", m.View())
	}
}

func TestTUIStatusPriorityDoneAndResize(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 11, 0, 0, 0, time.UTC)
	m, taskSvc, _, _ := setupTestTUI(t, start)

	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:    "Una tarea con un título sumamente largo para probar el truncamiento responsivo en terminales muy pequeñas",
		Status:   domain.StatusBacklog,
		Priority: domain.PriorityNone,
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// Switch to FilterAll so the task stays visible across every status transition.
	m, _ = sendKey(t, m, tea.KeyRunes, '2')

	// Cycle status with 's': backlog -> todo -> in_progress -> done -> backlog.
	expectedStatuses := []domain.TaskStatus{
		domain.StatusTodo,
		domain.StatusInProgress,
		domain.StatusDone,
		domain.StatusBacklog,
	}
	for _, want := range expectedStatuses {
		var cmd tea.Cmd
		m, cmd = sendKey(t, m, tea.KeyRunes, 's')
		m = runModelCmd(t, m, cmd)
		sel, ok := m.SelectedTask()
		if !ok || sel.Status != want {
			t.Fatalf("expected status %q, got %+v", want, sel)
		}
	}

	// Cycle priority with 'p': none -> low -> medium -> high -> urgent -> none.
	expectedPriorities := []domain.Priority{
		domain.PriorityLow,
		domain.PriorityMedium,
		domain.PriorityHigh,
		domain.PriorityUrgent,
		domain.PriorityNone,
	}
	for _, want := range expectedPriorities {
		var cmd tea.Cmd
		m, cmd = sendKey(t, m, tea.KeyRunes, 'p')
		m = runModelCmd(t, m, cmd)
		sel, ok := m.SelectedTask()
		if !ok || sel.Priority != want {
			t.Fatalf("expected priority %v, got %+v", want, sel)
		}
	}

	// Mark done directly with 'd'.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'd')
	m = runModelCmd(t, m, cmd)
	if sel, _ := m.SelectedTask(); sel.Status != domain.StatusDone {
		t.Fatalf("after 'd' expected done, got %q", sel.Status)
	}

	// Help toggle '?' should not panic.
	m, _ = sendKey(t, m, tea.KeyRunes, '?')
	if !m.showFullHelp {
		t.Fatal("expected full help toggled on")
	}
	m, _ = sendKey(t, m, tea.KeyRunes, '?')
	if m.showFullHelp {
		t.Fatal("expected full help toggled off")
	}

	// Responsive resize across small, medium, and large terminals.
	for _, size := range []struct{ w, h int }{{35, 10}, {80, 24}, {140, 40}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m = next.(Model)
		view := m.View()
		if view == "" {
			t.Fatalf("empty view at %dx%d", size.w, size.h)
		}
		if size.w == 35 {
			if !strings.Contains(view, "…") {
				t.Fatalf("expected truncated title with ellipsis at 35x10, got:\n%s", view)
			}
			for _, line := range strings.Split(view, "\n") {
				if lw := lipgloss.Width(line); lw > size.w {
					t.Fatalf("line exceeded terminal width %d (got %d): %q", size.w, lw, line)
				}
			}
		}
	}
}
