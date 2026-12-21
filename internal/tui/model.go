package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/textinput"
	"github.com/charmbracelet/bubbles/viewport"

	"github.com/fdomerlo/t3/internal/doctor"
	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
	"github.com/fdomerlo/t3/internal/version"
)

const splitViewMinWidth = 110

const (
	detailSecChecklist = 0
	detailSecNotes     = 1
	detailSecEntries   = 2
	detailSecCount     = 3
)

var noteKindOrder = []domain.NoteKind{
	domain.NoteKindNote,
	domain.NoteKindDecision,
	domain.NoteKindBlocker,
	domain.NoteKindHandoff,
}

func noteKindByIndex(idx int) domain.NoteKind {
	if idx < 0 || idx >= len(noteKindOrder) {
		return domain.NoteKindNote
	}
	return noteKindOrder[idx]
}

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
	modeAddChecklist
	modeConfirmDeleteChecklist
	modeAddNote
	modeConfirmDeleteNote
	modeConfirmDeleteTask
	modeNewCycle
	modeNewProject
	modeDeleteProject
	modeRenameProject
	modePalette
	modeSaveView
	modeIdlePrompt
	modeExport
	modeImport
	modeBatchStatus
	modeBatchPriority
	modeBatchCycle
	modeBatchLabel
	modeBatchProject
	modeFocusGoals
	modeBudget
	modeDoctor
	modeSnapshotCreate
	modeSnapshotRestore
	modeRelation
	modeEisenhower
	modeSyncMenu
	modeSyncInit
	modeProjectMenu
)

type pomodoroPhase string

const (
	pomodoroFocus pomodoroPhase = "focus"
	pomodoroBreak pomodoroPhase = "break"
)

type Option func(*Model)

func withDisableAutoTick() Option {
	return func(m *Model) {
		m.disableAutoTick = true
	}
}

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

func WithIdleThreshold(threshold time.Duration) Option {
	return func(m *Model) {
		if threshold > 0 {
			m.idleThreshold = threshold
		}
	}
}

func WithViewStore(store ViewStore) Option {
	return func(m *Model) {
		if store != nil {
			m.viewStore = store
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
	ctx          context.Context
	taskSvc      *service.TaskService
	timerSvc     *service.TimerService
	projectSvc   *service.ProjectService
	cycleSvc     *service.CycleService
	reportSvc    *service.ReportService
	reviewSvc    *service.ReviewService
	agendaSvc    *service.AgendaService
	goalSvc      *service.GoalService
	budgetSvc    *service.BudgetService
	labelSvc     *service.LabelService
	checklistSvc *service.ChecklistService
	noteSvc      *service.NoteService
	transferSvc  *service.TransferService
	syncSvc      *service.SyncService
	relationSvc  *service.RelationService
	doctorRunner      func(context.Context) doctor.Report
	snapshotFn        func(ctx context.Context, destPath string, overwrite bool) (int64, error)
	snapshotVerifyFn  func(ctx context.Context, srcPath string) error
	snapshotRestoreFn func(ctx context.Context, srcPath string) (SnapshotRestoreResult, error)
	dataVersion       func(context.Context) (int64, error)
	clock        service.Clock
	location     *time.Location
	notifier     Notifier
	bell         BellFunc

	projects      []domain.Project
	cycles        []domain.Cycle
	labels        []domain.Label
	activeCycle   *domain.Cycle
	allTasks      []domain.Task
	filteredTasks []domain.Task
	baseDurations map[int64]time.Duration
	activeTimer   service.TimerStatus
	now           time.Time

	cursor             int
	scrollOffset       int
	selectedTaskIDs    map[int64]bool
	filterMode         FilterMode
	selectedProjectKey string
	filterActiveCycle  bool
	// startupDefaultsApplied ensures context defaults (such as filtering by the
	// active cycle) are only chosen on the first successful data load and never
	// override later user toggles or saved views.
	startupDefaultsApplied bool
	dueFilter              domain.DueFilter
	labelFilter            string
	matrixFilter           EisenhowerQuadrant
	matrixQuadIdx          int
	matrixRowCursor        int
	searchQuery            string
	mode                   InputMode

	detailOpen            bool
	detailFocused         bool
	detailTaskID          int64
	detailEntries         []domain.TimeEntry
	detailEntryCursor     int
	detailChecklist       []domain.ChecklistItem
	detailChecklistCursor int
	detailNotes           []domain.TaskNote
	detailNoteCursor      int
	detailSection         int // 0 = checklist, 1 = bitácora, 2 = time entries

	reviewOpen        bool
	reviewReport      *service.Report
	reviewPending     []service.PendingReviewItem
	reviewActions     map[int64]service.CarryOverAction
	reviewSelectedIDs map[int64]bool
	reviewCursor      int

	reportOpen    bool
	reportPeriod  string
	reportData    *service.Report
	reportBudget  *service.BudgetSummary
	reportBudgets []service.BudgetSummary

	agendaOpen        bool
	agendaDate        string
	agendaData        *service.DailyAgenda
	agendaSelectedIDs map[int64]bool
	agendaCursor      int

	pomodoroEnabled   bool
	pomodoroPhase     pomodoroPhase
	pomodoroDur       time.Duration
	breakDur          time.Duration
	pomodoroRemaining time.Duration
	pomodoroLastTick  time.Time
	pomodoroAlert     string

	focusProgress    service.FocusProgress
	lastBreakEntryID int64
	nextBreakAt      time.Duration
	goalDailyInput   textinput.Model
	goalWeeklyInput  textinput.Model
	goalBreakInput   textinput.Model
	goalFieldIdx     int

	budgetScopes          []budgetScopeOption
	budgetScopeIdx        int
	budgetTargetInput     textinput.Model
	budgetTargetDirty     bool
	budgetFieldIdx        int
	budgetReturnToReports bool

	doctorReport   *doctor.Report
	doctorLoading  bool
	doctorViewport viewport.Model
	doctorSeq      *atomic.Uint64

	snapshotPathInput           textinput.Model
	snapshotOverwrite           bool
	snapshotFieldIdx            int
	snapshotRestoreInput        textinput.Model
	snapshotRestoreConfirm      bool
	snapshotRestoreVerifiedPath string
	snapshotRestoreBusy         bool

	relationSummary     map[int64]service.TaskRelationSummary
	detailRelations     []service.TaskRelationItem
	relationTargetInput textinput.Model
	relationKindIdx     int
	relationFieldIdx    int
	relationRemove      bool

	detailViewport viewport.Model
	reviewViewport viewport.Model
	reportViewport viewport.Model
	agendaViewport viewport.Model

	newTaskInput textinput.Model
	searchInput  textinput.Model

	editTitleInput  textinput.Model
	editDescInput   textinput.Model
	editEstInput    textinput.Model
	editDueInput    textinput.Model
	editRecurInput  textinput.Model
	editLabelsInput  textinput.Model
	editLabelPicker  labelPickerState
	editProjectID    int64
	editCycleID      *int64
	editStatus       domain.TaskStatus
	editPriority     domain.Priority
	editFieldIdx     int

	entryDurInput  textinput.Model
	entryNoteInput textinput.Model
	entryFieldIdx  int
	editingEntryID int64

	deletingEntryID     int64
	deletingChecklistID int64
	deletingNoteID      int64
	deletingTaskID      int64
	deletingTaskCode    string
	deletingTaskRefs    []string
	checklistInput      textinput.Model
	noteInput           textinput.Model
	noteKindIdx         int

	batchStatusIdx   int
	batchPriorityIdx int
	batchProjectIdx  int
	batchCycleID     *int64
	batchLabelInput  textinput.Model
	batchLabelPicker labelPickerState
	moveProjectRefs  []string

	cycleNameInput   textinput.Model
	cycleStartInput  textinput.Model
	cycleEndInput    textinput.Model
	cycleActivate    bool
	cycleCloseActive bool
	cycleFieldIdx    int

	projectKeyInput  textinput.Model
	projectNameInput textinput.Model
	projectFieldIdx  int
	deleteProjectIdx int

	syncStatus        *service.SyncStatus
	syncBusy          bool
	pendingSyncOp     string
	projectMenuCursor int
	renameProjectKey  string
	syncMenuCursor    int
	syncRemoteInput   textinput.Model
	syncBranchInput   textinput.Model
	syncIncludeViews  bool
	syncFieldIdx      int
	lastDataVersion   int64
	dataPollBusy      bool

	lastActivity  time.Time
	idleThreshold time.Duration
	idleSince     time.Time

	tickSeq         *atomic.Uint64
	loadSeq         *atomic.Uint64
	detailSeq       *atomic.Uint64
	navSeq          *atomic.Uint64
	disableAutoTick bool
	lastClickTime   time.Time
	lastClickTarget string
	version         string
	commit          string
	startupNotice   string

	paletteInput  textinput.Model
	paletteItems  []PaletteItem
	paletteCursor int

	saveViewInput textinput.Model

	exportPathInput    textinput.Model
	exportFormat       service.TransferFormat
	exportOnlyFiltered bool
	exportFieldIdx     int

	importPathInput textinput.Model
	importConflict  service.ConflictStrategy
	importFieldIdx  int

	viewStore  ViewStore
	savedViews []SavedView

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

	editDueIn := textinput.New()
	editDueIn.Placeholder = "YYYY-MM-DD, hoy, +7d o vacío"
	editDueIn.Prompt = ""
	editDueIn.CharLimit = 20
	editDueIn.Width = 20

	editRecurIn := textinput.New()
	editRecurIn.Placeholder = "daily, weekdays, weekly, monthly, 2w..."
	editRecurIn.Prompt = ""
	editRecurIn.CharLimit = 20
	editRecurIn.Width = 24

	editLabelsIn := textinput.New()
	editLabelsIn.Placeholder = "bug, backend, urgente..."
	editLabelsIn.Prompt = ""
	editLabelsIn.CharLimit = 120
	editLabelsIn.Width = 44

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

	cycleNameIn := textinput.New()
	cycleNameIn.Placeholder = "Nombre del ciclo (ej: Sprint 2)..."
	cycleNameIn.Prompt = ""
	cycleNameIn.CharLimit = 80
	cycleNameIn.Width = 44

	cycleStartIn := textinput.New()
	cycleStartIn.Placeholder = "YYYY-MM-DD"
	cycleStartIn.Prompt = ""
	cycleStartIn.CharLimit = 10
	cycleStartIn.Width = 12

	cycleEndIn := textinput.New()
	cycleEndIn.Placeholder = "YYYY-MM-DD"
	cycleEndIn.Prompt = ""
	cycleEndIn.CharLimit = 10
	cycleEndIn.Width = 12

	projectKeyIn := textinput.New()
	projectKeyIn.Placeholder = "OPS"
	projectKeyIn.Prompt = ""
	projectKeyIn.CharLimit = 8
	projectKeyIn.Width = 10

	projectNameIn := textinput.New()
	projectNameIn.Placeholder = "Nombre del proyecto..."
	projectNameIn.Prompt = ""
	projectNameIn.CharLimit = 80
	projectNameIn.Width = 44

	paletteIn := textinput.New()
	paletteIn.Placeholder = "Buscar acción o vista..."
	paletteIn.Prompt = "❯ "
	paletteIn.CharLimit = 80
	paletteIn.Width = 44

	saveViewIn := textinput.New()
	saveViewIn.Placeholder = "Nombre de la vista..."
	saveViewIn.Prompt = ""
	saveViewIn.CharLimit = 40
	saveViewIn.Width = 40

	exportPathIn := textinput.New()
	exportPathIn.Placeholder = "t3-export.json"
	exportPathIn.Prompt = ""
	exportPathIn.CharLimit = 200
	exportPathIn.Width = 44

	importPathIn := textinput.New()
	importPathIn.Placeholder = "ruta/al/archivo.json o .md"
	importPathIn.Prompt = ""
	importPathIn.CharLimit = 200
	importPathIn.Width = 44

	batchLabelIn := textinput.New()
	batchLabelIn.Placeholder = "backend, urgente..."
	batchLabelIn.Prompt = ""
	batchLabelIn.CharLimit = 120
	batchLabelIn.Width = 44

	checklistIn := textinput.New()
	checklistIn.Placeholder = "Nuevo paso de checklist..."
	checklistIn.Prompt = "☐ "
	checklistIn.CharLimit = 200
	checklistIn.Width = 44

	noteIn := textinput.New()
	noteIn.Placeholder = "Nueva nota en bitácora..."
	noteIn.Prompt = "✎ "
	noteIn.CharLimit = 500
	noteIn.Width = 44

	goalDailyIn := textinput.New()
	goalDailyIn.Placeholder = "4h, 240m, o 0"
	goalDailyIn.Prompt = ""
	goalDailyIn.CharLimit = 20
	goalDailyIn.Width = 24

	goalWeeklyIn := textinput.New()
	goalWeeklyIn.Placeholder = "20h, 1200m, o 0"
	goalWeeklyIn.Prompt = ""
	goalWeeklyIn.CharLimit = 20
	goalWeeklyIn.Width = 24

	goalBreakIn := textinput.New()
	goalBreakIn.Placeholder = "50m, 1h, o 0"
	goalBreakIn.Prompt = ""
	goalBreakIn.CharLimit = 20
	goalBreakIn.Width = 24

	budgetTargetIn := textinput.New()
	budgetTargetIn.Placeholder = "2h, 90m, o 0 para borrar"
	budgetTargetIn.Prompt = ""
	budgetTargetIn.CharLimit = 20
	budgetTargetIn.Width = 26

	snapshotPathIn := textinput.New()
	snapshotPathIn.Placeholder = "t3-snapshot.db"
	snapshotPathIn.Prompt = ""
	snapshotPathIn.CharLimit = 240
	snapshotPathIn.Width = 48

	snapshotRestoreIn := textinput.New()
	snapshotRestoreIn.Placeholder = "ruta/al/snapshot.db"
	snapshotRestoreIn.Prompt = ""
	snapshotRestoreIn.CharLimit = 240
	snapshotRestoreIn.Width = 48

	relationTargetIn := textinput.New()
	relationTargetIn.Placeholder = "T3-12"
	relationTargetIn.Prompt = ""
	relationTargetIn.CharLimit = 40
	relationTargetIn.Width = 24

	syncRemoteIn := textinput.New()
	syncRemoteIn.Placeholder = "git@github.com:usuario/t3-data.git"
	syncRemoteIn.Prompt = ""
	syncRemoteIn.CharLimit = 200
	syncRemoteIn.Width = 44

	syncBranchIn := textinput.New()
	syncBranchIn.Placeholder = "main"
	syncBranchIn.Prompt = ""
	syncBranchIn.CharLimit = 60
	syncBranchIn.Width = 20

	styles := DefaultStyles()

	h := help.New()
	h.Width = 100
	h.Styles = help.Styles{
		Ellipsis:       styles.HelpSep,
		ShortKey:       styles.HelpKey,
		ShortDesc:      styles.HelpDesc,
		ShortSeparator: styles.HelpSep,
		FullKey:        styles.HelpKey,
		FullDesc:       styles.HelpDesc,
		FullSeparator:  styles.HelpSep,
	}

	detailVP := viewport.New(96, 18)
	detailVP.MouseWheelEnabled = true

	reviewVP := viewport.New(96, 18)
	reviewVP.MouseWheelEnabled = true

	reportVP := viewport.New(96, 18)
	reportVP.MouseWheelEnabled = true

	agendaVP := viewport.New(96, 18)
	agendaVP.MouseWheelEnabled = true

	doctorVP := viewport.New(96, 16)
	doctorVP.MouseWheelEnabled = true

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

	ver := strings.TrimSpace(cfg.Version)
	if ver == "" {
		ver = version.Current().Version
	}

	m := Model{
		ctx:                 ctx,
		taskSvc:             cfg.TaskSvc,
		timerSvc:            cfg.TimerSvc,
		projectSvc:          cfg.ProjectSvc,
		cycleSvc:            cfg.CycleSvc,
		reportSvc:           cfg.ReportSvc,
		reviewSvc:           cfg.ReviewSvc,
		agendaSvc:           cfg.AgendaSvc,
		goalSvc:             cfg.GoalSvc,
		budgetSvc:           cfg.BudgetSvc,
		labelSvc:            cfg.LabelSvc,
		checklistSvc:        cfg.ChecklistSvc,
		noteSvc:             cfg.NoteSvc,
		transferSvc:         cfg.TransferSvc,
		syncSvc:             cfg.SyncSvc,
		relationSvc:         cfg.RelationSvc,
		doctorRunner:        cfg.DoctorRunner,
		snapshotFn:          cfg.SnapshotFunc,
		snapshotVerifyFn:    cfg.SnapshotVerifyFunc,
		snapshotRestoreFn:   cfg.SnapshotRestoreFunc,
		dataVersion:         cfg.DataVersion,
		clock:               cfg.Clock,
		location:            loc,
		notifier:            cfg.Notifier,
		bell:                cfg.Bell,
		baseDurations:       make(map[int64]time.Duration),
		selectedTaskIDs:     make(map[int64]bool),
		reviewActions:       make(map[int64]service.CarryOverAction),
		reviewSelectedIDs:   make(map[int64]bool),
		agendaSelectedIDs:   make(map[int64]bool),
		now:                 time.Now().UTC(),
		filterMode:          FilterActive,
		mode:                modeNormal,
		detailSection:       detailSecEntries,
		checklistInput:      checklistIn,
		noteInput:           noteIn,
		pomodoroPhase:       pomodoroFocus,
		pomodoroDur:         pomoDur,
		breakDur:            brkDur,
		pomodoroRemaining:   pomoDur,
		lastActivity:        time.Now().UTC(),
		idleThreshold:       DefaultIdleThreshold,
		tickSeq:             new(atomic.Uint64),
		loadSeq:             new(atomic.Uint64),
		detailSeq:           new(atomic.Uint64),
		navSeq:              new(atomic.Uint64),
		doctorSeq:           new(atomic.Uint64),
		detailViewport:      detailVP,
		reviewViewport:      reviewVP,
		reportViewport:      reportVP,
		reportPeriod:        service.PeriodToday,
		agendaViewport:      agendaVP,
		doctorViewport:      doctorVP,
		agendaDate:          "today",
		exportFormat:        service.FormatJSON,
		importConflict:      service.ConflictSkip,
		newTaskInput:        newTaskIn,
		searchInput:         searchIn,
		editTitleInput:      editTitleIn,
		editDescInput:       editDescIn,
		editEstInput:        editEstIn,
		editDueInput:        editDueIn,
		editRecurInput:      editRecurIn,
		editLabelsInput:     editLabelsIn,
		editLabelPicker:     labelPickerState{input: newLabelPickerInput("filtrar o crear label...")},
		entryDurInput:       entryDurIn,
		entryNoteInput:      entryNoteIn,
		cycleNameInput:      cycleNameIn,
		cycleStartInput:     cycleStartIn,
		cycleEndInput:       cycleEndIn,
		projectKeyInput:     projectKeyIn,
		projectNameInput:    projectNameIn,
		syncRemoteInput:     syncRemoteIn,
		syncBranchInput:     syncBranchIn,
		syncIncludeViews:    true,
		paletteInput:        paletteIn,
		saveViewInput:       saveViewIn,
		exportPathInput:     exportPathIn,
		importPathInput:     importPathIn,
		batchLabelInput:     batchLabelIn,
		batchLabelPicker:    labelPickerState{input: newLabelPickerInput("filtrar o crear (coma para varios)...")},
		goalDailyInput:      goalDailyIn,
		goalWeeklyInput:     goalWeeklyIn,
		goalBreakInput:      goalBreakIn,
		budgetTargetInput:    budgetTargetIn,
		snapshotPathInput:    snapshotPathIn,
		snapshotRestoreInput: snapshotRestoreIn,
		relationTargetInput:  relationTargetIn,
		help:                h,
		keys:                DefaultKeyMap(),
		styles:              styles,
		version:             ver,
		commit:              strings.TrimSpace(cfg.Commit),
		startupNotice:       strings.TrimSpace(cfg.StartupNotice),
		width:               100,
		height:              30,
	}

	if cfg.ViewStore != nil {
		m.viewStore = cfg.ViewStore
	}
	if cfg.IdleThreshold > 0 {
		m.idleThreshold = cfg.IdleThreshold
	}

	for _, opt := range opts {
		if opt != nil {
			opt(&m)
		}
	}
	if m.clock != nil {
		m.now = m.clock().UTC()
	}
	if m.viewStore == nil {
		m.viewStore = DefaultViewStore()
	}
	if views, err := m.viewStore.Load(); err == nil {
		m.savedViews = views
	}
	if m.idleThreshold <= 0 {
		m.idleThreshold = DefaultIdleThreshold
	}
	m.lastActivity = m.now
	m.syncWidgets()

	return m
}

func (m Model) currentTime() time.Time {
	if m.clock != nil {
		return m.clock().UTC()
	}
	return time.Now().UTC()
}

func (m *Model) setFeedback(msg string, isErr bool) {
	hadFeedback := m.feedback != ""
	m.feedback = msg
	m.feedbackIsErr = isErr
	if msg == "" {
		m.feedbackTTL = 0
	} else if isErr {
		m.feedbackTTL = 6
	} else {
		m.feedbackTTL = 4
	}
	if hadFeedback != (m.feedback != "") {
		m.adjustScroll()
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
	return m.matchesContextForMode(t, m.filterMode)
}

func (m Model) matchesContextForMode(t domain.Task, mode FilterMode) bool {
	if pid, ok := m.selectedProjectID(); ok && t.ProjectID != pid {
		return false
	}
	if mode != FilterBacklog && m.filterActiveCycle && m.activeCycle != nil {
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
		if !m.dueFilter.MatchesDue(t.DueDate, t.Status, m.now, m.location) {
			continue
		}
		if m.labelFilter != "" && !hasLabel(t, m.labelFilter) {
			continue
		}
		if m.matrixFilter != MatrixAll && (t.Status == domain.StatusDone || t.Status == domain.StatusCanceled || classifyEisenhower(t, m.now, m.location) != m.matrixFilter) {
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
		m.syncWidgets()
		return
	}

	if preferredTaskID != 0 {
		for i, t := range m.filteredTasks {
			if t.ID == preferredTaskID {
				m.cursor = i
				m.adjustScroll()
				m.syncWidgets()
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
	m.syncWidgets()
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
		if !m.matchesContextForMode(t, mode) {
			continue
		}
		if !matchesFilterMode(t, mode) {
			continue
		}
		if !m.dueFilter.MatchesDue(t.DueDate, t.Status, m.now, m.location) {
			continue
		}
		if m.labelFilter != "" && !hasLabel(t, m.labelFilter) {
			continue
		}
		if m.matrixFilter != MatrixAll && (t.Status == domain.StatusDone || t.Status == domain.StatusCanceled || classifyEisenhower(t, m.now, m.location) != m.matrixFilter) {
			continue
		}
		count++
	}
	return count
}

func (m Model) effectiveWidth() int {
	if m.width < 24 {
		return 24
	}
	return m.width
}

func (m Model) splitWidths() (leftW, rightW int) {
	w := m.effectiveWidth()
	leftW = (w * 52) / 100
	if leftW < 44 {
		leftW = 44
	}
	rightW = w - leftW - 3
	if rightW < 36 {
		rightW = 36
	}
	return leftW, rightW
}

func (m Model) taskTableWidth() int {
	if m.isSplitView() {
		leftW, _ := m.splitWidths()
		return leftW
	}
	return m.effectiveWidth()
}

func (m Model) detailPaneWidth() int {
	if m.isSplitView() {
		_, rightW := m.splitWidths()
		return rightW
	}
	return m.effectiveWidth()
}

func (m Model) visibleTaskRows() int {
	h := m.height
	if h <= 0 {
		h = 24
	}
	// Fixed chrome: header (1) + gap (1) + context (1) + divider (1) + table header (1) + feedback slot (1) + divider (1) + footer (1) + help (1)
	reserved := 9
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
	if m.mode == modeNewCycle {
		// Modal box: 7 content lines (title, 3 inputs, 2 toggles/placeholder, hint) + 2 border lines.
		reserved += 9
	}
	if m.mode == modeNewProject {
		// Modal box: 4 content lines (title, key, name, hint) + 2 border lines.
		reserved += 6
	}
	if m.mode == modeDeleteProject {
		// Modal box: 3 content lines (title, pills, hint) + 2 border lines.
		reserved += 5
	}
	if m.mode == modeRenameProject {
		// Modal box: 3 content lines (title, name input, hint) + 2 border lines.
		reserved += 5
	}
	if m.mode == modeConfirmDeleteTask {
		reserved++
	}
	if m.mode == modePalette {
		// Modal box: title + input + N items + hint + 2 border lines.
		reserved += paletteMaxVisible + 5
	}
	if m.mode == modeSaveView {
		// Modal box: title + input + hint + 2 border lines.
		reserved += 5
	}
	if m.mode == modeIdlePrompt {
		// Modal box: title + question + hint + 2 border lines.
		reserved += 5
	}
	if m.mode == modeExport {
		// Modal box: 5 content lines + 2 border lines.
		reserved += 7
	}
	if m.mode == modeImport {
		// Modal box: 4 content lines + 2 border lines.
		reserved += 6
	}
	if m.mode == modeFocusGoals {
		// Modal box: 5 content lines + 2 border lines.
		reserved += 7
	}
	if m.mode == modeSyncMenu {
		// Modal box: title + status + items + hint + 2 border lines.
		reserved += len(m.syncMenuItems()) + 5
	}
	if m.mode == modeSyncInit {
		// Modal box: title + 3 fields + hint + 2 border lines.
		reserved += 7
	}
	if m.mode == modeProjectMenu {
		start, end := m.projectMenuVisibleRange(len(m.projectMenuItems()))
		// Modal box: title + visible items + hint + 2 border lines.
		reserved += (end - start) + 4
	}
	if m.mode == modeBatchStatus || m.mode == modeBatchPriority || m.mode == modeBatchCycle || m.mode == modeBatchProject {
		// Modal box: 3 content lines + 2 border lines.
		reserved += 5
	}
	if m.mode == modeBatchLabel {
		reserved += minInt(maxInt(len(m.batchLabelPicker.filteredOptions()), 1), 6) + 6
	}
	if m.mode == modeBudget {
		reserved += 8
	}
	if m.mode == modeDoctor {
		reserved += m.doctorViewport.Height + 6
	}
	if m.mode == modeSnapshotCreate {
		reserved += 7
	}
	if m.mode == modeSnapshotRestore {
		reserved += 7
	}
	if m.mode == modeRelation {
		reserved += 6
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

func (m Model) viewportBodyHeight() int {
	// DetailBox uses top+bottom borders (2 lines) + bottom divider & hint line (2 lines).
	h := m.visibleTaskRows() - 3
	if h < 4 {
		return 4
	}
	return h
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

func (m *Model) syncWidgets() {
	if m.detailOpen {
		m.syncDetailViewport(false)
	}
	if m.reviewOpen {
		m.syncReviewViewport(false)
	}
	if m.reportOpen {
		m.syncReportViewport()
	}
	if m.agendaOpen {
		m.syncAgendaViewport()
	}
}

type tableLayout struct {
	width         int
	showPrio      bool
	showEst       bool
	showCycle     bool
	showDue       bool
	showTime      bool
	compactStatus bool
	markerWidth   int
	codeWidth     int
	statusWidth   int
	prioWidth     int
	titleWidth    int
	estWidth      int
	cycleWidth    int
	dueWidth      int
	timeWidth     int
}

func (m Model) computeTableLayout(w int) tableLayout {
	showPrio := w >= 68
	showEst := w >= 80
	// Cycle is only informative when the active-cycle filter is OFF (mixed
	// cycles or tasks without a cycle). Keeping it hidden by default avoids a
	// constant, redundant column and preserves title width on narrow terminals.
	showCycle := !m.filterActiveCycle && w >= 110
	showDue := w >= 96
	showTime := w >= 48
	compactStatus := w < 56

	codeWidth := 8
	codeSource := m.allTasks
	if len(codeSource) == 0 {
		codeSource = m.filteredTasks
	}
	for _, t := range codeSource {
		if lw := len([]rune(t.Code)); lw > codeWidth {
			codeWidth = lw
		}
	}
	if codeWidth > 12 {
		codeWidth = 12
	}

	statusWidth := 13
	if compactStatus {
		statusWidth = 1
	}

	markerWidth := 2
	if len(m.selectedTaskIDs) > 0 && w >= 44 {
		markerWidth = 3
	}
	const (
		prioWidth  = 6
		estWidth   = 5
		cycleWidth = 10
		dueWidth   = 10
		timeWidth  = 8
	)

	colCount := 4 // marker, code, status, title
	fixed := markerWidth + codeWidth + statusWidth
	if showPrio {
		colCount++
		fixed += prioWidth
	}
	if showEst {
		colCount++
		fixed += estWidth
	}
	if showCycle {
		colCount++
		fixed += cycleWidth
	}
	if showDue {
		colCount++
		fixed += dueWidth
	}
	if showTime {
		colCount++
		fixed += timeWidth
	}

	titleWidth := w - fixed - (colCount - 1)
	if titleWidth < 4 {
		titleWidth = 4
	}

	return tableLayout{
		width:         w,
		showPrio:      showPrio,
		showEst:       showEst,
		showCycle:     showCycle,
		showDue:       showDue,
		showTime:      showTime,
		compactStatus: compactStatus,
		markerWidth:   markerWidth,
		codeWidth:     codeWidth,
		statusWidth:   statusWidth,
		prioWidth:     prioWidth,
		titleWidth:    titleWidth,
		estWidth:      estWidth,
		cycleWidth:    cycleWidth,
		dueWidth:      dueWidth,
		timeWidth:     timeWidth,
	}
}

func (m Model) parseQuickTaskInput(raw string) service.CreateTaskInput {
	var status domain.TaskStatus
	if m.filterMode == FilterBacklog {
		status = domain.StatusBacklog
	}
	in := service.CreateTaskInput{
		ProjectKey: m.selectedProjectKey,
		Status:     status,
		Priority:   domain.PriorityNone,
	}

	knownProjects := make(map[string]string, len(m.projects))
	for _, p := range m.projects {
		knownProjects[strings.ToUpper(p.Key)] = p.Key
	}

	var titleParts []string
	for _, tok := range strings.Fields(raw) {
		lower := strings.ToLower(tok)
		switch {
		case strings.HasPrefix(lower, "due:") && len(tok) > 4:
			if due, err := domain.ParseDueDate(tok[4:], m.now, m.location); err == nil {
				in.DueDate = due
				continue
			}
		case strings.HasPrefix(lower, "recur:") && len(tok) > 6:
			if recur, err := domain.ParseRecurrence(tok[6:]); err == nil {
				in.Recurrence = recur
				continue
			}
		case strings.HasPrefix(lower, "every:") && len(tok) > 6:
			if recur, err := domain.ParseRecurrence(tok[6:]); err == nil {
				in.Recurrence = recur
				continue
			}
		case strings.HasPrefix(lower, "label:") && len(tok) > 6:
			in.Labels = append(in.Labels, domain.ParseLabels(tok[6:])...)
			continue
		case isDueOffsetToken(tok):
			if due, err := domain.ParseDueDate(tok, m.now, m.location); err == nil {
				in.DueDate = due
				continue
			}
		case strings.HasPrefix(tok, "+") && len(tok) > 1:
			in.Labels = append(in.Labels, domain.ParseLabels(tok[1:])...)
			continue
		case strings.HasPrefix(tok, "@") && len(tok) > 1:
			if key, ok := knownProjects[strings.ToUpper(tok[1:])]; ok {
				in.ProjectKey = key
				continue
			}
		case strings.HasPrefix(tok, "!") && len(tok) > 1:
			switch lower[1:] {
			case "none":
				in.Priority = domain.PriorityNone
				continue
			case "low":
				in.Priority = domain.PriorityLow
				continue
			case "med", "medium":
				in.Priority = domain.PriorityMedium
				continue
			case "high":
				in.Priority = domain.PriorityHigh
				continue
			case "urg", "urgent":
				in.Priority = domain.PriorityUrgent
				continue
			}
		case strings.HasPrefix(tok, "~") && len(tok) > 1:
			if mins, err := parseEstimateInput(tok[1:]); err == nil && mins >= 0 {
				in.EstimateMinutes = mins
				continue
			}
		case strings.HasPrefix(tok, "#") && len(tok) > 1:
			switch lower[1:] {
			case "backlog":
				in.Status = domain.StatusBacklog
				continue
			case "todo":
				in.Status = domain.StatusTodo
				continue
			case "in_progress", "in-progress":
				in.Status = domain.StatusInProgress
				continue
			}
		}
		titleParts = append(titleParts, tok)
	}
	in.Title = strings.TrimSpace(strings.Join(titleParts, " "))
	in.Labels = domain.NormalizeLabels(in.Labels)
	return in
}

// isDueOffsetToken reports whether tok looks like +3d / -1d (due date offset).
func isDueOffsetToken(tok string) bool {
	if len(tok) < 2 || (tok[0] != '+' && tok[0] != '-') {
		return false
	}
	rest := strings.TrimSuffix(tok[1:], "d")
	if rest == "" {
		return false
	}
	_, err := strconv.Atoi(rest)
	return err == nil
}

func cycleTaskStatus(cur domain.TaskStatus, step int) domain.TaskStatus {
	statuses := []domain.TaskStatus{
		domain.StatusBacklog,
		domain.StatusTodo,
		domain.StatusInProgress,
		domain.StatusDone,
		domain.StatusCanceled,
	}
	idx := 0
	for i, s := range statuses {
		if s == cur {
			idx = i
			break
		}
	}
	next := (idx + step + len(statuses)) % len(statuses)
	return statuses[next]
}

func cycleTaskPriority(cur domain.Priority, step int) domain.Priority {
	total := 5
	next := (int(cur) + step + total) % total
	return domain.Priority(next)
}

func (m *Model) syncDetailViewport(ensureVisible bool) {
	boxW := maxInt(m.detailPaneWidth()-2, 20)
	innerW := maxInt(boxW-2, 18)
	m.detailViewport.Width = innerW
	m.detailViewport.Height = m.viewportBodyHeight()

	layout := m.buildDetailContent(innerW)
	m.detailViewport.SetContent(layout.content)
	if ensureVisible && layout.focusLine >= 0 {
		m.ensureViewportLineVisible(&m.detailViewport, layout.focusLine)
	}
}

func (m *Model) syncReviewViewport(ensureVisible bool) {
	boxW := maxInt(m.effectiveWidth()-2, 24)
	innerW := maxInt(boxW-2, 20)
	m.reviewViewport.Width = innerW
	m.reviewViewport.Height = m.viewportBodyHeight()
	layout := m.buildDailyReviewContent(innerW)
	m.reviewViewport.SetContent(layout.content)
	if ensureVisible && layout.focusLine >= 0 {
		m.ensureViewportLineVisible(&m.reviewViewport, layout.focusLine)
	}
}

func (m *Model) ensureViewportLineVisible(vp *viewport.Model, line int) {
	if vp == nil || vp.Height <= 0 {
		return
	}
	if line < vp.YOffset {
		vp.SetYOffset(line)
	} else if line >= vp.YOffset+vp.Height {
		vp.SetYOffset(line - vp.Height + 1)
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

func (m Model) ReviewPending() []service.PendingReviewItem {
	out := make([]service.PendingReviewItem, len(m.reviewPending))
	copy(out, m.reviewPending)
	return out
}

func (m Model) ReviewAction(taskID int64) service.CarryOverAction {
	if act, ok := m.reviewActions[taskID]; ok && act.Valid() {
		return act
	}
	return service.ActionCarryOver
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

// cycleColumnLabel returns the compact cycle label used by the main task
// table. It intentionally omits the lifecycle suffix used in the detail pane.
func (m Model) cycleColumnLabel(cycleID *int64) string {
	if cycleID == nil {
		return "-"
	}
	for _, c := range m.cycles {
		if c.ID == *cycleID {
			return c.Name
		}
	}
	return fmt.Sprintf("#%d", *cycleID)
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

// hasLabel reports whether a task carries the given label (case-insensitive).
func hasLabel(t domain.Task, label string) bool {
	norm := domain.NormalizeLabel(label)
	for _, l := range t.Labels {
		if domain.NormalizeLabel(l) == norm {
			return true
		}
	}
	return false
}
