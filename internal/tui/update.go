package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

type tickMsg time.Time

type dataLoadedMsg struct {
	projects      []domain.Project
	cycles        []domain.Cycle
	activeCycle   *domain.Cycle
	tasks         []domain.Task
	active        service.TimerStatus
	totals        map[int64]time.Duration
	detailEntries []domain.TimeEntry
	loadedAt      time.Time
	selectTaskID  int64
	feedback      string
	err           error
}

type dailyReviewLoadedMsg struct {
	report *service.Report
	err    error
}

type pomodoroAlertMsg struct{}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadDataCmd(0, ""), tickCmd())
}

// RefreshCmd triggers an asynchronous reload of projects, cycles, tasks, active timer, and totals.
func (m Model) RefreshCmd() tea.Cmd {
	return m.loadDataCmd(0, "")
}

func (m Model) loadDailyReviewCmd() tea.Cmd {
	return func() tea.Msg {
		if m.reportSvc == nil {
			return dailyReviewLoadedMsg{err: fmt.Errorf("report service not configured")}
		}
		rep, err := m.reportSvc.Generate(m.ctx, service.ReportInput{
			Period:   service.PeriodToday,
			Location: m.location,
		})
		if err != nil {
			return dailyReviewLoadedMsg{err: err}
		}
		return dailyReviewLoadedMsg{report: &rep}
	}
}

func (m Model) alertCmd(title, body string) tea.Cmd {
	bell := m.bell
	notifier := m.notifier
	return func() tea.Msg {
		if bell != nil {
			bell()
		}
		if notifier != nil {
			notifier(title, body)
		}
		return pomodoroAlertMsg{}
	}
}

func (m Model) loadDataCmd(selectTaskID int64, feedback string) tea.Cmd {
	detailID := m.detailTaskID
	if !m.detailOpen {
		detailID = 0
	}
	if selectTaskID != 0 && m.detailOpen {
		detailID = selectTaskID
	}

	return func() tea.Msg {
		var projects []domain.Project
		if m.projectSvc != nil {
			var err error
			projects, err = m.projectSvc.List(m.ctx)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
		}

		var cycles []domain.Cycle
		var activeCycle *domain.Cycle
		if m.cycleSvc != nil {
			var err error
			cycles, err = m.cycleSvc.List(m.ctx)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
			ac, err := m.cycleSvc.GetActive(m.ctx)
			if err == nil {
				activeCycle = &ac
			} else if !errors.Is(err, domain.ErrCycleNotFound) {
				return dataLoadedMsg{err: err}
			}
		}

		tasks, err := m.taskSvc.ListTasks(m.ctx, domain.TaskFilter{})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		active, err := m.timerSvc.Status(m.ctx)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		totals, err := m.timerSvc.TotalDurations(m.ctx)
		if err != nil {
			return dataLoadedMsg{err: err}
		}

		var entries []domain.TimeEntry
		if detailID > 0 {
			entries, err = m.timerSvc.ListTimeEntries(m.ctx, fmt.Sprintf("%d", detailID))
			if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
				return dataLoadedMsg{err: err}
			}
		}

		return dataLoadedMsg{
			projects:      projects,
			cycles:        cycles,
			activeCycle:   activeCycle,
			tasks:         tasks,
			active:       active,
			totals:        totals,
			detailEntries: entries,
			loadedAt:      m.currentTime(),
			selectTaskID:  selectTaskID,
			feedback:      feedback,
		}
	}
}

func (m Model) createTaskCmd(title string) tea.Cmd {
	status := domain.StatusTodo
	if m.filterMode == FilterBacklog {
		status = domain.StatusBacklog
	}
	projectKey := m.selectedProjectKey
	return func() tea.Msg {
		created, err := m.taskSvc.CreateTask(m.ctx, service.CreateTaskInput{
			ProjectKey: projectKey,
			Title:      title,
			Status:     status,
		})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(created.ID, fmt.Sprintf("Creada %s: %s", created.Code, created.Title))()
	}
}

func (m Model) updateTaskCmd(ref, title, desc string, estMinutes int, cycleID *int64) tea.Cmd {
	return func() tea.Msg {
		updated, err := m.taskSvc.UpdateTask(m.ctx, service.UpdateTaskInput{
			Ref:             ref,
			Title:           title,
			Description:     desc,
			EstimateMinutes: estMinutes,
			CycleID:         cycleID,
		})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(updated.ID, fmt.Sprintf("%s actualizada", updated.Code))()
	}
}

func (m Model) addManualEntryCmd(taskRef string, dur time.Duration, note string, taskID int64) tea.Cmd {
	return func() tea.Msg {
		entry, err := m.timerSvc.CreateManualTimeEntry(m.ctx, taskRef, dur, note)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Tiempo registrado (%s #%d)", formatHMS(entry.Duration(m.currentTime())), entry.ID))()
	}
}

func (m Model) updateTimeEntryCmd(entryID int64, dur time.Duration, note string, taskID int64) tea.Cmd {
	return func() tea.Msg {
		updated, err := m.timerSvc.UpdateTimeEntry(m.ctx, entryID, dur, note)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Registro #%d actualizado (%s)", updated.ID, formatHMS(updated.Duration(m.currentTime()))))()
	}
}

func (m Model) deleteTimeEntryCmd(entryID int64, taskID int64) tea.Cmd {
	return func() tea.Msg {
		if err := m.timerSvc.DeleteTimeEntry(m.ctx, entryID); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Registro #%d eliminado", entryID))()
	}
}

func (m Model) toggleTimerCmd(task domain.Task) tea.Cmd {
	return func() tea.Msg {
		res, err := m.timerSvc.ToggleTimer(m.ctx, task.Code)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		msg := fmt.Sprintf("Timer detenido: %s", res.Task.Code)
		if res.Started {
			msg = fmt.Sprintf("Timer iniciado: %s", res.Task.Code)
		}
		return m.loadDataCmd(res.Task.ID, msg)()
	}
}

func (m Model) cycleStatusCmd(task domain.Task) tea.Cmd {
	nextStatus := task.Status.NextWorkflowStatus()
	return func() tea.Msg {
		updated, err := m.taskSvc.UpdateTaskStatus(m.ctx, task.Code, nextStatus)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(updated.ID, fmt.Sprintf("%s → %s", updated.Code, updated.Status))()
	}
}

func (m Model) cyclePriorityCmd(task domain.Task) tea.Cmd {
	nextPriority := task.Priority.NextPriority()
	return func() tea.Msg {
		updated, err := m.taskSvc.UpdateTaskPriority(m.ctx, task.Code, nextPriority)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(updated.ID, fmt.Sprintf("%s prioridad → %s", updated.Code, updated.Priority.String()))()
	}
}

func (m Model) markDoneCmd(task domain.Task) tea.Cmd {
	return func() tea.Msg {
		updated, err := m.taskSvc.CompleteTask(m.ctx, task.Code)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(updated.ID, fmt.Sprintf("%s completada", updated.Code))()
	}
}

func (m Model) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.width = msg.Width
		m.height = msg.Height
		m.help.Width = msg.Width
		inputWidth := msg.Width - 10
		if inputWidth < 16 {
			inputWidth = 16
		}
		m.newTaskInput.Width = inputWidth
		m.searchInput.Width = inputWidth
		detailInputW := inputWidth
		if m.isSplitView() {
			detailInputW = maxInt((m.width/2)-18, 16)
		}
		m.editTitleInput.Width = detailInputW
		m.editDescInput.Width = detailInputW
		m.entryNoteInput.Width = detailInputW
		m.adjustScroll()
		return m, nil

	case tickMsg:
		t := time.Time(msg)
		var nextNow time.Time
		if t.IsZero() {
			nextNow = m.currentTime()
		} else {
			nextNow = t.UTC()
		}
		delta := time.Second
		if !m.pomodoroLastTick.IsZero() {
			delta = nextNow.Sub(m.pomodoroLastTick)
			if delta < 0 {
				delta = 0
			}
		}
		m.now = nextNow
		m.pomodoroLastTick = nextNow

		if m.feedbackTTL > 0 {
			m.feedbackTTL--
			if m.feedbackTTL == 0 {
				m.feedback = ""
				m.feedbackIsErr = false
			}
		}

		var alert tea.Cmd
		if m.pomodoroEnabled {
			shouldTick := m.pomodoroPhase == pomodoroBreak || (m.pomodoroPhase == pomodoroFocus && m.activeTimer.Active)
			if shouldTick && delta > 0 {
				m.pomodoroRemaining -= delta
				if m.pomodoroRemaining <= 0 {
					if m.pomodoroPhase == pomodoroFocus {
						m.pomodoroPhase = pomodoroBreak
						m.pomodoroRemaining = m.breakDur
						m.pomodoroAlert = fmt.Sprintf("🍅 ¡Bloque de foco completado! Descanso %s", formatMMSS(m.breakDur))
						alert = m.alertCmd("t3 Pomodoro", "Bloque de foco completado. ¡Toma un descanso!")
					} else {
						m.pomodoroPhase = pomodoroFocus
						m.pomodoroRemaining = m.pomodoroDur
						m.pomodoroAlert = fmt.Sprintf("☕ ¡Descanso completado! Foco %s", formatMMSS(m.pomodoroDur))
						alert = m.alertCmd("t3 Pomodoro", "Descanso terminado. ¡Hora de volver al foco!")
					}
				}
			}
		}

		if alert != nil {
			return m, tea.Batch(tickCmd(), alert)
		}
		return m, tickCmd()

	case dailyReviewLoadedMsg:
		if msg.err != nil {
			m.reviewOpen = false
			m.setFeedback(msg.err.Error(), true)
			return m, nil
		}
		m.reviewReport = msg.report
		return m, nil

	case pomodoroAlertMsg:
		return m, nil

	case dataLoadedMsg:
		if msg.err != nil {
			m.setFeedback(msg.err.Error(), true)
			return m, nil
		}
		m.projects = msg.projects
		m.cycles = msg.cycles
		m.activeCycle = msg.activeCycle
		m.allTasks = msg.tasks
		m.activeTimer = msg.active
		m.now = msg.loadedAt
		if m.pomodoroLastTick.IsZero() {
			m.pomodoroLastTick = msg.loadedAt
		}
		m.detailEntries = msg.detailEntries
		if m.detailEntryCursor >= len(m.detailEntries) {
			m.detailEntryCursor = maxInt(len(m.detailEntries)-1, 0)
		}

		if m.selectedProjectKey != "" {
			if _, ok := m.selectedProjectID(); !ok {
				m.selectedProjectKey = ""
			}
		}
		if m.filterActiveCycle && m.activeCycle == nil {
			m.filterActiveCycle = false
		}

		base := make(map[int64]time.Duration, len(msg.totals))
		for id, dur := range msg.totals {
			base[id] = dur
		}
		if msg.active.Active && msg.active.Task != nil {
			activeID := msg.active.Task.ID
			rem := base[activeID] - msg.active.Elapsed
			if rem < 0 {
				rem = 0
			}
			base[activeID] = rem
		}
		m.baseDurations = base

		m.applyFilter(msg.selectTaskID)
		if msg.feedback != "" {
			m.setFeedback(msg.feedback, false)
		}
		return m, nil

	case tea.KeyMsg:
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}

		if m.reviewOpen {
			return m.updateDailyReviewMode(msg)
		}

		switch m.mode {
		case modeNewTask:
			return m.updateNewTaskMode(msg)
		case modeSearch:
			return m.updateSearchMode(msg)
		case modeEditTask:
			return m.updateEditTaskMode(msg)
		case modeAddEntry, modeEditEntry:
			return m.updateEntryFormMode(msg)
		case modeConfirmDeleteEntry:
			return m.updateConfirmDeleteMode(msg)
		default:
			if m.detailOpen {
				return m.updateDetailBrowseMode(msg)
			}
			return m.updateNormalMode(msg)
		}
	}

	return m, nil
}

func (m Model) updateDailyReviewMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Clear), key.Matches(msg, m.keys.DailyReview):
		m.reviewOpen = false
		m.reviewReport = nil
		return m, nil
	}
	return m, nil
}

func (m Model) updateNewTaskMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.newTaskInput.Reset()
		m.newTaskInput.Blur()
		return m, nil

	case tea.KeyEnter:
		title := strings.TrimSpace(m.newTaskInput.Value())
		if title == "" {
			m.setFeedback("El título no puede estar vacío", true)
			return m, nil
		}
		m.mode = modeNormal
		m.newTaskInput.Reset()
		m.newTaskInput.Blur()
		return m, m.createTaskCmd(title)
	}

	var cmd tea.Cmd
	m.newTaskInput, cmd = m.newTaskInput.Update(msg)
	return m, cmd
}

func (m Model) updateSearchMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.searchQuery = ""
		m.searchInput.Reset()
		m.searchInput.Blur()
		m.applyFilter(0)
		return m, nil

	case tea.KeyEnter:
		m.mode = modeNormal
		m.searchQuery = strings.TrimSpace(m.searchInput.Value())
		m.searchInput.Blur()
		m.applyFilter(0)
		return m, nil
	}

	var cmd tea.Cmd
	m.searchInput, cmd = m.searchInput.Update(msg)
	m.searchQuery = m.searchInput.Value()
	m.applyFilter(0)
	return m, cmd
}

func (m *Model) openDetail(task domain.Task) tea.Cmd {
	m.detailOpen = true
	m.detailTaskID = task.ID
	m.detailEntryCursor = 0
	m.mode = modeNormal
	return m.loadDataCmd(task.ID, "")
}

func (m *Model) startEditTaskForm(task domain.Task) tea.Cmd {
	m.mode = modeEditTask
	m.editFieldIdx = 0
	m.editTitleInput.SetValue(task.Title)
	m.editTitleInput.CursorEnd()
	m.editDescInput.SetValue(task.Description)
	m.editDescInput.CursorEnd()
	if task.EstimateMinutes > 0 {
		m.editEstInput.SetValue(formatEstimate(task.EstimateMinutes))
	} else {
		m.editEstInput.SetValue("")
	}
	m.editEstInput.CursorEnd()
	if task.CycleID != nil {
		id := *task.CycleID
		m.editCycleID = &id
	} else {
		m.editCycleID = nil
	}
	m.focusEditField(0)
	return nil
}

func (m *Model) focusEditField(idx int) {
	m.editFieldIdx = idx
	m.editTitleInput.Blur()
	m.editDescInput.Blur()
	m.editEstInput.Blur()
	switch idx {
	case 0:
		m.editTitleInput.Focus()
	case 1:
		m.editDescInput.Focus()
	case 2:
		m.editEstInput.Focus()
	}
}

func (m Model) updateEditTaskMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusEditField(-1)
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		next := (m.editFieldIdx + 1) % 4
		m.focusEditField(next)
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		prev := (m.editFieldIdx + 3) % 4
		m.focusEditField(prev)
		return m, nil

	case tea.KeyLeft:
		if m.editFieldIdx == 3 {
			m.editCycleID = m.cycleCycleSelection(m.editCycleID, -1)
			return m, nil
		}

	case tea.KeyRight, tea.KeySpace:
		if m.editFieldIdx == 3 {
			m.editCycleID = m.cycleCycleSelection(m.editCycleID, 1)
			return m, nil
		}

	case tea.KeyEnter:
		task, ok := m.DetailTask()
		if !ok {
			m.mode = modeNormal
			return m, nil
		}
		title := strings.TrimSpace(m.editTitleInput.Value())
		if title == "" {
			m.setFeedback("El título no puede estar vacío", true)
			return m, nil
		}
		estMinutes, err := parseEstimateInput(m.editEstInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			return m, nil
		}
		desc := strings.TrimSpace(m.editDescInput.Value())
		var cycleID *int64
		if m.editCycleID != nil {
			id := *m.editCycleID
			cycleID = &id
		}
		m.mode = modeNormal
		m.focusEditField(-1)
		return m, m.updateTaskCmd(task.Code, title, desc, estMinutes, cycleID)
	}

	var cmd tea.Cmd
	switch m.editFieldIdx {
	case 0:
		m.editTitleInput, cmd = m.editTitleInput.Update(msg)
	case 1:
		m.editDescInput, cmd = m.editDescInput.Update(msg)
	case 2:
		m.editEstInput, cmd = m.editEstInput.Update(msg)
	}
	return m, cmd
}

func (m *Model) startAddEntryForm() {
	m.mode = modeAddEntry
	m.editingEntryID = 0
	m.entryFieldIdx = 0
	m.entryDurInput.SetValue("")
	m.entryNoteInput.SetValue("")
	m.entryDurInput.Focus()
	m.entryNoteInput.Blur()
}

func (m *Model) startEditEntryForm(entry domain.TimeEntry) {
	m.mode = modeEditEntry
	m.editingEntryID = entry.ID
	m.entryFieldIdx = 0
	m.entryDurInput.SetValue(formatEditableDuration(entry.Duration(m.now)))
	m.entryDurInput.CursorEnd()
	m.entryNoteInput.SetValue(entry.Note)
	m.entryNoteInput.CursorEnd()
	m.entryDurInput.Focus()
	m.entryNoteInput.Blur()
}

func (m Model) updateEntryFormMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.entryDurInput.Blur()
		m.entryNoteInput.Blur()
		return m, nil

	case tea.KeyTab, tea.KeyShiftTab, tea.KeyUp, tea.KeyDown:
		if m.entryFieldIdx == 0 {
			m.entryFieldIdx = 1
			m.entryDurInput.Blur()
			m.entryNoteInput.Focus()
		} else {
			m.entryFieldIdx = 0
			m.entryNoteInput.Blur()
			m.entryDurInput.Focus()
		}
		return m, nil

	case tea.KeyEnter:
		task, ok := m.DetailTask()
		if !ok {
			m.mode = modeNormal
			return m, nil
		}
		durRaw := strings.TrimSpace(m.entryDurInput.Value())
		dur, err := time.ParseDuration(durRaw)
		if err != nil || dur <= 0 {
			m.setFeedback("Duración inválida (ej: 45m, 1h30m)", true)
			return m, nil
		}
		note := strings.TrimSpace(m.entryNoteInput.Value())
		isEdit := m.mode == modeEditEntry
		entryID := m.editingEntryID
		m.mode = modeNormal
		m.entryDurInput.Blur()
		m.entryNoteInput.Blur()
		if isEdit {
			return m, m.updateTimeEntryCmd(entryID, dur, note, task.ID)
		}
		return m, m.addManualEntryCmd(task.Code, dur, note, task.ID)
	}

	var cmd tea.Cmd
	if m.entryFieldIdx == 0 {
		m.entryDurInput, cmd = m.entryDurInput.Update(msg)
	} else {
		m.entryNoteInput, cmd = m.entryNoteInput.Update(msg)
	}
	return m, cmd
}

func (m Model) updateConfirmDeleteMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyEsc || strings.EqualFold(msg.String(), "n"):
		m.mode = modeNormal
		m.deletingEntryID = 0
		return m, nil

	case msg.Type == tea.KeyEnter || strings.EqualFold(msg.String(), "y"):
		task, ok := m.DetailTask()
		entryID := m.deletingEntryID
		m.mode = modeNormal
		m.deletingEntryID = 0
		if !ok || entryID <= 0 {
			return m, nil
		}
		return m, m.deleteTimeEntryCmd(entryID, task.ID)
	}
	return m, nil
}

func (m Model) updateDetailBrowseMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	task, ok := m.DetailTask()
	if !ok {
		m.detailOpen = false
		m.detailTaskID = 0
		return m, nil
	}

	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, m.keys.Help):
		m.showFullHelp = !m.showFullHelp
		m.help.ShowAll = m.showFullHelp
		return m, nil

	case key.Matches(msg, m.keys.Clear):
		m.detailOpen = false
		m.detailTaskID = 0
		m.detailEntries = nil
		m.detailEntryCursor = 0
		return m, nil

	case key.Matches(msg, m.keys.Down):
		if len(m.detailEntries) > 0 && m.detailEntryCursor < len(m.detailEntries)-1 {
			m.detailEntryCursor++
		}
		return m, nil

	case key.Matches(msg, m.keys.Up):
		if len(m.detailEntries) > 0 && m.detailEntryCursor > 0 {
			m.detailEntryCursor--
		}
		return m, nil

	case key.Matches(msg, m.keys.EditTask):
		return m, m.startEditTaskForm(task)

	case key.Matches(msg, m.keys.AddEntry):
		m.startAddEntryForm()
		return m, nil

	case key.Matches(msg, m.keys.EditEntry):
		if len(m.detailEntries) == 0 {
			m.setFeedback("Sin registros para editar (usa 'a' para registrar o 'i' para editar tarea)", true)
			return m, nil
		}
		entry := m.detailEntries[m.detailEntryCursor]
		if entry.IsActive() {
			m.setFeedback("No se puede editar un timer activo; detenlo primero", true)
			return m, nil
		}
		m.startEditEntryForm(entry)
		return m, nil

	case key.Matches(msg, m.keys.DeleteEntry):
		if len(m.detailEntries) == 0 {
			m.setFeedback("No hay registros para eliminar", true)
			return m, nil
		}
		entry := m.detailEntries[m.detailEntryCursor]
		if entry.IsActive() {
			m.setFeedback("No se puede eliminar un timer activo; detenlo primero", true)
			return m, nil
		}
		m.mode = modeConfirmDeleteEntry
		m.deletingEntryID = entry.ID
		return m, nil

	case key.Matches(msg, m.keys.ToggleTimer):
		return m, m.toggleTimerCmd(task)

	case key.Matches(msg, m.keys.TogglePomodoro):
		m.togglePomodoro()
		return m, nil

	case key.Matches(msg, m.keys.DailyReview):
		m.reviewOpen = true
		return m, m.loadDailyReviewCmd()

	case key.Matches(msg, m.keys.CycleStatus):
		return m, m.cycleStatusCmd(task)

	case key.Matches(msg, m.keys.CyclePriority):
		return m, m.cyclePriorityCmd(task)

	case key.Matches(msg, m.keys.MarkDone):
		return m, m.markDoneCmd(task)
	}

	return m, nil
}

func (m Model) updateNormalMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, m.keys.Help):
		m.showFullHelp = !m.showFullHelp
		m.help.ShowAll = m.showFullHelp
		m.adjustScroll()
		return m, nil

	case key.Matches(msg, m.keys.Clear):
		if m.pomodoroAlert != "" {
			m.pomodoroAlert = ""
		} else if m.searchQuery != "" {
			m.searchQuery = ""
			m.searchInput.Reset()
			m.applyFilter(0)
		} else if m.showFullHelp {
			m.showFullHelp = false
			m.help.ShowAll = false
			m.adjustScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.TogglePomodoro):
		m.togglePomodoro()
		return m, nil

	case key.Matches(msg, m.keys.DailyReview):
		m.reviewOpen = true
		return m, m.loadDailyReviewCmd()

	case key.Matches(msg, m.keys.OpenDetail):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.openDetail(task)

	case key.Matches(msg, m.keys.CycleProject):
		m.cycleProjectFilter()
		return m, nil

	case key.Matches(msg, m.keys.FilterCycle):
		if m.activeCycle == nil {
			m.filterActiveCycle = false
			m.setFeedback("No hay ciclo activo", true)
			return m, nil
		}
		m.filterActiveCycle = !m.filterActiveCycle
		m.applyFilter(0)
		if m.filterActiveCycle {
			m.setFeedback("Filtro ciclo activo: "+m.activeCycle.Name, false)
		} else {
			m.setFeedback("Mostrando todos los ciclos", false)
		}
		return m, nil

	case key.Matches(msg, m.keys.Down):
		if len(m.filteredTasks) > 0 && m.cursor < len(m.filteredTasks)-1 {
			m.cursor++
			m.adjustScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.Up):
		if len(m.filteredTasks) > 0 && m.cursor > 0 {
			m.cursor--
			m.adjustScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.Top):
		if len(m.filteredTasks) > 0 {
			m.cursor = 0
			m.adjustScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.Bottom):
		if len(m.filteredTasks) > 0 {
			m.cursor = len(m.filteredTasks) - 1
			m.adjustScroll()
		}
		return m, nil

	case key.Matches(msg, m.keys.FilterActive):
		m.filterMode = FilterActive
		m.applyFilter(0)
		return m, nil

	case key.Matches(msg, m.keys.FilterAll):
		m.filterMode = FilterAll
		m.applyFilter(0)
		return m, nil

	case key.Matches(msg, m.keys.FilterBacklog):
		m.filterMode = FilterBacklog
		m.applyFilter(0)
		return m, nil

	case key.Matches(msg, m.keys.CycleFilter):
		m.filterMode = m.filterMode.Next()
		m.applyFilter(0)
		return m, nil

	case key.Matches(msg, m.keys.Search):
		m.mode = modeSearch
		m.searchInput.SetValue(m.searchQuery)
		m.searchInput.CursorEnd()
		return m, m.searchInput.Focus()

	case key.Matches(msg, m.keys.NewTask):
		m.mode = modeNewTask
		m.newTaskInput.Reset()
		return m, m.newTaskInput.Focus()

	case key.Matches(msg, m.keys.ToggleTimer):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.toggleTimerCmd(task)

	case key.Matches(msg, m.keys.CycleStatus):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.cycleStatusCmd(task)

	case key.Matches(msg, m.keys.CyclePriority):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.cyclePriorityCmd(task)

	case key.Matches(msg, m.keys.MarkDone):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.markDoneCmd(task)
	}

	return m, nil
}

func (m *Model) cycleProjectFilter() {
	if len(m.projects) == 0 {
		m.selectedProjectKey = ""
		return
	}
	if m.selectedProjectKey == "" {
		m.selectedProjectKey = m.projects[0].Key
	} else {
		nextIdx := -1
		for i, p := range m.projects {
			if p.Key == m.selectedProjectKey {
				if i+1 < len(m.projects) {
					nextIdx = i + 1
				}
				break
			}
		}
		if nextIdx >= 0 {
			m.selectedProjectKey = m.projects[nextIdx].Key
		} else {
			m.selectedProjectKey = ""
		}
	}
	m.applyFilter(0)
	label := "ALL"
	if m.selectedProjectKey != "" {
		label = m.selectedProjectKey
	}
	m.setFeedback("Proyecto: "+label, false)
}

func (m *Model) togglePomodoro() {
	m.pomodoroEnabled = !m.pomodoroEnabled
	m.pomodoroAlert = ""
	if m.pomodoroEnabled {
		m.pomodoroPhase = pomodoroFocus
		m.pomodoroRemaining = m.pomodoroDur
		m.pomodoroLastTick = m.now
		m.setFeedback(fmt.Sprintf("Modo Pomodoro activado (%s)", formatMMSS(m.pomodoroDur)), false)
	} else {
		m.setFeedback("Modo Pomodoro desactivado", false)
	}
}
