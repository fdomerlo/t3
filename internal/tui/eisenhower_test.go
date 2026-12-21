package tui

import (
	"context"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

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

func TestTUIEisenhowerWidthBoundsHeightScrollAndDesync(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	cyc, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint E", Active: true})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}

	// Seed 10 Q1 tasks so Q1 overflows maxRows while Q2 has 1 item.
	for i := 1; i <= 10; i++ {
		_, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
			Title:      "Urgent item " + strings.Repeat("X", i),
			ProjectKey: "INBOX",
			Status:     domain.StatusTodo,
			Priority:   domain.PriorityUrgent,
			DueDate:    &today,
			CycleID:    &cyc.ID,
		})
		if err != nil {
			t.Fatalf("create q1 #%d: %v", i, err)
		}
	}
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:      "Strategic plan",
		ProjectKey: "INBOX",
		Status:     domain.StatusTodo,
		Priority:   domain.PriorityHigh,
		CycleID:    &cyc.ID,
	})
	if err != nil {
		t.Fatalf("create q2: %v", err)
	}

	// Backlog task with NO cycle for Enter desync test.
	backlogTask, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:      "Unassigned backlog urgent",
		ProjectKey: "INBOX",
		Status:     domain.StatusBacklog,
		Priority:   domain.PriorityUrgent,
	})
	if err != nil {
		t.Fatalf("create backlog task: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Open Eisenhower matrix and assert no horizontal overflow at 120, 92, and 64 cols.
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	for _, w := range []int{120, 92, 64} {
		next, _ = m.Update(tea.WindowSizeMsg{Width: w, Height: 30})
		m = next.(Model)
		view := m.View()
		for i, line := range strings.Split(view, "\n") {
			if lw := lipgloss.Width(line); lw > w {
				t.Fatalf("width %d line %d overflows (%d > %d): %q", w, i, lw, w, line)
			}
		}
	}

	// Header must not highlight filter tabs while Eisenhower overlay is open (use distinct
	// side borders on active styles so the check is deterministic even without TTY ANSI colors).
	headerModel := m
	headerModel.styles.TabActive = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, true, false, true)
	headerModel.styles.ViewTabActive = lipgloss.NewStyle().Border(lipgloss.NormalBorder(), false, true, false, true)
	header, _ := headerModel.buildHeader(120)
	if strings.Contains(header, "│Activas (11)│") {
		t.Fatalf("expected Activas tab not highlighted in Eisenhower mode: %q", header)
	}
	if !strings.Contains(header, "│E Matriz│") {
		t.Fatalf("expected E Matriz tab highlighted in Eisenhower mode: %q", header)
	}

	// Render matrix at 120x30 and verify Q1/Q2 top border and bottom border align (uniform height).
	next, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)
	grid := m.renderEisenhowerView(120)
	topBorderCount := 0
	botBorderCount := 0
	for _, line := range strings.Split(grid, "\n") {
		if strings.Count(line, "╭") == 2 {
			topBorderCount++
		}
		if strings.Count(line, "╰") == 2 {
			botBorderCount++
		}
	}
	if topBorderCount != 2 || botBorderCount != 2 {
		t.Fatalf("expected 2 aligned top/bottom row pairs in 2x2 grid (top=%d bot=%d):\n%s", topBorderCount, botBorderCount, grid)
	}

	// Scroll down past maxRows in Q1 and verify cursor item is rendered in view.
	for i := 0; i < 9; i++ {
		m, _ = sendKey(t, m, tea.KeyRunes, 'j')
	}
	if m.matrixQuadIdx != 0 || m.matrixRowCursor != 9 {
		t.Fatalf("expected Q1 cursor at 9, got quad=%d row=%d", m.matrixQuadIdx, m.matrixRowCursor)
	}
	scrolledView := m.renderEisenhowerView(120)
	if !strings.Contains(scrolledView, "INBOX-10") || !strings.Contains(scrolledView, "10/10") {
		t.Fatalf("expected scrolled Q1 view to show INBOX-10 and range ending in 10/10:\n%s", scrolledView)
	}

	// Tall terminal expands quadrants vertically beyond the old 8-row cap (shows all 10 Q1 tasks).
	next, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 46})
	m = next.(Model)
	tallLayout := m.computeEisenhowerLayout(120)
	if tallLayout.maxRows < 10 {
		t.Fatalf("expected tall terminal maxRows >= 10 without artificial 8-row cap, got %d", tallLayout.maxRows)
	}
	tallView := m.renderEisenhowerView(120)
	if !strings.Contains(tallView, "INBOX-1") || !strings.Contains(tallView, "INBOX-10") {
		t.Fatalf("expected tall Eisenhower view to show INBOX-1 through INBOX-10 simultaneously:\n%s", tallView)
	}
	next, _ = m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)

	// Reload clamps matrixRowCursor when out of range.
	m.matrixRowCursor = 999
	m = runModelCmd(t, m, m.loadDataCmd(0, ""))
	if m.matrixRowCursor != 9 {
		t.Fatalf("expected matrixRowCursor clamped to 9 after reload, got %d", m.matrixRowCursor)
	}

	// Real-world Backlog + active cycle desync: when matrix is opened from FilterBacklog
	// with filterActiveCycle=true, backlogTask is visible in Q2. Pressing Enter switches to
	// FilterAll and MUST clear filterActiveCycle so backlogTask stays visible and selected.
	m.filterMode = FilterBacklog
	m.filterActiveCycle = true
	m.matrixQuadIdx = 1
	buckets := m.buildEisenhowerBuckets()
	foundIdx := -1
	for i, bt := range buckets[1] {
		if bt.ID == backlogTask.ID {
			foundIdx = i
			break
		}
	}
	if foundIdx < 0 {
		t.Fatalf("expected backlog task %s in Q2 buckets under FilterBacklog", backlogTask.Code)
	}
	m.matrixRowCursor = foundIdx
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.filterActiveCycle {
		t.Fatalf("expected Enter on cycle-less backlog task to clear filterActiveCycle")
	}
	if !m.detailOpen || m.detailTaskID != backlogTask.ID {
		t.Fatalf("expected detail opened for backlog task %d, open=%v id=%d", backlogTask.ID, m.detailOpen, m.detailTaskID)
	}
	if sel, ok := m.SelectedTask(); !ok || sel.ID != backlogTask.ID {
		t.Fatalf("expected backlog task %d selected in filteredTasks, got %+v ok=%v", backlogTask.ID, sel, ok)
	}

	// applySavedView must reset matrixFilter to MatrixAll.
	m.matrixFilter = MatrixQ1
	m.savedViews = []SavedView{{Name: "AllOpen", FilterMode: int(FilterActive)}}
	m.applySavedView("AllOpen")
	if m.matrixFilter != MatrixAll {
		t.Fatalf("expected applySavedView to reset matrixFilter to MatrixAll, got %v", m.matrixFilter)
	}
}

func TestTUIEisenhowerHeaderMouseClicks(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	if _, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Matrix click test", ProjectKey: "INBOX", Status: domain.StatusTodo}); err != nil {
		t.Fatalf("create task: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	clickHeader := func(kind headerTargetKind, filterMode FilterMode) {
		t.Helper()
		_, hits := m.buildHeader(m.effectiveWidth())
		for _, h := range hits {
			if h.kind == kind && (kind != headerTargetFilter || h.filterMode == filterMode) {
				n, cmd := m.Update(tea.MouseMsg{X: h.startX + 1, Y: 0, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				m = n.(Model)
				if cmd != nil {
					m = runModelCmd(t, m, cmd)
				}
				return
			}
		}
		t.Fatalf("header hit not found: kind=%v filter=%v", kind, filterMode)
	}

	// Open Eisenhower via header click, then click E Matriz again to toggle off.
	clickHeader(headerTargetEisenhower, FilterActive)
	if m.mode != modeEisenhower {
		t.Fatalf("expected modeEisenhower after clicking E Matriz, got %v", m.mode)
	}
	clickHeader(headerTargetEisenhower, FilterActive)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after toggling E Matriz off, got %v", m.mode)
	}

	// From Eisenhower, clicking Todas switches back to normal mode with FilterAll.
	clickHeader(headerTargetEisenhower, FilterActive)
	clickHeader(headerTargetFilter, FilterAll)
	if m.mode != modeNormal || m.filterMode != FilterAll {
		t.Fatalf("expected modeNormal + FilterAll from Eisenhower, mode=%v filter=%v", m.mode, m.filterMode)
	}

	// From Eisenhower, clicking Agenda / Resumen / Reportes switches to each overlay.
	clickHeader(headerTargetEisenhower, FilterActive)
	clickHeader(headerTargetAgenda, FilterActive)
	if m.mode != modeNormal || !m.agendaOpen {
		t.Fatalf("expected agendaOpen after clicking Agenda from Eisenhower, mode=%v agenda=%v", m.mode, m.agendaOpen)
	}

	clickHeader(headerTargetEisenhower, FilterActive)
	clickHeader(headerTargetReview, FilterActive)
	if m.mode != modeNormal || !m.reviewOpen {
		t.Fatalf("expected reviewOpen after clicking Resumen from Eisenhower, mode=%v review=%v", m.mode, m.reviewOpen)
	}

	clickHeader(headerTargetEisenhower, FilterActive)
	clickHeader(headerTargetReports, FilterActive)
	if m.mode != modeNormal || !m.reportOpen {
		t.Fatalf("expected reportOpen after clicking Reportes from Eisenhower, mode=%v report=%v", m.mode, m.reportOpen)
	}

	// Clicking outside the quadrants in the matrix body does not leak through to close or change filters.
	clickHeader(headerTargetEisenhower, FilterActive)
	prevFilter := m.filterMode
	n, _ := m.Update(tea.MouseMsg{X: 10, Y: m.tableStartY() + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = n.(Model)
	if m.mode != modeEisenhower || m.filterMode != prevFilter {
		t.Fatalf("expected title/outside click ignored in Eisenhower mode, mode=%v filter=%v", m.mode, m.filterMode)
	}
}

func TestTUIReportsTabsAndEisenhowerQuadrantMouseSelection(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, now)

	today := time.Date(2026, 12, 21, 0, 0, 0, 0, time.UTC)
	_, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Q1 task", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityUrgent, DueDate: &today})
	if err != nil {
		t.Fatalf("create q1: %v", err)
	}
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Q2 task", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityHigh})
	if err != nil {
		t.Fatalf("create q2: %v", err)
	}
	q3Task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Q3 task", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityLow, DueDate: &today})
	if err != nil {
		t.Fatalf("create q3: %v", err)
	}
	q4Task, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Q4 task", ProjectKey: "INBOX", Status: domain.StatusTodo, Priority: domain.PriorityNone})
	if err != nil {
		t.Fatalf("create q4: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// 1. Reportes: clicking [2] Ayer, [3] Semana, and [1] Hoy switches reportPeriod.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	if !m.reportOpen || m.reportPeriod != service.PeriodToday {
		t.Fatalf("expected reportOpen on today, open=%v period=%q", m.reportOpen, m.reportPeriod)
	}
	clickReportTab := func(period string) {
		t.Helper()
		_, tabs := m.reportPeriodTabs()
		for _, tab := range tabs {
			if tab.period == period {
				m.reportViewport.SetYOffset(0)
				clickY := m.tableStartY() + 1
				clickX := tab.startX + 2
				n, c := m.Update(tea.MouseMsg{X: clickX, Y: clickY, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
				m = n.(Model)
				if c != nil {
					m = runModelCmd(t, m, c)
				}
				return
			}
		}
		t.Fatalf("report tab not found: %q", period)
	}
	clickReportTab(service.PeriodYesterday)
	if m.reportPeriod != service.PeriodYesterday {
		t.Fatalf("expected reportPeriod=yesterday after clicking Ayer, got %q", m.reportPeriod)
	}
	clickReportTab(service.PeriodWeek)
	if m.reportPeriod != service.PeriodWeek {
		t.Fatalf("expected reportPeriod=week after clicking Semana, got %q", m.reportPeriod)
	}
	clickReportTab(service.PeriodToday)
	if m.reportPeriod != service.PeriodToday {
		t.Fatalf("expected reportPeriod=today after clicking Hoy, got %q", m.reportPeriod)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)

	// 2. Eisenhower 2x2: click Q2 header focuses Q2; click Q3 row selects Q3; double-click opens Q3 detail.
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	layout := m.computeEisenhowerLayout(m.effectiveWidth())
	topY := m.tableStartY()

	// Click Q2 header.
	q2 := layout.rects[1]
	next, _ = m.Update(tea.MouseMsg{X: q2.startX + 3, Y: topY + q2.startY + 1, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = next.(Model)
	if m.matrixQuadIdx != 1 || m.matrixRowCursor != 0 {
		t.Fatalf("expected Q2 focused on click, quad=%d row=%d", m.matrixQuadIdx, m.matrixRowCursor)
	}

	// Single click Q3 first task row -> focuses Q3 row 0.
	q3 := layout.rects[2]
	next, _ = m.Update(tea.MouseMsg{X: q3.startX + 3, Y: topY + q3.startY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = next.(Model)
	if m.matrixQuadIdx != 2 || m.matrixRowCursor != 0 || m.detailOpen {
		t.Fatalf("expected Q3 row 0 selected on single click, quad=%d row=%d detailOpen=%v", m.matrixQuadIdx, m.matrixRowCursor, m.detailOpen)
	}

	// Double-click Q3 first task row -> opens detail for q3Task.
	next, cmd = m.Update(tea.MouseMsg{X: q3.startX + 3, Y: topY + q3.startY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = runModelCmd(t, next.(Model), cmd)
	if m.mode != modeNormal || !m.detailOpen || m.detailTaskID != q3Task.ID {
		t.Fatalf("expected detail opened for Q3 task %d on double-click, mode=%v open=%v id=%d", q3Task.ID, m.mode, m.detailOpen, m.detailTaskID)
	}

	// 3. Narrow stacked layout: click Q4 task row focuses Q4.
	m, _ = sendKey(t, m, tea.KeyEsc)
	next, _ = m.Update(tea.WindowSizeMsg{Width: 64, Height: 38})
	m = next.(Model)
	m, _ = sendKey(t, m, tea.KeyRunes, 'E')
	narrowLayout := m.computeEisenhowerLayout(m.effectiveWidth())
	q4 := narrowLayout.rects[3]
	next, _ = m.Update(tea.MouseMsg{X: q4.startX + 3, Y: m.tableStartY() + q4.startY + 2, Action: tea.MouseActionPress, Button: tea.MouseButtonLeft})
	m = next.(Model)
	if m.matrixQuadIdx != 3 || m.matrixRowCursor != 0 || m.buildEisenhowerBuckets()[3][0].ID != q4Task.ID {
		t.Fatalf("expected Q4 focused on %s in stacked layout, quad=%d row=%d", q4Task.Code, m.matrixQuadIdx, m.matrixRowCursor)
	}
}
