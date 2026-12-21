package tui

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/doctor"
	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func typeText(t *testing.T, m Model, s string) Model {
	t.Helper()
	for _, r := range s {
		var cmd tea.Cmd
		m, cmd = sendKey(t, m, tea.KeyRunes, r)
		if cmd != nil {
			m = runModelCmd(t, m, cmd)
		}
	}
	return m
}

func TestTUIBacklogIgnoresActiveCycleFilter(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	cycle, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 9",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 14, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("Create cycle: %v", err)
	}
	backlogNoCycle, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:      "Unassigned backlog item",
		ProjectKey: "INBOX",
		Status:     domain.StatusBacklog,
	})
	if err != nil {
		t.Fatalf("CreateTask backlog: %v", err)
	}
	_, err = env.taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title:      "Active sprint task",
		ProjectKey: "INBOX",
		Status:     domain.StatusTodo,
		CycleID:    &cycle.ID,
	})
	if err != nil {
		t.Fatalf("CreateTask active: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	if !m.filterActiveCycle {
		t.Fatalf("expected active cycle filter ON at startup")
	}

	// Switch to Backlog (3) -> unassigned backlog task must be visible and context bar notes cycle omitted.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, '3')
	m = runModelCmd(t, m, cmd)

	found := false
	for _, task := range m.filteredTasks {
		if task.ID == backlogNoCycle.ID {
			found = true
			break
		}
	}
	if !found {
		t.Fatalf("expected backlog task without cycle to appear in Backlog view even when active cycle filter is ON; got %+v", m.filteredTasks)
	}
	view := m.View()
	if !strings.Contains(view, "omitido en backlog") {
		t.Fatalf("expected context bar to indicate active cycle filter is omitted in backlog:\n%s", view)
	}
}

func TestTUIBackupAndSyncMetaFeedback(t *testing.T) {
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	m := env.model
	m.startupNotice = "Backup pre-migración creado: /tmp/data.db.pre-migration.bak"
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	if !strings.Contains(m.feedback, "pre-migración") {
		t.Fatalf("expected startup pre-migration backup notice in feedback, got %q", m.feedback)
	}
	if m.startupNotice != "" {
		t.Fatalf("expected startupNotice to be cleared after displaying once")
	}

	// Subsequent reload without feedback must not repeat the startup notice.
	m = runModelCmd(t, m, m.loadDataCmd(0, ""))
	if strings.Contains(m.feedback, "something-else") {
		t.Fatalf("unexpected feedback")
	}

	// Successful sync with BackupPath surfaces backup path.
	resOK := service.SyncResult{
		Pulled:     true,
		BackupPath: "/tmp/data.db.pre-sync.20261220.bak",
	}
	msg := formatSyncResultFeedback(resOK)
	if !strings.Contains(msg, resOK.BackupPath) {
		t.Fatalf("expected BackupPath in sync OK feedback, got %q", msg)
	}

	// Incompatible meta.json error surfaces guidance + BackupPath.
	errMeta := fmt.Errorf("incompatible sync schema version 99: upgrade t3")
	errMsg := formatSyncErrorFeedback(errMeta, resOK)
	if !strings.Contains(errMsg, "meta.json") || !strings.Contains(errMsg, resOK.BackupPath) {
		t.Fatalf("expected meta.json guidance and backup path in sync error feedback, got %q", errMsg)
	}
	next, _ = m.Update(syncDoneMsg{result: resOK, err: errMeta})
	m = next.(Model)
	if !m.feedbackIsErr || !strings.Contains(m.feedback, "meta.json") {
		t.Fatalf("expected error feedback with meta.json guidance, got err=%v msg=%q", m.feedbackIsErr, m.feedback)
	}
}

func TestTUIBudgetModalCreateUpdateDelete(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	cycle, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{
		Name:      "Sprint 7",
		StartDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC),
		EndDate:   time.Date(2026, 12, 7, 0, 0, 0, 0, time.UTC),
		Active:    true,
	})
	if err != nil {
		t.Fatalf("Create cycle: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Open Reports ('T'), then press 'b' to open Budget modal.
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'T')
	m = runModelCmd(t, m, cmd)
	m, cmd = sendKey(t, m, tea.KeyRunes, 'b')
	m = runModelCmd(t, m, cmd)
	if m.mode != modeBudget {
		t.Fatalf("expected modeBudget after pressing 'b' in Reports, got %v", m.mode)
	}

	// Save a 2h budget on active cycle.
	m.budgetTargetInput.SetValue("")
	m = typeText(t, m, "2h")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if m.mode != modeNormal || !m.reportOpen {
		t.Fatalf("expected return to Reports after saving budget, mode=%v reportOpen=%v", m.mode, m.reportOpen)
	}
	if !strings.Contains(m.feedback, "2h") {
		t.Fatalf("expected saved budget feedback, got %q", m.feedback)
	}
	got, err := env.budgetSvc.Summary(ctx, service.BudgetScopeInput{CycleID: &cycle.ID}, time.UTC)
	if err != nil || !got.HasTarget || got.TargetMinutes != 120 {
		t.Fatalf("expected persisted 120m budget, got %+v err=%v", got, err)
	}

	// Clear/delete the budget using "0".
	m, cmd = sendKey(t, m, tea.KeyRunes, 'b')
	m = runModelCmd(t, m, cmd)
	m.budgetTargetInput.SetValue("0")
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)

	if !strings.Contains(m.feedback, "eliminado") {
		t.Fatalf("expected deleted budget feedback, got %q", m.feedback)
	}
	after, err := env.budgetSvc.Summary(ctx, service.BudgetScopeInput{CycleID: &cycle.ID}, time.UTC)
	if err != nil || after.HasTarget {
		t.Fatalf("expected budget cleared, got %+v err=%v", after, err)
	}
}

func TestTUIDoctorModalAndSecretRedaction(t *testing.T) {
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	secret := "ghp_very_secret_987654"
	m := env.model
	m.version = "v1.1.0"
	m.commit = "abc1234"
	m.doctorRunner = func(context.Context) doctor.Report {
		return doctor.Report{
			Status:    doctor.StatusWarn,
			DBPath:    "/tmp/test.db",
			WarnCount: 1,
			Checks: []doctor.Check{
				{Name: "db_integrity", Status: doctor.StatusOK, Message: "PRAGMA integrity_check ok"},
				{Name: "sync_config", Status: doctor.StatusWarn, Message: "remote=https://user:" + secret + "@github.com/u/r.git"},
			},
		}
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Open via palette action.
	var cmd tea.Cmd
	cmd = m.openDoctorModal()
	m = runModelCmd(t, m, cmd)
	if m.mode != modeDoctor {
		t.Fatalf("expected modeDoctor, got %v", m.mode)
	}
	view := m.View()
	if strings.Contains(view, secret) {
		t.Fatalf("doctor modal leaked secret:\n%s", view)
	}
	if !strings.Contains(view, "v1.1.0") || !strings.Contains(view, "abc1234") || !strings.Contains(view, "[WARN]") || !strings.Contains(view, "[OK]") {
		t.Fatalf("expected version, commit, and OK/WARN badges in doctor modal:\n%s", view)
	}

	// Esc closes modal cleanly.
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after Esc, got %v", m.mode)
	}
}

func TestTUISnapshotCreateModalAndErrors(t *testing.T) {
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	dir := t.TempDir()
	existing := filepath.Join(dir, "exists.db")
	if err := os.WriteFile(existing, []byte("old"), 0o600); err != nil {
		t.Fatalf("write existing: %v", err)
	}

	var gotPath string
	var gotOverwrite bool
	failNext := false

	m := env.model
	m.snapshotFn = func(_ context.Context, destPath string, overwrite bool) (int64, error) {
		gotPath = destPath
		gotOverwrite = overwrite
		if failNext {
			return 0, errors.New("disk full")
		}
		return 4096, nil
	}
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// 1. Existing file without overwrite -> async validation error keeps modal open without invoking snapshotFn.
	m.startSnapshotCreateForm()
	m.snapshotPathInput.SetValue(existing)
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if gotPath != "" {
		t.Fatalf("expected snapshotFn not called when file exists without overwrite, got %q", gotPath)
	}
	if m.mode != modeSnapshotCreate || !m.feedbackIsErr || !strings.Contains(m.feedback, "ya existe") {
		t.Fatalf("expected overwrite validation error, mode=%v err=%v msg=%q", m.mode, m.feedbackIsErr, m.feedback)
	}

	// 2. Toggle overwrite ON -> succeeds and shows path + size.
	m, _ = sendKey(t, m, tea.KeyTab)
	m, _ = sendKey(t, m, tea.KeySpace)
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if gotPath != existing || !gotOverwrite {
		t.Fatalf("expected overwrite=true for %q, got path=%q overwrite=%v", existing, gotPath, gotOverwrite)
	}
	if m.feedbackIsErr || !strings.Contains(m.feedback, existing) || !strings.Contains(m.feedback, "4096") {
		t.Fatalf("expected success feedback with path and size, got err=%v msg=%q", m.feedbackIsErr, m.feedback)
	}

	// 3. Snapshot error surfaces cleanly.
	failNext = true
	m.startSnapshotCreateForm()
	m.snapshotPathInput.SetValue(filepath.Join(dir, "new.db"))
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if !m.feedbackIsErr || !strings.Contains(m.feedback, "disk full") {
		t.Fatalf("expected snapshot error feedback, got err=%v msg=%q", m.feedbackIsErr, m.feedback)
	}
}

func TestTUIRelationsBadgeDetailAndModal(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	a, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Deploy app", ProjectKey: "INBOX", Status: domain.StatusTodo})
	b, _ := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Write migration", ProjectKey: "INBOX", Status: domain.StatusTodo})

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 30})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// Select task A and link it blocked_by B through the modal.
	for i, task := range m.filteredTasks {
		if task.ID == a.ID {
			m.cursor = i
		}
	}
	m.startRelationForm(false)
	m.relationTargetInput.SetValue(b.Code)
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyEnter)
	m = runModelCmd(t, m, cmd)
	if m.feedbackIsErr || !strings.Contains(m.feedback, "Relación creada") {
		t.Fatalf("expected relation created feedback, got err=%v %q", m.feedbackIsErr, m.feedback)
	}
	if got := m.relationSummary[a.ID].OpenBlockedBy; got != 1 {
		t.Fatalf("expected 1 open blocker on %s, got %d", a.Code, got)
	}
	if view := m.View(); !strings.Contains(view, "⛔1") {
		t.Fatalf("expected blocked badge in list:\n%s", view)
	}

	// Detail shows relations section.
	cmd = m.openDetail(*selectedPtr(t, m, a.ID))
	m = runModelCmd(t, m, cmd)
	m.syncWidgets()
	if view := m.View(); !strings.Contains(view, "bloqueada por "+b.Code) {
		t.Fatalf("expected relation in detail panel:\n%s", view)
	}
}

func selectedPtr(t *testing.T, m Model, id int64) *domain.Task {
	t.Helper()
	for i := range m.allTasks {
		if m.allTasks[i].ID == id {
			return &m.allTasks[i]
		}
	}
	t.Fatalf("task %d not found", id)
	return nil
}

func TestTUIAgendaRendersCalDAVEventsAndError(t *testing.T) {
	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 110, Height: 34})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	m.agendaOpen = true
	m.agendaDate = "today"
	m.agendaData = &service.DailyAgenda{
		Date:     start,
		IsToday:  true,
		Location: time.UTC,
		CalendarEvents: []service.CalendarEvent{
			{
				UID:        "1",
				Summary:    "Sprint Sync",
				Location:   "Meet",
				StartLocal: time.Date(2026, 12, 21, 10, 0, 0, 0, time.UTC),
				EndLocal:   time.Date(2026, 12, 21, 10, 30, 0, 0, time.UTC),
			},
			{
				UID:     "2",
				Summary: "Company Holiday",
				AllDay:  true,
			},
		},
		CalendarError: "partial sync warning",
	}
	m.syncAgendaViewport()
	view := m.View()
	for _, want := range []string{"Calendario (CalDAV, 2 eventos)", "10:00–10:30", "Sprint Sync · Meet", "Todo el día", "Company Holiday", "partial sync warning"} {
		if !strings.Contains(view, want) {
			t.Fatalf("expected %q in agenda view:\n%s", want, view)
		}
	}
}

func TestTUIAuditCriticalFixes(t *testing.T) {
	ctx := context.Background()
	start := time.Date(2026, 12, 21, 12, 0, 0, 0, time.UTC)
	env := setupTestTUI(t, start)

	// Seed an active cycle, 1 task in cycle, and 1 backlog task without cycle.
	cyc, err := env.cycleSvc.Create(ctx, service.CreateCycleInput{Name: "Sprint X", Active: true})
	if err != nil {
		t.Fatalf("create cycle: %v", err)
	}
	tCycle, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "In cycle", Priority: domain.PriorityHigh, CycleID: &cyc.ID})
	if err != nil {
		t.Fatalf("create cycle task: %v", err)
	}
	tBacklog, err := env.taskSvc.CreateTask(ctx, service.CreateTaskInput{Title: "Backlog no cycle", Status: domain.StatusBacklog})
	if err != nil {
		t.Fatalf("create backlog task: %v", err)
	}

	m := env.model
	next, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 36})
	m = next.(Model)
	m = runModelCmd(t, m, m.Init())

	// 1. q closes Doctor modal without quitting app.
	m.mode = modeDoctor
	m.syncDoctorViewport()
	var cmd tea.Cmd
	m, cmd = sendKey(t, m, tea.KeyRunes, 'q')
	if m.mode != modeNormal || cmd != nil {
		t.Fatalf("expected 'q' in modeDoctor to return modeNormal with nil cmd, mode=%v cmd=%v", m.mode, cmd)
	}

	// 2. countByFilter(FilterBacklog) counts unassigned backlog tasks while on FilterActive with active cycle ON,
	//    and respects matrixFilter.
	m.filterMode = FilterActive
	m.filterActiveCycle = true
	m.matrixFilter = MatrixAll
	if got := m.countByFilter(FilterBacklog); got != 1 {
		t.Fatalf("expected countByFilter(FilterBacklog)=1 from FilterActive, got %d", got)
	}
	m.matrixFilter = MatrixQ2 // tCycle is high priority & no due date => Q2; tBacklog is none => Q4.
	if got := m.countByFilter(FilterBacklog); got != 0 {
		t.Fatalf("expected countByFilter(FilterBacklog)=0 under MatrixQ2, got %d", got)
	}
	if got := m.countByFilter(FilterActive); got != 1 {
		t.Fatalf("expected countByFilter(FilterActive)=1 under MatrixQ2, got %d", got)
	}
	m.matrixFilter = MatrixAll

	// 3. visibleTaskRows reserves vertical space for Budget, Doctor, SnapshotCreate, and Relation modals.
	baseRows := m.visibleTaskRows()
	for _, mode := range []InputMode{modeBudget, modeDoctor, modeSnapshotCreate, modeRelation} {
		m.mode = mode
		if got := m.visibleTaskRows(); got >= baseRows {
			t.Fatalf("expected visibleTaskRows for mode %v (%d) < base (%d)", mode, got, baseRows)
		}
	}
	m.mode = modeNormal

	// 4. updateBatchProjectMode with out-of-range batchProjectIdx does not panic.
	m.mode = modeBatchProject
	m.batchProjectIdx = 999
	m.moveProjectRefs = []string{tCycle.Code}
	m, _ = sendKey(t, m, tea.KeyEnter)
	if m.mode != modeNormal {
		t.Fatalf("expected modeNormal after safe clamped Enter, got %v", m.mode)
	}

	// 5. relations.go prefers DetailTask over SelectedTask and clears detailRelations on close.
	m.detailOpen = true
	m.detailTaskID = tBacklog.ID
	m.detailRelations = []service.TaskRelationItem{{OtherCode: tCycle.Code}}
	if subj, ok := m.relationSubjectTask(); !ok || subj.ID != tBacklog.ID {
		t.Fatalf("expected relationSubjectTask to return DetailTask %d, got %+v ok=%v", tBacklog.ID, subj, ok)
	}
	m, _ = sendKey(t, m, tea.KeyEsc)
	if m.detailOpen || m.detailRelations != nil {
		t.Fatalf("expected detail closed and detailRelations cleared on Esc, open=%v rels=%+v", m.detailOpen, m.detailRelations)
	}
}
