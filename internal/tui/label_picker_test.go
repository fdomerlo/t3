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

func TestTUILabelPickerInEditTaskForm(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	t1, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:      "API handler",
		ProjectKey: "INBOX",
		Status:     domain.StatusTodo,
		Labels:     []string{"backend"},
	})
	if err != nil {
		t.Fatalf("create t1: %v", err)
	}
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:      "UI cleanup",
		ProjectKey: "INBOX",
		Status:     domain.StatusTodo,
		Labels:     []string{"frontend", "urgent"},
	})
	if err != nil {
		t.Fatalf("create t2: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Open detail for t1 and enter edit mode ('i').
	cmd := m.openDetail(t1)
	m = runModelCmd(t, m, cmd)
	m, _ = sendKey(t, m, tea.KeyRunes, 'i')

	// Tab 5 times to land on Labels field (index 5).
	for i := 0; i < 5; i++ {
		m, _ = sendKey(t, m, tea.KeyTab)
	}
	if m.editFieldIdx != 5 || m.editLabelPicker.typing {
		t.Fatalf("expected browse label picker at field 5, idx=%d typing=%v", m.editFieldIdx, m.editLabelPicker.typing)
	}

	// Sorted catalog: [backend, frontend, urgent]. Uncheck "backend", move to "frontend" and check it.
	m, _ = sendKey(t, m, tea.KeySpace) // backend off
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeySpace) // frontend on

	view := m.View()
	if !strings.Contains(view, "[x] frontend") || !strings.Contains(view, "[ ] backend") {
		t.Fatalf("expected toggled label states in edit form:\n%s", view)
	}

	// Quick-create a new label via '/' -> type -> Enter (stays in edit form).
	m, _ = sendKey(t, m, tea.KeyRunes, '/')
	if !m.editLabelPicker.typing {
		t.Fatalf("expected typing=true after '/'")
	}
	m = typeText(t, m, "security")
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeEditTask || m.editLabelPicker.typing {
		t.Fatalf("expected Enter after quick-create to return to edit browse mode, mode=%v typing=%v", m.mode, m.editLabelPicker.typing)
	}

	// Save task with Enter.
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	got, err := env.taskSvc.GetTask(ctx, t1.Code)
	if err != nil {
		t.Fatalf("get t1: %v", err)
	}
	if strings.Join(got.Labels, ",") != "frontend,security" {
		t.Fatalf("expected labels [frontend security], got %v", got.Labels)
	}
}

func TestTUILabelPickerInBatchLabelModal(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Task A", ProjectKey: "INBOX", Status: domain.StatusTodo, Labels: []string{"alpha"}})
	t2, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Task B", ProjectKey: "INBOX", Status: domain.StatusTodo, Labels: []string{"beta"}})

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Select both tasks ('V') and open bulk labels ('A').
	m, _ = sendKey(t, m, tea.KeyRunes, 'V')
	m, _ = sendKey(t, m, tea.KeyRunes, 'A')
	if m.mode != modeBatchLabel || m.batchLabelPicker.typing {
		t.Fatalf("expected modeBatchLabel in browse mode with existing catalog, mode=%v typing=%v", m.mode, m.batchLabelPicker.typing)
	}

	// Select "beta" (index 1) and quick-create "gamma".
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeySpace)
	m, _ = sendKey(t, m, tea.KeyRunes, '/')
	m = typeText(t, m, "gamma")
	m, _ = sendKey(t, m, tea.KeyEnter) // adds gamma and returns to browse mode
	if m.mode != modeBatchLabel || m.batchLabelPicker.typing {
		t.Fatalf("expected return to browse mode after quick-create, mode=%v typing=%v", m.mode, m.batchLabelPicker.typing)
	}

	// Apply selected labels ("beta", "gamma") to both tasks.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after applying batch labels, got %v", m.mode)
	}

	got1, _ := env.taskSvc.GetTask(ctx, t1.Code)
	got2, _ := env.taskSvc.GetTask(ctx, t2.Code)
	if strings.Join(got1.Labels, ",") != "alpha,beta,gamma" {
		t.Fatalf("expected t1 labels [alpha beta gamma], got %v", got1.Labels)
	}
	if strings.Join(got2.Labels, ",") != "beta,gamma" {
		t.Fatalf("expected t2 labels [beta gamma], got %v", got2.Labels)
	}
}

func TestTUILabelPickerBatchEmptyCatalogImmediateTyping(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Only task", ProjectKey: "INBOX", Status: domain.StatusTodo})

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	m, _ = sendKey(t, m, tea.KeyRunes, 'A')
	if !m.batchLabelPicker.typing {
		t.Fatalf("expected immediate typing=true when label catalog is empty")
	}
	m = typeText(t, m, "sprint, focus")
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	got, _ := env.taskSvc.GetTask(ctx, t1.Code)
	if strings.Join(got.Labels, ",") != "focus,sprint" {
		t.Fatalf("expected labels [focus sprint], got %v", got.Labels)
	}
}
