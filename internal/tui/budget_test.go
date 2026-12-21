package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/service"
)

func TestTUIReportsBudgetAndBurnDown(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	cycle, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 5",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 5, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("Create cycle: %v", err)
	}
	task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Ship budget UI",
		ProjectKey:      "INBOX",
		CycleID:         &cycle.ID,
		EstimateMinutes: 120,
	})
	if err != nil {
		t.Fatalf("CreateTask: %v", err)
	}
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, task.Code, 90*time.Minute, "impl"); err != nil {
		t.Fatalf("CreateManualTimeEntry: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// 1. Open report with no explicit budget configured -> shows empty target guidance + estimate fallback burn-down.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	view := m.View()
	if !strings.Contains(view, "Presupuesto y burn-down") {
		t.Fatalf("expected budget section header in report view:\n%s", view)
	}
	if !strings.Contains(view, "Fijá uno con 'b'") {
		t.Fatalf("expected budget TUI shortcut hint when no target set:\n%s", view)
	}

	// 2. Set target smaller than tracked -> over budget badge + burn-down chart rendered.
	if _, err := env.budgetSvc.Set(ctx, service.SetBudgetInput{CycleID: &cycle.ID, TargetMinutes: 60}); err != nil {
		t.Fatalf("Set budget: %v", err)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, '3')
	m = runModelCmd(t, m, cmd)
	view = m.View()
	if !strings.Contains(view, "[excedido]") || !strings.Contains(view, "Burn-down (base objetivo:") || !strings.Contains(view, "D1") {
		t.Fatalf("expected over-budget and burn-down rows:\n%s", view)
	}

	// 3. Report contextual help shows report-specific labels (not list filter labels).
	helpView := m.help.View(m.activeHelpMap())
	if !strings.Contains(helpView, "hoy") || !strings.Contains(helpView, "semana") {
		t.Fatalf("expected report contextual help labels, got %q", helpView)
	}

	// 4. Narrow terminal width renders cleanly without panicking.
	next, _ = m.Update(tea.WindowSizeMsg{Width: 48, Height: 20})
	m = next.(Model)
	if narrowView := m.View(); narrowView == "" {
		t.Fatalf("expected non-empty narrow view")
	}
}
