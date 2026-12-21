package tui

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/storage/sqlite"
	"github.com/fdomerlo/t3/internal/sync/config"
	"github.com/fdomerlo/t3/internal/sync/git"
)

type testTUIEnv struct {
	model        Model
	taskSvc      *service.TaskService
	timerSvc     *service.TimerService
	projectSvc   *service.ProjectService
	cycleSvc     *service.CycleService
	reportSvc    *service.ReportService
	agendaSvc    *service.AgendaService
	goalSvc      *service.GoalService
	budgetSvc    *service.BudgetService
	relationSvc  *service.RelationService
	labelSvc     *service.LabelService
	checklistSvc *service.ChecklistService
	noteSvc      *service.NoteService
	transferSvc  *service.TransferService
	now          *time.Time
	bellCount    *int
	notifies     *[]string
}

func setupTestTUI(t *testing.T, initial time.Time) testTUIEnv {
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
	loc := time.FixedZone("ART", -3*3600)
	bells := 0
	var notifies []string

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store), service.WithLabelRepository(store), service.WithTaskChecklistRepository(store), service.WithTaskLocation(loc))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	projectSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock))
	reportSvc := service.NewReportService(store, service.WithReportClock(clock), service.WithReportLocation(loc))
	agendaSvc := service.NewAgendaService(store, store, store, store, service.WithAgendaClock(clock), service.WithAgendaLocation(loc))
	goalSvc := service.NewGoalService(store, reportSvc, service.WithGoalClock(clock), service.WithGoalLocation(loc))
	budgetSvc := service.NewBudgetService(store, store, store, store, store, service.WithBudgetClock(clock), service.WithBudgetLocation(loc))
	labelSvc := service.NewLabelService(store)
	relationSvc := service.NewRelationService(store, store, service.WithRelationClock(clock))
	checklistSvc := service.NewChecklistService(store, store, service.WithChecklistClock(clock))
	noteSvc := service.NewNoteService(store, store, service.WithNoteClock(clock))
	transferSvc := service.NewTransferService(store, store, store, store, service.WithTransferClock(clock), service.WithTransferLabelRepository(store), service.WithTransferChecklistRepository(store), service.WithTransferNoteRepository(store))
	reviewSvc := service.NewReviewService(reportSvc, store, store, store, service.WithReviewClock(clock), service.WithReviewLocation(loc))

	m := NewModel(context.Background(), Config{
		TaskSvc:          taskSvc,
		TimerSvc:         timerSvc,
		ProjectSvc:       projectSvc,
		CycleSvc:         cycleSvc,
		ReportSvc:        reportSvc,
		ReviewSvc:        reviewSvc,
		AgendaSvc:        agendaSvc,
		GoalSvc:          goalSvc,
		BudgetSvc:        budgetSvc,
		RelationSvc:      relationSvc,
		LabelSvc:         labelSvc,
		ChecklistSvc:     checklistSvc,
		NoteSvc:          noteSvc,
		TransferSvc:      transferSvc,
		PomodoroDuration: 25 * time.Minute,
		BreakDuration:    5 * time.Minute,
		Clock:            clock,
		Location:         loc,
		Bell:             func() { bells++ },
		Notifier:         func(title, body string) { notifies = append(notifies, title+": "+body) },
		ViewStore:        newMemoryViewStore(nil),
		IdleThreshold:    8 * time.Hour,
		Version:          "v0.7.2",
	}, withDisableAutoTick())
	return testTUIEnv{
		model:        m,
		taskSvc:      taskSvc,
		timerSvc:     timerSvc,
		projectSvc:   projectSvc,
		cycleSvc:     cycleSvc,
		reportSvc:    reportSvc,
		agendaSvc:    agendaSvc,
		goalSvc:      goalSvc,
		budgetSvc:    budgetSvc,
		relationSvc:  relationSvc,
		labelSvc:     labelSvc,
		checklistSvc: checklistSvc,
		noteSvc:      noteSvc,
		transferSvc:  transferSvc,
		now:          &now,
		bellCount:    &bells,
		notifies:     &notifies,
	}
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
	// Avoid recursing into tickCmd()'s timer during tests.
	if _, isTick := msg.(tickMsg); isTick {
		return nextModel
	}
	if _, isSeqTick := msg.(seqTickMsg); isSeqTick {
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
	env := setupTestTUI(t, start)
	m, taskSvc := env.model, env.taskSvc

	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Active Alpha", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Active Beta", Status: domain.StatusInProgress}); err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Backlog Gamma", Status: domain.StatusBacklog}); err != nil {
		t.Fatalf("create INBOX-3: %v", err)
	}
	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Done Delta", Status: domain.StatusDone}); err != nil {
		t.Fatalf("create INBOX-4: %v", err)
	}

	m = runModelCmd(t, m, m.RefreshCmd())

	// Default view is FilterActive (todo + in_progress).
	if m.FilterMode() != FilterActive {
		t.Fatalf("expected FilterActive initially, got %v", m.FilterMode())
	}
	if got := len(m.FilteredTasks()); got != 2 {
		t.Fatalf("expected 2 active tasks, got %d", got)
	}

	// Navigation with j/k and G/g (in_progress INBOX-2 sorts before todo INBOX-1).
	sel, ok := m.SelectedTask()
	if !ok || sel.Code != "INBOX-2" {
		t.Fatalf("expected in_progress INBOX-2 selected first, got %+v", sel)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	if sel, _ = m.SelectedTask(); sel.Code != "INBOX-1" {
		t.Fatalf("after j expected INBOX-1, got %s", sel.Code)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'k')
	if sel, _ = m.SelectedTask(); sel.Code != "INBOX-2" {
		t.Fatalf("after k expected INBOX-2, got %s", sel.Code)
	}
	m, _ = sendKey(t, m, tea.KeyDown)
	if sel, _ = m.SelectedTask(); sel.Code != "INBOX-1" {
		t.Fatalf("after down arrow expected INBOX-1, got %s", sel.Code)
	}

	// Filter switching: 2 -> All (4), 3 -> Backlog (1), Tab -> Active (2).
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	if m.FilterMode() != FilterAll || len(m.FilteredTasks()) != 4 {
		t.Fatalf("expected FilterAll with 4 tasks, got mode=%v len=%d", m.FilterMode(), len(m.FilteredTasks()))
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'G')
	if sel, _ = m.SelectedTask(); sel.Code != "INBOX-4" {
		t.Fatalf("after G expected INBOX-4, got %s", sel.Code)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'g')
	if sel, _ = m.SelectedTask(); sel.Code != "INBOX-2" {
		t.Fatalf("after g expected INBOX-2, got %s", sel.Code)
	}

	m, _ = sendKey(t, m, tea.KeyRunes, '3')
	if m.FilterMode() != FilterBacklog || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "INBOX-3" {
		t.Fatalf("expected FilterBacklog with INBOX-3, got %+v", m.FilteredTasks())
	}

	m, _ = sendKey(t, m, tea.KeyTab)
	if m.FilterMode() != FilterActive || len(m.FilteredTasks()) != 2 {
		t.Fatalf("after tab expected FilterActive with 2 tasks, got mode=%v len=%d", m.FilterMode(), len(m.FilteredTasks()))
	}

	// Search with '/'.
	m, _ = sendKey(t, m, tea.KeyRunes, '/')
	m = sendRunesAndExec(t, m, "beta")
	if len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "INBOX-2" {
		t.Fatalf("expected live search to match INBOX-2, got %+v", m.FilteredTasks())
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
	env := setupTestTUI(t, start)
	m, taskSvc := env.model, env.taskSvc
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

	// Create unscheduled task in INBOX -> lands in Backlog (without polluting Activas).
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "Idea en bandeja")
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	tasks, err = taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list tasks after backlog create: %v", err)
	}
	if len(tasks) != 1 || tasks[0].Code != "INBOX-1" || tasks[0].Status != domain.StatusBacklog {
		t.Fatalf("expected unscheduled INBOX task in backlog, got %+v", tasks)
	}
	if !strings.Contains(m.feedback, "Backlog") {
		t.Fatalf("expected Backlog feedback on unscheduled INBOX capture, got %q", m.feedback)
	}
	// Switch to Backlog tab ('3') -> INBOX-1 is listed & selected.
	m, _ = sendKey(t, m, tea.KeyRunes, '3')
	if sel, ok := m.SelectedTask(); !ok || sel.Code != "INBOX-1" {
		t.Fatalf("expected INBOX-1 selected in Backlog tab, got %+v", sel)
	}

	// Switch back to Activas ('1') and create with #todo -> persists in Activas and selects it.
	m, _ = sendKey(t, m, tea.KeyRunes, '1')
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "Implementar Bubble Tea #todo")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	tasks, err = taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list tasks after create: %v", err)
	}
	if len(tasks) != 2 || tasks[0].Code != "INBOX-2" || tasks[0].Title != "Implementar Bubble Tea" || tasks[0].Status != domain.StatusTodo {
		t.Fatalf("unexpected persisted task: %+v", tasks)
	}
	if sel, ok := m.SelectedTask(); !ok || sel.Code != "INBOX-2" {
		t.Fatalf("expected INBOX-2 selected after creation, got %+v", sel)
	}
}

func TestTUITimerToggleTickAndQuitPreservesActiveTimer(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m, taskSvc, timerSvc, now := env.model, env.taskSvc, env.timerSvc, env.now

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

	if !m.ActiveTimer().Active || m.ActiveTimer().Task.Code != "INBOX-1" {
		t.Fatalf("expected INBOX-1 active timer, got %+v", m.ActiveTimer())
	}
	if sel, _ := m.SelectedTask(); sel.Status != domain.StatusInProgress {
		t.Fatalf("expected INBOX-1 auto-transitioned to in_progress, got %q", sel.Status)
	}

	// Simulate 12m34s passing via tickMsg.
	*now = now.Add(12*time.Minute + 34*time.Second)
	next, _ := m.Update(tickMsg(*now))
	m = next.(Model)

	view := m.View()
	if !strings.Contains(view, "● INBOX-1 — Escribir tests TUI [00:12:34]") {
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
	if !persistedStatus.Active || persistedStatus.Task.Code != "INBOX-1" {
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
	env := setupTestTUI(t, start)
	m, taskSvc := env.model, env.taskSvc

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

func TestTUIProjectCycleContextAndDetailCRUD(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	sprint1, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint 1", Active: true})
	if err != nil {
		t.Fatalf("create Sprint 1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "Core Sprint Task",
		Status:     domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "OPS",
		Title:      "Ops No-Cycle Task",
		NoCycle:    true,
	}); err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}

	m = runModelCmd(t, m, m.RefreshCmd())
	view := m.View()
	if !strings.Contains(view, "Proyecto: ALL") || !strings.Contains(view, "Ciclo: Sprint 1") {
		t.Fatalf("expected project ALL and active cycle in header context, got:\n%s", view)
	}
	// Startup defaults to ALL projects + active-cycle filter ON, so only INBOX-1 is visible.
	if !m.FilterActiveCycle() || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "INBOX-1" {
		t.Fatalf("expected startup active cycle filter showing INBOX-1, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}

	// Turning the cycle filter OFF shows both active tasks.
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	if m.FilterActiveCycle() || len(m.FilteredTasks()) != 2 {
		t.Fatalf("expected active cycle filter OFF showing 2 tasks, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}

	// 'P' opens the project selector: 1 -> INBOX, 2 -> OPS, 'a' -> ALL.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	m, _ = sendKey(t, m, tea.KeyRunes, '1')
	if m.SelectedProjectKey() != "INBOX" || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "INBOX-1" {
		t.Fatalf("expected INBOX project filter, got key=%q tasks=%+v", m.SelectedProjectKey(), m.FilteredTasks())
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	if m.SelectedProjectKey() != "OPS" || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "OPS-1" {
		t.Fatalf("expected OPS project filter, got key=%q tasks=%+v", m.SelectedProjectKey(), m.FilteredTasks())
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	m, _ = sendKey(t, m, tea.KeyRunes, 'a')
	if m.SelectedProjectKey() != "" || len(m.FilteredTasks()) != 2 {
		t.Fatalf("expected ALL project filter, got key=%q len=%d", m.SelectedProjectKey(), len(m.FilteredTasks()))
	}

	// 'c' toggles active cycle filter back ON -> shows only INBOX-1.
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	if !m.FilterActiveCycle() || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "INBOX-1" {
		t.Fatalf("expected active cycle filter showing INBOX-1, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}

	// Open detail panel on INBOX-1 with Enter in wide split view (120x32) and narrow view (80x24).
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	m = next.(Model)
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.DetailOpen() || !m.isSplitView() {
		t.Fatalf("expected split detail view open at 120x32")
	}
	splitView := m.View()
	if !strings.Contains(splitView, " │ ") || !strings.Contains(splitView, "Time Entries (0)") {
		t.Fatalf("expected split view separator and Time Entries section, got:\n%s", splitView)
	}

	// Edit task inside detail ('i'): update title, description, estimate.
	m, _ = sendKey(t, m, tea.KeyRunes, 'i')
	m, _ = sendKey(t, m, tea.KeyCtrlU)
	m = sendRunesAndExec(t, m, "Core Sprint Updated")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "Full description text")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "1h30m")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	dt, ok := m.DetailTask()
	if !ok || dt.Title != "Core Sprint Updated" || dt.Description != "Full description text" || dt.EstimateMinutes != 90 || dt.CycleID == nil || *dt.CycleID != sprint1.ID {
		t.Fatalf("unexpected edited detail task: %+v", dt)
	}

	// Add manual TimeEntry ('a'): duration 45m, note "pairing".
	m, _ = sendKey(t, m, tea.KeyRunes, 'a')
	m = sendRunesAndExec(t, m, "45m")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "pairing")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	entries := m.DetailEntries()
	if len(entries) != 1 || entries[0].Duration(start) != 45*time.Minute || entries[0].Note != "pairing" {
		t.Fatalf("unexpected entries after manual add: %+v", entries)
	}

	// Edit existing TimeEntry ('e'): change duration to 1h and note to "deep pairing".
	m, _ = sendKey(t, m, tea.KeyRunes, 'e')
	m, _ = sendKey(t, m, tea.KeyCtrlU)
	m = sendRunesAndExec(t, m, "1h")
	m, _ = sendKey(t, m, tea.KeyTab)
	m, _ = sendKey(t, m, tea.KeyCtrlU)
	m = sendRunesAndExec(t, m, "deep pairing")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	entries = m.DetailEntries()
	if len(entries) != 1 || entries[0].Duration(start) != time.Hour || entries[0].Note != "deep pairing" {
		t.Fatalf("unexpected entries after edit: %+v", entries)
	}

	// Resize to narrow (80x24): full-screen detail view without split separator.
	next, _ = m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = next.(Model)
	if m.isSplitView() {
		t.Fatal("expected non-split full detail view at 80x24")
	}
	narrowView := m.View()
	if strings.Contains(narrowView, " │ ") || !strings.Contains(narrowView, "deep pairing") {
		t.Fatalf("unexpected narrow detail view:\n%s", narrowView)
	}

	// Delete entry ('x'): 'n' cancels, then 'x' + 'y' deletes.
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	if len(m.DetailEntries()) != 1 {
		t.Fatalf("expected delete canceled on 'n'")
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)
	if len(m.DetailEntries()) != 0 {
		t.Fatalf("expected 0 entries after confirmed delete, got %+v", m.DetailEntries())
	}

	// Esc closes detail back to list.
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.DetailOpen() {
		t.Fatal("expected Esc to close detail view")
	}
}

func TestTUIPomodoroAndDailyReview(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC) // 12:00 local ART
	env := setupTestTUI(t, start)
	m := env.model

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Pomodoro focus task",
		Status:          domain.StatusTodo,
		EstimateMinutes: 60,
	}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "OPS",
		Title:           "Completed today task",
		EstimateMinutes: 30,
	}); err != nil {
		t.Fatalf("create OPS-1: %v", err)
	}
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, "OPS-1", 30*time.Minute, "done"); err != nil {
		t.Fatalf("log OPS-1: %v", err)
	}
	if _, err := env.taskSvc.CompleteTask(ctx, "OPS-1"); err != nil {
		t.Fatalf("complete OPS-1: %v", err)
	}

	m = runModelCmd(t, m, m.RefreshCmd())

	// Enable Pomodoro with 'o'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'o')
	if !m.PomodoroEnabled() || m.PomodoroPhase() != "focus" || m.PomodoroRemaining() != 25*time.Minute {
		t.Fatalf("unexpected initial Pomodoro state: enabled=%v phase=%s rem=%v", m.PomodoroEnabled(), m.PomodoroPhase(), m.PomodoroRemaining())
	}

	// Without an active timer, focus countdown pauses on tick.
	*env.now = env.now.Add(10 * time.Second)
	next, _ := m.Update(tickMsg(*env.now))
	m = next.(Model)
	if m.PomodoroRemaining() != 25*time.Minute {
		t.Fatalf("expected Pomodoro focus paused while timer idle, got %v", m.PomodoroRemaining())
	}

	// Start active timer on INBOX-1 -> focus countdown ticks down.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 't')
	m = runModelCmd(t, m, cmd)
	if !m.ActiveTimer().Active {
		t.Fatal("expected INBOX-1 timer active")
	}

	*env.now = env.now.Add(5 * time.Minute)
	next, _ = m.Update(tickMsg(*env.now))
	m = next.(Model)
	if m.PomodoroRemaining() != 20*time.Minute {
		t.Fatalf("expected 20m remaining after 5m tick, got %v", m.PomodoroRemaining())
	}
	if !strings.Contains(m.View(), "🍅 FOCO 20:00") {
		t.Fatalf("expected Pomodoro countdown in footer, got:\n%s", m.View())
	}

	// Advance remaining 20m -> completes focus block, transitions to break (5m), sets alert banner.
	*env.now = env.now.Add(20 * time.Minute)
	next, _ = m.Update(tickMsg(*env.now))
	m = next.(Model)
	if m.PomodoroPhase() != "break" || m.PomodoroRemaining() != 5*time.Minute {
		t.Fatalf("expected break phase with 5m, got phase=%s rem=%v", m.PomodoroPhase(), m.PomodoroRemaining())
	}
	if !strings.Contains(m.PomodoroAlert(), "Bloque de foco completado") || !strings.Contains(m.View(), "☕ DESCANSO 05:00") {
		t.Fatalf("expected focus completion alert and break badge in view, got:\n%s", m.View())
	}

	// Verify bell and desktop notifier hook.
	_ = m.alertCmd("t3 Pomodoro", "Focus done")()
	if *env.bellCount != 1 || len(*env.notifies) != 1 {
		t.Fatalf("expected bell=1 and notifies=1, got bell=%d notifies=%v", *env.bellCount, *env.notifies)
	}

	// Advance 5m break -> transitions back to focus (25m).
	*env.now = env.now.Add(5 * time.Minute)
	next, _ = m.Update(tickMsg(*env.now))
	m = next.(Model)
	if m.PomodoroPhase() != "focus" || m.PomodoroRemaining() != 25*time.Minute {
		t.Fatalf("expected focus phase after break, got phase=%s rem=%v", m.PomodoroPhase(), m.PomodoroRemaining())
	}

	// Open Daily Review ('r').
	m, cmd = sendKey(t, m, tea.KeyRunes, 'r')
	m = runModelCmd(t, m, cmd)
	if !m.ReviewOpen() || m.ReviewReport() == nil {
		t.Fatalf("expected Daily Review open with loaded report")
	}
	revView := m.View()
	if !strings.Contains(revView, "Resumen Diario") ||
		!strings.Contains(revView, "01:00:00") ||
		!strings.Contains(revView, "Tareas completadas hoy: 1") ||
		!strings.Contains(revView, "OPS-1") ||
		!strings.Contains(revView, "INBOX") {
		t.Fatalf("unexpected Daily Review view:\n%s", revView)
	}

	// Esc closes Daily Review.
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.ReviewOpen() {
		t.Fatal("expected Esc to close Daily Review")
	}
}

func TestTUITableAndViewportScrolling(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	// Create 20 tasks with long descriptions and multiple entries on INBOX-1.
	var longDesc strings.Builder
	for i := 1; i <= 20; i++ {
		title := "Task item"
		if i == 1 {
			for l := 1; l <= 25; l++ {
				longDesc.WriteString("Line of detailed description for viewport scrolling test.\n")
			}
		}
		created, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
			Title:       title,
			Description: longDesc.String(),
			Status:      domain.StatusTodo,
		})
		if err != nil {
			t.Fatalf("create task %d: %v", i, err)
		}
		if i <= 10 {
			if _, err := env.timerSvc.CreateManualTimeEntry(ctx, created.Code, 15*time.Minute, "work"); err != nil {
				t.Fatalf("create entry %d: %v", i, err)
			}
		}
		longDesc.Reset()
	}

	m = runModelCmd(t, m, m.RefreshCmd())

	// Shrink terminal height to 16 so table and viewports require scrolling.
	next, _ := m.Update(tea.WindowSizeMsg{Width: 90, Height: 16})
	m = next.(Model)

	if sel, ok := m.SelectedTask(); !ok || sel.Code != "INBOX-1" {
		t.Fatalf("expected INBOX-1 initially selected, got %+v", sel)
	}

	// PageDown on bubbles/table moves past visible rows.
	m, _ = sendKey(t, m, tea.KeyPgDown)
	if sel, ok := m.SelectedTask(); !ok || sel.Code == "INBOX-1" {
		t.Fatalf("expected PageDown to advance selection in bubbles/table, got %+v", sel)
	}
	m, _ = sendKey(t, m, tea.KeyPgUp)
	if sel, ok := m.SelectedTask(); !ok || sel.Code != "INBOX-1" {
		t.Fatalf("expected PageUp to return to INBOX-1, got %+v", sel)
	}

	// Open detail view on INBOX-1 and verify detailViewport scrolls with PgDown / PgUp.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.detailViewport.TotalLineCount() <= m.detailViewport.VisibleLineCount() {
		t.Fatalf("expected detail viewport content to exceed height: total=%d visible=%d", m.detailViewport.TotalLineCount(), m.detailViewport.VisibleLineCount())
	}
	if m.detailViewport.YOffset != 0 {
		t.Fatalf("expected initial detail YOffset=0, got %d", m.detailViewport.YOffset)
	}
	m, _ = sendKey(t, m, tea.KeyPgDown)
	if m.detailViewport.YOffset <= 0 {
		t.Fatalf("expected detail viewport YOffset > 0 after PgDown, got %d", m.detailViewport.YOffset)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)

	// Open Daily Review and verify reviewViewport scrolls cleanly.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'r')
	m = runModelCmd(t, m, cmd)
	if m.reviewViewport.TotalLineCount() <= m.reviewViewport.VisibleLineCount() {
		t.Fatalf("expected review viewport content to exceed height: total=%d visible=%d", m.reviewViewport.TotalLineCount(), m.reviewViewport.VisibleLineCount())
	}
	m, _ = sendKey(t, m, tea.KeyPgDown)
	if m.reviewViewport.YOffset <= 0 {
		t.Fatalf("expected review viewport YOffset > 0 after PgDown, got %d", m.reviewViewport.YOffset)
	}
}

func TestTUIDailyReviewInteractiveCarryOverAndClose(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	t1, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Active focus task", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	t2, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Postpone task", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}
	t3, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Finish now task", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create INBOX-3: %v", err)
	}
	if _, err := env.timerSvc.StartTimer(ctx, t1.Code, "working"); err != nil {
		t.Fatalf("start timer INBOX-1: %v", err)
	}
	*env.now = env.now.Add(15 * time.Minute)

	m = runModelCmd(t, m, m.RefreshCmd())

	// Open Daily Review ('r').
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'r')
	m = runModelCmd(t, m, cmd)

	if !m.ReviewOpen() || len(m.ReviewPending()) != 3 {
		t.Fatalf("expected 3 pending tasks in Daily Review, got open=%v pending=%d", m.ReviewOpen(), len(m.ReviewPending()))
	}
	if !strings.Contains(m.View(), "Timer activo en INBOX-1") || !strings.Contains(m.View(), "[→ Mañana]") {
		t.Fatalf("expected active timer warning and carry-over badge in Daily Review, got:\n%s", m.View())
	}

	// Keep INBOX-1 (cursor 0) as carry_over; move down to INBOX-2 and press 'b' (backlog); move down to INBOX-3 and press 'd' (done).
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'b')
	if m.ReviewAction(t2.ID) != service.ActionBacklog {
		t.Fatalf("expected INBOX-2 action=backlog, got %q", m.ReviewAction(t2.ID))
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'd')
	if m.ReviewAction(t3.ID) != service.ActionDone {
		t.Fatalf("expected INBOX-3 action=done, got %q", m.ReviewAction(t3.ID))
	}

	// Close the workday with 'c'.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'c')
	m = runModelCmd(t, m, cmd)

	if m.ReviewOpen() {
		t.Fatal("expected Daily Review modal closed after 'c'")
	}
	if m.ActiveTimer().Active {
		t.Fatalf("expected active timer stopped after closing day, got %+v", m.ActiveTimer())
	}

	got1, _ := env.taskSvc.GetTask(ctx, t1.Code)
	got2, _ := env.taskSvc.GetTask(ctx, t2.Code)
	got3, _ := env.taskSvc.GetTask(ctx, t3.Code)
	if got1.Status != domain.StatusTodo {
		t.Fatalf("expected INBOX-1 carried over to todo, got %q", got1.Status)
	}
	if got2.Status != domain.StatusBacklog {
		t.Fatalf("expected INBOX-2 moved to backlog, got %q", got2.Status)
	}
	if got3.Status != domain.StatusDone {
		t.Fatalf("expected INBOX-3 marked done, got %q", got3.Status)
	}
}

func TestTUIHeaderButtonTabsAndHelpContrast(t *testing.T) {
	env := setupTestTUI(t, time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC))
	m := runModelCmd(t, env.model, env.model.Init())

	if m.styles.TabActive.GetUnderline() || m.styles.TabInactive.GetUnderline() {
		t.Fatal("expected filter tabs not to use underline link styling")
	}
	if m.styles.TabActive.GetPaddingLeft() == 0 || m.styles.TabInactive.GetPaddingLeft() == 0 {
		t.Fatal("expected filter tabs to have horizontal padding like button pills")
	}
	if m.help.Styles.ShortKey.GetForeground() != m.styles.HelpKey.GetForeground() ||
		m.help.Styles.ShortDesc.GetForeground() != m.styles.HelpDesc.GetForeground() {
		t.Fatal("expected help bar styles to use high-contrast custom palette")
	}

	header := m.renderHeader(100)
	if !strings.Contains(header, "Activas") || !strings.Contains(header, "Todas") || !strings.Contains(header, "Backlog") {
		t.Fatalf("unexpected header tabs output: %q", header)
	}
	if !strings.Contains(header, "v0.7.2") {
		t.Fatalf("expected version badge v0.7.2 in header: %q", header)
	}
	if strings.Contains(header, "[1]") || strings.Contains(header, "[2]") || strings.Contains(header, "[3]") {
		t.Fatalf("unexpected header tabs output: %q", header)
	}
}

func TestTUIUXQuickTokensSplitFocusDeleteAndContextualHelp(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 14, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// 1. Quick-capture inline tokens with 'n'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "@OPS !high ~45m #backlog Fix cluster DNS")
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	ops1, err := env.taskSvc.GetTask(ctx, "OPS-1")
	if err != nil {
		t.Fatalf("GetTask OPS-1: %v", err)
	}
	if ops1.Title != "Fix cluster DNS" || ops1.Priority != domain.PriorityHigh ||
		ops1.EstimateMinutes != 45 || ops1.Status != domain.StatusBacklog {
		t.Fatalf("unexpected task from quick tokens: %+v", ops1)
	}

	// Create two todo tasks in INBOX to test split view live preview and delete.
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "First active task",
		Status:          domain.StatusTodo,
		EstimateMinutes: 30,
	}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:           "Second active task",
		Status:          domain.StatusTodo,
		EstimateMinutes: 15,
	}); err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}
	// Log 45m on INBOX-1 (> 30m estimate -> over-estimate state) and refresh.
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, "INBOX-1", 45*time.Minute, "over"); err != nil {
		t.Fatalf("log INBOX-1: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// Resize wide (120x32) for Split View and verify pagination/summary render cleanly.
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 32})
	m = next.(Model)
	if !strings.Contains(m.View(), "✓ 0/3 · ⏱ 00:45:00") {
		t.Fatalf("expected context summary metrics in view, got:\n%s", m.View())
	}

	// Open split detail on INBOX-1 -> detailFocused=true; contextual help reflects detail keys.
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.DetailOpen() || !m.detailFocused {
		t.Fatalf("expected detailOpen and detailFocused=true")
	}
	detailHelp := m.activeHelpMap().ShortHelp()
	if detailHelp[0].Help().Key != "←/h" {
		t.Fatalf("expected FocusList key first in split detail help, got %q", detailHelp[0].Help().Key)
	}

	// Switch focus back to list with 'h', move down to INBOX-2 -> detail preview updates live!
	m, _ = sendKey(t, m, tea.KeyRunes, 'h')
	if m.detailFocused {
		t.Fatal("expected detailFocused=false after 'h'")
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, 'j')
	m = runModelCmd(t, m, cmd)
	if dt, ok := m.DetailTask(); !ok || dt.Code != "INBOX-2" {
		t.Fatalf("expected live split preview updated to INBOX-2, got %+v", dt)
	}

	// Focus detail with 'l', open unified edit ('i') and update Status (field 7) + Priority (field 8).
	m, _ = sendKey(t, m, tea.KeyRunes, 'l')
	if !m.detailFocused {
		t.Fatal("expected detailFocused=true after 'l'")
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'i')
	for i := 0; i < 7; i++ {
		m, _ = sendKey(t, m, tea.KeyTab)
	}
	m, _ = sendKey(t, m, tea.KeyRight) // todo -> in_progress
	m, _ = sendKey(t, m, tea.KeyTab)
	m, _ = sendKey(t, m, tea.KeyRight) // none -> low
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	got2, err := env.taskSvc.GetTask(ctx, "INBOX-2")
	if err != nil {
		t.Fatalf("GetTask INBOX-2: %v", err)
	}
	if got2.Status != domain.StatusInProgress || got2.Priority != domain.PriorityLow {
		t.Fatalf("expected INBOX-2 status=in_progress priority=low, got status=%s prio=%s", got2.Status, got2.Priority)
	}

	// Close detail, then test delete task ('x') cancel and confirm.
	m, _ = sendKey(t, m, tea.KeyEsc)
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	if _, err := env.taskSvc.GetTask(ctx, "INBOX-2"); err != nil {
		t.Fatalf("expected INBOX-2 preserved after canceling delete: %v", err)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)
	if _, err := env.taskSvc.GetTask(ctx, "INBOX-2"); err == nil {
		t.Fatal("expected INBOX-2 deleted after confirmation")
	}
}

func TestTUINewCycleFormCreatesClosesAndActivates(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	c1, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 1",
		StartDate: start,
		EndDate:   start.AddDate(0, 0, 14),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("create cycle 1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Carry me", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("create task: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// Open the new-cycle modal with 'C'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'C')
	if m.mode != modeNewCycle {
		t.Fatalf("expected modeNewCycle after 'C', got %v", m.mode)
	}
	view := m.View()
	if !strings.Contains(view, "Nuevo ciclo") || !strings.Contains(view, "2026-12-14") || !strings.Contains(view, "2026-12-28") {
		t.Fatalf("unexpected new cycle modal view: %q", view)
	}

	// Defaults: activate=true, closeActive=true (since Sprint 1 is active).
	m = sendRunesAndExec(t, m, "Sprint 2")
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after submit, got %v", m.mode)
	}
	cycles, err := env.cycleSvc.List(ctx)
	if err != nil {
		t.Fatalf("list cycles: %v", err)
	}
	if len(cycles) != 2 {
		t.Fatalf("expected 2 cycles, got %d: %+v", len(cycles), cycles)
	}
	if cycles[0].ID != c1.ID || cycles[0].Status != domain.CycleStatusClosed {
		t.Fatalf("expected Sprint 1 closed, got %+v", cycles[0])
	}
	if cycles[1].Name != "Sprint 2" || cycles[1].Status != domain.CycleStatusActive {
		t.Fatalf("expected Sprint 2 active, got %+v", cycles[1])
	}
	if m.activeCycle == nil || m.activeCycle.ID != cycles[1].ID {
		t.Fatalf("expected activeCycle=Sprint 2, got %+v", m.activeCycle)
	}
	task, err := env.taskSvc.GetTask(ctx, "INBOX-1")
	if err != nil {
		t.Fatalf("get migrated task: %v", err)
	}
	if task.CycleID == nil || *task.CycleID != cycles[1].ID {
		t.Fatalf("expected task migrated to Sprint 2 (id %d), got cycle_id=%v", cycles[1].ID, task.CycleID)
	}
	if !strings.Contains(m.feedback, "Ciclo creado: Sprint 2") || !strings.Contains(m.feedback, "1 tareas migradas") {
		t.Fatalf("unexpected feedback: %q", m.feedback)
	}

	// Esc cancels without creating.
	m, _ = sendKey(t, m, tea.KeyRunes, 'C')
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal {
		t.Fatalf("expected Esc to return to modeNormal, got %v", m.mode)
	}
	cyclesAfter, _ := env.cycleSvc.List(ctx)
	if len(cyclesAfter) != 2 {
		t.Fatalf("expected no cycle created on cancel, got %d", len(cyclesAfter))
	}
}

func TestTUINewCycleModalFitsWindow(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	if _, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 1",
		StartDate: start,
		EndDate:   start.AddDate(0, 0, 14),
		Active:    true,
	}); err != nil {
		t.Fatalf("create active cycle: %v", err)
	}
	for i := 0; i < 5; i++ {
		if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Task", Status: domain.StatusTodo}); err != nil {
			t.Fatalf("create task: %v", err)
		}
	}
	m := env.model
	m = runModelCmd(t, m, m.RefreshCmd())

	for _, size := range []struct{ w, h int }{{80, 24}, {100, 30}, {60, 20}} {
		next, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m = next.(Model)
		m, _ = sendKey(t, m, tea.KeyRunes, 'C')
		view := m.View()
		lines := strings.Split(view, "\n")
		if len(lines) > size.h {
			t.Fatalf("%dx%d: view has %d lines, exceeds window height", size.w, size.h, len(lines))
		}
		if !strings.Contains(lines[0], "t3") || len(lines) < 3 || !strings.Contains(lines[2], "Proyecto") {
			t.Fatalf("%dx%d: header/context bar not visible while modal is open: %q", size.w, size.h, lines[:minInt(3, len(lines))])
		}
		if !strings.Contains(view, "Nuevo ciclo") {
			t.Fatalf("%dx%d: new cycle modal not visible", size.w, size.h)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > size.w {
				t.Fatalf("%dx%d: line %d is %d cols wide: %q", size.w, size.h, i, w, line)
			}
		}
		m, _ = sendKey(t, m, tea.KeyEsc)

		// Same layout guarantees for the new-project modal.
		m, _ = sendKey(t, m, tea.KeyRunes, 'N')
		view = m.View()
		lines = strings.Split(view, "\n")
		if len(lines) > size.h {
			t.Fatalf("%dx%d: project modal view has %d lines, exceeds window height", size.w, size.h, len(lines))
		}
		if !strings.Contains(lines[0], "t3") || len(lines) < 3 || !strings.Contains(lines[2], "Proyecto") {
			t.Fatalf("%dx%d: header/context bar not visible while project modal is open", size.w, size.h)
		}
		if !strings.Contains(view, "Nuevo proyecto") {
			t.Fatalf("%dx%d: new project modal not visible", size.w, size.h)
		}
		for i, line := range lines {
			if w := lipgloss.Width(line); w > size.w {
				t.Fatalf("%dx%d: project modal line %d is %d cols wide: %q", size.w, size.h, i, w, line)
			}
		}
		m, _ = sendKey(t, m, tea.KeyEsc)
	}
}

func TestTUINewProjectFormCreatesProject(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := runModelCmd(t, env.model, env.model.RefreshCmd())

	// Open the new-project modal with 'N'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'N')
	if m.mode != modeNewProject {
		t.Fatalf("expected modeNewProject after 'N', got %v", m.mode)
	}
	if view := m.View(); !strings.Contains(view, "Nuevo proyecto") {
		t.Fatalf("expected new project modal, got %q", view)
	}

	m = sendRunesAndExec(t, m, "ops")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "Operations")
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after submit, got %v", m.mode)
	}
	project, err := env.projectSvc.GetByKey(ctx, "OPS")
	if err != nil {
		t.Fatalf("expected OPS project created: %v", err)
	}
	if project.Name != "Operations" {
		t.Fatalf("expected project name Operations, got %q", project.Name)
	}
	if !strings.Contains(m.feedback, "Proyecto creado: OPS") {
		t.Fatalf("unexpected feedback: %q", m.feedback)
	}

	// Invalid short key shows an error and keeps the modal open.
	m, _ = sendKey(t, m, tea.KeyRunes, 'N')
	m = sendRunesAndExec(t, m, "X")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "Bad")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNewProject || !strings.Contains(m.feedback, "Clave inválida") {
		t.Fatalf("expected validation error in modal, mode=%v feedback=%q", m.mode, m.feedback)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal {
		t.Fatalf("expected Esc to return to modeNormal, got %v", m.mode)
	}
}

func TestTUIPaletteOpensAndRunsActions(t *testing.T) {
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := runModelCmd(t, env.model, env.model.RefreshCmd())

	// Ctrl+K opens the command palette.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	if m.mode != modePalette {
		t.Fatalf("expected modePalette after ctrl+k, got %v", m.mode)
	}
	if view := m.View(); !strings.Contains(view, "Comandos") {
		t.Fatalf("expected palette in view, got %q", view)
	}

	// Typing filters the entries, Enter executes "Nueva tarea".
	m = sendRunesAndExec(t, m, "nueva tarea")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionNewTask {
		t.Fatalf("expected NewTask entry, got %+v", m.paletteItems)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNewTask {
		t.Fatalf("expected modeNewTask after palette enter, got %v", m.mode)
	}

	// Esc closes the new-task modal; palette can be cancelled too.
	m, _ = sendKey(t, m, tea.KeyEsc)
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after cancel, got %v", m.mode)
	}
}

func TestTUISavedViewsPersistAndApply(t *testing.T) {
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := runModelCmd(t, env.model, env.model.RefreshCmd())

	// Switch to the "Todas" view and a due filter, then save the view.
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	if m.dueFilter != domain.DueToday {
		t.Fatalf("expected DueToday after 'f', got %v", m.dueFilter)
	}
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "guardar vista")
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeSaveView {
		t.Fatalf("expected modeSaveView, got %v", m.mode)
	}
	m = sendRunesAndExec(t, m, "Hoy")
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after saving view, got %v", m.mode)
	}
	if len(m.savedViews) != 1 || m.savedViews[0].Name != "Hoy" {
		t.Fatalf("expected saved view 'Hoy', got %+v", m.savedViews)
	}

	// Change filters, then re-apply the saved view from the palette.
	m, _ = sendKey(t, m, tea.KeyRunes, '1')
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "vista: hoy")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionView {
		t.Fatalf("expected saved view entry, got %+v", m.paletteItems)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after applying view, got %v", m.mode)
	}
	if m.filterMode != FilterAll || m.dueFilter != domain.DueToday {
		t.Fatalf("expected restored filters, got mode=%v due=%v", m.filterMode, m.dueFilter)
	}
	if len(m.savedViews) != 1 {
		t.Fatalf("expected 1 saved view, got %d", len(m.savedViews))
	}
}

func TestTUIIdlePromptTrimsAndResumeLast(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open memory sqlite: %v", err)
	}
	t.Cleanup(func() { _ = store.Close() })

	now := start
	clock := func() time.Time { return now }
	loc := time.FixedZone("ART", -3*3600)
	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock), service.WithCycleRepository(store), service.WithLabelRepository(store))
	timerSvc := service.NewTimerService(store, store, service.WithTimerClock(clock))
	projectSvc := service.NewProjectService(store, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(store, store, service.WithCycleClock(clock))
	labelSvc := service.NewLabelService(store)

	m := NewModel(ctx, Config{
		TaskSvc:       taskSvc,
		TimerSvc:      timerSvc,
		ProjectSvc:    projectSvc,
		CycleSvc:      cycleSvc,
		LabelSvc:      labelSvc,
		Clock:         clock,
		Location:      loc,
		ViewStore:     newMemoryViewStore(nil),
		IdleThreshold: 10 * time.Minute,
	})
	m = runModelCmd(t, m, m.RefreshCmd())

	task, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Idle task", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())
	m, cmd := sendKey(t, m, tea.KeyRunes, 't')
	m = runModelCmd(t, m, cmd)
	if !m.activeTimer.Active {
		t.Fatal("expected active timer after 't'")
	}

	// 15 minutes without interaction triggers the idle prompt.
	now = now.Add(15 * time.Minute)
	next, _ := m.Update(tickMsg(now))
	m = next.(Model)
	if m.mode != modeIdlePrompt {
		t.Fatalf("expected idle prompt, got %v", m.mode)
	}
	if view := m.View(); !strings.Contains(view, "¿Seguís trabajando?") {
		t.Fatalf("expected idle prompt in view, got %q", view)
	}

	// 't' trims the entry to the last activity (10:00), leaving 0s tracked.
	m, cmd = sendKey(t, m, tea.KeyRunes, 't')
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNormal {
		t.Fatalf("expected normal mode after trim, got %v", m.mode)
	}
	if m.activeTimer.Active {
		t.Fatal("expected timer stopped after trim")
	}
	entries, err := timerSvc.ListTimeEntries(ctx, task.Code)
	if err != nil {
		t.Fatalf("list entries: %v", err)
	}
	if len(entries) != 1 || entries[0].EndedAt == nil || !entries[0].EndedAt.Equal(start) {
		t.Fatalf("expected entry trimmed to %v, got %+v", start, entries)
	}

	// Resume the last timer with 'R'.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'R')
	m = runModelCmd(t, m, cmd)
	if !m.activeTimer.Active || m.activeTimer.Task == nil || m.activeTimer.Task.ID != task.ID {
		t.Fatalf("expected resumed timer on %s, got %+v", task.Code, m.activeTimer)
	}
}

func TestTUIQuickCaptureDueAndLabelFilters(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := runModelCmd(t, env.model, env.model.RefreshCmd())

	// Quick capture with due and label tokens.
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "Write report due:today label:work +urgent")
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	tasks, err := env.taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		t.Fatalf("list tasks: %v", err)
	}
	if len(tasks) != 1 {
		t.Fatalf("expected 1 task, got %d", len(tasks))
	}
	created := tasks[0]
	if created.Title != "Write report" {
		t.Fatalf("expected tokens stripped from title, got %q", created.Title)
	}
	today := domain.TodayIn(start, env.model.location)
	if created.DueDate == nil || !created.DueDate.Equal(today) {
		t.Fatalf("expected due today (%v), got %v", today, created.DueDate)
	}
	if len(created.Labels) != 2 || created.Labels[0] != "urgent" || created.Labels[1] != "work" {
		t.Fatalf("unexpected labels: %#v", created.Labels)
	}

	// A second task due tomorrow should only appear under "Próximas".
	tomorrow := today.AddDate(0, 0, 1)
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:   "Tomorrow task",
		DueDate: &tomorrow,
		Labels:  []string{"work"},
	}); err != nil {
		t.Fatalf("create tomorrow task: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// f -> Hoy.
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	if m.dueFilter != domain.DueToday || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Title != "Write report" {
		t.Fatalf("expected only today's task, got due=%v tasks=%+v", m.dueFilter, m.FilteredTasks())
	}
	// f -> Próximas.
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	if m.dueFilter != domain.DueUpcoming || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Title != "Tomorrow task" {
		t.Fatalf("expected only upcoming task, got due=%v tasks=%+v", m.dueFilter, m.FilteredTasks())
	}
	// f -> Vencidas (none).
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	if m.dueFilter != domain.DueOverdue || len(m.FilteredTasks()) != 0 {
		t.Fatalf("expected no overdue tasks, got due=%v tasks=%+v", m.dueFilter, m.FilteredTasks())
	}

	// Reset the due filter, then cycle labels: urgent -> work -> all.
	m, _ = sendKey(t, m, tea.KeyRunes, 'f')
	if m.dueFilter != domain.DueAny {
		t.Fatalf("expected DueAny, got %v", m.dueFilter)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'L')
	if m.labelFilter != "urgent" || len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Title != "Write report" {
		t.Fatalf("expected urgent label filter, got %q tasks=%+v", m.labelFilter, m.FilteredTasks())
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'L')
	if m.labelFilter != "work" || len(m.FilteredTasks()) != 2 {
		t.Fatalf("expected work label filter with 2 tasks, got %q tasks=%+v", m.labelFilter, m.FilteredTasks())
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'L')
	if m.labelFilter != "" || len(m.FilteredTasks()) != 2 {
		t.Fatalf("expected label filter cleared, got %q tasks=%+v", m.labelFilter, m.FilteredTasks())
	}
}

func TestTUIPaletteJumpsToTaskAndProject(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := runModelCmd(t, env.model, env.model.RefreshCmd())

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create project: %v", err)
	}
	task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "OPS", Title: "Palette jump", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// Jump to a task by code: opens its detail panel.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, task.Code)
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionGotoTask {
		t.Fatalf("expected goto-task entry, got %+v", m.paletteItems)
	}
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.detailOpen || m.detailTaskID != task.ID {
		t.Fatalf("expected detail open on %s, got open=%v id=%d", task.Code, m.detailOpen, m.detailTaskID)
	}

	// Jump to a project by key: applies the project filter.
	m, _ = sendKey(t, m, tea.KeyEsc)
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "OPS")
	var projectEntry *PaletteItem
	for i := range m.paletteItems {
		if m.paletteItems[i].Action == paletteActionGotoProject && m.paletteItems[i].Target == "OPS" {
			projectEntry = &m.paletteItems[i]
			m.paletteCursor = i
			break
		}
	}
	if projectEntry == nil {
		t.Fatalf("expected goto-project entry, got %+v", m.paletteItems)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.selectedProjectKey != "OPS" {
		t.Fatalf("expected OPS project filter, got %q", m.selectedProjectKey)
	}
	if len(m.filteredTasks) != 1 || m.filteredTasks[0].ID != task.ID {
		t.Fatalf("expected only the OPS task, got %+v", m.filteredTasks)
	}
}

func TestTUIReportsViewAndExportImportModals(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 15, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	due := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Sprint report task",
		EstimateMinutes: 60,
		DueDate:         &due,
		Labels:          []string{"tui", "report"},
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, task.Code, 30*time.Minute, "focus"); err != nil {
		t.Fatalf("log time: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// 1. Open Reports view with 'T', verify today view, switch to '3' (week), then Esc.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	if !m.reportOpen || m.reportPeriod != service.PeriodToday || m.reportData == nil {
		t.Fatalf("expected reportOpen on today, got open=%v period=%q data=%v", m.reportOpen, m.reportPeriod, m.reportData)
	}
	repView := m.View()
	if !strings.Contains(repView, "Reporte (today)") || !strings.Contains(repView, "INBOX-1") || !strings.Contains(repView, "00:30:00") {
		t.Fatalf("unexpected today report view:\n%s", repView)
	}

	m, cmd = sendKey(t, m, tea.KeyRunes, '3')
	m = runModelCmd(t, m, cmd)
	if m.reportPeriod != service.PeriodWeek || !strings.Contains(m.View(), "Reporte (week)") {
		t.Fatalf("expected week report period, got %q", m.reportPeriod)
	}

	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.reportOpen {
		t.Fatal("expected Esc to close reports view")
	}

	// 2. Open Export modal from Ctrl+K palette, switch to Markdown, export to temp path.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "Exportar")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionExport {
		t.Fatalf("expected export palette action, got %+v", m.paletteItems)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeExport {
		t.Fatalf("expected modeExport, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyRight) // json -> md
	if m.exportFormat != service.FormatMarkdown {
		t.Fatalf("expected md format, got %q", m.exportFormat)
	}

	exportPath := filepath.Join(t.TempDir(), "export.md")
	m, _ = sendKey(t, m, tea.KeyTab)
	m, _ = sendKey(t, m, tea.KeyCtrlU)
	m = sendRunesAndExec(t, m, exportPath)
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	exportedBytes, err := os.ReadFile(exportPath)
	if err != nil {
		t.Fatalf("read exported file: %v", err)
	}
	if !strings.Contains(string(exportedBytes), "[due:2026-12-20]") || !strings.Contains(string(exportedBytes), "[labels:report,tui]") {
		t.Fatalf("expected due and labels in exported markdown:\n%s", string(exportedBytes))
	}

	// 3. Import the Markdown file into a fresh TUI instance via Ctrl+K -> Importar.
	env2 := setupTestTUI(t, start)
	m2 := runModelCmd(t, env2.model, env2.model.RefreshCmd())
	m2, _ = sendKey(t, m2, tea.KeyCtrlK)
	m2 = sendRunesAndExec(t, m2, "Importar")
	if len(m2.paletteItems) == 0 || m2.paletteItems[0].Action != paletteActionImport {
		t.Fatalf("expected import palette action, got %+v", m2.paletteItems)
	}
	m2, _ = sendKey(t, m2, tea.KeyEnter)
	if m2.mode != modeImport {
		t.Fatalf("expected modeImport, got %v", m2.mode)
	}
	m2 = sendRunesAndExec(t, m2, exportPath)
	m2, cmd = sendKey(t, m2, tea.KeyEnter)
	m2 = runModelCmd(t, m2, cmd)

	imported, err := env2.taskSvc.GetTask(ctx, "INBOX-1")
	if err != nil {
		t.Fatalf("GetTask INBOX-1 in env2: %v", err)
	}
	if domain.FormatDueDate(imported.DueDate) != "2026-12-20" || len(imported.Labels) != 2 {
		t.Fatalf("expected imported due_date and labels preserved, got %+v", imported)
	}
}

func TestTUIMultiselectAndBatchActions(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 15, 9, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	m := env.model

	c1, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint 1", Active: true})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Alpha", Status: domain.StatusTodo, NoCycle: true}); err != nil {
		t.Fatalf("create INBOX-1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Beta", Status: domain.StatusTodo, NoCycle: true}); err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Gamma", Status: domain.StatusTodo, NoCycle: true}); err != nil {
		t.Fatalf("create INBOX-3: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	// The task fixtures live outside the active cycle; turn the startup cycle
	// filter OFF so all three tasks are visible for batch operations.
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	if m.FilterActiveCycle() || len(m.FilteredTasks()) != 3 {
		t.Fatalf("expected active cycle filter OFF showing 3 tasks, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}

	// Toggle selection with 'v' on INBOX-1 and INBOX-2.
	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	if len(m.selectedTaskIDs) != 2 {
		t.Fatalf("expected 2 selected tasks, got %d", len(m.selectedTaskIDs))
	}
	if !strings.Contains(m.View(), "☑ 2 sel.") {
		t.Fatalf("expected selection pill in view:\n%s", m.View())
	}

	// Batch status change via 's' -> '3' (in_progress).
	m, _ = sendKey(t, m, tea.KeyRunes, 's')
	if m.mode != modeBatchStatus {
		t.Fatalf("expected modeBatchStatus, got %v", m.mode)
	}
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, '3')
	m = runModelCmd(t, m, cmd)
	if len(m.selectedTaskIDs) != 0 {
		t.Fatalf("expected selection cleared after batch status, got %d", len(m.selectedTaskIDs))
	}
	got1, _ := env.taskSvc.GetTask(ctx, "INBOX-1")
	got2, _ := env.taskSvc.GetTask(ctx, "INBOX-2")
	got3, _ := env.taskSvc.GetTask(ctx, "INBOX-3")
	if got1.Status != domain.StatusInProgress || got2.Status != domain.StatusInProgress || got3.Status != domain.StatusTodo {
		t.Fatalf("unexpected statuses after batch update: %s, %s, %s", got1.Status, got2.Status, got3.Status)
	}

	// Select all with 'V', then assign priority '4' (urgent) via 'p'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'V')
	if len(m.selectedTaskIDs) != 3 {
		t.Fatalf("expected 3 selected tasks after 'V', got %d", len(m.selectedTaskIDs))
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'p')
	m, cmd = sendKey(t, m, tea.KeyRunes, '4')
	m = runModelCmd(t, m, cmd)
	for _, code := range []string{"INBOX-1", "INBOX-2", "INBOX-3"} {
		tk, _ := env.taskSvc.GetTask(ctx, code)
		if tk.Priority != domain.PriorityUrgent {
			t.Fatalf("expected %s urgent, got %s", code, tk.Priority)
		}
	}

	// Select all with 'V', assign active cycle with 'M' -> Enter, then add labels with 'A'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'V')
	m, _ = sendKey(t, m, tea.KeyRunes, 'M')
	if m.mode != modeBatchCycle {
		t.Fatalf("expected modeBatchCycle, got %v", m.mode)
	}
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	got1, _ = env.taskSvc.GetTask(ctx, "INBOX-1")
	if got1.CycleID == nil || *got1.CycleID != c1.ID {
		t.Fatalf("expected INBOX-1 assigned to cycle %d, got %v", c1.ID, got1.CycleID)
	}

	m, _ = sendKey(t, m, tea.KeyRunes, 'V')
	m, _ = sendKey(t, m, tea.KeyRunes, 'A')
	m = sendRunesAndExec(t, m, "sprint, focus")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	got3, _ = env.taskSvc.GetTask(ctx, "INBOX-3")
	if len(got3.Labels) != 2 || got3.Labels[0] != "focus" || got3.Labels[1] != "sprint" {
		t.Fatalf("expected batch labels on INBOX-3, got %v", got3.Labels)
	}

	// Select INBOX-1 & INBOX-2 via 'v', cancel Esc clears selection; reselect and batch delete with 'x' -> 'y'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'g')
	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	m, _ = sendKey(t, m, tea.KeyEsc)
	if len(m.selectedTaskIDs) != 0 {
		t.Fatalf("expected Esc to clear selection, got %d", len(m.selectedTaskIDs))
	}

	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	if m.mode != modeConfirmDeleteTask || len(m.deletingTaskRefs) != 2 {
		t.Fatalf("expected batch delete confirmation for 2 tasks, got mode=%v refs=%v", m.mode, m.deletingTaskRefs)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)

	remaining, _ := env.taskSvc.ListTasks(ctx, domain.TaskFilter{})
	if len(remaining) != 1 || remaining[0].Code != "INBOX-3" {
		t.Fatalf("expected only INBOX-3 remaining after batch delete, got %+v", remaining)
	}
}

func TestTUIChecklistCRUDAndRollup(t *testing.T) {
	now := time.Date(2026, 12, 15, 11, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Deploy service", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("create task: %v", err)
	}

	m := env.model
	var cmd tea.Cmd
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 28})
	m = next.(Model)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Open detail panel on INBOX-1.
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.detailOpen {
		t.Fatalf("expected detail panel open")
	}

	// Add two checklist items with 'c'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	if m.mode != modeAddChecklist {
		t.Fatalf("expected modeAddChecklist, got %v", m.mode)
	}
	m = sendRunesAndExec(t, m, "Build image")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	m = sendRunesAndExec(t, m, "Smoke test")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if len(m.detailChecklist) != 2 {
		t.Fatalf("expected 2 checklist items in detail, got %d", len(m.detailChecklist))
	}

	// Toggle first item done using 'g'/'k' or move up then 'v'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'k')
	m, cmd = sendKey(t, m, tea.KeyRunes, 'v')
	m = runModelCmd(t, m, cmd)

	if len(m.detailChecklist) != 2 || !m.detailChecklist[0].Done {
		t.Fatalf("expected first item marked done, got %+v", m.detailChecklist)
	}
	detailView := m.View()
	if !strings.Contains(detailView, "Checklist (1/2)") || !strings.Contains(detailView, "[✓] Build image") {
		t.Fatalf("expected checklist rollup & done item in detail view:\n%s", detailView)
	}

	// Switch section with Tab (checklist -> bitácora -> time entries -> checklist).
	m, _ = sendKey(t, m, tea.KeyTab)
	if m.detailSection != detailSecNotes {
		t.Fatalf("expected detailSection %d (bitácora) after first Tab, got %d", detailSecNotes, m.detailSection)
	}
	m, _ = sendKey(t, m, tea.KeyTab)
	if m.detailSection != detailSecEntries {
		t.Fatalf("expected detailSection %d (entries) after second Tab, got %d", detailSecEntries, m.detailSection)
	}
	m, _ = sendKey(t, m, tea.KeyTab)
	if m.detailSection != detailSecChecklist {
		t.Fatalf("expected detailSection %d (checklist) after third Tab, got %d", detailSecChecklist, m.detailSection)
	}

	// Move down to second item and delete with 'x' -> 'y'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	if m.mode != modeConfirmDeleteChecklist {
		t.Fatalf("expected modeConfirmDeleteChecklist, got %v", m.mode)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)
	if len(m.detailChecklist) != 1 {
		t.Fatalf("expected 1 checklist item remaining, got %d", len(m.detailChecklist))
	}

	// Close detail view with Esc and verify roll-up badge [1/1] appears in main task table.
	m, _ = sendKey(t, m, tea.KeyEsc)
	listView := m.View()
	if !strings.Contains(listView, "Deploy service [1/1]") {
		t.Fatalf("expected roll-up badge [1/1] in main table:\n%s", listView)
	}
}

func TestTUIRecurrenceAndDailyAgenda(t *testing.T) {
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	m := env.model
	var cmd tea.Cmd
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Create recurring task for today via inline quick capture ('n').
	m, _ = sendKey(t, m, tea.KeyRunes, 'n')
	m = sendRunesAndExec(t, m, "Daily backup due:today recur:daily ~15m")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	// Create an unscheduled task and log 30m on INBOX-1 so timeline has a real block.
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Plan architecture", EstimateMinutes: 45}); err != nil {
		t.Fatalf("create INBOX-2: %v", err)
	}
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, "INBOX-1", 30*time.Minute, "snapshot run"); err != nil {
		t.Fatalf("log INBOX-1: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())

	if !strings.Contains(m.View(), "Daily backup ↻") {
		t.Fatalf("expected recurrence indicator ↻ in main table:\n%s", m.View())
	}

	// Complete recurring INBOX-1 ('d') -> spawns INBOX-3 due 2026-12-16.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'd')
	m = runModelCmd(t, m, cmd)

	// Open Daily Agenda with 'a'.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'a')
	m = runModelCmd(t, m, cmd)
	if !m.agendaOpen {
		t.Fatalf("expected agenda view open")
	}
	todayView := m.View()
	if !strings.Contains(todayView, "Timeline del día (1 bloques)") || !strings.Contains(todayView, "snapshot run") || !strings.Contains(todayView, "Plan architecture") {
		t.Fatalf("expected timeline block and unscheduled task in today agenda:\n%s", todayView)
	}

	// Schedule INBOX-2 for Today ('h') and verify it moves to Planificadas.
	m, cmd = sendKey(t, m, tea.KeyRunes, 'h')
	m = runModelCmd(t, m, cmd)
	if m.agendaData == nil || len(m.agendaData.PlannedTasks) != 1 || m.agendaData.PlannedTasks[0].Task.Code != "INBOX-2" {
		t.Fatalf("expected INBOX-2 planned for today, got %+v", m.agendaData)
	}

	// Move INBOX-2 to Tomorrow ('m'), then switch to Mañana tab ('2').
	m, cmd = sendKey(t, m, tea.KeyRunes, 'm')
	m = runModelCmd(t, m, cmd)
	m, cmd = sendKey(t, m, tea.KeyRunes, '2')
	m = runModelCmd(t, m, cmd)
	tomorrowView := m.View()
	if !strings.Contains(tomorrowView, "INBOX-2") || !strings.Contains(tomorrowView, "INBOX-3") {
		t.Fatalf("expected moved INBOX-2 and spawned recurring INBOX-3 in tomorrow agenda:\n%s", tomorrowView)
	}

	// Close agenda with Esc.
	m, cmd = sendKey(t, m, tea.KeyEsc)
	m = runModelCmd(t, m, cmd)
	if m.agendaOpen {
		t.Fatalf("expected agenda closed on Esc")
	}
}

func TestTUIProjectReassignmentSingleEditAndBatchModal(t *testing.T) {
	now := time.Date(2026, 12, 15, 15, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	ops, err := env.projectSvc.Create(ctx, "OPS", "Operations")
	if err != nil {
		t.Fatalf("create OPS: %v", err)
	}

	m := env.model
	var cmd tea.Cmd
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 28})
	m = next.(Model)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Create 2 tasks on the fly in INBOX with #todo using 'n'.
	for _, title := range []string{"Quick task A #todo", "Quick task B #todo"} {
		m, _ = sendKey(t, m, tea.KeyRunes, 'n')
		m = sendRunesAndExec(t, m, title)
		m, cmd = sendKey(t, m, tea.KeyEnter)
		m = runModelCmd(t, m, cmd)
	}

	// Single-task project move on cursor ('m' -> '2' for OPS).
	m, _ = sendKey(t, m, tea.KeyRunes, 'g')
	m, _ = sendKey(t, m, tea.KeyRunes, 'm')
	if m.mode != modeBatchProject || len(m.moveProjectRefs) != 1 {
		t.Fatalf("expected modeBatchProject with 1 ref, got mode=%v refs=%v", m.mode, m.moveProjectRefs)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, '2')
	m = runModelCmd(t, m, cmd)

	if _, err := env.taskSvc.GetTask(ctx, "OPS-1"); err != nil {
		t.Fatalf("expected Quick task A moved to OPS-1: %v", err)
	}

	// Batch select all ('V') -> 'm' -> '2' moves all filtered tasks to OPS.
	m, _ = sendKey(t, m, tea.KeyRunes, 'V')
	m, _ = sendKey(t, m, tea.KeyRunes, 'm')
	if m.mode != modeBatchProject || len(m.moveProjectRefs) != 2 {
		t.Fatalf("expected modeBatchProject with 2 refs, got mode=%v refs=%v", m.mode, m.moveProjectRefs)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, '2')
	m = runModelCmd(t, m, cmd)

	allOps, err := env.taskSvc.ListTasks(ctx, domain.TaskFilter{ProjectKey: "OPS"})
	if err != nil || len(allOps) != 2 {
		t.Fatalf("expected 2 tasks in OPS after batch move, got %d err=%v", len(allOps), err)
	}

	// Edit task ('Enter' -> 'i') and cycle Proy field (index 9) back to INBOX.
	m, _ = sendKey(t, m, tea.KeyRunes, 'g')
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	m, _ = sendKey(t, m, tea.KeyRunes, 'i')
	for i := 0; i < 9; i++ {
		m, _ = sendKey(t, m, tea.KeyTab)
	}
	m, _ = sendKey(t, m, tea.KeyRight) // OPS -> INBOX
	if m.editProjectID == ops.ID {
		t.Fatalf("expected editProjectID switched away from OPS")
	}
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	coreTasks, _ := env.taskSvc.ListTasks(ctx, domain.TaskFilter{ProjectKey: "INBOX"})
	if len(coreTasks) != 1 || coreTasks[0].Code != "INBOX-1" || coreTasks[0].Title != "Quick task A" {
		t.Fatalf("expected moved back task in INBOX (INBOX-1 / Quick task A), got %+v", coreTasks)
	}
	opsTasks, _ := env.taskSvc.ListTasks(ctx, domain.TaskFilter{ProjectKey: "OPS"})
	if len(opsTasks) != 1 || opsTasks[0].Title != "Quick task B" {
		t.Fatalf("expected Quick task B remaining in OPS, got %+v", opsTasks)
	}
}

func TestTUIFocusStabilityNoRaceOrJump(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "First", Status: domain.StatusTodo})
	t2, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Second", Status: domain.StatusTodo})
	t3, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Third", Status: domain.StatusTodo})
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, t1.Code, 10*time.Minute, "entry on first"); err != nil {
		t.Fatalf("log entry: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24}) // Split View
	m = next.(Model)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Open split detail on First, unfocus to list, then rapidly move down to Third.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	m, _ = sendKey(t, m, tea.KeyRunes, 'h')

	m, cmd1 := sendKey(t, m, tea.KeyRunes, 'j') // moves to Second, returns loadDataCmd for Second
	m, cmd2 := sendKey(t, m, tea.KeyRunes, 'j') // moves to Third, returns loadDataCmd for Third

	// Execute cmd2 first, then stale cmd1 out-of-order: cursor MUST stay on Third (never jump back).
	m = runModelCmd(t, m, cmd2)
	m = runModelCmd(t, m, cmd1)
	if sel, ok := m.SelectedTask(); !ok || sel.ID != t3.ID || m.detailTaskID != t3.ID {
		t.Fatalf("expected cursor and detail to remain on Third (%d), got sel=%+v detailID=%d", t3.ID, sel, m.detailTaskID)
	}
	if strings.Contains(m.View(), "entry on first") {
		t.Fatalf("stale entries leaked into Third's detail view")
	}
	_ = t2

	// Table height must stay identical before feedback, during feedback, and after feedback expires.
	rowsIdle := m.visibleTaskRows()
	m.setFeedback("Guardado", false)
	rowsDuring := m.visibleTaskRows()
	if rowsIdle != rowsDuring {
		t.Fatalf("expected constant visibleTaskRows with feedback, got idle=%d during=%d", rowsIdle, rowsDuring)
	}
	for i := 0; i < 4; i++ {
		now = now.Add(time.Second)
		nxt, _ := m.Update(tickMsg(now))
		m = nxt.(Model)
	}
	if m.feedback != "" || m.visibleTaskRows() != rowsIdle {
		t.Fatalf("expected feedback cleared with invariant visibleTaskRows (%d), got feedback=%q rows=%d", rowsIdle, m.feedback, m.visibleTaskRows())
	}
}

func TestTUIMouseClickMultiSelectDoubleClickAndWheel(t *testing.T) {
	now := time.Date(2026, 12, 15, 17, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Mouse task 1"})
	t2, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Mouse task 2"})
	t3, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Mouse task 3", Status: domain.StatusBacklog})

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 24})
	m = next.(Model)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Switch to 'Todas' tab by clicking on the header tab at Y=0.
	todasX := strings.Index(ansi.Strip(m.renderHeader(100)), "Todas")
	if todasX <= 0 {
		t.Fatalf("could not locate Todas tab in header: %q", m.renderHeader(100))
	}
	nxt, _ := m.Update(tea.MouseMsg{X: todasX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.filterMode != FilterAll || len(m.filteredTasks) != 3 {
		t.Fatalf("expected FilterAll (3 tasks) after clicking Todas tab, got mode=%v len=%d", m.filterMode, len(m.filteredTasks))
	}

	topY := m.tableStartY()

	// Left click row 2 (Mouse task 2) -> selects INBOX-2.
	nxt, _ = m.Update(tea.MouseMsg{X: 10, Y: topY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if sel, ok := m.SelectedTask(); !ok || sel.ID != t2.ID {
		t.Fatalf("expected %s selected on left click, got %+v", t2.Code, sel)
	}

	// Ctrl+Click row 3 -> toggles multi-select on INBOX-3.
	nxt, _ = m.Update(tea.MouseMsg{X: 10, Y: topY + 3, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	m = nxt.(Model)
	if !m.selectedTaskIDs[t3.ID] || len(m.selectedTaskIDs) != 1 {
		t.Fatalf("expected INBOX-3 multi-selected via Ctrl+Click, got %+v", m.selectedTaskIDs)
	}

	// Shift+Click row 1 -> range-selects rows 1..3 cleanly.
	nxt, _ = m.Update(tea.MouseMsg{X: 10, Y: topY + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Shift: true})
	m = nxt.(Model)
	if !m.selectedTaskIDs[t1.ID] || !m.selectedTaskIDs[t2.ID] || !m.selectedTaskIDs[t3.ID] {
		t.Fatalf("expected range 1..3 selected via Shift+Click, got %+v", m.selectedTaskIDs)
	}

	// Double-click row 2 within 400ms -> opens detail view on INBOX-2.
	nxt, _ = m.Update(tea.MouseMsg{X: 10, Y: topY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	now = now.Add(150 * time.Millisecond)
	nxt, cmd := m.Update(tea.MouseMsg{X: 10, Y: topY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.detailOpen || m.detailTaskID != t2.ID {
		t.Fatalf("expected detail opened on INBOX-2 via double-click, got open=%v id=%d", m.detailOpen, m.detailTaskID)
	}
}

func TestTUIGoalsModalProgressAndBreakReminder(t *testing.T) {
	now := time.Date(2026, 12, 15, 14, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Deep work session", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("create task: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 28})
	m = next.(Model)
	m = runModelCmd(t, m, m.RefreshCmd())

	// Open Goals & Breaks modal with 'O'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'O')
	if m.mode != modeFocusGoals {
		t.Fatalf("expected modeFocusGoals, got %v", m.mode)
	}
	m = sendRunesAndExec(t, m, "1h")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "5h")
	m, _ = sendKey(t, m, tea.KeyTab)
	m = sendRunesAndExec(t, m, "30m")
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if m.focusProgress.Settings.DailyGoalMinutes != 60 || m.focusProgress.Settings.WeeklyGoalMinutes != 300 || m.focusProgress.Settings.BreakEveryMinutes != 30 {
		t.Fatalf("unexpected saved focus settings: %+v", m.focusProgress.Settings)
	}
	if !strings.Contains(m.View(), "🎯") {
		t.Fatalf("expected focus goal progress badge in context bar:\n%s", m.View())
	}

	// Start timer ('t') and advance 31 minutes via tickMsg -> break reminder triggers!
	m, cmd = sendKey(t, m, tea.KeyRunes, 't')
	m = runModelCmd(t, m, cmd)
	now = now.Add(31 * time.Minute)
	nxt, breakCmd := m.Update(tickMsg(now))
	m = runModelCmd(t, nxt.(Model), breakCmd)

	if !strings.Contains(m.pomodoroAlert, "Pausa sugerida") {
		t.Fatalf("expected break reminder alert in pomodoroAlert, got %q", m.pomodoroAlert)
	}
	if *env.bellCount == 0 || len(*env.notifies) == 0 {
		t.Fatalf("expected bell and desktop notification on break reminder, bell=%d notifies=%v", *env.bellCount, *env.notifies)
	}
}

func TestTUIHeaderViewButtonsAndResponsiveLayout(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	_, _ = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Header active"})
	_, _ = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Header backlog", Status: domain.StatusBacklog})

	m := env.model
	if m.styles.ViewTabInactive.GetForeground() == m.styles.TabInactive.GetForeground() ||
		m.styles.ViewTabActive.GetBackground() == m.styles.TabActive.GetBackground() {
		t.Fatal("expected view buttons in header to use a distinct tone from filter tabs")
	}

	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	wideHeader := ansi.Strip(m.renderHeader(110))
	for _, want := range []string{"Activas", "Todas", "Backlog", "a Agenda", "r Resumen", "T Reportes"} {
		if !strings.Contains(wideHeader, want) {
			t.Fatalf("expected %q in wide header: %q", want, wideHeader)
		}
	}

	narrowHeader := ansi.Strip(m.renderHeader(80))
	for _, want := range []string{"a Agd", "r Res", "T Rep"} {
		if !strings.Contains(narrowHeader, want) {
			t.Fatalf("expected compact label %q in 80-col header: %q", want, narrowHeader)
		}
	}

	// Click "a Agenda" at Y=0 -> opens Agenda.
	agendaX := strings.Index(wideHeader, "a Agenda")
	if agendaX <= 0 {
		t.Fatalf("could not locate Agenda button in header: %q", wideHeader)
	}
	nxt, cmd := m.Update(tea.MouseMsg{X: agendaX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.agendaOpen || m.reviewOpen || m.reportOpen {
		t.Fatalf("expected agendaOpen after clicking Agenda button, got agenda=%v review=%v report=%v", m.agendaOpen, m.reviewOpen, m.reportOpen)
	}

	// Switch directly to Reports from inside Agenda via header click.
	reportsX := strings.Index(ansi.Strip(m.renderHeader(110)), "T Reportes")
	nxt, cmd = m.Update(tea.MouseMsg{X: reportsX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.reportOpen || m.agendaOpen || m.reviewOpen {
		t.Fatalf("expected switch from Agenda to Reports, got report=%v agenda=%v review=%v", m.reportOpen, m.agendaOpen, m.reviewOpen)
	}

	// Clicking active "T Reportes" again toggles Reports closed.
	nxt, cmd = m.Update(tea.MouseMsg{X: reportsX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if m.reportOpen || m.agendaOpen || m.reviewOpen {
		t.Fatalf("expected Reports closed when clicking active Reports button again")
	}

	// Open Daily Review via header click, then switch back to Todas filter via header click.
	reviewX := strings.Index(ansi.Strip(m.renderHeader(110)), "r Resumen")
	nxt, cmd = m.Update(tea.MouseMsg{X: reviewX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.reviewOpen {
		t.Fatal("expected reviewOpen after clicking Resumen button")
	}

	todasX := strings.Index(ansi.Strip(m.renderHeader(110)), "Todas")
	nxt, cmd = m.Update(tea.MouseMsg{X: todasX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if m.reviewOpen || m.filterMode != FilterAll || len(m.filteredTasks) != 2 {
		t.Fatalf("expected Daily Review closed and FilterAll active, got review=%v mode=%v len=%d", m.reviewOpen, m.filterMode, len(m.filteredTasks))
	}
}

func TestTUIContextBarInteractivePillsAndReportBars(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create project: %v", err)
	}
	overdueDate := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	doneOverdue := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	coreTask, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Overdue core task", ProjectKey: "INBOX", DueDate: &overdueDate})
	_, _ = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Done old task", ProjectKey: "INBOX", DueDate: &doneOverdue, Status: domain.StatusDone})
	opsTask, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Ops normal task", ProjectKey: "OPS"})

	_, _ = env.timerSvc.CreateManualTimeEntry(ctx, coreTask.Code, 30*time.Minute, "core work")
	_, _ = env.timerSvc.CreateManualTimeEntry(ctx, opsTask.Code, 15*time.Minute, "ops work")
	dailyGoal, weeklyGoal, breakEvery := 60, 300, 25
	if _, err := env.goalSvc.SetGoals(ctx, service.SetGoalsInput{
		DailyGoalMinutes:  &dailyGoal,
		WeeklyGoalMinutes: &weeklyGoal,
		BreakEveryMinutes: &breakEvery,
	}); err != nil {
		t.Fatalf("update focus goals: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 24})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	// Context bar shows 1 overdue task (done task excluded) and active click targets.
	ctxLine := ansi.Strip(m.renderContextBar(110))
	if !strings.Contains(ctxLine, "⚠ 1 venc.") {
		t.Fatalf("expected overdue warning badge in context bar, got %q", ctxLine)
	}

	// Click "Proyecto: ALL" (Y=2) -> opens the project selector; choosing INBOX/OPS applies the filter directly.
	// Right-click still steps backward through ALL <- INBOX <- OPS.
	projX := strings.Index(ctxLine, "Proyecto:")
	if projX < 0 {
		t.Fatalf("could not locate Proyecto pill in context bar: %q", ctxLine)
	}
	nxt, _ := m.Update(tea.MouseMsg{X: projX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeProjectMenu {
		t.Fatalf("expected project selector after left click on Proyecto, got mode=%v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, '1')
	if m.selectedProjectKey != "INBOX" {
		t.Fatalf("expected INBOX after selecting project 1, got %q", m.selectedProjectKey)
	}
	projX = strings.Index(ansi.Strip(m.renderContextBar(110)), "Proyecto:")
	nxt, _ = m.Update(tea.MouseMsg{X: projX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeProjectMenu {
		t.Fatalf("expected project selector after second left click on Proyecto, got mode=%v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	if m.selectedProjectKey != "OPS" {
		t.Fatalf("expected OPS after selecting project 2, got %q", m.selectedProjectKey)
	}
	nxt, _ = m.Update(tea.MouseMsg{X: projX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonRight})
	m = nxt.(Model)
	if m.selectedProjectKey != "INBOX" {
		t.Fatalf("expected INBOX after right click on Proyecto, got %q", m.selectedProjectKey)
	}
	nxt, _ = m.Update(tea.MouseMsg{X: projX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonRight})
	m = nxt.(Model)
	if m.selectedProjectKey != "" {
		t.Fatalf("expected ALL after second right click on Proyecto, got %q", m.selectedProjectKey)
	}

	// Click "Ciclo: Sin ciclo activo" -> shows feedback; create active cycle and toggle ON/OFF via click.
	cycleX := strings.Index(ansi.Strip(m.renderContextBar(110)), "Ciclo:")
	nxt, _ = m.Update(tea.MouseMsg{X: cycleX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.filterActiveCycle || !strings.Contains(m.feedback, "No hay ciclo activo") {
		t.Fatalf("expected feedback when clicking Ciclo without active cycle, got filter=%v feedback=%q", m.filterActiveCycle, m.feedback)
	}

	if _, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 9",
		StartDate: now.AddDate(0, 0, -1),
		EndDate:   now.AddDate(0, 0, 6),
		Active:    true,
	}); err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	m = runModelCmd(t, m, m.RefreshCmd())
	cycleX = strings.Index(ansi.Strip(m.renderContextBar(110)), "Ciclo:")
	nxt, _ = m.Update(tea.MouseMsg{X: cycleX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if !m.filterActiveCycle {
		t.Fatal("expected filterActiveCycle toggled ON via click")
	}
	nxt, _ = m.Update(tea.MouseMsg{X: cycleX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.filterActiveCycle {
		t.Fatal("expected filterActiveCycle toggled OFF via second click")
	}

	// Click "⚠ 1 venc." -> filters to DueOverdue; clicking "⚠ 1 venc." again toggles back to DueAny.
	ctxLine = ansi.Strip(m.renderContextBar(110))
	warnX := strings.Index(ctxLine, "⚠ 1 venc.")
	if warnX < 0 {
		t.Fatalf("could not locate overdue badge in %q", ctxLine)
	}
	nxt, _ = m.Update(tea.MouseMsg{X: warnX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.dueFilter != domain.DueOverdue || len(m.filteredTasks) != 1 || m.filteredTasks[0].ID != coreTask.ID {
		t.Fatalf("expected DueOverdue filter with 1 task after clicking warning, got filter=%v len=%d", m.dueFilter, len(m.filteredTasks))
	}
	warnX = strings.Index(ansi.Strip(m.renderContextBar(110)), "⚠ 1 venc.")
	nxt, _ = m.Update(tea.MouseMsg{X: warnX + 1, Y: 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.dueFilter != domain.DueAny {
		t.Fatalf("expected DueAny after second click on overdue warning, got %v", m.dueFilter)
	}

	// Open Reports ('T') with enough vertical viewport height to render all sections without scrolling.
	nxt, _ = m.Update(tea.WindowSizeMsg{Width: 110, Height: 36})
	m = nxt.(Model)
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	reportOut := ansi.Strip(m.renderReportsView(110))
	for _, want := range []string{"Metas de foco", "Diaria", "Semanal", "75%", "67%", "33%", "█", "░"} {
		if !strings.Contains(reportOut, want) {
			t.Fatalf("expected %q in reports view with progress bars:\n%s", want, reportOut)
		}
	}
}

func findScreenLineY(view, needle string) int {
	for y, line := range strings.Split(ansi.Strip(view), "\n") {
		if strings.Contains(line, needle) {
			return y
		}
	}
	return -1
}

func TestTUIAgendaMouseSelectionMultiAndBatchActions(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	overdue := time.Date(2026, 12, 13, 0, 0, 0, 0, time.UTC)
	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Overdue item", DueDate: &overdue})
	t2, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Unsched alpha"})
	t3, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Unsched beta"})

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	// Keep a main-table selection to verify Agenda selection remains isolated.
	m.toggleTaskSelection(t1.ID)

	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'a')
	m = runModelCmd(t, m, cmd)
	if !m.agendaOpen {
		t.Fatal("expected agenda view open")
	}

	view := m.View()
	y1 := findScreenLineY(view, "INBOX-1")
	y2 := findScreenLineY(view, "INBOX-2")
	y3 := findScreenLineY(view, "INBOX-3")
	if y1 < 0 || y2 < 0 || y3 < 0 {
		t.Fatalf("failed to locate agenda task lines in view:\n%s", ansi.Strip(view))
	}

	// Left click INBOX-2 -> moves agendaCursor to row 1.
	nxt, _ := m.Update(tea.MouseMsg{X: 8, Y: y2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.agendaCursor != 1 {
		t.Fatalf("expected agendaCursor=1 on click INBOX-2, got %d", m.agendaCursor)
	}

	// Ctrl+Click INBOX-3 -> toggles multi-select on INBOX-3.
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y3, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	m = nxt.(Model)
	if !m.agendaSelectedIDs[t3.ID] || len(m.agendaSelectedIDs) != 1 {
		t.Fatalf("expected only t3 selected in agenda via Ctrl+Click, got %+v", m.agendaSelectedIDs)
	}

	// Shift+Click INBOX-1 -> range-selects rows 0..2 cleanly.
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Shift: true})
	m = nxt.(Model)
	if !m.agendaSelectedIDs[t1.ID] || !m.agendaSelectedIDs[t2.ID] || !m.agendaSelectedIDs[t3.ID] {
		t.Fatalf("expected all 3 selected via Shift+Click in agenda, got %+v", m.agendaSelectedIDs)
	}

	// Esc clears agenda multi-select first without closing Agenda.
	m, _ = sendKey(t, m, tea.KeyEsc)
	if !m.agendaOpen || len(m.agendaSelectedIDs) != 0 {
		t.Fatalf("expected Esc to clear agenda selection keeping agendaOpen=true, got open=%v sel=%+v", m.agendaOpen, m.agendaSelectedIDs)
	}

	// Select INBOX-2 and INBOX-3 and batch-plan them for Today ('h').
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	m = nxt.(Model)
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y3, Action: tea.MouseActionPress, Button: tea.MouseButtonRight})
	m = nxt.(Model)
	m, cmd = sendKey(t, m, tea.KeyRunes, 'h')
	m = runModelCmd(t, m, cmd)
	if len(m.agendaSelectedIDs) != 0 || m.agendaData == nil || len(m.agendaData.PlannedTasks) != 2 {
		t.Fatalf("expected 2 planned tasks after batch 'h', got sel=%d planned=%d", len(m.agendaSelectedIDs), len(m.agendaData.PlannedTasks))
	}

	// Switch to Mañana via clicking the "[2] Mañana" tab inside Agenda, then back to "[1] Hoy".
	agendaView := m.View()
	tabsY := findScreenLineY(agendaView, "[2] Mañana")
	tabsLine := strings.Split(ansi.Strip(agendaView), "\n")[tabsY]
	mananaX := strings.Index(tabsLine, "[2] Mañana")
	nxt, cmd = m.Update(tea.MouseMsg{X: mananaX + 2, Y: tabsY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if m.agendaDate != "tomorrow" {
		t.Fatalf("expected agendaDate=tomorrow after clicking tab, got %q", m.agendaDate)
	}
	hoyX := strings.Index(tabsLine, "[1] Hoy")
	nxt, cmd = m.Update(tea.MouseMsg{X: hoyX + 2, Y: tabsY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)

	// Mark INBOX-2 and INBOX-3 done in batch ('Ctrl+Click' on planned rows then 'd'), staying in Agenda.
	y2 = findScreenLineY(m.View(), "INBOX-2")
	y3 = findScreenLineY(m.View(), "INBOX-3")
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	m = nxt.(Model)
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y3, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	m = nxt.(Model)
	m, cmd = sendKey(t, m, tea.KeyRunes, 'd')
	m = runModelCmd(t, m, cmd)
	if !m.agendaOpen || len(m.agendaData.CompletedTasks) != 2 || len(m.agendaSelectableRows()) != 1 {
		t.Fatalf("expected 2 completed and 1 remaining row in Agenda, got open=%v comp=%d rows=%d", m.agendaOpen, len(m.agendaData.CompletedTasks), len(m.agendaSelectableRows()))
	}

	// Double-click INBOX-1 -> closes Agenda and opens detail panel on INBOX-1; main selection remains untouched.
	y1 = findScreenLineY(m.View(), "INBOX-1")
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	now = now.Add(120 * time.Millisecond)
	nxt, cmd = m.Update(tea.MouseMsg{X: 8, Y: y1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if m.agendaOpen || !m.detailOpen || m.detailTaskID != t1.ID {
		t.Fatalf("expected detail opened for INBOX-1 on double-click, got agenda=%v detail=%v id=%d", m.agendaOpen, m.detailOpen, m.detailTaskID)
	}
	if !m.selectedTaskIDs[t1.ID] {
		t.Fatal("expected main table selection to remain isolated from agenda operations")
	}
}

func TestTUIProjectMenuQuickSelect(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	if _, err := env.projectSvc.Create(ctx, "LAB", "Laboratory"); err != nil {
		t.Fatalf("create LAB: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Inbox one", ProjectKey: "INBOX"}); err != nil {
		t.Fatalf("create inbox task 1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Inbox two", ProjectKey: "INBOX"}); err != nil {
		t.Fatalf("create inbox task 2: %v", err)
	}
	ops1, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Ops one", ProjectKey: "OPS"})
	if err != nil {
		t.Fatalf("create ops task 1: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Ops two", ProjectKey: "OPS"}); err != nil {
		t.Fatalf("create ops task 2: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Lab one", ProjectKey: "LAB"}); err != nil {
		t.Fatalf("create lab task: %v", err)
	}
	if _, err := env.timerSvc.StartTimer(ctx, ops1.Code, ""); err != nil {
		t.Fatalf("start timer: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	// P opens the selector instead of cycling the filter.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	if m.mode != modeProjectMenu {
		t.Fatalf("expected project menu mode, got %v", m.mode)
	}
	items := m.projectMenuItems()
	if len(items) != 4 {
		t.Fatalf("expected ALL + INBOX + OPS + LAB (4 items), got %d", len(items))
	}
	if items[0].Count != 5 || items[1].Count != 2 || items[2].Count != 2 || items[3].Count != 1 {
		t.Fatalf("unexpected project counts: %+v", items)
	}
	if !items[2].ActiveTimer || items[1].ActiveTimer || items[3].ActiveTimer {
		t.Fatalf("expected active timer marker on OPS only, got %+v", items)
	}
	rendered := ansi.Strip(m.renderProjectMenu(60))
	for _, want := range []string{"Proyectos (3)", "Todos los proyectos", "INBOX", "Operations", "Laboratory", "●"} {
		if !strings.Contains(rendered, want) {
			t.Fatalf("expected %q in project menu render, got:\n%s", want, rendered)
		}
	}

	// j/j moves to OPS and Enter applies the filter directly.
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	if m.projectMenuCursor != 2 {
		t.Fatalf("expected cursor on OPS (2), got %d", m.projectMenuCursor)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNormal || m.selectedProjectKey != "OPS" {
		t.Fatalf("expected OPS applied, got mode=%v key=%q", m.mode, m.selectedProjectKey)
	}
	if len(m.filteredTasks) != 2 {
		t.Fatalf("expected 2 OPS tasks under active filter, got %d", len(m.filteredTasks))
	}

	// Reopening starts on the currently selected project; digit 3 selects LAB directly.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	if m.projectMenuCursor != 2 {
		t.Fatalf("expected initial cursor on current project OPS, got %d", m.projectMenuCursor)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, '3')
	if m.selectedProjectKey != "LAB" {
		t.Fatalf("expected LAB via digit shortcut, got %q", m.selectedProjectKey)
	}

	// 'a' selects ALL; Esc cancels without changing the current project.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	m, _ = sendKey(t, m, tea.KeyRunes, 'a')
	if m.selectedProjectKey != "" {
		t.Fatalf("expected ALL after 'a', got %q", m.selectedProjectKey)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal || m.selectedProjectKey != "" {
		t.Fatalf("expected Esc to close menu preserving ALL, got mode=%v key=%q", m.mode, m.selectedProjectKey)
	}

	// Mouse click on a visible row selects it directly.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	firstY := m.projectMenuFirstItemY()
	nxt, _ := m.Update(tea.MouseMsg{X: 1, Y: firstY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.selectedProjectKey != "OPS" || m.mode != modeNormal {
		t.Fatalf("expected mouse row click to select OPS, got key=%q mode=%v", m.selectedProjectKey, m.mode)
	}

	// Palette entry opens the same selector.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "elegir proyecto")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionProject {
		t.Fatalf("expected palette project action, got %+v", m.paletteItems)
	}
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeProjectMenu {
		t.Fatalf("expected palette action to open project menu, got mode=%v", m.mode)
	}
}

func TestTUIProjectRenameFromProjectMenu(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: 24})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	// 'r' on ALL does not open the rename modal.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	m, _ = sendKey(t, m, tea.KeyRunes, 'r')
	if m.mode != modeProjectMenu || !strings.Contains(m.feedback, "Elegí un proyecto para renombrar") {
		t.Fatalf("expected rename hint feedback on ALL, got mode=%v feedback=%q", m.mode, m.feedback)
	}

	// Select OPS (items: ALL, INBOX, OPS) and open the selector again.
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	if m.selectedProjectKey != "OPS" {
		t.Fatalf("expected OPS selected, got %q", m.selectedProjectKey)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	if m.projectMenuCursor != 2 {
		t.Fatalf("expected cursor on OPS, got %d", m.projectMenuCursor)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'r')
	if m.mode != modeRenameProject || m.renameProjectKey != "OPS" {
		t.Fatalf("expected rename modal for OPS, got mode=%v key=%q", m.mode, m.renameProjectKey)
	}
	if m.projectNameInput.Value() != "Operations" {
		t.Fatalf("expected rename input prefilled with Operations, got %q", m.projectNameInput.Value())
	}

	// The rename modal fits standard and compact windows.
	for _, size := range []struct{ w, h int }{{80, 24}, {50, 18}} {
		nxt, _ := m.Update(tea.WindowSizeMsg{Width: size.w, Height: size.h})
		m = nxt.(Model)
		view := ansi.Strip(m.View())
		if !strings.Contains(view, "Renombrar proyecto · OPS") || !strings.Contains(view, "Operations") {
			t.Fatalf("%dx%d: rename modal not visible in view: %q", size.w, size.h, view)
		}
		lines := strings.Split(view, "\n")
		if len(lines) > size.h {
			t.Fatalf("%dx%d: view has %d lines, exceeds height", size.w, size.h, len(lines))
		}
		for i, line := range lines {
			if lw := lipgloss.Width(line); lw > size.w {
				t.Fatalf("%dx%d: line %d is %d cols wide: %q", size.w, size.h, i, lw, line)
			}
		}
	}

	// Esc cancels and returns to the selector with the cursor preserved.
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeProjectMenu || m.projectMenuCursor != 2 {
		t.Fatalf("expected Esc to return to project menu on OPS, got mode=%v cursor=%d", m.mode, m.projectMenuCursor)
	}

	// Reopen rename, clear the name, and validate empty input.
	m, _ = sendKey(t, m, tea.KeyRunes, 'r')
	for i := 0; i < len("Operations"); i++ {
		m, _ = sendKey(t, m, tea.KeyBackspace)
	}
	if m.projectNameInput.Value() != "" {
		t.Fatalf("expected empty rename input, got %q", m.projectNameInput.Value())
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeRenameProject || !strings.Contains(m.feedback, "El nombre del proyecto no puede estar vacío") {
		t.Fatalf("expected empty-name validation error, got mode=%v feedback=%q", m.mode, m.feedback)
	}

	// Type the new name and commit.
	m, _ = sendKey(t, m, tea.KeyRunes, []rune("Plataforma")...)
	if m.projectNameInput.Value() != "Plataforma" {
		t.Fatalf("expected typed rename input Plataforma, got %q", m.projectNameInput.Value())
	}
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after rename, got %v", m.mode)
	}
	if m.selectedProjectKey != "OPS" {
		t.Fatalf("expected OPS filter preserved after rename, got %q", m.selectedProjectKey)
	}
	project, err := env.projectSvc.GetByKey(ctx, "OPS")
	if err != nil {
		t.Fatalf("get renamed project: %v", err)
	}
	if project.Name != "Plataforma" {
		t.Fatalf("expected project renamed to Plataforma, got %q", project.Name)
	}
	if !strings.Contains(m.feedback, "Proyecto renombrado: OPS (Plataforma)") {
		t.Fatalf("unexpected rename feedback: %q", m.feedback)
	}

	// The selector reflects the new name and still starts on the selected project.
	m, _ = sendKey(t, m, tea.KeyRunes, 'P')
	if m.projectMenuCursor != 2 {
		t.Fatalf("expected cursor on OPS after reopen, got %d", m.projectMenuCursor)
	}
	rendered := ansi.Strip(m.renderProjectMenu(60))
	if !strings.Contains(rendered, "Plataforma") || strings.Contains(rendered, "Operations") {
		t.Fatalf("expected renamed project in selector render, got:\n%s", rendered)
	}
}

func TestTUIDailyReviewMouseSelectionAndBatchActions(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Review alpha", Status: domain.StatusTodo})
	t2, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Review beta", Status: domain.StatusTodo})
	t3, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Review gamma", Status: domain.StatusTodo})

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'r')
	m = runModelCmd(t, m, cmd)
	if !m.reviewOpen || len(m.reviewPending) != 3 {
		t.Fatalf("expected reviewOpen with 3 pending items, got open=%v len=%d", m.reviewOpen, len(m.reviewPending))
	}

	view := m.View()
	y1 := findScreenLineY(view, t1.Code)
	y2 := findScreenLineY(view, t2.Code)
	y3 := findScreenLineY(view, t3.Code)
	if y1 < 0 || y2 < 0 || y3 < 0 {
		t.Fatalf("failed to locate pending review rows in view:\n%s", ansi.Strip(view))
	}

	// Single click moves cursor; double-click cycles carry-over action on that task.
	nxt, _ := m.Update(tea.MouseMsg{X: 8, Y: y2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.reviewCursor != 1 {
		t.Fatalf("expected reviewCursor=1 on click, got %d", m.reviewCursor)
	}
	initialAction := m.ReviewAction(t2.ID)
	now = now.Add(100 * time.Millisecond)
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.ReviewAction(t2.ID) != initialAction.Next() {
		t.Fatalf("expected double-click to cycle review action from %v to %v, got %v", initialAction, initialAction.Next(), m.ReviewAction(t2.ID))
	}

	// Ctrl+Click t1, Shift+Click t3 -> range-selects all 3 pending items; batch 'd' marks all Done.
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Ctrl: true})
	m = nxt.(Model)
	if len(m.reviewSelectedIDs) != 1 || !m.reviewSelectedIDs[t1.ID] {
		t.Fatalf("expected t1 selected via Ctrl+Click, got %+v", m.reviewSelectedIDs)
	}
	nxt, _ = m.Update(tea.MouseMsg{X: 8, Y: y3, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft, Shift: true})
	m = nxt.(Model)
	if len(m.reviewSelectedIDs) != 3 {
		t.Fatalf("expected 3 items selected via Shift+Click range, got %+v", m.reviewSelectedIDs)
	}

	m, _ = sendKey(t, m, tea.KeyRunes, 'd')
	if len(m.reviewSelectedIDs) != 0 {
		t.Fatalf("expected review selection cleared after batch 'd', got %+v", m.reviewSelectedIDs)
	}
	for _, id := range []int64{t1.ID, t2.ID, t3.ID} {
		if m.ReviewAction(id) != service.ActionDone {
			t.Fatalf("expected task %d marked ActionDone, got %v", id, m.ReviewAction(id))
		}
	}

	// 'V' selects all pending items, 'b' marks them ActionBacklog; 'v' + Esc clears selection first before closing.
	m, _ = sendKey(t, m, tea.KeyRunes, 'V')
	if len(m.reviewSelectedIDs) != 3 {
		t.Fatalf("expected 3 items selected with 'V', got %+v", m.reviewSelectedIDs)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'b')
	for _, id := range []int64{t1.ID, t2.ID, t3.ID} {
		if m.ReviewAction(id) != service.ActionBacklog {
			t.Fatalf("expected task %d marked ActionBacklog, got %v", id, m.ReviewAction(id))
		}
	}

	m, _ = sendKey(t, m, tea.KeyRunes, 'v')
	m, _ = sendKey(t, m, tea.KeyEsc)
	if !m.reviewOpen || len(m.reviewSelectedIDs) != 0 {
		t.Fatalf("expected first Esc to clear review selection keeping reviewOpen=true, got open=%v sel=%+v", m.reviewOpen, m.reviewSelectedIDs)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.reviewOpen {
		t.Fatal("expected second Esc to close Daily Review")
	}
}

func TestTUITaskOrderingAndDetailMouseInteraction(t *testing.T) {
	now := time.Date(2026, 12, 15, 16, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	dueLater := time.Date(2026, 12, 20, 0, 0, 0, 0, time.UTC)
	dueSoon := time.Date(2026, 12, 16, 0, 0, 0, 0, time.UTC)

	_, _ = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Done first", Status: domain.StatusDone, Priority: domain.PriorityUrgent})
	tLater, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Todo high later", Status: domain.StatusTodo, Priority: domain.PriorityHigh, DueDate: &dueLater})
	tSoon, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Todo high soon", Status: domain.StatusTodo, Priority: domain.PriorityHigh, DueDate: &dueSoon})
	tUrgent, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Todo urgent nodue", Status: domain.StatusTodo, Priority: domain.PriorityUrgent})
	tIP, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "In progress low", Status: domain.StatusInProgress, Priority: domain.PriorityLow})
	tBacklog, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Backlog item", Status: domain.StatusBacklog})
	tCanceled, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Canceled item", Status: domain.StatusCanceled})

	if _, err := env.checklistSvc.Add(ctx, tIP.Code, "Paso alpha"); err != nil {
		t.Fatalf("add checklist 1: %v", err)
	}
	if _, err := env.checklistSvc.Add(ctx, tIP.Code, "Paso beta"); err != nil {
		t.Fatalf("add checklist 2: %v", err)
	}
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, tIP.Code, 20*time.Minute, "session work"); err != nil {
		t.Fatalf("add time entry: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = runModelCmd(t, next.(Model), next.(Model).RefreshCmd())

	// Switch to FilterAll to verify full ordering:
	// in_progress -> todo (urgent -> high dueSoon -> high dueLater) -> backlog -> done -> canceled.
	m, _ = sendKey(t, m, tea.KeyRunes, '2')
	got := m.FilteredTasks()
	wantCodes := []string{tIP.Code, tUrgent.Code, tSoon.Code, tLater.Code, tBacklog.Code, "INBOX-1", tCanceled.Code}
	if len(got) != len(wantCodes) {
		t.Fatalf("expected %d tasks, got %d", len(wantCodes), len(got))
	}
	for i, want := range wantCodes {
		if got[i].Code != want {
			t.Fatalf("order mismatch at index %d: want %s, got %s", i, want, got[i].Code)
		}
	}

	// Open Split View detail on first task (tIP).
	m, _ = sendKey(t, m, tea.KeyRunes, 'g')
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.detailOpen || !m.isSplitView() {
		t.Fatalf("expected split view detail open")
	}
	view := ansi.Strip(m.View())
	for _, wantHint := range []string{"c +paso", "v check", "Tab sección"} {
		if !strings.Contains(view, wantHint) {
			t.Fatalf("expected detail hint %q in view:\n%s", wantHint, view)
		}
	}

	// Find exact coordinates of "Paso beta" in the right split pane.
	lines := strings.Split(view, "\n")
	betaY := findScreenLineY(view, "Paso beta")
	if betaY < 0 {
		t.Fatalf("could not locate Paso beta in split detail view:\n%s", view)
	}
	betaTitleX := strings.Index(lines[betaY], "Paso beta")
	// Single click on title text -> focuses detail & selects Paso beta (index 1) without toggling.
	nxt, cmd := m.Update(tea.MouseMsg{X: betaTitleX + 1, Y: betaY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.detailFocused || m.detailSection != 0 || m.detailChecklistCursor != 1 || m.detailChecklist[1].Done {
		t.Fatalf("expected Paso beta selected cleanly without toggling, focused=%v sec=%d cur=%d done=%v", m.detailFocused, m.detailSection, m.detailChecklistCursor, m.detailChecklist[1].Done)
	}

	// Single click directly on "[ ]" checkbox of Paso alpha -> toggles immediately!
	alphaY := findScreenLineY(m.View(), "Paso alpha")
	alphaLine := strings.Split(ansi.Strip(m.View()), "\n")[alphaY]
	alphaBoxX := strings.Index(alphaLine, "[ ]")
	nxt, cmd = m.Update(tea.MouseMsg{X: alphaBoxX + 1, Y: alphaY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.detailChecklist[0].Done {
		t.Fatal("expected single click on [ ] checkbox to toggle Paso alpha done")
	}

	// Double-click on Paso beta title -> toggles Paso beta done.
	nxt, cmd = m.Update(tea.MouseMsg{X: betaTitleX + 1, Y: betaY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	now = now.Add(120 * time.Millisecond)
	nxt, cmd = m.Update(tea.MouseMsg{X: betaTitleX + 1, Y: betaY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if !m.detailChecklist[1].Done {
		t.Fatal("expected double-click on checklist item to toggle Paso beta done")
	}

	// Switch to narrow single-pane detail and double-click Time Entry -> opens modeEditEntry.
	nxt, _ = m.Update(tea.WindowSizeMsg{Width: 90, Height: 34})
	m = nxt.(Model)
	narrowView := ansi.Strip(m.View())
	entryY := findScreenLineY(narrowView, "session work")
	if entryY < 0 {
		t.Fatalf("could not locate time entry in narrow detail view:\n%s", narrowView)
	}
	entryX := strings.Index(strings.Split(narrowView, "\n")[entryY], "session work")
	nxt, _ = m.Update(tea.MouseMsg{X: entryX + 1, Y: entryY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.detailSection != detailSecEntries || m.detailEntryCursor != 0 {
		t.Fatalf("expected detailSection=%d after clicking entry, got sec=%d cur=%d", detailSecEntries, m.detailSection, m.detailEntryCursor)
	}
	now = now.Add(120 * time.Millisecond)
	nxt, _ = m.Update(tea.MouseMsg{X: entryX + 1, Y: entryY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeEditEntry {
		t.Fatalf("expected modeEditEntry on double-click of time entry, got %v", m.mode)
	}
}

func TestTUISyncInitRunAndErrorHandling(t *testing.T) {
	ctx := context.Background()
	remoteDir := filepath.Join(t.TempDir(), "remote.git")
	if out, err := exec.Command("git", "init", "--bare", "-b", "main", remoteDir).CombinedOutput(); err != nil {
		t.Fatalf("git init --bare: %v\n%s", err, string(out))
	}

	emptyHome := t.TempDir()
	gitClient := git.NewClient(git.WithEnv([]string{
		"HOME=" + emptyHome,
		"GIT_CONFIG_GLOBAL=/dev/null",
		"GIT_CONFIG_SYSTEM=/dev/null",
	}))
	start := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	clock := func() time.Time { return start }

	// Seed remote repo from Device A with checklist, recurrence, and focus goals.
	storeA, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open storeA: %v", err)
	}
	t.Cleanup(func() { _ = storeA.Close() })
	taskA := service.NewTaskService(storeA, storeA, storeA, service.WithTaskClock(clock), service.WithCycleRepository(storeA), service.WithLabelRepository(storeA), service.WithTaskChecklistRepository(storeA))
	checkA := service.NewChecklistService(storeA, storeA, service.WithChecklistClock(clock))
	seeded, err := taskA.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Remote seed task", Recurrence: "daily"})
	if err != nil {
		t.Fatalf("seed task on A: %v", err)
	}
	if _, err := checkA.Add(ctx, seeded.Code, "Verify remote checklist"); err != nil {
		t.Fatalf("seed checklist on A: %v", err)
	}
	if _, err := storeA.SaveFocusSettings(ctx, domain.FocusSettings{DailyGoalMinutes: 90, BreakEveryMinutes: 30, UpdatedAt: start}); err != nil {
		t.Fatalf("seed goals on A: %v", err)
	}
	snapA := service.NewSyncSnapshotStore(storeA, storeA, storeA, storeA, storeA, storeA, clock,
		service.WithSyncSnapshotChecklists(storeA),
		service.WithSyncSnapshotGoals(storeA),
	)
	syncA := service.NewSyncService(
		snapA,
		service.WithSyncGitClient(gitClient),
		service.WithSyncConfigPath(filepath.Join(t.TempDir(), "sync-a.json")),
		service.WithSyncViewsPath(filepath.Join(t.TempDir(), "views-a.json")),
		service.WithSyncClock(clock),
	)
	if _, err := syncA.Init(ctx, service.InitSyncInput{
		Backend:  config.BackendGit,
		Remote:   remoteDir,
		Branch:   "main",
		LocalDir: filepath.Join(t.TempDir(), "repo-a"),
	}); err != nil {
		t.Fatalf("init A: %v", err)
	}

	// Setup TUI Model on Device B without sync.json yet.
	storeB, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open storeB: %v", err)
	}
	t.Cleanup(func() { _ = storeB.Close() })
	taskB := service.NewTaskService(storeB, storeB, storeB, service.WithTaskClock(clock), service.WithCycleRepository(storeB), service.WithLabelRepository(storeB), service.WithTaskChecklistRepository(storeB))
	timerB := service.NewTimerService(storeB, storeB, service.WithTimerClock(clock))
	projectB := service.NewProjectService(storeB, service.WithProjectClock(clock))
	cycleB := service.NewCycleService(storeB, storeB, service.WithCycleClock(clock))
	reportB := service.NewReportService(storeB, service.WithReportClock(clock), service.WithReportLocation(time.UTC))
	labelB := service.NewLabelService(storeB)
	checkB := service.NewChecklistService(storeB, storeB, service.WithChecklistClock(clock))
	agendaB := service.NewAgendaService(storeB, storeB, storeB, storeB, service.WithAgendaClock(clock), service.WithAgendaLocation(time.UTC))
	goalB := service.NewGoalService(storeB, reportB, service.WithGoalClock(clock), service.WithGoalLocation(time.UTC))
	reviewB := service.NewReviewService(reportB, storeB, storeB, storeB, service.WithReviewClock(clock), service.WithReviewLocation(time.UTC))
	snapB := service.NewSyncSnapshotStore(storeB, storeB, storeB, storeB, storeB, storeB, clock,
		service.WithSyncSnapshotChecklists(storeB),
		service.WithSyncSnapshotGoals(storeB),
	)
	tmpB := t.TempDir()
	t.Setenv(config.EnvXDGData, tmpB)
	syncB := service.NewSyncService(
		snapB,
		service.WithSyncGitClient(gitClient),
		service.WithSyncConfigPath(filepath.Join(tmpB, "sync-b.json")),
		service.WithSyncViewsPath(filepath.Join(tmpB, "views-b.json")),
		service.WithSyncInProcessDB(true),
		service.WithSyncClock(clock),
	)

	m := NewModel(ctx, Config{
		TaskSvc:       taskB,
		TimerSvc:      timerB,
		ProjectSvc:    projectB,
		CycleSvc:      cycleB,
		ReportSvc:     reportB,
		ReviewSvc:     reviewB,
		AgendaSvc:     agendaB,
		GoalSvc:       goalB,
		LabelSvc:      labelB,
		ChecklistSvc:  checkB,
		SyncSvc:       syncB,
		Clock:         clock,
		Location:      time.UTC,
		ViewStore:     newMemoryViewStore(nil),
		IdleThreshold: 8 * time.Hour,
	}, withDisableAutoTick())
	nxt, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 28})
	m = runModelCmd(t, nxt.(Model), nxt.(Model).RefreshCmd())

	// 1. Top bar exposes the [S Sync] button; pressing 'S' or clicking it opens modeSyncMenu,
	// and selecting "Configurar repositorio Git" opens modeSyncInit (which ignores stray mouse clicks).
	syncBtnHit, hasSyncBtn := findHeaderHitByKind(m, headerTargetSync)
	if !hasSyncBtn {
		t.Fatalf("expected [S Sync] button in top header bar, view:\n%s", m.View())
	}
	nxt, _ = m.Update(tea.MouseMsg{X: syncBtnHit.startX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeSyncMenu {
		t.Fatalf("expected modeSyncMenu after clicking [S Sync], got %v", m.mode)
	}
	if !strings.Contains(m.View(), "Sincronización") || !strings.Contains(m.View(), "Configurar repositorio Git") {
		t.Fatalf("expected sync submenu modal rendered, got:\n%s", m.View())
	}
	// Clicking [S Sync] again toggles the submenu closed; pressing 'S' opens it again.
	nxt, _ = m.Update(tea.MouseMsg{X: syncBtnHit.startX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal when toggling [S Sync] off, got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'S')
	if m.mode != modeSyncMenu {
		t.Fatalf("expected modeSyncMenu after 'S', got %v", m.mode)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeSyncInit {
		t.Fatalf("expected modeSyncInit after confirming Configurar in submenu, got %v", m.mode)
	}
	if !strings.Contains(m.View(), "Configurar Sync (Git)") {
		t.Fatalf("expected sync init modal rendered, got:\n%s", m.View())
	}
	nxt, _ = m.Update(tea.MouseMsg{X: 10, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeSyncInit {
		t.Fatalf("expected mouse click ignored while in modeSyncInit, got %v", m.mode)
	}

	// 2. Submit remote URL -> clones remote, loads tasks/checklist/recurrence/goals, and updates header & footer badges.
	m = sendRunesAndExec(t, m, remoteDir)
	m, cmd := sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNormal || !m.syncBusy {
		t.Fatalf("expected modeNormal with syncBusy=true after submit, mode=%v busy=%v", m.mode, m.syncBusy)
	}
	m = runModelCmd(t, m, cmd)
	if m.syncBusy || m.feedbackIsErr {
		t.Fatalf("expected sync init success, busy=%v feedback=%q err=%v", m.syncBusy, m.feedback, m.feedbackIsErr)
	}
	if len(m.allTasks) != 1 || m.allTasks[0].Title != "Remote seed task" || m.allTasks[0].Recurrence != "daily" || m.allTasks[0].Checklist.Total != 1 {
		t.Fatalf("expected remote task with recurrence & checklist loaded into TUI, got %+v", m.allTasks)
	}
	if m.focusProgress.Settings.DailyGoalMinutes != 90 {
		t.Fatalf("expected synced daily focus goal 90m loaded into TUI, got %+v", m.focusProgress.Settings)
	}
	viewStr := m.View()
	if !strings.Contains(viewStr, "sync: ok") || !strings.Contains(viewStr, "S Sync ✓") {
		t.Fatalf("expected sync: ok footer badge and S Sync ✓ header button, got:\n%s", viewStr)
	}

	// 3. Device A adds another task and pushes; clicking [S Sync] and clicking item 0 ("Sincronizar ahora") pulls it.
	start = start.Add(5 * time.Minute)
	if _, err := taskA.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "INBOX", Title: "Second remote task"}); err != nil {
		t.Fatalf("create second task on A: %v", err)
	}
	if _, err := syncA.Push(ctx, service.SyncOptions{}); err != nil {
		t.Fatalf("push second task from A: %v", err)
	}

	syncBtnHit, hasSyncBtn = findHeaderHitByKind(m, headerTargetSync)
	if !hasSyncBtn {
		t.Fatalf("expected [S Sync ✓] hit target in header")
	}
	nxt, _ = m.Update(tea.MouseMsg{X: syncBtnHit.startX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = nxt.(Model)
	if m.mode != modeSyncMenu {
		t.Fatalf("expected modeSyncMenu on click, got %v", m.mode)
	}
	firstItemY := m.syncMenuFirstItemY()
	nxt, cmd = m.Update(tea.MouseMsg{X: 8, Y: firstItemY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, nxt.(Model), cmd)
	if len(m.allTasks) != 2 {
		t.Fatalf("expected 2 tasks in TUI after clicking Sincronizar ahora in submenu, got %+v", m.allTasks)
	}

	// 4. Ctrl+K palette sync still executes directly, and 80-column header keeps [S Sync] visible.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "Sincronizar ahora")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionSyncNow {
		t.Fatalf("expected Sync: Sincronizar ahora in palette, got %+v", m.paletteItems)
	}
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNormal || m.feedbackIsErr {
		t.Fatalf("expected palette sync to succeed, mode=%v feedback=%q err=%v", m.mode, m.feedback, m.feedbackIsErr)
	}

	narrowM := m
	narrowM.width = 80
	if _, ok := findHeaderHitByKind(narrowM, headerTargetSync); !ok {
		t.Fatalf("expected [S Sync] button to stay visible on 80-column terminal, header:\n%s", narrowM.renderHeader(80))
	}

	// 5. Unreachable remote error sets feedbackIsErr without crashing or losing focus.
	nextModel, _ := m.Update(syncDoneMsg{err: git.ErrRemoteUnreachable})
	errM := nextModel.(Model)
	if errM.syncBusy || !errM.feedbackIsErr || !strings.Contains(errM.feedback, "Sync error") || errM.mode != modeNormal {
		t.Fatalf("unexpected error handling state: busy=%v isErr=%v feedback=%q mode=%v", errM.syncBusy, errM.feedbackIsErr, errM.feedback, errM.mode)
	}
}

func findHeaderHitByKind(m Model, kind headerTargetKind) (headerHit, bool) {
	_, hits := m.buildHeader(m.effectiveWidth())
	for _, h := range hits {
		if h.kind == kind {
			return h, true
		}
	}
	return headerHit{}, false
}

func TestTUIDeleteEmptyProjectViaPalette(t *testing.T) {
	env := setupTestTUI(t, time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()

	// Seed one project with a task (OPS) and one empty project (LAB).
	if _, err := env.projectSvc.Create(ctx, "OPS", "Operations"); err != nil {
		t.Fatalf("create OPS: %v", err)
	}
	if _, err := env.projectSvc.Create(ctx, "LAB", "Sandbox"); err != nil {
		t.Fatalf("create LAB: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "OPS", Title: "Keep OPS"}); err != nil {
		t.Fatalf("create task in OPS: %v", err)
	}

	nxt, _ := env.model.Update(tea.WindowSizeMsg{Width: 110, Height: 28})
	m := runModelCmd(t, nxt.(Model), nxt.(Model).RefreshCmd())
	m.selectedProjectKey = "LAB"

	// Open Ctrl+K -> "Eliminar proyecto vacío" -> opens modeDeleteProject listing only LAB (not INBOX or OPS).
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "Eliminar proyecto")
	if len(m.paletteItems) == 0 || m.paletteItems[0].Action != paletteActionDeleteProject {
		t.Fatalf("expected Eliminar proyecto vacío in palette, got %+v", m.paletteItems)
	}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeDeleteProject {
		t.Fatalf("expected modeDeleteProject, got %v (feedback=%q)", m.mode, m.feedback)
	}
	viewStr := m.View()
	if !strings.Contains(viewStr, "LAB") || strings.Contains(viewStr, "[1] OPS") || strings.Contains(viewStr, "[1] INBOX") {
		t.Fatalf("expected only empty LAB project in delete picker, got:\n%s", viewStr)
	}

	// Confirm Enter -> deletes LAB, clears stale LAB filter, and reloads projects.
	m, cmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.mode != modeNormal || m.feedbackIsErr || !strings.Contains(m.feedback, "Proyecto eliminado: LAB") {
		t.Fatalf("expected project deleted feedback, mode=%v err=%v feedback=%q", m.mode, m.feedbackIsErr, m.feedback)
	}
	if m.selectedProjectKey != "" {
		t.Fatalf("expected selectedProjectKey cleared after deleting filtered project, got %q", m.selectedProjectKey)
	}
	for _, p := range m.projects {
		if p.Key == "LAB" {
			t.Fatalf("expected LAB removed from model.projects, got %+v", m.projects)
		}
	}

	// Re-triggering when no empty non-INBOX project exists stays in modeNormal with helpful feedback.
	m, _ = sendKey(t, m, tea.KeyCtrlK)
	m = sendRunesAndExec(t, m, "Eliminar proyecto")
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNormal || !strings.Contains(m.feedback, "No hay proyectos vacíos") {
		t.Fatalf("expected no-empty-projects feedback in modeNormal, mode=%v feedback=%q", m.mode, m.feedback)
	}
}

func TestTUIRenderFlickerAndAsyncFocusStability(t *testing.T) {
	// 1. DEC Mode 2026 synchronized output writer wraps each frame atomically,
	// and syncTTYWriter preserves term.File (Read/Write/Close/Fd) so SIGWINCH resize works.
	var sb strings.Builder
	sw := newSyncOutputWriter(&sb)
	n, err := sw.Write([]byte("frame-data"))
	if err != nil || n != len("frame-data") {
		t.Fatalf("syncOutputWriter write failed: n=%d err=%v", n, err)
	}
	if got, want := sb.String(), "\x1b[?2026hframe-data\x1b[?2026l"; got != want {
		t.Fatalf("syncOutputWriter output = %q, want %q", got, want)
	}
	type ttyFile interface {
		Read([]byte) (int, error)
		Write([]byte) (int, error)
		Close() error
		Fd() uintptr
	}
	tmpOut, err := os.CreateTemp(t.TempDir(), "tty-test-*")
	if err != nil {
		t.Fatalf("create temp file: %v", err)
	}
	defer tmpOut.Close()
	ttyW := newSyncTTYWriter(tmpOut)
	var asTTY ttyFile = ttyW
	if asTTY.Fd() != tmpOut.Fd() {
		t.Fatalf("expected syncTTYWriter.Fd()=%d, got %d", tmpOut.Fd(), asTTY.Fd())
	}
	if _, err := asTTY.Write([]byte("ok")); err != nil {
		t.Fatalf("syncTTYWriter write: %v", err)
	}
	rawWritten, err := os.ReadFile(tmpOut.Name())
	if err != nil || string(rawWritten) != "\x1b[?2026hok\x1b[?2026l" {
		t.Fatalf("unexpected syncTTYWriter content: %q err=%v", string(rawWritten), err)
	}

	// 2. Async action (p / s) followed immediately by 'j' must NOT snap focus back to previous row.
	env := setupTestTUI(t, time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC))
	ctx := context.Background()

	t1, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Row 1", Status: domain.StatusTodo})
	t2, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Row 2", Status: domain.StatusTodo})
	t3, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Row 3 backlog", Status: domain.StatusBacklog})
	if _, err := env.timerSvc.CreateManualTimeEntry(ctx, t1.Code, 15*time.Minute, "row1-only-entry"); err != nil {
		t.Fatalf("log row1: %v", err)
	}

	nxt, _ := env.model.Update(tea.WindowSizeMsg{Width: 120, Height: 26})
	m := runModelCmd(t, nxt.(Model), nxt.(Model).RefreshCmd())

	// Press 'p' (cycle priority on Row 1) -> returns async cmd, DO NOT run it yet.
	m, prioCmd := sendKey(t, m, tea.KeyRunes, 'p')
	// User immediately moves down to Row 2 before prioCmd completes.
	m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	if sel, ok := m.SelectedTask(); !ok || sel.ID != t2.ID {
		t.Fatalf("expected cursor on Row 2 before async reload, got %+v", sel)
	}
	// Now async prioCmd returns dataLoadedMsg with selectTaskID=t1.ID -> cursor MUST stay on Row 2!
	m = runModelCmd(t, m, prioCmd)
	if sel, ok := m.SelectedTask(); !ok || sel.ID != t2.ID {
		t.Fatalf("expected cursor to stay on Row 2 after stale selectTaskID, got %+v", sel)
	}

	// 3. In Split View, moving to Row 2 immediately clears Row 1's entries (no stale flash) and uses detailLoadedMsg.
	m, _ = sendKey(t, m, tea.KeyRunes, 'k')
	m, openCmd := sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, openCmd)
	if !strings.Contains(m.View(), "row1-only-entry") {
		t.Fatalf("expected row1-only-entry loaded in detail pane")
	}
	m, _ = sendKey(t, m, tea.KeyRunes, 'h')
	m, moveCmd := sendKey(t, m, tea.KeyRunes, 'j')
	// Before moveCmd executes, Row 1's stale entry must already be cleared from Row 2's preview!
	if strings.Contains(m.View(), "row1-only-entry") {
		t.Fatalf("stale entry from Row 1 flashed inside Row 2 preview before async load")
	}
	m = runModelCmd(t, m, moveCmd)
	if m.detailTaskID != t2.ID {
		t.Fatalf("expected detailTaskID=%d, got %d", t2.ID, m.detailTaskID)
	}

	// 4. Switching tabs ('3' Backlog) in Split View immediately syncs detailTaskID to the Backlog task.
	m, tabCmd := sendKey(t, m, tea.KeyRunes, '3')
	m = runModelCmd(t, m, tabCmd)
	if m.detailTaskID != t3.ID {
		t.Fatalf("expected split detail synced to backlog task %d on tab switch, got %d", t3.ID, m.detailTaskID)
	}

	// 5. View() line count stays strictly equal to m.height across toggles (no EraseScreenBelow flicker).
	if got := len(strings.Split(m.View(), "\n")); got != 26 {
		t.Fatalf("expected constant 26 lines in View(), got %d", got)
	}
	m, _ = sendKey(t, m, tea.KeyRunes, '?')
	if got := len(strings.Split(m.View(), "\n")); got != 26 {
		t.Fatalf("expected constant 26 lines in View() with full help, got %d", got)
	}

	// 6. Status badges share exact display width (13) so columns never wobble across statuses/filters,
	// and context bar never exceeds terminal width even with ambiguous-width symbols (⚠, ⏱, ☑).
	for _, st := range []domain.TaskStatus{domain.StatusBacklog, domain.StatusTodo, domain.StatusInProgress, domain.StatusDone, domain.StatusCanceled} {
		rendered := renderStatusBadgeStyled(st, false, m.styles, false)
		if gotW := lipgloss.Width(rendered); gotW != 13 {
			t.Fatalf("status badge %q display width = %d, want 13", st, gotW)
		}
	}
	if ctxW := safeDisplayWidth(m.renderContextBar(110)); ctxW > 110 {
		t.Fatalf("context bar safeDisplayWidth = %d, exceeds 110", ctxW)
	}
}

func TestTUILiveReloadOnExternalDataVersionChange(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "live-tui.db")

	tuiStore, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open tui store: %v", err)
	}
	defer tuiStore.Close()
	mcpStore, err := sqlite.Open(ctx, dbPath)
	if err != nil {
		t.Fatalf("open mcp store: %v", err)
	}
	defer mcpStore.Close()

	start := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	clock := func() time.Time { return start }

	taskSvc := service.NewTaskService(tuiStore, tuiStore, tuiStore, service.WithTaskClock(clock), service.WithCycleRepository(tuiStore), service.WithLabelRepository(tuiStore), service.WithTaskChecklistRepository(tuiStore))
	timerSvc := service.NewTimerService(tuiStore, tuiStore, service.WithTimerClock(clock))
	projectSvc := service.NewProjectService(tuiStore, service.WithProjectClock(clock))
	cycleSvc := service.NewCycleService(tuiStore, tuiStore, service.WithCycleClock(clock))

	if _, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Existing task", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("seed existing task: %v", err)
	}

	m := NewModel(ctx, Config{
		TaskSvc:       taskSvc,
		TimerSvc:      timerSvc,
		ProjectSvc:    projectSvc,
		CycleSvc:      cycleSvc,
		DataVersion:   tuiStore.DataVersion,
		Clock:         clock,
		Location:      time.UTC,
		ViewStore:     newMemoryViewStore(nil),
		IdleThreshold: 8 * time.Hour,
	}, withDisableAutoTick())

	nxt, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 26})
	m = runModelCmd(t, nxt.(Model), nxt.(Model).RefreshCmd())
	initialActivity := m.lastActivity
	if len(m.allTasks) != 1 || m.lastDataVersion == 0 {
		t.Fatalf("expected 1 initial task and non-zero lastDataVersion, len=%d ver=%d", len(m.allTasks), m.lastDataVersion)
	}

	// Second process (MCP) creates a project + task cleanly on the same SQLite DB.
	mcpProjSvc := service.NewProjectService(mcpStore, service.WithProjectClock(clock))
	mcpTaskSvc := service.NewTaskService(mcpStore, mcpStore, mcpStore, service.WithTaskClock(clock), service.WithCycleRepository(mcpStore))
	if _, err := mcpProjSvc.Create(ctx, "DOTS", "Dotfiles"); err != nil {
		t.Fatalf("mcp create project: %v", err)
	}
	if _, err := mcpTaskSvc.CreateTask(ctx, service.CreateTaskInput{ProjectKey: "DOTS", Title: "Agent created task"}); err != nil {
		t.Fatalf("mcp create task: %v", err)
	}

	// Tick detects incremented PRAGMA data_version -> runs externalSync reload without resetting lastActivity.
	start = start.Add(5 * time.Second)
	nxt, tickCmd := m.Update(tickMsg(start))
	m = runModelCmd(t, nxt.(Model), tickCmd)

	if len(m.allTasks) != 2 || len(m.projects) != 2 {
		t.Fatalf("expected live reload to pick up MCP task and DOTS project, tasks=%d projects=%d", len(m.allTasks), len(m.projects))
	}
	if !m.lastActivity.Equal(initialActivity) {
		t.Fatalf("expected external live reload not to bump user lastActivity: before=%v after=%v", initialActivity, m.lastActivity)
	}
}

func TestTUIBitacoraCRUDAndTabCycle(t *testing.T) {
	now := time.Date(2026, 12, 16, 18, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)
	ctx := context.Background()

	_, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Bitácora TUI", Status: domain.StatusTodo})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	m := env.model
	nxt, _ := m.Update(tea.WindowSizeMsg{Width: 100, Height: 30})
	m = runModelCmd(t, nxt.(Model), nxt.(Model).RefreshCmd())

	// Open detail view on INBOX-1.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.detailOpen {
		t.Fatal("expected detail panel open")
	}

	// Open inline Bitácora form with 'b', cycle kind 3x via Tab (note -> decision -> blocker -> handoff), submit.
	m, _ = sendKey(t, m, tea.KeyRunes, 'b')
	if m.mode != modeAddNote {
		t.Fatalf("expected modeAddNote, got %v", m.mode)
	}
	for range 3 {
		m, _ = sendKey(t, m, tea.KeyTab)
	}
	m = sendRunesAndExec(t, m, "Handoff ready for Fase 3")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if len(m.detailNotes) != 1 || m.detailNotes[0].Kind != domain.NoteKindHandoff || m.detailNotes[0].Body != "Handoff ready for Fase 3" {
		t.Fatalf("unexpected detailNotes after add: %+v", m.detailNotes)
	}
	if m.detailSection != detailSecNotes {
		t.Fatalf("expected detailSection=%d after adding note, got %d", detailSecNotes, m.detailSection)
	}
	detailView := ansi.Strip(m.View())
	for _, want := range []string{"Bitácora (1)", "[handoff]", "(human)", "Handoff ready for Fase 3"} {
		if !strings.Contains(detailView, want) {
			t.Fatalf("expected %q in detail view:\n%s", want, detailView)
		}
	}

	// Delete note via 'x' -> 'y'.
	m, _ = sendKey(t, m, tea.KeyRunes, 'x')
	if m.mode != modeConfirmDeleteNote {
		t.Fatalf("expected modeConfirmDeleteNote, got %v", m.mode)
	}
	m, cmd = sendKey(t, m, tea.KeyRunes, 'y')
	m = runModelCmd(t, m, cmd)
	if len(m.detailNotes) != 0 {
		t.Fatalf("expected 0 notes remaining after delete, got %d", len(m.detailNotes))
	}
}

func TestTUIStartupCycleFilterDefault(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)
	if _, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 1",
		StartDate: start,
		EndDate:   start.AddDate(0, 0, 14),
		Active:    true,
	}); err != nil {
		t.Fatalf("create active cycle: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "In active cycle",
		Status:     domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create in-cycle task: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "Outside cycle",
		Status:     domain.StatusTodo,
		NoCycle:    true,
	}); err != nil {
		t.Fatalf("create no-cycle task: %v", err)
	}

	m := runModelCmd(t, env.model, env.model.RefreshCmd())
	if m.FilterMode() != FilterActive {
		t.Fatalf("expected FilterActive default, got %v", m.FilterMode())
	}
	if !m.FilterActiveCycle() {
		t.Fatal("expected active cycle filter ON at startup when an active cycle exists")
	}
	if m.SelectedProjectKey() != "" {
		t.Fatalf("expected ALL projects at startup, got %q", m.SelectedProjectKey())
	}
	if len(m.FilteredTasks()) != 1 || m.FilteredTasks()[0].Code != "INBOX-1" {
		t.Fatalf("expected only the task in the active cycle, got %+v", m.FilteredTasks())
	}
	if line := ansi.Strip(m.renderContextBar(110)); !strings.Contains(line, "Ciclo: Sprint 1 [ON]") {
		t.Fatalf("expected active cycle marker in context bar, got %q", line)
	}

	// Explicitly turning the filter OFF must survive subsequent refreshes.
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	m = runModelCmd(t, m, m.RefreshCmd())
	if m.FilterActiveCycle() || len(m.FilteredTasks()) != 2 {
		t.Fatalf("expected filter to stay OFF after refresh with 2 tasks, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}

	// Without an active cycle, startup keeps the cycle filter OFF and shows the empty state label.
	envNoCycle := setupTestTUI(t, start)
	if _, err := envNoCycle.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey: "INBOX",
		Title:      "Loose task",
		Status:     domain.StatusTodo,
	}); err != nil {
		t.Fatalf("create no-cycle task: %v", err)
	}
	mNoCycle := runModelCmd(t, envNoCycle.model, envNoCycle.model.RefreshCmd())
	if mNoCycle.FilterActiveCycle() {
		t.Fatal("expected active cycle filter OFF when there is no active cycle")
	}
	if len(mNoCycle.FilteredTasks()) != 1 || mNoCycle.FilteredTasks()[0].Code != "INBOX-1" {
		t.Fatalf("expected active tasks visible without an active cycle, got %+v", mNoCycle.FilteredTasks())
	}
	if line := ansi.Strip(mNoCycle.renderContextBar(110)); !strings.Contains(line, "Ciclo: Sin ciclo activo") {
		t.Fatalf("expected Sin ciclo activo in context bar, got %q", line)
	}
}

func TestTUITableCycleColumnConditional(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 14, 10, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	prevCycle, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "LongCycleName",
		StartDate: start.AddDate(0, 0, -14),
		EndDate:   start.AddDate(0, 0, -1),
	})
	if err != nil {
		t.Fatalf("create previous cycle: %v", err)
	}
	if _, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint26",
		StartDate: start,
		EndDate:   start.AddDate(0, 0, 14),
		Active:    true,
	}); err != nil {
		t.Fatalf("create active cycle: %v", err)
	}

	due := start.AddDate(0, 0, 1)
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Current",
		Status:          domain.StatusTodo,
		EstimateMinutes: 30,
		DueDate:         &due,
	}); err != nil {
		t.Fatalf("create current task: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Carry",
		Status:          domain.StatusTodo,
		EstimateMinutes: 45,
		CycleID:         &prevCycle.ID,
		DueDate:         &due,
	}); err != nil {
		t.Fatalf("create carried task: %v", err)
	}
	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      "INBOX",
		Title:           "Loose",
		Status:          domain.StatusTodo,
		EstimateMinutes: 20,
		NoCycle:         true,
		DueDate:         &due,
	}); err != nil {
		t.Fatalf("create no-cycle task: %v", err)
	}

	m := runModelCmd(t, env.model, env.model.RefreshCmd())
	if !m.FilterActiveCycle() || len(m.FilteredTasks()) != 1 {
		t.Fatalf("expected startup active-cycle filter with one task, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}
	if layout := m.computeTableLayout(140); layout.showCycle {
		t.Fatal("expected cycle column hidden while active-cycle filter is ON")
	}
	if header := strings.Split(ansi.Strip(m.renderTable(140)), "\n")[0]; strings.Contains(header, "CICLO") {
		t.Fatalf("expected no CICLO header with active-cycle filter ON, got %q", header)
	}

	// Turning the filter OFF enables the mixed-cycle view.
	m, _ = sendKey(t, m, tea.KeyRunes, 'c')
	if m.FilterActiveCycle() || len(m.FilteredTasks()) != 3 {
		t.Fatalf("expected all 3 tasks with cycle filter OFF, got active=%v tasks=%+v", m.FilterActiveCycle(), m.FilteredTasks())
	}
	if layout := m.computeTableLayout(109); layout.showCycle {
		t.Fatal("expected cycle column hidden below 110 columns")
	}
	layout := m.computeTableLayout(110)
	if !layout.showCycle || layout.cycleWidth != 10 {
		t.Fatalf("expected cycle column visible at 110 columns, got %+v", layout)
	}

	rendered := ansi.Strip(m.renderTable(110))
	lines := strings.Split(rendered, "\n")
	header := lines[0]
	titleIdx := strings.Index(header, "TÍTULO")
	cycleIdx := strings.Index(header, "CICLO")
	dueIdx := strings.Index(header, "VENCE")
	estIdx := strings.Index(header[titleIdx:], "EST") + titleIdx
	if titleIdx < 0 || estIdx < titleIdx || cycleIdx < estIdx || dueIdx < cycleIdx {
		t.Fatalf("expected header order TÍTULO → EST → CICLO → VENCE, got %q", header)
	}
	for _, line := range lines {
		if lw := lipgloss.Width(line); lw > 110 {
			t.Fatalf("line exceeded width 110 (got %d): %q", lw, line)
		}
	}

	// Columns before CICLO: marker, code, status, priority, title, estimate.
	wantCycle := map[string]string{
		"Current": "Sprint26",
		"Carry":   "LongCycle…",
		"Loose":   "-",
	}
	for _, line := range lines[1:] {
		fields := strings.Fields(line)
		for i, field := range fields {
			want, ok := wantCycle[field]
			if !ok {
				continue
			}
			if i+2 >= len(fields) {
				t.Fatalf("row %q missing cycle column: %q", field, line)
			}
			if got := fields[i+2]; got != want {
				t.Fatalf("row %q cycle cell = %q, want %q (line %q)", field, got, want, line)
			}
			delete(wantCycle, field)
		}
	}
	if len(wantCycle) != 0 {
		t.Fatalf("missing rendered rows for %v in:\n%s", wantCycle, rendered)
	}

	// Narrower widths never show the cycle column, even with filter OFF.
	narrow := ansi.Strip(m.renderTable(80))
	if strings.Contains(strings.Split(narrow, "\n")[0], "CICLO") {
		t.Fatalf("expected no cycle column at 80 columns, got:\n%s", narrow)
	}
	for _, line := range strings.Split(narrow, "\n") {
		if lw := lipgloss.Width(line); lw > 80 {
			t.Fatalf("narrow line exceeded width 80 (got %d): %q", lw, line)
		}
	}
}
