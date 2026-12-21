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

func TestClassifyEisenhowerQuadrants(t *testing.T) {
	loc := time.FixedZone("ART", -3*3600)
	// 2026-12-21 12:00 UTC (09:00 ART)
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	overdue := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	future := time.Date(2026, 12, 28, 0, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		task domain.Task
		want EisenhowerQuadrant
	}{
		{"overdue+urgent", domain.Task{DueDate: &overdue, Priority: domain.PriorityUrgent}, MatrixQ1},
		{"today+high", domain.Task{DueDate: &today, Priority: domain.PriorityHigh}, MatrixQ1},
		{"future+high", domain.Task{DueDate: &future, Priority: domain.PriorityHigh}, MatrixQ2},
		{"nodue+urgent", domain.Task{Priority: domain.PriorityUrgent}, MatrixQ2},
		{"overdue+low", domain.Task{DueDate: &overdue, Priority: domain.PriorityLow}, MatrixQ3},
		{"today+medium", domain.Task{DueDate: &today, Priority: domain.PriorityMedium}, MatrixQ3},
		{"future+none", domain.Task{DueDate: &future, Priority: domain.PriorityNone}, MatrixQ4},
		{"nodue+medium", domain.Task{Priority: domain.PriorityMedium}, MatrixQ4},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := classifyEisenhower(tc.task, now, loc); got != tc.want {
				t.Fatalf("classifyEisenhower(%s) = %v, want %v", tc.name, got, tc.want)
			}
		})
	}
}

func TestTUIEisenhowerViewFilterNavigationAndNarrowLayout(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	future := time.Date(2026, 12, 29, 0, 0, 0, 0, time.UTC)

	q1Task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Hotfix prod", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityUrgent, DueDate: &today})
	if err != nil {
		t.Fatalf("create q1: %v", err)
	}
	q2Task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Refactor core", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityHigh, DueDate: &future})
	if err != nil {
		t.Fatalf("create q2: %v", err)
	}
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Reply ping", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityLow, DueDate: &today})
	if err != nil {
		t.Fatalf("create q3: %v", err)
	}
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Clean backlog", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityNone})
	if err != nil {
		t.Fatalf("create q4: %v", err)
	}
	// Completed tasks must not appear in the matrix.
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Already shipped", ProjectKey: "INBOX", Status: domain.StatusDone, Priority: domain.PriorityUrgent, DueDate: &today})
	if err != nil {
		t.Fatalf("create done: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Open Eisenhower matrix with 'E'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	if m.mode != modeEisenhower {
		t.Fatalf("expected modeEisenhower after 'E', got %v", m.mode)
	}
	view := m.View()
	for _, want := range []string{"Q1 HACER (1)", "Q2 PLANIFICAR (1)", "Q3 DELEGAR (1)", "Q4 DIFERIR (1)", "Hotfix prod", "Refactor core", "Reply ping", "Clean backlog"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected %q in Eisenhower 2x2 view:\n%s", want, view)
		}
	}
	if strings.Contains(view, "Already shipped") {
		t.Fatalf("done task should not appear in Eisenhower matrix:\n%s", view)
	}

	// Narrow layout stacks cleanly without panicking or losing content.
	next, _ = m.Update(tea.WindowSizeMsg{Width: 64, Height: 38})
	m = next.(Model)
	narrow := m.View()
	if !strings.Contains(narrow, "Q1 HACER") || !strings.Contains(narrow, "Q4 DIFERIR") {
		t.Fatalf("expected stacked quadrants in narrow layout:\n%s", narrow)
	}

	// Press '2' to filter main list to Q2.
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	if m.mode != modeNormal || m.matrixFilter != MatrixQ2 {
		t.Fatalf("expected MatrixQ2 filter in normal mode, mode=%v filter=%v", m.mode, m.matrixFilter)
	}
	if len(m.filteredTasks) != 1 || m.filteredTasks[0].ID != q2Task.ID {
		t.Fatalf("expected only Q2 task %s, got %+v", q2Task.Code, m.filteredTasks)
	}
	if listView := m.View(); !strings.Contains(listView, "Matriz: Q2 Planificar") {
		t.Fatalf("expected context bar pill for active matrix filter:\n%s", listView)
	}

	// Esc clears matrix filter and restores full list.
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.matrixFilter != MatrixAll || len(m.filteredTasks) != 4 {
		t.Fatalf("expected matrix filter cleared and 4 tasks visible, filter=%v count=%d", m.matrixFilter, len(m.filteredTasks))
	}

	// Open matrix, Tab stays focused on Q1 first -> Enter opens q1Task detail.
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNormal || !m.detailOpen || m.detailTaskID != q1Task.ID {
		t.Fatalf("expected detail opened for Q1 task %d, mode=%v open=%v id=%d", q1Task.ID, m.mode, m.detailOpen, m.detailTaskID)
	}

	// Pressing 'q' in Eisenhower closes the matrix without quitting the app.
	m, _ = sendKey(t, m, tea.KeyEsc)
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	if m.mode != modeEisenhower {
		t.Fatalf("expected modeEisenhower, got %v", m.mode)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, 'q')
	if m.mode != modeNormal || cmd != nil {
		t.Fatalf("expected 'q' to close Eisenhower matrix without quitting, mode=%v cmd=%v", m.mode, cmd)
	}
}
