package tui

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func TestTUIPaletteAvailableAcrossAllViews(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "Test overlay palette",
		Status:     domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	m := runModelCmd(t, env.model, env.model.Init())

	// 1. Reports view: Ctrl+K opens palette, accepts typing, Esc returns to Reports.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	if !m.reportOpen {
		t.Fatal("expected reportOpen")
	}
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	if m.mode != modePalette {
		t.Fatalf("expected modePalette in Reports, got %v", m.mode)
	}
	m = sendRunesAndExec(t, m, "exportar reporte")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionReportExport {
		t.Fatalf("expected report export action from Reports palette, got %+v", m.paletteItems)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal || !m.reportOpen {
		t.Fatalf("expected Esc to return to Reports, mode=%v reportOpen=%v", m.mode, m.reportOpen)
	}

	// From Reports -> Ctrl+K -> "Nueva tarea" closes Reports and opens modeNewTask accepting input.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "nueva tarea")
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNewTask || m.reportOpen {
		t.Fatalf("expected modeNewTask with reportOpen=false, mode=%v reportOpen=%v", m.mode, m.reportOpen)
	}
	m = sendRunesAndExec(t, m, "Desde paleta")
	if !strings.Contains(m.newTaskInput.Value(), "Desde paleta") {
		t.Fatalf("expected newTaskInput to receive typed text, got %q", m.newTaskInput.Value())
	}
	m, _ = sendKey(t, m, tea.KeyEsc)

	// 2. Agenda view: Ctrl+K opens palette, Esc returns to Agenda.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'a')
	m = runModelCmd(t, m, cmd)
	if !m.agendaOpen {
		t.Fatal("expected agendaOpen")
	}
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	if m.mode != modePalette {
		t.Fatalf("expected modePalette in Agenda, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal || !m.agendaOpen {
		t.Fatalf("expected Esc to return to Agenda, mode=%v agendaOpen=%v", m.mode, m.agendaOpen)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)

	// 3. Daily Review view: Ctrl+K opens palette, Esc returns to Daily Review.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'r')
	m = runModelCmd(t, m, cmd)
	if !m.reviewOpen {
		t.Fatal("expected reviewOpen")
	}
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	if m.mode != modePalette {
		t.Fatalf("expected modePalette in Daily Review, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal || !m.reviewOpen {
		t.Fatalf("expected Esc to return to Daily Review, mode=%v reviewOpen=%v", m.mode, m.reviewOpen)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)

	// 4. Eisenhower view: Ctrl+K opens palette, Esc restores Eisenhower.
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	if m.mode != modeEisenhower {
		t.Fatalf("expected modeEisenhower, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	if m.mode != modePalette {
		t.Fatalf("expected modePalette in Eisenhower, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeEisenhower {
		t.Fatalf("expected Esc to restore modeEisenhower, got %v", m.mode)
	}
}

func TestTUIReportExportFromReportsAndPalette(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	cycle, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 12",
		StartDate: time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 18, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	doneTask, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Ship report export",
		CycleID:         &cycle.ID,
		EstimateMinutes: 60,
	})
	if err != nil {
		t.Fatalf("create done task: %v", err)
	}
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, doneTask.Code, 40*time.Minute, "coding"); err != nil {
		t.Fatalf("log time: %v", err)
	}
	if _, err := env.taskSvc.CompleteTask(ctx, doneTask.Code); err != nil {
		t.Fatalf("complete task: %v", err)
	}
	pendingTask, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Polish docs",
		CycleID:         &cycle.ID,
		EstimateMinutes: 30,
	})
	if err != nil {
		t.Fatalf("create pending task: %v", err)
	}
	if _, err := env.budgetSvc.Set(ctx, service.SetBudgetInput{
		CycleID:       &cycle.ID,
		TargetMinutes: 120,
	}); err != nil {
		t.Fatalf("set budget: %v", err)
	}

	m := runModelCmd(t, env.model, env.model.Init())

	// Open Reports ('T'), switch to week ('3'), press 'e' to export Markdown report.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	m, cmd = sendKey(t, m, tea.KeyRunes, '3')
	m = runModelCmd(t, m, cmd)
	m, _ = sendKey(t, m, tea.KeyRunes, 'e')
	if m.mode != modeReportExport || !m.reportOpen {
		t.Fatalf("expected modeReportExport over Reports, mode=%v reportOpen=%v", m.mode, m.reportOpen)
	}
	if m.reportExportPeriod != service.PeriodWeek || m.reportExportFormat != service.FormatMarkdown {
		t.Fatalf("unexpected defaults: period=%q format=%q", m.reportExportPeriod, m.reportExportFormat)
	}

	mdPath := filepath.Join(t.TempDir(), "reporte.md")
	m, _ = sendKey(t, m, tea.KeyCtrlU)
	m = sendRunesAndExec(t, m, mdPath)
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNormal || !m.reportOpen {
		t.Fatalf("expected return to Reports after export, mode=%v reportOpen=%v", m.mode, m.reportOpen)
	}
	mdBytes, err := os.ReadFile(mdPath)
	if err != nil {
		t.Fatalf("read exported md: %v", err)
	}
	md := string(mdBytes)
	for _, want := range []string{doneTask.Code, pendingTask.Code, "00:40:00", "cycle:Sprint 12"} {
		if !strings.Contains(md, want) {
			t.Fatalf("expected %q in exported md:\n%s", want, md)
		}
	}

	// Open Ctrl+K directly from Reports -> "Exportar reporte de trabajo" -> switch to JSON -> export.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "exportar reporte")
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeReportExport {
		t.Fatalf("expected modeReportExport, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyShiftTab) // 2 -> 1 (Formato)
	m, _ = sendKey(t, m, tea.KeyRight)    // md -> json
	if m.reportExportFormat != service.FormatJSON {
		t.Fatalf("expected json format, got %q", m.reportExportFormat)
	}
	m, _ = sendKey(t, m, tea.KeyTab) // 1 -> 2 (Archivo)
	jsonPath := filepath.Join(t.TempDir(), "reporte.json")
	m, _ = sendKey(t, m, tea.KeyCtrlU)
	m = sendRunesAndExec(t, m, jsonPath)
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	jsonBytes, err := os.ReadFile(jsonPath)
	if err != nil {
		t.Fatalf("read exported json: %v", err)
	}
	var parsed service.WorkReportJSON
	if err := json.Unmarshal(jsonBytes, &parsed); err != nil {
		t.Fatalf("unmarshal json: %v\n%s", err, string(jsonBytes))
	}
	if parsed.Summary.CompletedCount != 1 || parsed.Summary.PendingCount != 1 || parsed.Summary.BudgetCount != 1 {
		t.Fatalf("unexpected summary counters: %+v", parsed.Summary)
	}
}
