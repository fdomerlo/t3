package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/textinput"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

const splitViewMinWidth = 110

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
	modeEditTask
	modeAddEntry
	modeEditEntry
	modeConfirmDeleteEntry
)

type pomodoroPhase string

const (
	pomodoroFocus pomodoroPhase = "focus"
	pomodoroBreak pomodoroPhase = "break"
)

type Option func(*Model)

func WithClock(clock service.Clock) Option {
	return func(m *Model) {
		if clock != nil {
			m.clock = clock
		}
	}
}

func WithLocation(loc *time.Location) Option {
	return func(m *Model) {
		if loc != nil {
			m.location = loc
		}
	}
}

func WithPomodoroDurations(focus, brk time.Duration) Option {
	return func(m *Model) {
		if focus > 0 {
			m.pomodoroDur = focus
		}
		if brk > 0 {
			m.breakDur = brk
		}
	}
}

func WithNotifier(notifier Notifier) Option {
	return func(m *Model) {
		if notifier != nil {
			m.notifier = notifier
		}
	}
}

func WithBell(bell BellFunc) Option {
	return func(m *Model) {
		if bell != nil {
			m.bell = bell
		}
	}
}

type Model struct {
	ctx        context.Context
	taskSvc    *service.TaskService
	timerSvc   *service.TimerService
	projectSvc *service.ProjectService
	cycleSvc   *service.CycleService
	reportSvc  *service.ReportService
	clock      service.Clock
	location   *time.Location
	notifier   Notifier
	bell       BellFunc

	projects      []domain.Project
	cycles        []domain.Cycle
	activeCycle   *domain.Cycle
	allTasks      []domain.Task
	filteredTasks []domain.Task
	baseDurations map[int64]time.Duration
	activeTimer   service.TimerStatus
	now           time.Time

	cursor             int
	scrollOffset       int
	filterMode         FilterMode
	selectedProjectKey string
	filterActiveCycle  bool
	searchQuery        string
	mode               InputMode

	detailOpen        bool
	detailTaskID      int64
	detailEntries     []domain.TimeEntry
	detailEntryCursor int

	reviewOpen   bool
	reviewReport *service.Report

	pomodoroEnabled   bool
	pomodoroPhase     pomodoroPhase
	pomodoroDur       time.Duration
	breakDur          time.Duration
	pomodoroRemaining time.Duration
	pomodoroLastTick  time.Time
	pomodoroAlert     string

	newTaskInput textinput.Model
	searchInput  textinput.Model

	editTitleInput textinput.Model
	editDescInput  textinput.Model
	editEstInput   textinput.Model
	editCycleID    *int64
	editFieldIdx   int

	entryDurInput  textinput.Model
	entryNoteInput textinput.Model
	entryFieldIdx  int
	editingEntryID int64

	deletingEntryID int64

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

func NewModel(ctx context.Context, cfg Config, opts ...Option) Model {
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

	editTitleIn := textinput.New()
	editTitleIn.Placeholder = "Título..."
	editTitleIn.Prompt = ""
	editTitleIn.CharLimit = 200
	editTitleIn.Width = 44

	editDescIn := textinput.New()
	editDescIn.Placeholder = "Descripción..."
	editDescIn.Prompt = ""
	editDescIn.CharLimit = 500
	editDescIn.Width = 44

	editEstIn := textinput.New()
	editEstIn.Placeholder = "30m, 1h30m, o 0"
	editEstIn.Prompt = ""
	editEstIn.CharLimit = 20
	editEstIn.Width = 20

	entryDurIn := textinput.New()
	entryDurIn.Placeholder = "45m, 1h15m..."
	entryDurIn.Prompt = ""
	entryDurIn.CharLimit = 20
	entryDurIn.Width = 20

	entryNoteIn := textinput.New()
	entryNoteIn.Placeholder = "Nota opcional..."
	entryNoteIn.Prompt = ""
	entryNoteIn.CharLimit = 200
	entryNoteIn.Width = 44

	h := help.New()
	h.Width = 100

	pomoDur := cfg.PomodoroDuration
	if pomoDur <= 0 {
		pomoDur = DefaultPomodoroDuration
	}
	brkDur := cfg.BreakDuration
	if brkDur <= 0 {
		brkDur = DefaultBreakDuration
	}
	loc := cfg.Location
	if loc == nil {
		loc = time.Local
	}

	m := Model{
		ctx:               ctx,
		taskSvc:           cfg.TaskSvc,
		timerSvc:          cfg.TimerSvc,
		projectSvc:        cfg.ProjectSvc,
		cycleSvc:          cfg.CycleSvc,
		reportSvc:         cfg.ReportSvc,
		clock:             cfg.Clock,
		location:          loc,
		notifier:          cfg.Notifier,
		bell:              cfg.Bell,
		baseDurations:     make(map[int64]time.Duration),
		now:               time.Now().UTC(),
		filterMode:        FilterActive,
		mode:              modeNormal,
		pomodoroPhase:     pomodoroFocus,
		pomodoroDur:       pomoDur,
		breakDur:          brkDur,
		pomodoroRemaining: pomoDur,
		newTaskInput:      newTaskIn,
		searchInput:       searchIn,
		editTitleInput:    editTitleIn,
		editDescInput:     editDescIn,
		editEstInput:      editEstIn,
		entryDurInput:     entryDurIn,
		entryNoteInput:    entryNoteIn,
		help:              h,
		keys:              DefaultKeyMap(),
		styles:            DefaultStyles(),
		width:             100,
		height:            30,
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

func (m Model) selectedProjectID() (int64, bool) {
	if m.selectedProjectKey == "" {
		return 0, false
	}
	for _, p := range m.projects {
		if p.Key == m.selectedProjectKey {
			return p.ID, true
		}
	}
	return 0, false
}

func (m Model) matchesContext(t domain.Task) bool {
	if pid, ok := m.selectedProjectID(); ok && t.ProjectID != pid {
		return false
	}
	if m.filterActiveCycle && m.activeCycle != nil {
		if t.CycleID == nil || *t.CycleID != m.activeCycle.ID {
			return false
		}
	}
	return true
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
		if !m.matchesContext(t) {
			continue
		}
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
		if !m.matchesContext(t) {
			continue
		}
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
	// Fixed chrome: header (1) + context (1) + divider (1) + table header (1) + divider (1) + footer (1) + help (1)
	reserved := 7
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
	if m.pomodoroAlert != "" {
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

func (m Model) isSplitView() bool {
	return m.detailOpen && m.width >= splitViewMinWidth
}

func (m Model) SelectedTask() (domain.Task, bool) {
	if len(m.filteredTasks) == 0 || m.cursor < 0 || m.cursor >= len(m.filteredTasks) {
		return domain.Task{}, false
	}
	return m.filteredTasks[m.cursor], true
}

func (m Model) DetailTask() (domain.Task, bool) {
	if !m.detailOpen || m.detailTaskID == 0 {
		return domain.Task{}, false
	}
	for _, t := range m.allTasks {
		if t.ID == m.detailTaskID {
			return t, true
		}
	}
	return m.SelectedTask()
}

func (m Model) FilteredTasks() []domain.Task {
	out := make([]domain.Task, len(m.filteredTasks))
	copy(out, m.filteredTasks)
	return out
}

func (m Model) FilterMode() FilterMode {
	return m.filterMode
}

func (m Model) SelectedProjectKey() string {
	return m.selectedProjectKey
}

func (m Model) FilterActiveCycle() bool {
	return m.filterActiveCycle
}

func (m Model) DetailOpen() bool {
	return m.detailOpen
}

func (m Model) DetailEntries() []domain.TimeEntry {
	out := make([]domain.TimeEntry, len(m.detailEntries))
	copy(out, m.detailEntries)
	return out
}

func (m Model) PomodoroEnabled() bool {
	return m.pomodoroEnabled
}

func (m Model) PomodoroPhase() string {
	return string(m.pomodoroPhase)
}

func (m Model) PomodoroRemaining() time.Duration {
	return m.pomodoroRemaining
}

func (m Model) PomodoroAlert() string {
	return m.pomodoroAlert
}

func (m Model) ReviewOpen() bool {
	return m.reviewOpen
}

func (m Model) ReviewReport() *service.Report {
	return m.reviewReport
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

func (m Model) projectName(projectID int64) string {
	for _, p := range m.projects {
		if p.ID == projectID {
			return p.Key + " — " + p.Name
		}
	}
	return fmt.Sprintf("#%d", projectID)
}

func (m Model) cycleName(cycleID *int64) string {
	if cycleID == nil {
		return "Sin ciclo"
	}
	for _, c := range m.cycles {
		if c.ID == *cycleID {
			if c.Status == domain.CycleStatusActive {
				return c.Name + " (activo)"
			}
			return c.Name + " (" + string(c.Status) + ")"
		}
	}
	return fmt.Sprintf("Ciclo #%d", *cycleID)
}

func (m Model) cycleCycleSelection(cur *int64, step int) *int64 {
	if len(m.cycles) == 0 {
		return nil
	}
	// Options: nil, cycles[0].ID, cycles[1].ID, ...
	idx := 0
	if cur != nil {
		for i, c := range m.cycles {
			if c.ID == *cur {
				idx = i + 1
				break
			}
		}
	}
	total := len(m.cycles) + 1
	next := (idx + step + total) % total
	if next == 0 {
		return nil
	}
	id := m.cycles[next-1].ID
	return &id
}

func parseEstimateInput(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "-" {
		return 0, nil
	}
	if mins, err := strconv.Atoi(trimmed); err == nil {
		if mins < 0 {
			return 0, fmt.Errorf("%w: la estimación no puede ser negativa", domain.ErrInvalidInput)
		}
		return mins, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("%w: estimación inválida %q (ej: 30m, 1h30m)", domain.ErrInvalidInput, raw)
	}
	if d < 0 {
		return 0, fmt.Errorf("%w: la estimación no puede ser negativa", domain.ErrInvalidInput)
	}
	if d > 0 && d < time.Minute {
		return 0, fmt.Errorf("%w: la estimación mínima es 1m", domain.ErrInvalidInput)
	}
	return int(d / time.Minute), nil
}

func formatEditableDuration(d time.Duration) string {
	d = d.Round(time.Second)
	if d <= 0 {
		return "1m"
	}
	if d%time.Minute == 0 {
		totalMins := int(d / time.Minute)
		if totalMins%60 == 0 {
			return fmt.Sprintf("%dh", totalMins/60)
		}
		if totalMins > 60 {
			return fmt.Sprintf("%dh%dm", totalMins/60, totalMins%60)
		}
		return fmt.Sprintf("%dm", totalMins)
	}
	return d.String()
}
