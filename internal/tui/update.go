package tui

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/sync/config"
	"github.com/fdomerlo/t3/internal/sync/git"
)

type tickMsg time.Time

type seqTickMsg struct {
	at  time.Time
	seq uint64
}

type dataLoadedMsg struct {
	projects        []domain.Project
	cycles          []domain.Cycle
	labels          []domain.Label
	activeCycle     *domain.Cycle
	tasks           []domain.Task
	active          service.TimerStatus
	totals          map[int64]time.Duration
	focusProgress   service.FocusProgress
	detailTaskID    int64
	detailEntries   []domain.TimeEntry
	detailChecklist []domain.ChecklistItem
	detailNotes     []domain.TaskNote
	relationSummary map[int64]service.TaskRelationSummary
	detailRelations []service.TaskRelationItem
	loadedAt        time.Time
	selectTaskID    int64
	loadSeq         uint64
	navSeq          uint64
	dataVersion     int64
	externalSync    bool
	feedback        string
	err             error
}

type dataVersionCheckedMsg struct {
	version int64
	err     error
}

type detailLoadedMsg struct {
	seq       uint64
	taskID    int64
	entries   []domain.TimeEntry
	checklist []domain.ChecklistItem
	notes     []domain.TaskNote
	relations []service.TaskRelationItem
	err       error
}

type dailyReviewLoadedMsg struct {
	review *service.DailyReview
	err    error
}

type pomodoroAlertMsg struct{}

type syncStatusMsg struct {
	status service.SyncStatus
	err    error
	notify bool
}

type syncDoneMsg struct {
	result service.SyncResult
	err    error
}

func (m Model) needsFastTick() bool {
	return m.activeTimer.Active || m.pomodoroEnabled || m.feedbackTTL > 0
}

func (m Model) scheduleTickCmd() tea.Cmd {
	if m.disableAutoTick {
		return nil
	}
	delay := 30 * time.Second
	if m.needsFastTick() {
		delay = time.Second
	} else if m.dataVersion != nil {
		delay = 2 * time.Second
	}
	var seq uint64
	if m.tickSeq != nil {
		seq = m.tickSeq.Add(1)
	}
	return tea.Tick(delay, func(t time.Time) tea.Msg {
		return seqTickMsg{at: t, seq: seq}
	})
}

func (m Model) Init() tea.Cmd {
	cmds := []tea.Cmd{m.loadDataCmd(0, ""), m.scheduleTickCmd()}
	if m.syncSvc != nil {
		cmds = append(cmds, m.syncStatusCmd(false, false))
	}
	return tea.Batch(cmds...)
}

// RefreshCmd triggers an asynchronous reload of projects, cycles, tasks, active timer, and totals.
func (m Model) RefreshCmd() tea.Cmd {
	return m.loadDataCmd(0, "")
}

func (m Model) loadDailyReviewCmd() tea.Cmd {
	return func() tea.Msg {
		if m.reviewSvc != nil {
			rev, err := m.reviewSvc.GetDailyReview(m.ctx, service.DailyReviewInput{
				Location: m.location,
			})
			if err != nil {
				return dailyReviewLoadedMsg{err: err}
			}
			return dailyReviewLoadedMsg{review: &rev}
		}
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
		allTasks, err := m.taskSvc.ListTasks(m.ctx, domain.TaskFilter{})
		if err != nil {
			return dailyReviewLoadedMsg{err: err}
		}
		todayByTask := make(map[int64]time.Duration, len(rep.ByTask))
		for _, item := range rep.ByTask {
			todayByTask[item.Task.ID] = item.Duration
		}
		var pending []service.PendingReviewItem
		for _, t := range allTasks {
			if t.Status != domain.StatusTodo && t.Status != domain.StatusInProgress {
				continue
			}
			spent, ok := todayByTask[t.ID]
			pending = append(pending, service.PendingReviewItem{
				Task:        t,
				HasTimeLogs: ok,
				TodaySpent:  spent,
			})
		}
		active, _ := m.timerSvc.Status(m.ctx)
		return dailyReviewLoadedMsg{
			review: &service.DailyReview{
				Report:       rep,
				PendingTasks: pending,
				ActiveTimer:  active,
			},
		}
	}
}

func (m Model) closeDayCmd() tea.Cmd {
	decisions := make([]service.TaskCloseDecision, 0, len(m.reviewPending))
	for _, item := range m.reviewPending {
		decisions = append(decisions, service.TaskCloseDecision{
			Ref:    item.Task.Code,
			Action: m.ReviewAction(item.Task.ID),
		})
	}
	return func() tea.Msg {
		if m.reviewSvc != nil {
			outcome, err := m.reviewSvc.CloseDay(m.ctx, service.CloseDayInput{
				Decisions:       decisions,
				StopActiveTimer: true,
				Location:        m.location,
			})
			if err != nil {
				return dataLoadedMsg{err: err}
			}
			msg := fmt.Sprintf(
				"Jornada cerrada: %d a mañana, %d a backlog, %d completadas",
				len(outcome.CarriedOver),
				len(outcome.MovedToBacklog),
				len(outcome.Completed),
			)
			if outcome.StoppedTimerTask != nil {
				msg += " (timer detenido: " + outcome.StoppedTimerTask.Code + ")"
			}
			return m.loadDataCmd(0, msg)()
		}

		// Fallback if ReviewSvc was not explicitly wired.
		var carried, backlogged, completed int
		for _, dec := range decisions {
			switch dec.Action {
			case service.ActionCarryOver:
				t, err := m.taskSvc.GetTask(m.ctx, dec.Ref)
				if err != nil {
					return dataLoadedMsg{err: err}
				}
				if t.Status == domain.StatusInProgress {
					if _, err := m.taskSvc.UpdateTaskStatus(m.ctx, t.Code, domain.StatusTodo); err != nil {
						return dataLoadedMsg{err: err}
					}
				}
				carried++
			case service.ActionBacklog:
				if _, err := m.taskSvc.UpdateTaskStatus(m.ctx, dec.Ref, domain.StatusBacklog); err != nil {
					return dataLoadedMsg{err: err}
				}
				backlogged++
			case service.ActionDone:
				if _, err := m.taskSvc.CompleteTask(m.ctx, dec.Ref); err != nil {
					return dataLoadedMsg{err: err}
				}
				completed++
			}
		}
		if st, err := m.timerSvc.Status(m.ctx); err == nil && st.Active {
			_, _ = m.timerSvc.StopTimer(m.ctx)
		}
		msg := fmt.Sprintf("Jornada cerrada: %d a mañana, %d a backlog, %d completadas", carried, backlogged, completed)
		return m.loadDataCmd(0, msg)()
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

func (m Model) currentNavSeq() uint64 {
	if m.navSeq == nil {
		return 0
	}
	return m.navSeq.Load()
}

func (m Model) markUserNav() {
	if m.navSeq != nil {
		m.navSeq.Add(1)
	}
}

func (m Model) loadDetailCmd(taskID int64) tea.Cmd {
	var seq uint64
	if m.detailSeq != nil {
		seq = m.detailSeq.Add(1)
	}
	return func() tea.Msg {
		if taskID <= 0 {
			return detailLoadedMsg{seq: seq, taskID: taskID}
		}
		var (
			entries   []domain.TimeEntry
			checklist []domain.ChecklistItem
			notes     []domain.TaskNote
			err       error
		)
		if m.timerSvc != nil {
			entries, err = m.timerSvc.ListTimeEntries(m.ctx, fmt.Sprintf("%d", taskID))
			if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
				return detailLoadedMsg{seq: seq, taskID: taskID, err: err}
			}
		}
		if m.checklistSvc != nil {
			_, checklist, err = m.checklistSvc.List(m.ctx, fmt.Sprintf("%d", taskID))
			if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
				return detailLoadedMsg{seq: seq, taskID: taskID, err: err}
			}
		}
		if m.noteSvc != nil {
			_, notes, err = m.noteSvc.List(m.ctx, fmt.Sprintf("%d", taskID))
			if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
				return detailLoadedMsg{seq: seq, taskID: taskID, err: err}
			}
		}
		var rels []service.TaskRelationItem
		if m.relationSvc != nil {
			if r, rerr := m.relationSvc.ListByTaskID(m.ctx, taskID); rerr == nil {
				rels = r
			}
		}
		return detailLoadedMsg{
			seq:       seq,
			taskID:    taskID,
			entries:   entries,
			checklist: checklist,
			notes:     notes,
			relations: rels,
		}
	}
}

func (m Model) loadDataCmd(selectTaskID int64, feedback string) tea.Cmd {
	return m.loadDataWithNavCmd(selectTaskID, feedback, m.currentNavSeq())
}

func (m Model) loadExternalRefreshCmd() tea.Cmd {
	return m.loadDataWithOptsCmd(0, "", m.currentNavSeq(), true)
}

func (m Model) loadDataWithNavCmd(selectTaskID int64, feedback string, navSeq uint64) tea.Cmd {
	return m.loadDataWithOptsCmd(selectTaskID, feedback, navSeq, false)
}

func (m Model) loadDataWithOptsCmd(selectTaskID int64, feedback string, navSeq uint64, externalSync bool) tea.Cmd {
	detailID := m.detailTaskID
	if !m.detailOpen {
		detailID = 0
	}
	if selectTaskID != 0 && m.detailOpen {
		detailID = selectTaskID
	}

	return func() tea.Msg {
		var loadSeq uint64
		if m.loadSeq != nil {
			loadSeq = m.loadSeq.Add(1)
		}
		var projects []domain.Project
		if m.projectSvc != nil {
			var err error
			projects, err = m.projectSvc.List(m.ctx)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
		}

		var labels []domain.Label
		if m.labelSvc != nil {
			var err error
			labels, err = m.labelSvc.List(m.ctx)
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

		var focusProg service.FocusProgress
		if m.goalSvc != nil {
			focusProg, err = m.goalSvc.Progress(m.ctx, m.location)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
		}

		var entries []domain.TimeEntry
		var checklist []domain.ChecklistItem
		var notes []domain.TaskNote
		if detailID > 0 {
			entries, err = m.timerSvc.ListTimeEntries(m.ctx, fmt.Sprintf("%d", detailID))
			if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
				return dataLoadedMsg{err: err}
			}
			if m.checklistSvc != nil {
				_, checklist, err = m.checklistSvc.List(m.ctx, fmt.Sprintf("%d", detailID))
				if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
					return dataLoadedMsg{err: err}
				}
			}
			if m.noteSvc != nil {
				_, notes, err = m.noteSvc.List(m.ctx, fmt.Sprintf("%d", detailID))
				if err != nil && !errors.Is(err, domain.ErrTaskNotFound) {
					return dataLoadedMsg{err: err}
				}
			}
		}

		var dataVer int64
		var relSummary map[int64]service.TaskRelationSummary
		var detailRels []service.TaskRelationItem
		if m.relationSvc != nil {
			if rs, rerr := m.relationSvc.SummaryByTask(m.ctx); rerr == nil {
				relSummary = rs
			}
			if detailID > 0 {
				if dr, rerr := m.relationSvc.ListByTaskID(m.ctx, detailID); rerr == nil {
					detailRels = dr
				}
			}
		}
		if m.dataVersion != nil {
			if v, err := m.dataVersion(m.ctx); err == nil {
				dataVer = v
			}
		}

		return dataLoadedMsg{
			projects:        projects,
			cycles:          cycles,
			labels:          labels,
			activeCycle:     activeCycle,
			tasks:           tasks,
			active:          active,
			totals:          totals,
			focusProgress:   focusProg,
			detailTaskID:    detailID,
			detailEntries:   entries,
			detailChecklist: checklist,
			detailNotes:     notes,
			relationSummary: relSummary,
			detailRelations: detailRels,
			loadedAt:        m.currentTime(),
			selectTaskID:    selectTaskID,
			loadSeq:         loadSeq,
			navSeq:          navSeq,
			dataVersion:     dataVer,
			externalSync:    externalSync,
			feedback:        feedback,
		}
	}
}

func (m Model) createTaskCmd(input service.CreateTaskInput) tea.Cmd {
	return func() tea.Msg {
		created, err := m.taskSvc.CreateTask(m.ctx, input)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		feedback := fmt.Sprintf("Creada %s: %s", created.Code, created.Title)
		if created.Status == domain.StatusBacklog {
			feedback = fmt.Sprintf("Creada en Backlog %s: %s", created.Code, created.Title)
		}
		return m.loadDataCmd(created.ID, feedback)()
	}
}

func (m Model) updateTaskCmd(ref, title, desc string, estMinutes int, cycleID *int64, dueDate *time.Time, recurrence string, labels []string, status domain.TaskStatus, priority domain.Priority, origStatus domain.TaskStatus, origPriority domain.Priority, projectKey string) tea.Cmd {
	return func() tea.Msg {
		updated, err := m.taskSvc.UpdateTask(m.ctx, service.UpdateTaskInput{
			Ref:             ref,
			Title:           title,
			Description:     desc,
			EstimateMinutes: estMinutes,
			CycleID:         cycleID,
			DueDate:         dueDate,
			Recurrence:      recurrence,
			SetRecurrence:   true,
			Labels:          labels,
			SetLabels:       true,
		})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		if status != origStatus {
			updated, err = m.taskSvc.UpdateTaskStatus(m.ctx, updated.Code, status)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
		}
		if priority != origPriority {
			updated, err = m.taskSvc.UpdateTaskPriority(m.ctx, updated.Code, priority)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
		}
		if strings.TrimSpace(projectKey) != "" {
			updated, err = m.taskSvc.MoveTask(m.ctx, service.MoveTaskInput{
				Ref:        updated.Code,
				ProjectKey: projectKey,
			})
			if err != nil {
				return dataLoadedMsg{err: err}
			}
		}
		return m.loadDataCmd(updated.ID, fmt.Sprintf("%s actualizada", updated.Code))()
	}
}

func (m Model) deleteTaskCmd(code string, deletedID int64) tea.Cmd {
	return func() tea.Msg {
		if err := m.taskSvc.DeleteTask(m.ctx, code); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Tarea %s eliminada", code))()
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

func (m Model) addChecklistItemCmd(taskRef, title string, taskID int64) tea.Cmd {
	return func() tea.Msg {
		item, err := m.checklistSvc.Add(m.ctx, taskRef, title)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Paso agregado: %s", item.Title))()
	}
}

func (m Model) toggleChecklistItemCmd(itemID, taskID int64) tea.Cmd {
	return func() tea.Msg {
		item, err := m.checklistSvc.Toggle(m.ctx, itemID)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		state := "pendiente"
		if item.Done {
			state = "completado"
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Paso %s: %s", state, item.Title))()
	}
}

func (m Model) deleteChecklistItemCmd(itemID, taskID int64) tea.Cmd {
	return func() tea.Msg {
		if err := m.checklistSvc.Delete(m.ctx, itemID); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Paso #%d eliminado", itemID))()
	}
}

func (m Model) addNoteCmd(taskRef string, kind domain.NoteKind, body string, taskID int64) tea.Cmd {
	return func() tea.Msg {
		note, err := m.noteSvc.Add(m.ctx, taskRef, kind, domain.DefaultNoteAuthor, body)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Nota #%d [%s] agregada", note.ID, note.Kind))()
	}
}

func (m Model) deleteNoteCmd(noteID, taskID int64) tea.Cmd {
	return func() tea.Msg {
		if err := m.noteSvc.Delete(m.ctx, noteID); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(taskID, fmt.Sprintf("Nota #%d eliminada", noteID))()
	}
}

func (m Model) toggleTimerCmd(task domain.Task) tea.Cmd {
	nav := m.currentNavSeq()
	return func() tea.Msg {
		res, err := m.timerSvc.ToggleTimer(m.ctx, task.Code)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		msg := fmt.Sprintf("Timer detenido: %s", res.Task.Code)
		if res.Started {
			msg = fmt.Sprintf("Timer iniciado: %s", res.Task.Code)
		}
		return m.loadDataWithNavCmd(res.Task.ID, msg, nav)()
	}
}

func (m Model) cycleStatusCmd(task domain.Task) tea.Cmd {
	nextStatus := task.Status.NextWorkflowStatus()
	nav := m.currentNavSeq()
	return func() tea.Msg {
		updated, err := m.taskSvc.UpdateTaskStatus(m.ctx, task.Code, nextStatus)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataWithNavCmd(updated.ID, fmt.Sprintf("%s → %s", updated.Code, updated.Status), nav)()
	}
}

func (m Model) cyclePriorityCmd(task domain.Task) tea.Cmd {
	nextPriority := task.Priority.NextPriority()
	nav := m.currentNavSeq()
	return func() tea.Msg {
		updated, err := m.taskSvc.UpdateTaskPriority(m.ctx, task.Code, nextPriority)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataWithNavCmd(updated.ID, fmt.Sprintf("%s prioridad → %s", updated.Code, updated.Priority.String()), nav)()
	}
}

func (m Model) markDoneCmd(task domain.Task) tea.Cmd {
	nav := m.currentNavSeq()
	return func() tea.Msg {
		updated, err := m.taskSvc.CompleteTask(m.ctx, task.Code)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataWithNavCmd(updated.ID, fmt.Sprintf("%s completada", updated.Code), nav)()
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
		m.editDueInput.Width = maxInt(minInt(detailInputW, 20), 12)
		m.editRecurInput.Width = maxInt(minInt(detailInputW, 24), 12)
		m.editLabelPicker.setWidth(maxInt(detailInputW-6, 12))
		m.entryNoteInput.Width = detailInputW
		m.checklistInput.Width = detailInputW
		m.noteInput.Width = detailInputW
		m.cycleNameInput.Width = maxInt(minInt(msg.Width-16, 60), 12)
		m.projectNameInput.Width = maxInt(minInt(msg.Width-16, 60), 12)
		m.syncRemoteInput.Width = maxInt(minInt(msg.Width-16, 60), 12)
		m.syncBranchInput.Width = maxInt(minInt(msg.Width-16, 40), 12)
		m.exportPathInput.Width = maxInt(minInt(msg.Width-18, 60), 14)
		m.reportExportPathInput.Width = maxInt(minInt(msg.Width-18, 60), 14)
		m.importPathInput.Width = maxInt(minInt(msg.Width-18, 60), 14)
		m.batchLabelPicker.setWidth(maxInt(minInt(msg.Width-22, 56), 12))
		m.budgetTargetInput.Width = maxInt(minInt(msg.Width-24, 30), 12)
		m.snapshotPathInput.Width = maxInt(minInt(msg.Width-18, 60), 14)
		m.snapshotRestoreInput.Width = maxInt(minInt(msg.Width-18, 60), 14)
		m.relationTargetInput.Width = maxInt(minInt(msg.Width-24, 30), 12)
		m.goalDailyInput.Width = maxInt(minInt(msg.Width-24, 24), 10)
		m.goalWeeklyInput.Width = maxInt(minInt(msg.Width-24, 24), 10)
		m.goalBreakInput.Width = maxInt(minInt(msg.Width-24, 24), 10)
		m.paletteInput.Width = maxInt(minInt(msg.Width-16, 60), 14)
		m.saveViewInput.Width = maxInt(minInt(msg.Width-16, 50), 14)
		m.adjustScroll()
		m.syncWidgets()
		if m.detailOpen {
			m.syncDetailViewport(true)
		}
		if m.mode == modeDoctor {
			m.syncDoctorViewport()
		}
		return m, nil

	case seqTickMsg:
		if m.tickSeq != nil && msg.seq != m.tickSeq.Load() {
			return m, nil
		}
		return m.handleTick(msg.at)

	case tickMsg:
		return m.handleTick(time.Time(msg))

	case dailyReviewLoadedMsg:
		if msg.err != nil {
			m.reviewOpen = false
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if msg.review != nil {
			rep := msg.review.Report
			m.reviewReport = &rep
			m.reviewPending = msg.review.PendingTasks
			m.reviewActions = make(map[int64]service.CarryOverAction, len(m.reviewPending))
			for _, pt := range m.reviewPending {
				m.reviewActions[pt.Task.ID] = service.ActionCarryOver
			}
			clearIDSet(m.reviewSelectedIDs)
			m.reviewCursor = 0
		}
		m.reviewViewport.GotoTop()
		m.syncReviewViewport(false)
		return m, nil

	case reportLoadedMsg:
		if msg.err != nil {
			m.reportOpen = false
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		m.reportData = msg.report
		m.reportBudget = msg.budget
		m.reportBudgets = msg.budgets
		if msg.period != "" {
			m.reportPeriod = msg.period
		}
		m.reportViewport.GotoTop()
		m.syncReportViewport()
		return m, nil

	case agendaLoadedMsg:
		if msg.err != nil {
			m.agendaOpen = false
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		m.agendaData = msg.agenda
		if msg.date != "" {
			m.agendaDate = msg.date
		}
		rows := m.agendaSelectableRows()
		if len(rows) == 0 {
			m.agendaCursor = 0
		} else if m.agendaCursor >= len(rows) {
			m.agendaCursor = len(rows) - 1
		}
		pruneIDSet(m.agendaSelectedIDs, agendaRowIDs(rows))
		if msg.feedback != "" {
			m.setFeedback(msg.feedback, false)
		}
		m.syncAgendaViewport()
		return m, nil

	case transferDoneMsg:
		if msg.err != nil {
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if msg.reload {
			return m, m.loadDataCmd(0, msg.feedback)
		}
		if msg.feedback != "" {
			m.setFeedback(msg.feedback, false)
		}
		m.syncWidgets()
		return m, nil

	case pomodoroAlertMsg:
		return m, nil

	case syncStatusMsg:
		if msg.err != nil {
			m.pendingSyncOp = ""
			if msg.notify {
				m.setFeedback("Sync estado: "+msg.err.Error(), true)
				m.syncWidgets()
			}
			return m, nil
		}
		st := msg.status
		m.syncStatus = &st
		if m.pendingSyncOp != "" {
			op := m.pendingSyncOp
			m.pendingSyncOp = ""
			return m.triggerSyncOp(op)
		}
		if msg.notify {
			m.setFeedback(formatSyncStatusFeedback(st), false)
			m.syncWidgets()
		}
		return m, nil

	case savedViewsLoadedMsg:
		if msg.err == nil {
			m.savedViews = msg.views
		}
		return m, nil

	case savedViewsSavedMsg:
		if msg.err != nil {
			m.setFeedback("Error guardando vista: "+msg.err.Error(), true)
			m.syncWidgets()
		}
		return m, nil

	case relationDoneMsg:
		if msg.err != nil {
			m.setFeedback("Relación: "+msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		m.setFeedback(msg.feedback, false)
		m.syncWidgets()
		return m, m.loadDataCmd(0, msg.feedback)

	case budgetListLoadedMsg:
		if msg.err == nil && m.mode == modeBudget {
			m.applyBudgetTargetsToScopes(msg.budgets)
			if !m.budgetTargetDirty {
				m.syncBudgetTargetInput()
			}
		}
		return m, nil

	case budgetSavedMsg:
		if msg.err != nil {
			m.setFeedback("Error de presupuesto: "+msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if msg.feedback != "" {
			m.setFeedback(msg.feedback, false)
		}
		m.syncWidgets()
		if msg.reloadReports && m.reportOpen {
			return m, m.loadReportCmd(msg.reportPeriod)
		}
		return m, nil

	case doctorLoadedMsg:
		if m.mode != modeDoctor {
			return m, nil
		}
		if m.doctorSeq != nil && msg.seq != 0 && msg.seq != m.doctorSeq.Load() {
			return m, nil
		}
		m.doctorLoading = false
		rep := msg.report
		m.doctorReport = &rep
		m.doctorViewport.GotoTop()
		m.syncDoctorViewport()
		return m, nil

	case snapshotCreatedMsg:
		if msg.keepModal {
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if m.mode == modeSnapshotCreate {
			m.mode = modeNormal
			m.focusSnapshotField(-1)
		}
		if msg.err != nil {
			m.setFeedback("Error creando snapshot: "+msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if msg.sizeBytes > 0 {
			m.setFeedback(fmt.Sprintf("Snapshot creado: %s (%d bytes)", msg.path, msg.sizeBytes), false)
		} else {
			m.setFeedback("Snapshot creado: "+msg.path, false)
		}
		m.syncWidgets()
		return m, nil

	case snapshotVerifiedMsg:
		m.snapshotRestoreBusy = false
		if msg.err != nil {
			m.setFeedback("Snapshot inválido: "+msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if m.mode == modeSnapshotRestore {
			m.snapshotRestoreConfirm = true
			m.snapshotRestoreVerifiedPath = msg.path
			m.snapshotRestoreInput.Blur()
			m.setFeedback("Snapshot verificado. Confirmá la restauración.", false)
			m.syncWidgets()
		}
		return m, nil

	case snapshotRestoredMsg:
		m.snapshotRestoreBusy = false
		m.snapshotRestoreConfirm = false
		m.snapshotRestoreVerifiedPath = ""
		m.snapshotRestoreInput.Blur()
		if m.mode == modeSnapshotRestore {
			m.mode = modeNormal
		}
		if msg.err != nil {
			m.setFeedback("Error restaurando snapshot: "+msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if msg.res.NeedsRestart {
			return m, tea.Quit
		}
		feedback := "Snapshot restaurado desde " + msg.path
		if msg.res.BackupPath != "" {
			feedback = fmt.Sprintf("Snapshot restaurado desde %s (backup: %s)", msg.path, msg.res.BackupPath)
		}
		m.setFeedback(feedback, false)
		m.syncWidgets()
		return m, m.loadDataCmd(0, feedback)

	case syncDoneMsg:
		m.syncBusy = false
		if msg.err != nil {
			m.setFeedback(formatSyncErrorFeedback(msg.err, msg.result), true)
			m.syncWidgets()
			if m.syncSvc != nil {
				return m, m.syncStatusCmd(false, false)
			}
			return m, nil
		}
		feedback := formatSyncResultFeedback(msg.result)
		cmds := []tea.Cmd{m.loadDataCmd(0, feedback)}
		if m.viewStore != nil {
			store := m.viewStore
			cmds = append(cmds, func() tea.Msg {
				views, err := store.Load()
				return savedViewsLoadedMsg{views: views, err: err}
			})
		}
		if m.syncSvc != nil {
			cmds = append(cmds, m.syncStatusCmd(false, false))
		}
		if m.agendaOpen {
			cmds = append(cmds, m.loadAgendaCmd(m.agendaDate, ""))
		}
		if m.reportOpen {
			cmds = append(cmds, m.loadReportCmd(m.reportPeriod))
		}
		if m.reviewOpen {
			cmds = append(cmds, m.loadDailyReviewCmd())
		}
		return m, tea.Batch(cmds...)

	case detailLoadedMsg:
		if m.detailSeq != nil && msg.seq != 0 && msg.seq != m.detailSeq.Load() {
			return m, nil
		}
		if !m.detailOpen || msg.taskID != m.detailTaskID {
			return m, nil
		}
		if msg.err != nil {
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		m.applyDetailLists(msg.entries, msg.checklist, msg.notes)
		m.detailRelations = msg.relations
		m.syncDetailViewport(false)
		return m, nil

	case dataVersionCheckedMsg:
		m.dataPollBusy = false
		if msg.err != nil || msg.version <= 0 {
			return m, nil
		}
		if m.lastDataVersion == 0 {
			m.lastDataVersion = msg.version
			return m, nil
		}
		if msg.version != m.lastDataVersion && !m.syncBusy {
			m.lastDataVersion = msg.version
			return m, m.loadExternalRefreshCmd()
		}
		return m, nil

	case dataLoadedMsg:
		if msg.err != nil {
			m.setFeedback(msg.err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if m.loadSeq != nil && msg.loadSeq != 0 && msg.loadSeq != m.loadSeq.Load() {
			return m, nil
		}
		if msg.dataVersion > 0 {
			m.lastDataVersion = msg.dataVersion
		}
		m.projects = msg.projects
		m.cycles = msg.cycles
		m.labels = msg.labels
		m.clampCycleManagerCursor()
		m.clampDeleteLabelCursor()
		m.activeCycle = msg.activeCycle
		m.allTasks = msg.tasks
		m.activeTimer = msg.active
		m.relationSummary = msg.relationSummary
		if !m.detailOpen || msg.detailTaskID == m.detailTaskID {
			m.detailRelations = msg.detailRelations
		}
		m.focusProgress = msg.focusProgress
		m.now = msg.loadedAt
		if !msg.externalSync {
			m.lastActivity = msg.loadedAt
		}
		if m.pomodoroLastTick.IsZero() {
			m.pomodoroLastTick = msg.loadedAt
		}
		if !m.detailOpen || msg.detailTaskID == m.detailTaskID {
			m.applyDetailLists(msg.detailEntries, msg.detailChecklist, msg.detailNotes)
		}

		if m.selectedProjectKey != "" {
			if _, ok := m.selectedProjectID(); !ok {
				m.selectedProjectKey = ""
			}
		}
		if !m.startupDefaultsApplied {
			m.startupDefaultsApplied = true
			m.filterActiveCycle = m.activeCycle != nil
		}
		if m.filterActiveCycle && m.activeCycle == nil {
			m.filterActiveCycle = false
		}
		if m.labelFilter != "" {
			found := false
			for _, label := range m.labels {
				if label.Name == m.labelFilter {
					found = true
					break
				}
			}
			if !found {
				m.labelFilter = ""
			}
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

		if msg.feedback != "" {
			m.setFeedback(msg.feedback, false)
		} else if m.startupNotice != "" {
			m.setFeedback(m.startupNotice, false)
			m.startupNotice = ""
		}
		m.pruneSelectedTaskIDs()
		preferredID := msg.selectTaskID
		if preferredID != 0 && m.navSeq != nil && msg.navSeq != m.navSeq.Load() {
			// User navigated after dispatching this async action; never yank focus back.
			preferredID = 0
		}
		m.applyFilter(preferredID)
		m.clampMatrixCursor()
		var postCmds []tea.Cmd
		if m.needsFastTick() {
			if c := m.scheduleTickCmd(); c != nil {
				postCmds = append(postCmds, c)
			}
		}
		if msg.externalSync {
			if m.agendaOpen {
				postCmds = append(postCmds, m.loadAgendaCmd(m.agendaDate, ""))
			}
			if m.reportOpen {
				postCmds = append(postCmds, m.loadReportCmd(m.reportPeriod))
			}
			if m.reviewOpen {
				postCmds = append(postCmds, m.loadDailyReviewCmd())
			}
		}
		if len(postCmds) == 0 {
			return m, nil
		}
		if len(postCmds) == 1 {
			return m, postCmds[0]
		}
		return m, tea.Batch(postCmds...)

	case tea.MouseMsg:
		return m.updateMouseMsg(msg)

	case tea.KeyMsg:
		if m.mode == modeIdlePrompt {
			return m.updateIdlePromptMode(msg)
		}
		if msg.Type == tea.KeyCtrlC {
			return m, tea.Quit
		}
		m.lastActivity = m.currentTime()

		if m.mode == modePalette {
			return m.updatePaletteMode(msg)
		}
		if m.mode == modeBudget {
			return m.updateBudgetMode(msg)
		}
		if m.mode == modeDoctor {
			return m.updateDoctorMode(msg)
		}
		if m.mode == modeRelation {
			return m.updateRelationMode(msg)
		}
		if m.mode == modeSnapshotCreate {
			return m.updateSnapshotCreateMode(msg)
		}
		if m.mode == modeSnapshotRestore {
			return m.updateSnapshotRestoreMode(msg)
		}
		if m.mode == modeReportExport {
			return m.updateReportExportMode(msg)
		}
		if m.mode == modeExport {
			return m.updateExportMode(msg)
		}
		if m.mode == modeImport {
			return m.updateImportMode(msg)
		}
		if m.mode != modeNormal && m.mode != modeEisenhower {
			return m.updateModalMode(msg)
		}
		if m.mode == modeEisenhower {
			return m.updateEisenhowerMode(msg)
		}

		if m.reviewOpen {
			return m.updateDailyReviewMode(msg)
		}
		if m.reportOpen {
			return m.updateReportsMode(msg)
		}
		if m.agendaOpen {
			return m.updateAgendaMode(msg)
		}
		if m.detailOpen && (!m.isSplitView() || m.detailFocused) {
			return m.updateDetailBrowseMode(msg)
		}
		return m.updateNormalMode(msg)
	}

	return m, nil
}

func (m Model) updateModalMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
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
	case modeAddChecklist:
		return m.updateAddChecklistMode(msg)
	case modeConfirmDeleteChecklist:
		return m.updateConfirmDeleteChecklistMode(msg)
	case modeAddNote:
		return m.updateAddNoteMode(msg)
	case modeConfirmDeleteNote:
		return m.updateConfirmDeleteNoteMode(msg)
	case modeConfirmDeleteTask:
		return m.updateConfirmDeleteTaskMode(msg)
	case modeNewCycle:
		return m.updateNewCycleMode(msg)
	case modeCycleManager:
		return m.updateCycleManagerMode(msg)
	case modeEditCycle:
		return m.updateEditCycleMode(msg)
	case modeDeleteLabel:
		return m.updateDeleteLabelMode(msg)
	case modeDeleteView:
		return m.updateDeleteViewMode(msg)
	case modeNewProject:
		return m.updateNewProjectMode(msg)
	case modeDeleteProject:
		return m.updateDeleteProjectMode(msg)
	case modeRenameProject:
		return m.updateRenameProjectMode(msg)
	case modePalette:
		return m.updatePaletteMode(msg)
	case modeSaveView:
		return m.updateSaveViewMode(msg)
	case modeExport:
		return m.updateExportMode(msg)
	case modeReportExport:
		return m.updateReportExportMode(msg)
	case modeImport:
		return m.updateImportMode(msg)
	case modeBatchStatus:
		return m.updateBatchStatusMode(msg)
	case modeBatchPriority:
		return m.updateBatchPriorityMode(msg)
	case modeBatchCycle:
		return m.updateBatchCycleMode(msg)
	case modeBatchLabel:
		return m.updateBatchLabelMode(msg)
	case modeBatchProject:
		return m.updateBatchProjectMode(msg)
	case modeFocusGoals:
		return m.updateFocusGoalsMode(msg)
	case modeSyncMenu:
		return m.updateSyncMenuMode(msg)
	case modeSyncInit:
		return m.updateSyncInitMode(msg)
	case modeProjectMenu:
		return m.updateProjectMenuMode(msg)
	default:
		if m.detailOpen && (!m.isSplitView() || m.detailFocused) {
			return m.updateDetailBrowseMode(msg)
		}
		return m.updateNormalMode(msg)
	}
}

func (m Model) reviewPendingIDs() []int64 {
	ids := make([]int64, len(m.reviewPending))
	for i, item := range m.reviewPending {
		ids[i] = item.Task.ID
	}
	return ids
}

func (m Model) reviewTargetIDs() []int64 {
	if len(m.reviewPending) == 0 {
		return nil
	}
	if len(m.reviewSelectedIDs) > 0 {
		ids := make([]int64, 0, len(m.reviewSelectedIDs))
		for _, item := range m.reviewPending {
			if m.reviewSelectedIDs[item.Task.ID] {
				ids = append(ids, item.Task.ID)
			}
		}
		if len(ids) > 0 {
			return ids
		}
	}
	idx := m.reviewCursor
	if idx < 0 {
		idx = 0
	}
	if idx >= len(m.reviewPending) {
		idx = len(m.reviewPending) - 1
	}
	return []int64{m.reviewPending[idx].Task.ID}
}

func (m Model) updateDailyReviewMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Palette):
		cmd := m.openPalette()
		m.syncWidgets()
		return m, cmd
	case key.Matches(msg, m.keys.DailyReview):
		m.reviewOpen = false
		m.reviewReport = nil
		m.reviewPending = nil
		clearIDSet(m.reviewSelectedIDs)
		m.reviewCursor = 0
		m.syncWidgets()
		return m, nil
	case key.Matches(msg, m.keys.Clear):
		if len(m.reviewSelectedIDs) > 0 {
			clearIDSet(m.reviewSelectedIDs)
			m.syncReviewViewport(false)
			return m, nil
		}
		m.reviewOpen = false
		m.reviewReport = nil
		m.reviewPending = nil
		m.reviewCursor = 0
		m.syncWidgets()
		return m, nil
	case key.Matches(msg, m.keys.Down):
		if len(m.reviewPending) > 0 {
			if m.reviewCursor < len(m.reviewPending)-1 {
				m.reviewCursor++
			}
			m.syncReviewViewport(true)
		} else {
			m.reviewViewport.ScrollDown(1)
		}
		return m, nil
	case key.Matches(msg, m.keys.Up):
		if len(m.reviewPending) > 0 {
			if m.reviewCursor > 0 {
				m.reviewCursor--
			}
			m.syncReviewViewport(true)
		} else {
			m.reviewViewport.ScrollUp(1)
		}
		return m, nil
	case key.Matches(msg, m.keys.PageDown):
		m.reviewViewport.HalfPageDown()
		return m, nil
	case key.Matches(msg, m.keys.PageUp):
		m.reviewViewport.HalfPageUp()
		return m, nil
	case key.Matches(msg, m.keys.Top):
		m.reviewViewport.GotoTop()
		return m, nil
	case key.Matches(msg, m.keys.Bottom):
		m.reviewViewport.GotoBottom()
		return m, nil
	case key.Matches(msg, m.keys.SelectToggle):
		if len(m.reviewPending) > 0 && m.reviewCursor < len(m.reviewPending) {
			toggleIDInSet(&m.reviewSelectedIDs, m.reviewPending[m.reviewCursor].Task.ID)
			m.syncReviewViewport(false)
		}
		return m, nil
	case key.Matches(msg, m.keys.SelectAll):
		toggleAllIDsInSet(&m.reviewSelectedIDs, m.reviewPendingIDs())
		m.syncReviewViewport(false)
		return m, nil
	}

	switch msg.String() {
	case " ", "enter", "a":
		for _, id := range m.reviewTargetIDs() {
			m.reviewActions[id] = m.ReviewAction(id).Next()
		}
		m.syncReviewViewport(true)
		return m, nil
	case "d":
		ids := m.reviewTargetIDs()
		for _, id := range ids {
			m.reviewActions[id] = service.ActionDone
		}
		if len(m.reviewSelectedIDs) > 0 {
			clearIDSet(m.reviewSelectedIDs)
			m.setFeedback(fmt.Sprintf("%d tarea(s) → done", len(ids)), false)
		}
		m.syncReviewViewport(true)
		return m, nil
	case "b":
		ids := m.reviewTargetIDs()
		for _, id := range ids {
			m.reviewActions[id] = service.ActionBacklog
		}
		if len(m.reviewSelectedIDs) > 0 {
			clearIDSet(m.reviewSelectedIDs)
			m.setFeedback(fmt.Sprintf("%d tarea(s) → backlog", len(ids)), false)
		}
		m.syncReviewViewport(true)
		return m, nil
	case "c", "C":
		cmd := m.closeDayCmd()
		m.reviewOpen = false
		m.reviewReport = nil
		m.reviewPending = nil
		clearIDSet(m.reviewSelectedIDs)
		m.reviewCursor = 0
		m.syncWidgets()
		return m, cmd
	}

	return m, nil
}

func (m Model) updateNewTaskMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.newTaskInput.Reset()
		m.newTaskInput.Blur()
		m.syncWidgets()
		return m, nil

	case tea.KeyEnter:
		raw := strings.TrimSpace(m.newTaskInput.Value())
		if raw == "" {
			m.setFeedback("El título no puede estar vacío", true)
			m.syncWidgets()
			return m, nil
		}
		input := m.parseQuickTaskInput(raw)
		if input.Title == "" {
			m.setFeedback("El título no puede estar vacío", true)
			m.syncWidgets()
			return m, nil
		}
		m.mode = modeNormal
		m.newTaskInput.Reset()
		m.newTaskInput.Blur()
		m.syncWidgets()
		return m, m.createTaskCmd(input)
	}

	var cmd tea.Cmd
	m.newTaskInput, cmd = m.newTaskInput.Update(msg)
	return m, cmd
}

func (m *Model) startNewCycleForm() {
	m.mode = modeNewCycle
	m.cycleFieldIdx = 0
	today := m.currentTime().UTC()
	today = time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, time.UTC)
	m.cycleNameInput.SetValue("")
	m.cycleNameInput.CursorEnd()
	m.cycleStartInput.SetValue(today.Format(time.DateOnly))
	m.cycleStartInput.CursorEnd()
	m.cycleEndInput.SetValue(today.AddDate(0, 0, 14).Format(time.DateOnly))
	m.cycleEndInput.CursorEnd()
	m.cycleActivate = true
	m.cycleCloseActive = m.activeCycle != nil
	m.focusNewCycleField(0)
}

func (m *Model) focusNewCycleField(idx int) {
	m.cycleFieldIdx = idx
	if idx == 0 {
		m.cycleNameInput.Focus()
	} else {
		m.cycleNameInput.Blur()
	}
	if idx == 1 {
		m.cycleStartInput.Focus()
	} else {
		m.cycleStartInput.Blur()
	}
	if idx == 2 {
		m.cycleEndInput.Focus()
	} else {
		m.cycleEndInput.Blur()
	}
}

func (m Model) cycleFieldCount() int {
	if m.activeCycle != nil {
		return 5
	}
	return 4
}

func (m Model) updateNewCycleMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	fieldCount := m.cycleFieldCount()
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusNewCycleField(-1)
		m.syncWidgets()
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		m.focusNewCycleField((m.cycleFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		m.focusNewCycleField((m.cycleFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyLeft, tea.KeyRight, tea.KeySpace:
		switch m.cycleFieldIdx {
		case 3:
			m.cycleActivate = !m.cycleActivate
			m.syncWidgets()
			return m, nil
		case 4:
			if m.activeCycle != nil {
				m.cycleCloseActive = !m.cycleCloseActive
			}
			m.syncWidgets()
			return m, nil
		}

	case tea.KeyEnter:
		name := strings.TrimSpace(m.cycleNameInput.Value())
		if name == "" {
			m.setFeedback("El nombre del ciclo no puede estar vacío", true)
			m.syncWidgets()
			return m, nil
		}
		start, err := parseCycleDate(m.cycleStartInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		end, err := parseCycleDate(m.cycleEndInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if !start.IsZero() && !end.IsZero() && end.Before(start) {
			m.setFeedback("La fecha de fin no puede ser anterior al inicio", true)
			m.syncWidgets()
			return m, nil
		}
		if m.cycleActivate && m.activeCycle != nil && !m.cycleCloseActive {
			m.setFeedback("Ya hay un ciclo activo: activa 'Cerrar ciclo activo' o desactiva 'Activar'", true)
			m.syncWidgets()
			return m, nil
		}
		activate := m.cycleActivate
		closeActive := m.cycleCloseActive && m.activeCycle != nil
		m.mode = modeNormal
		m.focusNewCycleField(-1)
		m.syncWidgets()
		return m, m.createCycleCmd(name, start, end, activate, closeActive)
	}

	if m.cycleFieldIdx >= 0 && m.cycleFieldIdx <= 2 {
		var cmd tea.Cmd
		switch m.cycleFieldIdx {
		case 0:
			m.cycleNameInput, cmd = m.cycleNameInput.Update(msg)
		case 1:
			m.cycleStartInput, cmd = m.cycleStartInput.Update(msg)
		case 2:
			m.cycleEndInput, cmd = m.cycleEndInput.Update(msg)
		}
		return m, cmd
	}
	return m, nil
}

func parseCycleDate(raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, nil
	}
	t, err := time.Parse(time.DateOnly, trimmed)
	if err != nil {
		return time.Time{}, fmt.Errorf("fecha inválida %q (formato YYYY-MM-DD)", trimmed)
	}
	return t, nil
}

func (m Model) createCycleCmd(name string, start, end time.Time, activate, closeActive bool) tea.Cmd {
	return func() tea.Msg {
		if m.cycleSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("cycle service not configured")}
		}
		var activeID int64
		if ac, err := m.cycleSvc.GetActive(m.ctx); err == nil {
			activeID = ac.ID
		}
		if activate && activeID > 0 && !closeActive {
			return dataLoadedMsg{err: domain.ErrActiveCycleExists}
		}
		created, err := m.cycleSvc.Create(m.ctx, service.CreateCycleInput{
			Name:      name,
			StartDate: start,
			EndDate:   end,
		})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		feedback := fmt.Sprintf("Ciclo creado: %s (%s..%s)", created.Name, created.StartDate.Format(time.DateOnly), created.EndDate.Format(time.DateOnly))
		if closeActive && activeID > 0 && activeID != created.ID {
			nextID := created.ID
			outcome, err := m.cycleSvc.Close(m.ctx, activeID, &nextID)
			if err != nil {
				return dataLoadedMsg{err: err}
			}
			feedback += fmt.Sprintf(" · ciclo #%d cerrado (%d tareas migradas)", activeID, outcome.MigratedTasks)
		}
		if activate {
			if _, err := m.cycleSvc.Activate(m.ctx, created.ID); err != nil {
				return dataLoadedMsg{err: err}
			}
			feedback += " · activado"
		}
		return m.loadDataCmd(0, feedback)()
	}
}

func (m *Model) startNewProjectForm() {
	m.mode = modeNewProject
	m.projectFieldIdx = 0
	m.projectKeyInput.SetValue("")
	m.projectKeyInput.CursorEnd()
	m.projectNameInput.SetValue("")
	m.projectNameInput.CursorEnd()
	m.focusNewProjectField(0)
}

func (m *Model) focusNewProjectField(idx int) {
	m.projectFieldIdx = idx
	if idx == 0 {
		m.projectKeyInput.Focus()
	} else {
		m.projectKeyInput.Blur()
	}
	if idx == 1 {
		m.projectNameInput.Focus()
	} else {
		m.projectNameInput.Blur()
	}
}

func (m Model) updateNewProjectMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 2
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusNewProjectField(-1)
		m.syncWidgets()
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		m.focusNewProjectField((m.projectFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		m.focusNewProjectField((m.projectFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyEnter:
		key := domain.NormalizeProjectKey(m.projectKeyInput.Value())
		if key == "" {
			m.setFeedback("La clave del proyecto no puede estar vacía", true)
			m.syncWidgets()
			return m, nil
		}
		if len(key) < 2 || len(key) > 8 || key[0] < 'A' || key[0] > 'Z' {
			m.setFeedback("Clave inválida: 2-8 caracteres, empieza con letra (A-Z, 0-9)", true)
			m.syncWidgets()
			return m, nil
		}
		name := strings.TrimSpace(m.projectNameInput.Value())
		if name == "" {
			m.setFeedback("El nombre del proyecto no puede estar vacío", true)
			m.syncWidgets()
			return m, nil
		}
		m.mode = modeNormal
		m.focusNewProjectField(-1)
		m.syncWidgets()
		return m, m.createProjectCmd(key, name)
	}

	if m.projectFieldIdx >= 0 && m.projectFieldIdx <= 1 {
		var cmd tea.Cmd
		if m.projectFieldIdx == 0 {
			m.projectKeyInput, cmd = m.projectKeyInput.Update(msg)
		} else {
			m.projectNameInput, cmd = m.projectNameInput.Update(msg)
		}
		return m, cmd
	}
	return m, nil
}

func (m Model) createProjectCmd(key, name string) tea.Cmd {
	return func() tea.Msg {
		if m.projectSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("project service not configured")}
		}
		project, err := m.projectSvc.Create(m.ctx, key, name)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Proyecto creado: %s (%s)", project.Key, project.Name))()
	}
}

func (m Model) deletableEmptyProjects() []domain.Project {
	taskCounts := make(map[int64]int, len(m.projects))
	for _, t := range m.allTasks {
		taskCounts[t.ProjectID]++
	}
	var out []domain.Project
	for _, p := range m.projects {
		if p.Key == domain.DefaultProjectKey {
			continue
		}
		if taskCounts[p.ID] == 0 {
			out = append(out, p)
		}
	}
	return out
}

func (m *Model) startDeleteProjectMode() {
	m.closeViewOverlays()
	candidates := m.deletableEmptyProjects()
	if len(candidates) == 0 {
		m.setFeedback("No hay proyectos vacíos para eliminar (INBOX no se puede borrar)", false)
		return
	}
	m.mode = modeDeleteProject
	m.deleteProjectIdx = 0
	for i, p := range candidates {
		if strings.EqualFold(p.Key, m.selectedProjectKey) {
			m.deleteProjectIdx = i
			break
		}
	}
}

func (m Model) updateDeleteProjectMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	candidates := m.deletableEmptyProjects()
	if len(candidates) == 0 {
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	}
	if m.deleteProjectIdx >= len(candidates) {
		m.deleteProjectIdx = 0
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyUp, tea.KeyShiftTab:
		m.deleteProjectIdx = (m.deleteProjectIdx + len(candidates) - 1) % len(candidates)
		return m, nil
	case tea.KeyRight, tea.KeyDown, tea.KeyTab, tea.KeySpace:
		m.deleteProjectIdx = (m.deleteProjectIdx + 1) % len(candidates)
		return m, nil
	case tea.KeyEnter:
		return m.applyDeleteProject(candidates[m.deleteProjectIdx])
	}
	switch msg.String() {
	case "h", "k":
		m.deleteProjectIdx = (m.deleteProjectIdx + len(candidates) - 1) % len(candidates)
	case "l", "j":
		m.deleteProjectIdx = (m.deleteProjectIdx + 1) % len(candidates)
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		idx := int(msg.String()[0] - '1')
		if idx >= 0 && idx < len(candidates) {
			return m.applyDeleteProject(candidates[idx])
		}
	}
	return m, nil
}

func (m Model) applyDeleteProject(proj domain.Project) (tea.Model, tea.Cmd) {
	m.mode = modeNormal
	if strings.EqualFold(m.selectedProjectKey, proj.Key) {
		m.selectedProjectKey = ""
	}
	m.syncWidgets()
	return m, m.deleteProjectCmd(proj.Key)
}

func (m Model) deleteProjectCmd(key string) tea.Cmd {
	return func() tea.Msg {
		if m.projectSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("project service not configured")}
		}
		if err := m.projectSvc.Delete(m.ctx, key); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Proyecto eliminado: %s", key))()
	}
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
	sameTask := m.detailOpen && m.detailTaskID == task.ID
	m.detailOpen = true
	m.detailFocused = true
	m.detailTaskID = task.ID
	m.detailEntryCursor = 0
	m.detailChecklistCursor = 0
	m.detailNoteCursor = 0
	if !sameTask {
		m.detailEntries = nil
		m.detailChecklist = nil
		m.detailNotes = nil
		m.detailRelations = nil
	}
	m.mode = modeNormal
	m.detailViewport.GotoTop()
	m.syncWidgets()
	return m.loadDetailCmd(task.ID)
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
	if task.DueDate != nil {
		m.editDueInput.SetValue(domain.FormatDueDate(task.DueDate))
	} else {
		m.editDueInput.SetValue("")
	}
	m.editDueInput.CursorEnd()
	m.editRecurInput.SetValue(task.Recurrence)
	m.editRecurInput.CursorEnd()
	m.editLabelPicker.init(m.labels, task.Labels, "filtrar o crear label...")
	m.editLabelPicker.typing = false
	if task.CycleID != nil {
		id := *task.CycleID
		m.editCycleID = &id
	} else {
		m.editCycleID = nil
	}
	m.editStatus = task.Status
	m.editPriority = task.Priority
	m.editProjectID = task.ProjectID
	m.focusEditField(0)
	return nil
}

func (m *Model) focusEditField(idx int) {
	m.editFieldIdx = idx
	m.editTitleInput.Blur()
	m.editDescInput.Blur()
	m.editEstInput.Blur()
	m.editDueInput.Blur()
	m.editRecurInput.Blur()
	if idx != 5 {
		m.editLabelPicker.typing = false
		m.editLabelPicker.input.Blur()
	}
	switch idx {
	case 0:
		m.editTitleInput.Focus()
	case 1:
		m.editDescInput.Focus()
	case 2:
		m.editEstInput.Focus()
	case 3:
		m.editDueInput.Focus()
	case 4:
		m.editRecurInput.Focus()
	case 5:
		m.editLabelPicker.clampCursor()
	}
}

func (m Model) updateEditTaskMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.editFieldIdx == 5 {
		if m.editLabelPicker.typing {
			switch msg.Type {
			case tea.KeyEsc:
				m.editLabelPicker.typing = false
				m.editLabelPicker.input.SetValue("")
				m.editLabelPicker.input.Blur()
				m.editLabelPicker.clampCursor()
				m.syncDetailViewport(true)
				return m, nil
			case tea.KeyTab:
				m.focusEditField(6)
				m.syncDetailViewport(true)
				return m, nil
			case tea.KeyShiftTab:
				m.focusEditField(4)
				m.syncDetailViewport(true)
				return m, nil
			case tea.KeyUp:
				m.editLabelPicker.move(-1)
				m.syncDetailViewport(true)
				return m, nil
			case tea.KeyDown:
				m.editLabelPicker.move(1)
				m.syncDetailViewport(true)
				return m, nil
			case tea.KeyEnter:
				m.editLabelPicker.addFromInput()
				m.editLabelPicker.typing = false
				m.editLabelPicker.input.Blur()
				m.syncDetailViewport(true)
				return m, nil
			}
			var cmd tea.Cmd
			m.editLabelPicker.input, cmd = m.editLabelPicker.input.Update(msg)
			m.editLabelPicker.clampCursor()
			m.syncDetailViewport(true)
			return m, cmd
		}

		switch msg.Type {
		case tea.KeyLeft:
			m.editLabelPicker.move(-1)
			m.syncDetailViewport(true)
			return m, nil
		case tea.KeyRight:
			m.editLabelPicker.move(1)
			m.syncDetailViewport(true)
			return m, nil
		case tea.KeySpace:
			m.editLabelPicker.toggleCurrent()
			m.syncDetailViewport(true)
			return m, nil
		}
		switch msg.String() {
		case "j", "l":
			m.editLabelPicker.move(1)
			m.syncDetailViewport(true)
			return m, nil
		case "k", "h":
			m.editLabelPicker.move(-1)
			m.syncDetailViewport(true)
			return m, nil
		case "/", "+", "n":
			m.editLabelPicker.typing = true
			cmd := m.editLabelPicker.input.Focus()
			m.syncDetailViewport(true)
			return m, cmd
		}
	}

	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusEditField(-1)
		m.syncDetailViewport(true)
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		next := (m.editFieldIdx + 1) % 10
		m.focusEditField(next)
		m.syncDetailViewport(true)
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		prev := (m.editFieldIdx + 9) % 10
		m.focusEditField(prev)
		m.syncDetailViewport(true)
		return m, nil

	case tea.KeyLeft:
		switch m.editFieldIdx {
		case 6:
			m.editCycleID = m.cycleCycleSelection(m.editCycleID, -1)
			m.syncDetailViewport(true)
			return m, nil
		case 7:
			m.editStatus = cycleTaskStatus(m.editStatus, -1)
			m.syncDetailViewport(true)
			return m, nil
		case 8:
			m.editPriority = cycleTaskPriority(m.editPriority, -1)
			m.syncDetailViewport(true)
			return m, nil
		case 9:
			m.editProjectID = m.cycleProjectSelection(m.editProjectID, -1)
			m.syncDetailViewport(true)
			return m, nil
		}

	case tea.KeyRight, tea.KeySpace:
		switch m.editFieldIdx {
		case 6:
			m.editCycleID = m.cycleCycleSelection(m.editCycleID, 1)
			m.syncDetailViewport(true)
			return m, nil
		case 7:
			m.editStatus = cycleTaskStatus(m.editStatus, 1)
			m.syncDetailViewport(true)
			return m, nil
		case 8:
			m.editPriority = cycleTaskPriority(m.editPriority, 1)
			m.syncDetailViewport(true)
			return m, nil
		case 9:
			m.editProjectID = m.cycleProjectSelection(m.editProjectID, 1)
			m.syncDetailViewport(true)
			return m, nil
		}

	case tea.KeyEnter:
		task, ok := m.DetailTask()
		if !ok {
			m.mode = modeNormal
			m.syncDetailViewport(false)
			return m, nil
		}
		title := strings.TrimSpace(m.editTitleInput.Value())
		if title == "" {
			m.setFeedback("El título no puede estar vacío", true)
			m.syncDetailViewport(true)
			return m, nil
		}
		estMinutes, err := parseEstimateInput(m.editEstInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncDetailViewport(true)
			return m, nil
		}
		dueDate, err := domain.ParseDueDate(m.editDueInput.Value(), m.now, m.location)
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncDetailViewport(true)
			return m, nil
		}
		recurrence, err := domain.ParseRecurrence(m.editRecurInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncDetailViewport(true)
			return m, nil
		}
		labels := m.editLabelPicker.selectedList()
		desc := strings.TrimSpace(m.editDescInput.Value())
		var cycleID *int64
		if m.editCycleID != nil {
			id := *m.editCycleID
			cycleID = &id
		}
		nextStatus := m.editStatus
		nextPriority := m.editPriority
		targetProjKey := ""
		if m.editProjectID != 0 && m.editProjectID != task.ProjectID {
			targetProjKey = m.projectKeyByID(m.editProjectID)
		}
		m.mode = modeNormal
		m.focusEditField(-1)
		m.syncDetailViewport(false)
		return m, m.updateTaskCmd(task.Code, title, desc, estMinutes, cycleID, dueDate, recurrence, labels, nextStatus, nextPriority, task.Status, task.Priority, targetProjKey)
	}

	var cmd tea.Cmd
	switch m.editFieldIdx {
	case 0:
		m.editTitleInput, cmd = m.editTitleInput.Update(msg)
	case 1:
		m.editDescInput, cmd = m.editDescInput.Update(msg)
	case 2:
		m.editEstInput, cmd = m.editEstInput.Update(msg)
	case 3:
		m.editDueInput, cmd = m.editDueInput.Update(msg)
	case 4:
		m.editRecurInput, cmd = m.editRecurInput.Update(msg)
	}
	m.syncDetailViewport(true)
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
		m.syncDetailViewport(false)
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
		m.syncDetailViewport(true)
		return m, nil

	case tea.KeyEnter:
		task, ok := m.DetailTask()
		if !ok {
			m.mode = modeNormal
			m.syncDetailViewport(false)
			return m, nil
		}
		durRaw := strings.TrimSpace(m.entryDurInput.Value())
		dur, err := time.ParseDuration(durRaw)
		if err != nil || dur <= 0 {
			m.setFeedback("Duración inválida (ej: 45m, 1h30m)", true)
			m.syncDetailViewport(true)
			return m, nil
		}
		note := strings.TrimSpace(m.entryNoteInput.Value())
		isEdit := m.mode == modeEditEntry
		entryID := m.editingEntryID
		m.mode = modeNormal
		m.entryDurInput.Blur()
		m.entryNoteInput.Blur()
		m.syncDetailViewport(false)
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
	m.syncDetailViewport(true)
	return m, cmd
}

func (m Model) updateConfirmDeleteMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyEsc || strings.EqualFold(msg.String(), "n"):
		m.mode = modeNormal
		m.deletingEntryID = 0
		m.syncDetailViewport(false)
		return m, nil

	case msg.Type == tea.KeyEnter || strings.EqualFold(msg.String(), "y"):
		task, ok := m.DetailTask()
		entryID := m.deletingEntryID
		m.mode = modeNormal
		m.deletingEntryID = 0
		m.syncDetailViewport(false)
		if !ok || entryID <= 0 {
			return m, nil
		}
		return m, m.deleteTimeEntryCmd(entryID, task.ID)
	}
	return m, nil
}

func (m Model) updateAddChecklistMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.checklistInput.Blur()
		m.syncDetailViewport(false)
		return m, nil

	case tea.KeyEnter:
		title := strings.TrimSpace(m.checklistInput.Value())
		if title == "" {
			m.setFeedback("El texto del paso no puede estar vacío", true)
			m.syncDetailViewport(true)
			return m, nil
		}
		task, ok := m.DetailTask()
		if !ok || m.checklistSvc == nil {
			m.mode = modeNormal
			m.checklistInput.Blur()
			return m, nil
		}
		m.mode = modeNormal
		m.checklistInput.Blur()
		m.detailSection = detailSecChecklist
		m.detailChecklistCursor = len(m.detailChecklist)
		m.syncDetailViewport(true)
		return m, m.addChecklistItemCmd(task.Code, title, task.ID)
	}

	var cmd tea.Cmd
	m.checklistInput, cmd = m.checklistInput.Update(msg)
	m.syncDetailViewport(true)
	return m, cmd
}

func (m Model) updateAddNoteMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.noteInput.Blur()
		m.syncDetailViewport(false)
		return m, nil

	case tea.KeyTab:
		m.noteKindIdx = (m.noteKindIdx + 1) % len(noteKindOrder)
		m.syncDetailViewport(true)
		return m, nil

	case tea.KeyShiftTab:
		m.noteKindIdx = (m.noteKindIdx - 1 + len(noteKindOrder)) % len(noteKindOrder)
		m.syncDetailViewport(true)
		return m, nil

	case tea.KeyEnter:
		body := strings.TrimSpace(m.noteInput.Value())
		if body == "" {
			m.setFeedback("El texto de la nota no puede estar vacío", true)
			m.syncDetailViewport(true)
			return m, nil
		}
		task, ok := m.DetailTask()
		if !ok || m.noteSvc == nil {
			m.mode = modeNormal
			m.noteInput.Blur()
			return m, nil
		}
		kind := noteKindByIndex(m.noteKindIdx)
		m.mode = modeNormal
		m.noteInput.Blur()
		m.detailSection = detailSecNotes
		m.detailNoteCursor = len(m.detailNotes)
		m.syncDetailViewport(true)
		return m, m.addNoteCmd(task.Code, kind, body, task.ID)
	}

	var cmd tea.Cmd
	m.noteInput, cmd = m.noteInput.Update(msg)
	m.syncDetailViewport(true)
	return m, cmd
}

func (m Model) updateConfirmDeleteNoteMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyEsc || strings.EqualFold(msg.String(), "n"):
		m.mode = modeNormal
		m.deletingNoteID = 0
		m.syncDetailViewport(false)
		return m, nil

	case msg.Type == tea.KeyEnter || strings.EqualFold(msg.String(), "y"):
		task, ok := m.DetailTask()
		noteID := m.deletingNoteID
		m.mode = modeNormal
		m.deletingNoteID = 0
		m.syncDetailViewport(false)
		if !ok || noteID <= 0 || m.noteSvc == nil {
			return m, nil
		}
		return m, m.deleteNoteCmd(noteID, task.ID)
	}
	return m, nil
}

func (m *Model) applyDetailLists(entries []domain.TimeEntry, checklist []domain.ChecklistItem, notes []domain.TaskNote) {
	prevChecklistLen := len(m.detailChecklist)
	prevNotesLen := len(m.detailNotes)
	m.detailEntries = entries
	if m.detailEntryCursor >= len(m.detailEntries) {
		m.detailEntryCursor = maxInt(len(m.detailEntries)-1, 0)
	}
	m.detailChecklist = checklist
	if m.detailChecklistCursor >= len(m.detailChecklist) {
		m.detailChecklistCursor = maxInt(len(m.detailChecklist)-1, 0)
	}
	m.detailNotes = notes
	if m.detailNoteCursor >= len(m.detailNotes) {
		m.detailNoteCursor = maxInt(len(m.detailNotes)-1, 0)
	}

	switch {
	case len(m.detailChecklist) == 0 && len(m.detailNotes) == 0:
		m.detailSection = detailSecEntries
	case len(m.detailChecklist) == 0 && m.detailSection == detailSecChecklist:
		if len(m.detailNotes) > 0 {
			m.detailSection = detailSecNotes
		} else {
			m.detailSection = detailSecEntries
		}
	case prevChecklistLen == 0 && len(m.detailChecklist) > 0 && len(m.detailNotes) == 0:
		m.detailSection = detailSecChecklist
		m.detailChecklistCursor = 0
	case prevNotesLen == 0 && len(m.detailNotes) > 0 && len(m.detailChecklist) == 0:
		m.detailSection = detailSecNotes
		m.detailNoteCursor = 0
	}
}

func (m Model) updateConfirmDeleteChecklistMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyEsc || strings.EqualFold(msg.String(), "n"):
		m.mode = modeNormal
		m.deletingChecklistID = 0
		m.syncDetailViewport(false)
		return m, nil

	case msg.Type == tea.KeyEnter || strings.EqualFold(msg.String(), "y"):
		task, ok := m.DetailTask()
		itemID := m.deletingChecklistID
		m.mode = modeNormal
		m.deletingChecklistID = 0
		m.syncDetailViewport(false)
		if !ok || itemID <= 0 || m.checklistSvc == nil {
			return m, nil
		}
		return m, m.deleteChecklistItemCmd(itemID, task.ID)
	}
	return m, nil
}

func (m Model) updateConfirmDeleteTaskMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyEsc || strings.EqualFold(msg.String(), "n"):
		m.mode = modeNormal
		m.deletingTaskID = 0
		m.deletingTaskCode = ""
		m.deletingTaskRefs = nil
		m.syncWidgets()
		return m, nil

	case msg.Type == tea.KeyEnter || strings.EqualFold(msg.String(), "y"):
		taskID := m.deletingTaskID
		code := m.deletingTaskCode
		refs := m.deletingTaskRefs
		m.mode = modeNormal
		m.deletingTaskID = 0
		m.deletingTaskCode = ""
		m.deletingTaskRefs = nil
		if len(refs) > 1 {
			if m.detailOpen && m.selectedTaskIDs[m.detailTaskID] {
				m.detailOpen = false
				m.detailFocused = false
				m.detailTaskID = 0
				m.detailEntries = nil
				m.detailEntryCursor = 0
				m.detailChecklist = nil
				m.detailChecklistCursor = 0
				m.detailNotes = nil
				m.detailNoteCursor = 0
				m.detailRelations = nil
			}
			m.clearTaskSelection()
			m.syncWidgets()
			return m, m.batchDeleteCmd(refs)
		}
		if m.detailOpen && m.detailTaskID == taskID {
			m.detailOpen = false
			m.detailFocused = false
			m.detailTaskID = 0
			m.detailEntries = nil
			m.detailEntryCursor = 0
			m.detailChecklist = nil
			m.detailChecklistCursor = 0
			m.detailNotes = nil
			m.detailNoteCursor = 0
			m.detailRelations = nil
		}
		if taskID != 0 {
			delete(m.selectedTaskIDs, taskID)
		}
		m.syncWidgets()
		if len(refs) == 1 {
			return m, m.deleteTaskCmd(refs[0], taskID)
		}
		if code == "" {
			return m, nil
		}
		return m, m.deleteTaskCmd(code, taskID)
	}
	return m, nil
}

func (m Model) updateDetailBrowseMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	task, ok := m.DetailTask()
	if !ok {
		m.detailOpen = false
		m.detailFocused = false
		m.detailTaskID = 0
		m.detailEntries = nil
		m.detailEntryCursor = 0
		m.detailChecklist = nil
		m.detailChecklistCursor = 0
		m.detailNotes = nil
		m.detailNoteCursor = 0
		m.detailRelations = nil
		m.syncWidgets()
		return m, nil
	}

	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, m.keys.ResumeLast):
		return m, m.resumeLastTimerCmd()

	case key.Matches(msg, m.keys.Palette):
		cmd := m.openPalette()
		m.syncWidgets()
		return m, cmd

	case key.Matches(msg, m.keys.Help):
		m.showFullHelp = !m.showFullHelp
		m.help.ShowAll = m.showFullHelp
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.FocusList):
		if m.isSplitView() {
			m.detailFocused = false
			m.syncWidgets()
			return m, nil
		}

	case key.Matches(msg, m.keys.Clear):
		m.detailOpen = false
		m.detailFocused = false
		m.detailTaskID = 0
		m.detailEntries = nil
		m.detailEntryCursor = 0
		m.detailChecklist = nil
		m.detailChecklistCursor = 0
		m.detailNotes = nil
		m.detailNoteCursor = 0
		m.detailRelations = nil
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.SwitchSection):
		m.detailSection = (m.detailSection + 1) % detailSecCount
		m.syncDetailViewport(true)
		return m, nil

	case key.Matches(msg, m.keys.Down):
		if m.detailSection == detailSecChecklist && len(m.detailChecklist) > 0 {
			if m.detailChecklistCursor < len(m.detailChecklist)-1 {
				m.detailChecklistCursor++
				m.syncDetailViewport(true)
			} else {
				m.detailViewport.ScrollDown(1)
			}
			return m, nil
		}
		if m.detailSection == detailSecNotes && len(m.detailNotes) > 0 {
			if m.detailNoteCursor < len(m.detailNotes)-1 {
				m.detailNoteCursor++
				m.syncDetailViewport(true)
			} else {
				m.detailViewport.ScrollDown(1)
			}
			return m, nil
		}
		if m.detailSection == detailSecEntries && len(m.detailEntries) > 0 && m.detailEntryCursor < len(m.detailEntries)-1 {
			m.detailEntryCursor++
			m.syncDetailViewport(true)
		} else {
			m.detailViewport.ScrollDown(1)
		}
		return m, nil

	case key.Matches(msg, m.keys.Up):
		if m.detailSection == detailSecChecklist && len(m.detailChecklist) > 0 {
			if m.detailChecklistCursor > 0 {
				m.detailChecklistCursor--
				m.syncDetailViewport(true)
			} else {
				m.detailViewport.ScrollUp(1)
			}
			return m, nil
		}
		if m.detailSection == detailSecNotes && len(m.detailNotes) > 0 {
			if m.detailNoteCursor > 0 {
				m.detailNoteCursor--
				m.syncDetailViewport(true)
			} else {
				m.detailViewport.ScrollUp(1)
			}
			return m, nil
		}
		if m.detailSection == detailSecEntries && len(m.detailEntries) > 0 && m.detailEntryCursor > 0 {
			m.detailEntryCursor--
			m.syncDetailViewport(true)
		} else {
			m.detailViewport.ScrollUp(1)
		}
		return m, nil

	case key.Matches(msg, m.keys.PageDown):
		m.detailViewport.HalfPageDown()
		return m, nil

	case key.Matches(msg, m.keys.PageUp):
		m.detailViewport.HalfPageUp()
		return m, nil

	case key.Matches(msg, m.keys.Top):
		m.detailViewport.GotoTop()
		return m, nil

	case key.Matches(msg, m.keys.Bottom):
		m.detailViewport.GotoBottom()
		return m, nil

	case key.Matches(msg, m.keys.EditTask):
		cmd := m.startEditTaskForm(task)
		m.syncDetailViewport(true)
		return m, cmd

	case key.Matches(msg, m.keys.AddChecklist):
		if m.checklistSvc == nil {
			m.setFeedback("Servicio de checklist no disponible", true)
			m.syncWidgets()
			return m, nil
		}
		m.mode = modeAddChecklist
		m.detailSection = detailSecChecklist
		m.checklistInput.SetValue("")
		m.checklistInput.Focus()
		m.syncDetailViewport(true)
		return m, textinput.Blink

	case key.Matches(msg, m.keys.ToggleChecklist):
		if m.checklistSvc == nil || len(m.detailChecklist) == 0 {
			m.setFeedback("Sin pasos de checklist (pulsa 'c' para agregar)", true)
			m.syncWidgets()
			return m, nil
		}
		m.detailSection = detailSecChecklist
		idx := m.detailChecklistCursor
		if idx < 0 || idx >= len(m.detailChecklist) {
			idx = 0
		}
		return m, m.toggleChecklistItemCmd(m.detailChecklist[idx].ID, task.ID)

	case key.Matches(msg, m.keys.AddNote):
		if m.noteSvc == nil {
			m.setFeedback("Servicio de bitácora no disponible", true)
			m.syncWidgets()
			return m, nil
		}
		m.mode = modeAddNote
		m.detailSection = detailSecNotes
		m.noteKindIdx = 0
		m.noteInput.SetValue("")
		m.noteInput.Focus()
		m.syncDetailViewport(true)
		return m, textinput.Blink

	case key.Matches(msg, m.keys.AddEntry):
		m.detailSection = detailSecEntries
		m.startAddEntryForm()
		m.syncDetailViewport(true)
		return m, nil

	case key.Matches(msg, m.keys.EditEntry):
		if len(m.detailEntries) == 0 {
			m.setFeedback("Sin registros para editar (usa 'a' para registrar o 'i' para editar tarea)", true)
			m.syncWidgets()
			return m, nil
		}
		m.detailSection = detailSecEntries
		entryIdx := m.detailEntryCursor
		if entryIdx < 0 || entryIdx >= len(m.detailEntries) {
			entryIdx = 0
		}
		entry := m.detailEntries[entryIdx]
		if entry.IsActive() {
			m.setFeedback("No se puede editar un timer activo; detenlo primero", true)
			m.syncWidgets()
			return m, nil
		}
		m.startEditEntryForm(entry)
		m.syncDetailViewport(true)
		return m, nil

	case key.Matches(msg, m.keys.DeleteEntry):
		if m.detailSection == detailSecChecklist && len(m.detailChecklist) > 0 {
			idx := m.detailChecklistCursor
			if idx < 0 || idx >= len(m.detailChecklist) {
				idx = 0
			}
			m.mode = modeConfirmDeleteChecklist
			m.deletingChecklistID = m.detailChecklist[idx].ID
			m.syncDetailViewport(true)
			return m, nil
		}
		if m.detailSection == detailSecNotes && len(m.detailNotes) > 0 {
			idx := m.detailNoteCursor
			if idx < 0 || idx >= len(m.detailNotes) {
				idx = 0
			}
			m.mode = modeConfirmDeleteNote
			m.deletingNoteID = m.detailNotes[idx].ID
			m.syncDetailViewport(true)
			return m, nil
		}
		if len(m.detailEntries) == 0 {
			m.setFeedback("No hay registros para eliminar", true)
			m.syncWidgets()
			return m, nil
		}
		entryIdx := m.detailEntryCursor
		if entryIdx < 0 || entryIdx >= len(m.detailEntries) {
			entryIdx = 0
		}
		entry := m.detailEntries[entryIdx]
		if entry.IsActive() {
			m.setFeedback("No se puede eliminar un timer activo; detenlo primero", true)
			m.syncWidgets()
			return m, nil
		}
		m.mode = modeConfirmDeleteEntry
		m.deletingEntryID = entry.ID
		m.syncDetailViewport(true)
		return m, nil

	case key.Matches(msg, m.keys.ToggleTimer):
		return m, m.toggleTimerCmd(task)

	case key.Matches(msg, m.keys.TogglePomodoro):
		m.togglePomodoro()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.FocusGoals):
		m.startFocusGoalsForm()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.DailyReview):
		m.reviewOpen = true
		m.reviewViewport.GotoTop()
		m.syncReviewViewport(false)
		return m, m.loadDailyReviewCmd()

	case key.Matches(msg, m.keys.Reports):
		return m, m.openReports("")

	case key.Matches(msg, m.keys.Agenda):
		return m, m.openAgenda("")

	case key.Matches(msg, m.keys.Sync):
		return m.toggleSyncMenu()

	case key.Matches(msg, m.keys.CycleStatus):
		return m, m.cycleStatusCmd(task)

	case key.Matches(msg, m.keys.CyclePriority):
		return m, m.cyclePriorityCmd(task)

	case key.Matches(msg, m.keys.MarkDone):
		return m, m.markDoneCmd(task)

	case key.Matches(msg, m.keys.MoveProject):
		m.clearTaskSelection()
		m.toggleTaskSelection(task.ID)
		m.startMoveProjectMode()
		m.syncWidgets()
		return m, nil
	}

	return m, nil
}

func (m Model) updateNormalMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit

	case key.Matches(msg, m.keys.ResumeLast):
		return m, m.resumeLastTimerCmd()

	case key.Matches(msg, m.keys.Palette):
		cmd := m.openPalette()
		m.syncWidgets()
		return m, cmd

	case key.Matches(msg, m.keys.Help):
		m.showFullHelp = !m.showFullHelp
		m.help.ShowAll = m.showFullHelp
		m.adjustScroll()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.Clear):
		if m.pomodoroAlert != "" {
			m.pomodoroAlert = ""
			m.syncWidgets()
		} else if len(m.selectedTaskIDs) > 0 {
			m.clearTaskSelection()
			m.syncWidgets()
		} else if m.matrixFilter != MatrixAll {
			m.matrixFilter = MatrixAll
			m.applyFilter(0)
			m.setFeedback("Filtro de matriz limpiado", false)
		} else if m.searchQuery != "" {
			m.searchQuery = ""
			m.searchInput.Reset()
			m.applyFilter(0)
		} else if m.showFullHelp {
			m.showFullHelp = false
			m.help.ShowAll = false
			m.adjustScroll()
			m.syncWidgets()
		} else if m.detailOpen {
			m.detailOpen = false
			m.detailFocused = false
			m.detailTaskID = 0
			m.detailEntries = nil
			m.detailEntryCursor = 0
			m.detailChecklist = nil
			m.detailChecklistCursor = 0
			m.detailNotes = nil
			m.detailNoteCursor = 0
			m.detailRelations = nil
			m.syncWidgets()
		}
		return m, nil

	case key.Matches(msg, m.keys.FocusDetail):
		if m.isSplitView() {
			m.detailFocused = true
			if sel, ok := m.SelectedTask(); ok && sel.ID != m.detailTaskID {
				return m, m.openDetail(sel)
			}
			m.syncWidgets()
			return m, nil
		}

	case key.Matches(msg, m.keys.TogglePomodoro):
		m.togglePomodoro()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.FocusGoals):
		m.startFocusGoalsForm()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.DailyReview):
		return m, m.toggleDailyReviewView()

	case key.Matches(msg, m.keys.Reports):
		return m, m.toggleReportsView()

	case key.Matches(msg, m.keys.Agenda):
		return m, m.toggleAgendaView()

	case key.Matches(msg, m.keys.Eisenhower):
		m.openEisenhower()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.OpenDetail):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.openDetail(task)

	case key.Matches(msg, m.keys.ProjectMenu):
		return m.openProjectMenu()

	case key.Matches(msg, m.keys.FilterCycle):
		m.markUserNav()
		m.toggleCycleFilter()
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.Down):
		if len(m.filteredTasks) > 0 && m.cursor < len(m.filteredTasks)-1 {
			m.markUserNav()
			m.cursor++
			m.adjustScroll()
			return m, m.syncSplitPreviewAfterMove()
		}
		return m, nil

	case key.Matches(msg, m.keys.Up):
		if len(m.filteredTasks) > 0 && m.cursor > 0 {
			m.markUserNav()
			m.cursor--
			m.adjustScroll()
			return m, m.syncSplitPreviewAfterMove()
		}
		return m, nil

	case key.Matches(msg, m.keys.PageDown):
		if len(m.filteredTasks) > 0 {
			m.markUserNav()
			m.cursor += m.visibleTaskRows()
			if m.cursor >= len(m.filteredTasks) {
				m.cursor = len(m.filteredTasks) - 1
			}
			m.adjustScroll()
			return m, m.syncSplitPreviewAfterMove()
		}
		return m, nil

	case key.Matches(msg, m.keys.PageUp):
		if len(m.filteredTasks) > 0 {
			m.markUserNav()
			m.cursor -= m.visibleTaskRows()
			if m.cursor < 0 {
				m.cursor = 0
			}
			m.adjustScroll()
			return m, m.syncSplitPreviewAfterMove()
		}
		return m, nil

	case key.Matches(msg, m.keys.Top):
		if len(m.filteredTasks) > 0 {
			m.markUserNav()
			m.cursor = 0
			m.adjustScroll()
			return m, m.syncSplitPreviewAfterMove()
		}
		return m, nil

	case key.Matches(msg, m.keys.Bottom):
		if len(m.filteredTasks) > 0 {
			m.markUserNav()
			m.cursor = len(m.filteredTasks) - 1
			m.adjustScroll()
			return m, m.syncSplitPreviewAfterMove()
		}
		return m, nil

	case key.Matches(msg, m.keys.FilterActive):
		m.markUserNav()
		m.filterMode = FilterActive
		m.applyFilter(0)
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.FilterAll):
		m.markUserNav()
		m.filterMode = FilterAll
		m.applyFilter(0)
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.FilterBacklog):
		m.markUserNav()
		m.filterMode = FilterBacklog
		m.applyFilter(0)
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.CycleFilter):
		m.markUserNav()
		m.filterMode = m.filterMode.Next()
		m.applyFilter(0)
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.DueFilter):
		m.markUserNav()
		m.cycleDueFilter()
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.LabelFilter):
		m.markUserNav()
		m.cycleLabelFilter()
		m.applyFilter(0)
		m.syncWidgets()
		return m, m.syncSplitPreviewAfterMove()

	case key.Matches(msg, m.keys.Search):
		m.mode = modeSearch
		m.searchInput.SetValue(m.searchQuery)
		m.searchInput.CursorEnd()
		cmd := m.searchInput.Focus()
		m.syncWidgets()
		return m, cmd

	case key.Matches(msg, m.keys.NewTask):
		m.mode = modeNewTask
		m.newTaskInput.Reset()
		cmd := m.newTaskInput.Focus()
		m.syncWidgets()
		return m, cmd

	case key.Matches(msg, m.keys.NewCycle):
		m.startNewCycleForm()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.NewProject):
		m.startNewProjectForm()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.Sync):
		return m.toggleSyncMenu()

	case key.Matches(msg, m.keys.DeleteTask):
		if len(m.selectedTaskIDs) > 0 {
			refs := m.selectedTaskRefs()
			m.mode = modeConfirmDeleteTask
			m.deletingTaskRefs = refs
			if len(refs) == 1 {
				m.deletingTaskCode = refs[0]
			} else {
				m.deletingTaskCode = ""
			}
			m.deletingTaskID = 0
			m.syncWidgets()
			return m, nil
		}
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		m.mode = modeConfirmDeleteTask
		m.deletingTaskID = task.ID
		m.deletingTaskCode = task.Code
		m.deletingTaskRefs = nil
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.SelectToggle):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		m.toggleTaskSelection(task.ID)
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.SelectAll):
		m.toggleSelectAllFiltered()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.BatchCycle):
		if len(m.selectedTaskIDs) > 0 {
			m.startBatchCycleMode()
			m.syncWidgets()
		}
		return m, nil

	case key.Matches(msg, m.keys.BatchLabel):
		if len(m.selectedTaskIDs) > 0 {
			cmd := m.startBatchLabelMode()
			m.syncWidgets()
			return m, cmd
		}
		return m, nil

	case key.Matches(msg, m.keys.MoveProject):
		m.startMoveProjectMode()
		m.syncWidgets()
		return m, nil

	case key.Matches(msg, m.keys.ToggleTimer):
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.toggleTimerCmd(task)

	case key.Matches(msg, m.keys.CycleStatus):
		if len(m.selectedTaskIDs) > 0 {
			m.startBatchStatusMode()
			m.syncWidgets()
			return m, nil
		}
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.cycleStatusCmd(task)

	case key.Matches(msg, m.keys.CyclePriority):
		if len(m.selectedTaskIDs) > 0 {
			m.startBatchPriorityMode()
			m.syncWidgets()
			return m, nil
		}
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.cyclePriorityCmd(task)

	case key.Matches(msg, m.keys.MarkDone):
		if len(m.selectedTaskIDs) > 0 {
			refs := m.selectedTaskRefs()
			m.clearTaskSelection()
			m.syncWidgets()
			doneSt := domain.StatusDone
			return m, m.batchUpdateCmd(service.BatchUpdateInput{Refs: refs, Status: &doneSt}, fmt.Sprintf("%d tarea(s) completada(s)", len(refs)))
		}
		task, ok := m.SelectedTask()
		if !ok {
			return m, nil
		}
		return m, m.markDoneCmd(task)
	}

	return m, nil
}

func (m *Model) cycleLabelFilter() {
	if len(m.labels) == 0 {
		m.labelFilter = ""
		m.setFeedback("No hay labels; crea una con 'label:nombre' o desde la CLI", true)
		return
	}
	if m.labelFilter == "" {
		m.labelFilter = m.labels[0].Name
	} else {
		nextIdx := -1
		for i, label := range m.labels {
			if label.Name == m.labelFilter {
				if i+1 < len(m.labels) {
					nextIdx = i + 1
				}
				break
			}
		}
		if nextIdx >= 0 {
			m.labelFilter = m.labels[nextIdx].Name
		} else {
			m.labelFilter = ""
		}
	}
	if m.labelFilter == "" {
		m.setFeedback("Label: todos", false)
	} else {
		m.setFeedback("Label: "+m.labelFilter, false)
	}
}

func (m *Model) closeViewOverlays() {
	m.reviewOpen = false
	m.reportOpen = false
	m.agendaOpen = false
	clearIDSet(m.reviewSelectedIDs)
	clearIDSet(m.agendaSelectedIDs)
}

func (m *Model) toggleAgendaView() tea.Cmd {
	if m.agendaOpen {
		m.agendaOpen = false
		clearIDSet(m.agendaSelectedIDs)
		m.syncWidgets()
		return nil
	}
	m.closeViewOverlays()
	return m.openAgenda("")
}

func (m *Model) toggleDailyReviewView() tea.Cmd {
	if m.reviewOpen {
		m.reviewOpen = false
		clearIDSet(m.reviewSelectedIDs)
		m.syncWidgets()
		return nil
	}
	m.closeViewOverlays()
	m.reviewOpen = true
	m.reviewViewport.GotoTop()
	m.syncReviewViewport(false)
	return m.loadDailyReviewCmd()
}

func (m *Model) toggleReportsView() tea.Cmd {
	if m.reportOpen {
		m.reportOpen = false
		m.syncWidgets()
		return nil
	}
	m.closeViewOverlays()
	return m.openReports("")
}

func (m *Model) toggleCycleFilter() {
	if m.activeCycle == nil {
		m.filterActiveCycle = false
		m.setFeedback("No hay ciclo activo", true)
		m.syncWidgets()
		return
	}
	m.filterActiveCycle = !m.filterActiveCycle
	m.applyFilter(0)
	if m.filterActiveCycle {
		m.setFeedback("Filtro ciclo activo: "+m.activeCycle.Name, false)
	} else {
		m.setFeedback("Mostrando todos los ciclos", false)
	}
	m.syncWidgets()
}

func (m *Model) cycleDueFilter() {
	m.dueFilter = m.dueFilter.Next()
	m.applyFilter(0)
	if m.dueFilter == domain.DueAny {
		m.setFeedback("Filtro de fechas: todas", false)
	} else {
		m.setFeedback("Filtro de fechas: "+m.dueFilter.String(), false)
	}
	m.syncWidgets()
}

func (m *Model) toggleOverdueFilter() {
	if m.dueFilter == domain.DueOverdue {
		m.dueFilter = domain.DueAny
		m.setFeedback("Filtro de fechas: todas", false)
	} else {
		m.dueFilter = domain.DueOverdue
		m.setFeedback("Filtro de fechas: "+m.dueFilter.String(), false)
	}
	m.applyFilter(0)
	m.syncWidgets()
}

func (m *Model) cycleProjectFilterStep(step int) {
	if len(m.projects) == 0 {
		m.selectedProjectKey = ""
		return
	}
	curIdx := -1 // -1 represents ALL
	for i, p := range m.projects {
		if p.Key == m.selectedProjectKey {
			curIdx = i
			break
		}
	}
	// Total states: len(m.projects) + 1 (ALL sits at index len(m.projects) / -1).
	n := len(m.projects) + 1
	pos := curIdx
	if pos < 0 {
		pos = n - 1
	}
	if step < 0 {
		pos = (pos - 1 + n) % n
	} else {
		pos = (pos + 1) % n
	}
	if pos == n-1 {
		m.selectedProjectKey = ""
	} else {
		m.selectedProjectKey = m.projects[pos].Key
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

func (m *Model) syncSplitPreviewAfterMove() tea.Cmd {
	if !m.isSplitView() || m.detailFocused {
		return nil
	}
	sel, ok := m.SelectedTask()
	if !ok {
		if m.detailTaskID != 0 {
			m.detailTaskID = 0
			m.detailEntries = nil
			m.detailChecklist = nil
			m.detailNotes = nil
			m.detailRelations = nil
			m.detailEntryCursor = 0
			m.detailChecklistCursor = 0
			m.detailNoteCursor = 0
			m.syncDetailViewport(false)
		}
		return nil
	}
	if sel.ID == m.detailTaskID {
		return nil
	}
	m.detailTaskID = sel.ID
	m.detailEntries = nil
	m.detailChecklist = nil
	m.detailNotes = nil
	m.detailRelations = nil
	m.detailEntryCursor = 0
	m.detailChecklistCursor = 0
	m.detailNoteCursor = 0
	m.detailViewport.GotoTop()
	m.syncDetailViewport(false)
	return m.loadDetailCmd(sel.ID)
}

func (m Model) resumeLastTimerCmd() tea.Cmd {
	return func() tea.Msg {
		outcome, err := m.timerSvc.ResumeLast(m.ctx)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Timer reanudado en %s: %s", outcome.Task.Code, outcome.Task.Title))()
	}
}

func (m Model) trimTimerCmd(endAt time.Time) tea.Cmd {
	return func() tea.Msg {
		stopped, err := m.timerSvc.TrimActiveTimer(m.ctx, endAt)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		elapsed := stopped.Entry.Duration(time.Time{})
		return m.loadDataCmd(0, fmt.Sprintf("Timer recortado en %s [%s]", stopped.Task.Code, formatHMS(elapsed)))()
	}
}

func (m Model) updateIdlePromptMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.IdleTrim):
		endAt := m.idleSince
		if endAt.IsZero() {
			endAt = m.lastActivity
		}
		m.mode = modeNormal
		m.syncWidgets()
		return m, m.trimTimerCmd(endAt)
	case key.Matches(msg, m.keys.IdleContinue), msg.Type == tea.KeyEsc, msg.Type == tea.KeyEnter, msg.Type == tea.KeyCtrlC:
		m.mode = modeNormal
		m.lastActivity = m.currentTime()
		m.setFeedback("Timer continúa", false)
		m.syncWidgets()
		return m, nil
	}
	return m, nil
}

func (m Model) checkDataVersionCmd() tea.Cmd {
	return func() tea.Msg {
		if m.dataVersion == nil {
			return dataVersionCheckedMsg{}
		}
		ver, err := m.dataVersion(m.ctx)
		return dataVersionCheckedMsg{version: ver, err: err}
	}
}

func (m Model) handleTick(t time.Time) (tea.Model, tea.Cmd) {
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

	feedbackCleared := false
	if m.feedbackTTL > 0 {
		m.feedbackTTL--
		if m.feedbackTTL == 0 {
			m.feedback = ""
			m.feedbackIsErr = false
			feedbackCleared = true
			m.adjustScroll()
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

	if m.activeTimer.Active && m.mode == modeNormal && !m.lastActivity.IsZero() {
		if nextNow.Sub(m.lastActivity) >= m.idleThreshold {
			m.mode = modeIdlePrompt
			m.idleSince = m.lastActivity
		}
	}

	breakAlert := m.checkBreakReminder()

	if m.detailOpen && (feedbackCleared || (m.activeTimer.Active && m.activeTimer.Task != nil && m.activeTimer.Task.ID == m.detailTaskID)) {
		m.syncDetailViewport(false)
	}
	if m.reviewOpen {
		m.syncReviewViewport(false)
	}
	if m.reportOpen {
		m.syncReportViewport()
	}
	if m.agendaOpen && (m.activeTimer.Active || feedbackCleared) {
		m.syncAgendaViewport()
	}

	nextTick := m.scheduleTickCmd()
	var cmds []tea.Cmd
	if nextTick != nil {
		cmds = append(cmds, nextTick)
	}
	if alert != nil {
		cmds = append(cmds, alert)
	}
	if breakAlert != nil {
		cmds = append(cmds, breakAlert)
	}
	if m.dataVersion != nil && !m.dataPollBusy && !m.syncBusy {
		m.dataPollBusy = true
		cmds = append(cmds, m.checkDataVersionCmd())
	}
	if len(cmds) == 0 {
		return m, nil
	}
	if len(cmds) == 1 {
		return m, cmds[0]
	}
	return m, tea.Batch(cmds...)
}

type syncMenuItem struct {
	Title  string
	Hint   string
	Action string
}

const (
	syncMenuActionNow    = "sync-now"
	syncMenuActionPull   = "sync-pull"
	syncMenuActionPush   = "sync-push"
	syncMenuActionStatus = "sync-status"
	syncMenuActionInit   = "sync-init"
)

func (m Model) syncMenuItems() []syncMenuItem {
	if m.syncStatus != nil && m.syncStatus.Configured {
		return []syncMenuItem{
			{Title: "Sincronizar ahora (pull + push)", Hint: "S", Action: syncMenuActionNow},
			{Title: "Pull desde remoto", Hint: "l", Action: syncMenuActionPull},
			{Title: "Push hacia remoto", Hint: "p", Action: syncMenuActionPush},
			{Title: "Actualizar estado (fetch)", Hint: "f", Action: syncMenuActionStatus},
			{Title: "Configurar repositorio Git", Hint: "c", Action: syncMenuActionInit},
		}
	}
	return []syncMenuItem{
		{Title: "Configurar repositorio Git", Hint: "c", Action: syncMenuActionInit},
	}
}

func (m Model) syncHeaderLabel() (string, string) {
	if m.syncBusy {
		return "S Sync ⟳", "S ⟳"
	}
	if m.syncSvc != nil && m.syncStatus != nil && m.syncStatus.Configured && m.syncStatus.Backend == config.BackendGit {
		switch m.syncStatus.Git.State {
		case git.StateSynced:
			return "S Sync ✓", "S ✓"
		case git.StateAhead:
			return "S Sync ↑", "S ↑"
		case git.StateBehind:
			return "S Sync ↓", "S ↓"
		case git.StateDiverged:
			return "S Sync !", "S !"
		}
	}
	return "S Sync", "S Syn"
}

func (m Model) toggleSyncMenu() (Model, tea.Cmd) {
	if m.mode == modeSyncMenu {
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	}
	return m.openSyncMenu()
}

func (m Model) openSyncMenu() (Model, tea.Cmd) {
	if m.syncSvc == nil {
		m.setFeedback("Sync no disponible", true)
		m.syncWidgets()
		return m, nil
	}
	m.closeViewOverlays()
	var cmd tea.Cmd
	if m.syncStatus == nil {
		cmd = m.syncStatusCmd(false, false)
	}
	m.mode = modeSyncMenu
	m.syncMenuCursor = 0
	m.syncWidgets()
	return m, cmd
}

func (m Model) updateSyncMenuMode(msg tea.KeyMsg) (Model, tea.Cmd) {
	items := m.syncMenuItems()
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyUp, tea.KeyShiftTab:
		if len(items) > 0 {
			m.syncMenuCursor = (m.syncMenuCursor + len(items) - 1) % len(items)
		}
		return m, nil
	case tea.KeyDown, tea.KeyTab:
		if len(items) > 0 {
			m.syncMenuCursor = (m.syncMenuCursor + 1) % len(items)
		}
		return m, nil
	case tea.KeyEnter:
		if len(items) > 0 && m.syncMenuCursor >= 0 && m.syncMenuCursor < len(items) {
			return m.execSyncMenuAction(items[m.syncMenuCursor].Action)
		}
		return m, nil
	}

	switch msg.String() {
	case "k":
		if len(items) > 0 {
			m.syncMenuCursor = (m.syncMenuCursor + len(items) - 1) % len(items)
		}
	case "j":
		if len(items) > 0 {
			m.syncMenuCursor = (m.syncMenuCursor + 1) % len(items)
		}
	case "S", "s":
		if m.syncStatus != nil && m.syncStatus.Configured {
			return m.execSyncMenuAction(syncMenuActionNow)
		}
		return m.execSyncMenuAction(syncMenuActionInit)
	case "l":
		if m.syncStatus != nil && m.syncStatus.Configured {
			return m.execSyncMenuAction(syncMenuActionPull)
		}
	case "p":
		if m.syncStatus != nil && m.syncStatus.Configured {
			return m.execSyncMenuAction(syncMenuActionPush)
		}
	case "f":
		if m.syncStatus != nil && m.syncStatus.Configured {
			return m.execSyncMenuAction(syncMenuActionStatus)
		}
	case "c":
		return m.execSyncMenuAction(syncMenuActionInit)
	case "1", "2", "3", "4", "5":
		idx := int(msg.String()[0] - '1')
		if idx >= 0 && idx < len(items) {
			return m.execSyncMenuAction(items[idx].Action)
		}
	}
	return m, nil
}

func (m Model) execSyncMenuAction(action string) (Model, tea.Cmd) {
	switch action {
	case syncMenuActionNow:
		m.mode = modeNormal
		return m.triggerSyncNow()
	case syncMenuActionPull:
		m.mode = modeNormal
		return m.triggerSyncPull()
	case syncMenuActionPush:
		m.mode = modeNormal
		return m.triggerSyncPush()
	case syncMenuActionStatus:
		m.mode = modeNormal
		if m.syncSvc == nil {
			m.setFeedback("Sync no disponible", true)
			m.syncWidgets()
			return m, nil
		}
		m.setFeedback("Consultando estado remoto...", false)
		m.syncWidgets()
		return m, m.syncStatusCmd(true, true)
	case syncMenuActionInit:
		m.startSyncInitForm()
		m.syncWidgets()
		return m, nil
	default:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	}
}

func (m *Model) startSyncInitForm() {
	m.closeViewOverlays()
	m.mode = modeSyncInit
	m.syncFieldIdx = 0
	remote := ""
	branch := config.DefaultBranch
	includeViews := true
	if m.syncStatus != nil {
		if m.syncStatus.Remote != "" && m.syncStatus.Backend == config.BackendGit {
			remote = m.syncStatus.Remote
		}
		if m.syncStatus.Branch != "" {
			branch = m.syncStatus.Branch
		}
		if m.syncStatus.Configured {
			includeViews = m.syncStatus.IncludeViews
		}
	}
	m.syncRemoteInput.SetValue(remote)
	m.syncRemoteInput.CursorEnd()
	m.syncBranchInput.SetValue(branch)
	m.syncBranchInput.CursorEnd()
	m.syncIncludeViews = includeViews
	m.focusSyncInitField(0)
}

func (m *Model) focusSyncInitField(idx int) {
	m.syncFieldIdx = idx
	if idx == 0 {
		m.syncRemoteInput.Focus()
	} else {
		m.syncRemoteInput.Blur()
	}
	if idx == 1 {
		m.syncBranchInput.Focus()
	} else {
		m.syncBranchInput.Blur()
	}
}

func (m Model) updateSyncInitMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 3
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusSyncInitField(-1)
		m.syncWidgets()
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		m.focusSyncInitField((m.syncFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		m.focusSyncInitField((m.syncFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyLeft, tea.KeyRight:
		if m.syncFieldIdx == 2 {
			m.syncIncludeViews = !m.syncIncludeViews
			m.syncWidgets()
			return m, nil
		}

	case tea.KeySpace:
		if m.syncFieldIdx == 2 {
			m.syncIncludeViews = !m.syncIncludeViews
			m.syncWidgets()
			return m, nil
		}

	case tea.KeyEnter:
		if m.syncSvc == nil {
			m.mode = modeNormal
			m.focusSyncInitField(-1)
			m.setFeedback("Sync no disponible", true)
			m.syncWidgets()
			return m, nil
		}
		remote := strings.TrimSpace(m.syncRemoteInput.Value())
		if remote == "" {
			m.setFeedback("La URL del repositorio remoto es obligatoria", true)
			m.syncWidgets()
			return m, nil
		}
		branch := strings.TrimSpace(m.syncBranchInput.Value())
		if branch == "" {
			branch = config.DefaultBranch
		}
		includeViews := m.syncIncludeViews
		m.mode = modeNormal
		m.focusSyncInitField(-1)
		m.syncBusy = true
		m.setFeedback("Conectando repositorio...", false)
		m.syncWidgets()
		return m, m.syncInitCmd(remote, branch, includeViews)
	}

	if m.syncFieldIdx == 0 || m.syncFieldIdx == 1 {
		var cmd tea.Cmd
		if m.syncFieldIdx == 0 {
			m.syncRemoteInput, cmd = m.syncRemoteInput.Update(msg)
		} else {
			m.syncBranchInput, cmd = m.syncBranchInput.Update(msg)
		}
		return m, cmd
	}
	return m, nil
}

func (m Model) triggerSyncNow() (Model, tea.Cmd) {
	return m.triggerSyncOp("sync")
}

func (m Model) triggerSyncPull() (Model, tea.Cmd) {
	return m.triggerSyncOp("pull")
}

func (m Model) triggerSyncPush() (Model, tea.Cmd) {
	return m.triggerSyncOp("push")
}

func (m Model) triggerSyncOp(op string) (Model, tea.Cmd) {
	if m.syncSvc == nil {
		m.setFeedback("Sync no disponible", true)
		m.syncWidgets()
		return m, nil
	}
	if m.syncBusy {
		m.setFeedback("Sincronización en curso...", false)
		m.syncWidgets()
		return m, nil
	}
	if m.syncStatus == nil {
		m.pendingSyncOp = op
		m.setFeedback("Consultando estado de sync...", false)
		m.syncWidgets()
		return m, m.syncStatusCmd(false, false)
	}
	if m.syncStatus == nil || !m.syncStatus.Configured {
		m.startSyncInitForm()
		m.syncWidgets()
		return m, nil
	}

	m.syncBusy = true
	switch op {
	case "pull":
		m.setFeedback("Sync pull en curso...", false)
	case "push":
		m.setFeedback("Sync push en curso...", false)
	default:
		m.setFeedback("Sincronizando...", false)
	}
	m.syncWidgets()
	return m, m.syncOpCmd(op)
}

func (m Model) syncStatusCmd(fetch, notify bool) tea.Cmd {
	return func() tea.Msg {
		if m.syncSvc == nil {
			return nil
		}
		st, err := m.syncSvc.Status(m.ctx, config.Overrides{}, fetch)
		return syncStatusMsg{status: st, err: err, notify: notify}
	}
}

func (m Model) syncInitCmd(remote, branch string, includeViews bool) tea.Cmd {
	return func() tea.Msg {
		if m.syncSvc == nil {
			return syncDoneMsg{err: fmt.Errorf("sync service not configured")}
		}
		res, err := m.syncSvc.Init(m.ctx, service.InitSyncInput{
			Backend:      config.BackendGit,
			Remote:       remote,
			Branch:       branch,
			IncludeViews: &includeViews,
		})
		return syncDoneMsg{result: res, err: err}
	}
}

func (m Model) syncOpCmd(op string) tea.Cmd {
	return func() tea.Msg {
		if m.syncSvc == nil {
			return syncDoneMsg{err: fmt.Errorf("sync service not configured")}
		}
		var (
			res service.SyncResult
			err error
		)
		switch op {
		case "pull":
			res, err = m.syncSvc.Pull(m.ctx, service.SyncOptions{})
		case "push":
			res, err = m.syncSvc.Push(m.ctx, service.SyncOptions{})
		default:
			res, err = m.syncSvc.Sync(m.ctx, service.SyncOptions{})
		}
		return syncDoneMsg{result: res, err: err}
	}
}

func formatSyncStatusFeedback(st service.SyncStatus) string {
	if !st.Configured {
		return "Sync sin configurar (pulsa S para conectar)"
	}
	if st.Backend != config.BackendGit {
		return fmt.Sprintf("Sync (%s): %s", st.Backend, st.Remote)
	}
	return fmt.Sprintf("Sync git (%s): %s · ↑%d ↓%d", st.Git.Branch, st.Git.State, st.Git.Ahead, st.Git.Behind)
}

func formatSyncErrorFeedback(err error, res service.SyncResult) string {
	msg := "Sync error: " + err.Error()
	lower := strings.ToLower(err.Error())
	if strings.Contains(lower, "meta.json") ||
		strings.Contains(lower, "unsupported sync format") ||
		strings.Contains(lower, "upgrade t3") ||
		strings.Contains(lower, "minimum version") ||
		strings.Contains(lower, "sync schema version") {
		msg += " — actualizá t3 o revisá meta.json del repo sync"
	}
	if res.BackupPath != "" {
		msg += " · backup: " + res.BackupPath
	}
	return msg
}

func formatSyncResultFeedback(res service.SyncResult) string {
	var parts []string
	if res.Cloned {
		parts = append(parts, "clonado")
	}
	if res.Pulled {
		parts = append(parts, "pull")
	}
	if res.Committed {
		parts = append(parts, "commit "+res.CommitSHA)
	}
	if res.Pushed {
		parts = append(parts, "push")
	}
	s := res.Summary
	changes := s.TasksCreated + s.TasksUpdated + s.TasksDeleted + s.TimeEntriesCreated + s.TimeEntriesDeleted
	if changes > 0 {
		parts = append(parts, fmt.Sprintf("+%d/~%d/-%d tareas", s.TasksCreated, s.TasksUpdated, s.TasksDeleted))
	}
	if s.FocusSettingsUpdated {
		parts = append(parts, "metas")
	}
	if len(res.ResolvedConflicts) > 0 {
		parts = append(parts, fmt.Sprintf("%d conflictos LWW", len(res.ResolvedConflicts)))
	}
	if res.BackupPath != "" {
		parts = append(parts, "backup: "+res.BackupPath)
	}
	if len(parts) == 0 {
		return "Sync OK: al día"
	}
	msg := "Sync OK: " + strings.Join(parts, " · ")
	if len(res.Warnings) > 0 {
		msg += " (" + res.Warnings[0] + ")"
	}
	return msg
}

func (m Model) syncStatusBadge() string {
	if m.syncBusy {
		return "sync: ⟳"
	}
	if m.syncStatus == nil || !m.syncStatus.Configured {
		return ""
	}
	if m.syncStatus.Backend != config.BackendGit {
		return "sync: " + m.syncStatus.Backend
	}
	switch m.syncStatus.Git.State {
	case git.StateSynced:
		return "sync: ok"
	case git.StateAhead:
		return "sync: ↑"
	case git.StateBehind:
		return "sync: ↓"
	case git.StateDiverged:
		return "sync: !"
	default:
		return "sync: git"
	}
}
