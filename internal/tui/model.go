package tui

import (
	"context"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

type FilterMode int

const (
	FilterActive FilterMode = iota
	FilterAll
	FilterBacklog
)

func (f FilterMode) String() string {
	switch f {
	case FilterActive:
		return "Activas"
	case FilterAll:
		return "Todas"
	case FilterBacklog:
		return "Backlog"
	default:
		return "Activas"
	}
}

func (f FilterMode) Next() FilterMode {
	switch f {
	case FilterActive:
		return FilterAll
	case FilterAll:
		return FilterBacklog
	default:
		return FilterActive
	}
}

type InputMode int

const (
	modeNormal InputMode = iota
	modeNewTask
	modeSearch
)

type Option func(*Model)

func WithClock(clock service.Clock) Option {
	return func(m *Model) {
		if clock != nil {
			m.clock = clock
		}
	}
}

type Model struct {
	ctx      context.Context
	taskSvc  *service.TaskService
	timerSvc *service.TimerService
	clock    service.Clock

	allTasks      []domain.Task
	filteredTasks []domain.Task
	baseDurations map[int64]time.Duration
	activeTimer   service.TimerStatus
	now           time.Time

	cursor       int
	scrollOffset int
	filterMode   FilterMode
	searchQuery  string
	mode         InputMode

	newTaskInput textinput.Model
	searchInput  textinput.Model
	help         help.Model
	showFullHelp bool

	keys   KeyMap
	styles Styles

	width  int
	height int

	feedback      string
	feedbackIsErr bool
	feedbackTTL   int
}

func NewModel(ctx context.Context, taskSvc *service.TaskService, timerSvc *service.TimerService, opts ...Option) Model {
	if ctx == nil {
		ctx = context.Background()
	}

	newTaskIn := textinput.New()
	newTaskIn.Placeholder = "Título de la nueva tarea..."
	newTaskIn.Prompt = "» "
	newTaskIn.CharLimit = 200
	newTaskIn.Width = 50

	searchIn := textinput.New()
	searchIn.Placeholder = "Filtrar por código, título o estado..."
	searchIn.Prompt = "/ "
	searchIn.CharLimit = 100
	searchIn.Width = 40

	h := help.New()
	h.Width = 100

	m := Model{
		ctx:           ctx,
		taskSvc:       taskSvc,
		timerSvc:      timerSvc,
		baseDurations: make(map[int64]time.Duration),
		now:           time.Now().UTC(),
		filterMode:    FilterActive,
		mode:          modeNormal,
		newTaskInput:  newTaskIn,
		searchInput:   searchIn,
		help:          h,
		keys:          DefaultKeyMap(),
		styles:        DefaultStyles(),
		width:         100,
		height:        30,
	}

	for _, opt := range opts {
		if opt != nil {
			opt(&m)
		}
	}
	if m.clock != nil {
		m.now = m.clock().UTC()
	}

	return m
}

func (m Model) currentTime() time.Time {
	if m.clock != nil {
		return m.clock().UTC()
	}
	return time.Now().UTC()
}

func (m *Model) setFeedback(msg string, isErr bool) {
	m.feedback = msg
	m.feedbackIsErr = isErr
	if msg == "" {
		m.feedbackTTL = 0
		return
	}
	if isErr {
		m.feedbackTTL = 6
	} else {
		m.feedbackTTL = 4
	}
}

func (m *Model) applyFilter(preferredTaskID int64) {
	if preferredTaskID == 0 {
		if sel, ok := m.SelectedTask(); ok {
			preferredTaskID = sel.ID
		}
	}

	query := strings.ToLower(strings.TrimSpace(m.searchQuery))
	filtered := make([]domain.Task, 0, len(m.allTasks))
	for _, t := range m.allTasks {
		if !matchesFilterMode(t, m.filterMode) {
			continue
		}
		if query != "" && !matchesSearch(t, query) {
			continue
		}
		filtered = append(filtered, t)
	}
	m.filteredTasks = filtered

	if len(m.filteredTasks) == 0 {
		m.cursor = 0
		m.scrollOffset = 0
		return
	}

	if preferredTaskID != 0 {
		for i, t := range m.filteredTasks {
			if t.ID == preferredTaskID {
				m.cursor = i
				m.adjustScroll()
				return
			}
		}
	}

	if m.cursor >= len(m.filteredTasks) {
		m.cursor = len(m.filteredTasks) - 1
	}
	if m.cursor < 0 {
		m.cursor = 0
	}
	m.adjustScroll()
}

func matchesFilterMode(t domain.Task, mode FilterMode) bool {
	switch mode {
	case FilterActive:
		return t.Status == domain.StatusTodo || t.Status == domain.StatusInProgress
	case FilterBacklog:
		return t.Status == domain.StatusBacklog
	case FilterAll:
		return true
	default:
		return true
	}
}

func matchesSearch(t domain.Task, query string) bool {
	return strings.Contains(strings.ToLower(t.Code), query) ||
		strings.Contains(strings.ToLower(t.Title), query) ||
		strings.Contains(strings.ToLower(t.Description), query) ||
		strings.Contains(strings.ToLower(string(t.Status)), query)
}

func (m Model) countByFilter(mode FilterMode) int {
	count := 0
	for _, t := range m.allTasks {
		if matchesFilterMode(t, mode) {
			count++
		}
	}
	return count
}

func (m Model) visibleTaskRows() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	// Fixed chrome: header (1) + divider (1) + table header (1) + divider (1) + footer (1) + help (1)
	reserved := 6
	if m.showFullHelp {
		reserved += 5
	}
	if m.mode == modeSearch {
		reserved += 3
	} else if m.searchQuery != "" {
		reserved++
	}
	if m.mode == modeNewTask {
		reserved += 5
	}
	if m.feedback != "" {
		reserved++
	}
	rows := h - reserved
	if rows < 1 {
		return 1
	}
	return rows
}

func (m *Model) adjustScroll() {
	rows := m.visibleTaskRows()
	if m.cursor < m.scrollOffset {
		m.scrollOffset = m.cursor
	}
	if m.cursor >= m.scrollOffset+rows {
		m.scrollOffset = m.cursor - rows + 1
	}
	maxOffset := len(m.filteredTasks) - rows
	if maxOffset < 0 {
		maxOffset = 0
	}
	if m.scrollOffset > maxOffset {
		m.scrollOffset = maxOffset
	}
	if m.scrollOffset < 0 {
		m.scrollOffset = 0
	}
}

func (m Model) SelectedTask() (domain.Task, bool) {
	if len(m.filteredTasks) == 0 || m.cursor < 0 || m.cursor >= len(m.filteredTasks) {
		return domain.Task{}, false
	}
	return m.filteredTasks[m.cursor], true
}

func (m Model) FilteredTasks() []domain.Task {
	out := make([]domain.Task, len(m.filteredTasks))
	copy(out, m.filteredTasks)
	return out
}

func (m Model) FilterMode() FilterMode {
	return m.filterMode
}

func (m Model) ActiveTimer() service.TimerStatus {
	return m.activeTimer
}

func (m Model) ActiveElapsed() time.Duration {
	if !m.activeTimer.Active || m.activeTimer.Entry == nil {
		return 0
	}
	return m.activeTimer.Entry.Duration(m.now)
}

func (m Model) TaskDuration(taskID int64) time.Duration {
	total := m.baseDurations[taskID]
	if m.activeTimer.Active && m.activeTimer.Task != nil && m.activeTimer.Entry != nil && m.activeTimer.Task.ID == taskID {
		total += m.activeTimer.Entry.Duration(m.now)
	}
	return total
}
