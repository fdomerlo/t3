package tui

import (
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
	tasks        []domain.Task
	active       service.TimerStatus
	totals       map[int64]time.Duration
	loadedAt     time.Time
	selectTaskID int64
	feedback     string
	err          error
}

func tickCmd() tea.Cmd {
	return tea.Tick(time.Second, func(t time.Time) tea.Msg {
		return tickMsg(t)
	})
}

func (m Model) Init() tea.Cmd {
	return tea.Batch(m.loadDataCmd(0, ""), tickCmd())
}

// RefreshCmd triggers an asynchronous reload of tasks, active timer, and totals.
func (m Model) RefreshCmd() tea.Cmd {
	return m.loadDataCmd(0, "")
}

func (m Model) loadDataCmd(selectTaskID int64, feedback string) tea.Cmd {
	return func() tea.Msg {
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
		return dataLoadedMsg{
			tasks:        tasks,
			active:       active,
			totals:       totals,
			loadedAt:     m.currentTime(),
			selectTaskID: selectTaskID,
			feedback:     feedback,
		}
	}
}

func (m Model) createTaskCmd(title string) tea.Cmd {
	status := domain.StatusTodo
	if m.filterMode == FilterBacklog {
		status = domain.StatusBacklog
	}
	return func() tea.Msg {
		created, err := m.taskSvc.CreateTask(m.ctx, service.CreateTaskInput{
			Title:  title,
			Status: status,
		})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(created.ID, fmt.Sprintf("Creada %s: %s", created.Code, created.Title))()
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
		m.adjustScroll()
		return m, nil

	case tickMsg:
		t := time.Time(msg)
		if t.IsZero() {
			m.now = m.currentTime()
		} else {
			m.now = t.UTC()
		}
		if m.feedbackTTL > 0 {
			m.feedbackTTL--
			if m.feedbackTTL == 0 {
				m.feedback = ""
				m.feedbackIsErr = false
			}
		}
		return m, tickCmd()

	case dataLoadedMsg:
		if msg.err != nil {
			m.setFeedback(msg.err.Error(), true)
			return m, nil
		}
		m.allTasks = msg.tasks
		m.activeTimer = msg.active
		m.now = msg.loadedAt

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

		switch m.mode {
		case modeNewTask:
			return m.updateNewTaskMode(msg)
		case modeSearch:
			return m.updateSearchMode(msg)
		default:
			return m.updateNormalMode(msg)
		}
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
		if m.searchQuery != "" {
			m.searchQuery = ""
			m.searchInput.Reset()
			m.applyFilter(0)
		} else if m.showFullHelp {
			m.showFullHelp = false
			m.help.ShowAll = false
			m.adjustScroll()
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
