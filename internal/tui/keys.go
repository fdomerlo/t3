package tui

import (
	"github.com/charmbracelet/bubbles/help"
	"github.com/charmbracelet/bubbles/key"
)

type KeyMap struct {
	Up              key.Binding
	Down            key.Binding
	Top             key.Binding
	Bottom          key.Binding
	PageUp          key.Binding
	PageDown        key.Binding
	FocusList       key.Binding
	FocusDetail     key.Binding
	FilterActive    key.Binding
	FilterAll       key.Binding
	FilterBacklog   key.Binding
	CycleFilter     key.Binding
	ProjectMenu     key.Binding
	FilterCycle     key.Binding
	DueFilter       key.Binding
	LabelFilter     key.Binding
	Palette         key.Binding
	ResumeLast      key.Binding
	IdleContinue    key.Binding
	IdleTrim        key.Binding
	Search          key.Binding
	Clear           key.Binding
	OpenDetail      key.Binding
	ToggleTimer     key.Binding
	TogglePomodoro  key.Binding
	FocusGoals      key.Binding
	DailyReview     key.Binding
	Reports         key.Binding
	Agenda          key.Binding
	Eisenhower      key.Binding
	NewTask         key.Binding
	NewCycle        key.Binding
	NewProject      key.Binding
	Sync            key.Binding
	DeleteTask      key.Binding
	SelectToggle    key.Binding
	SelectAll       key.Binding
	BatchCycle      key.Binding
	BatchLabel      key.Binding
	MoveProject     key.Binding
	CycleStatus     key.Binding
	CyclePriority   key.Binding
	MarkDone        key.Binding
	EditTask        key.Binding
	AddChecklist    key.Binding
	ToggleChecklist key.Binding
	AddNote         key.Binding
	SwitchSection   key.Binding
	AddEntry        key.Binding
	EditEntry       key.Binding
	DeleteEntry     key.Binding
	ReviewCycle     key.Binding
	ReviewBacklog   key.Binding
	ReviewClose     key.Binding
	Help            key.Binding
	Quit            key.Binding
}

func DefaultKeyMap() KeyMap {
	return KeyMap{
		Up: key.NewBinding(
			key.WithKeys("k", "up"),
			key.WithHelp("k/↑", "arriba"),
		),
		Down: key.NewBinding(
			key.WithKeys("j", "down"),
			key.WithHelp("j/↓", "abajo"),
		),
		Top: key.NewBinding(
			key.WithKeys("g", "home"),
			key.WithHelp("g", "inicio"),
		),
		Bottom: key.NewBinding(
			key.WithKeys("G", "end"),
			key.WithHelp("G", "final"),
		),
		PageUp: key.NewBinding(
			key.WithKeys("pgup", "K"),
			key.WithHelp("pgup/K", "subir pág"),
		),
		PageDown: key.NewBinding(
			key.WithKeys("pgdown", "J"),
			key.WithHelp("pgdn/J", "bajar pág"),
		),
		FocusList: key.NewBinding(
			key.WithKeys("left", "h"),
			key.WithHelp("←/h", "lista"),
		),
		FocusDetail: key.NewBinding(
			key.WithKeys("right", "l"),
			key.WithHelp("→/l", "detalle"),
		),
		FilterActive: key.NewBinding(
			key.WithKeys("1"),
			key.WithHelp("1", "activas"),
		),
		FilterAll: key.NewBinding(
			key.WithKeys("2"),
			key.WithHelp("2", "todas"),
		),
		FilterBacklog: key.NewBinding(
			key.WithKeys("3"),
			key.WithHelp("3", "backlog"),
		),
		CycleFilter: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "cambiar vista"),
		),
		ProjectMenu: key.NewBinding(
			key.WithKeys("P"),
			key.WithHelp("P", "proyectos"),
		),
		FilterCycle: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "ciclo activo"),
		),
		DueFilter: key.NewBinding(
			key.WithKeys("f"),
			key.WithHelp("f", "fechas"),
		),
		LabelFilter: key.NewBinding(
			key.WithKeys("L"),
			key.WithHelp("L", "label"),
		),
		Palette: key.NewBinding(
			key.WithKeys("ctrl+k"),
			key.WithHelp("ctrl+k", "comandos"),
		),
		ResumeLast: key.NewBinding(
			key.WithKeys("R"),
			key.WithHelp("R", "reanudar timer"),
		),
		IdleContinue: key.NewBinding(
			key.WithKeys("s", "enter", "esc"),
			key.WithHelp("s", "seguir"),
		),
		IdleTrim: key.NewBinding(
			key.WithKeys("t"),
			key.WithHelp("t", "recortar"),
		),
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "buscar"),
		),
		Clear: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "volver/limpiar"),
		),
		OpenDetail: key.NewBinding(
			key.WithKeys("enter", "e"),
			key.WithHelp("enter/e", "detalle"),
		),
		ToggleTimer: key.NewBinding(
			key.WithKeys("t", " "),
			key.WithHelp("t/space", "timer"),
		),
		TogglePomodoro: key.NewBinding(
			key.WithKeys("o"),
			key.WithHelp("o", "pomodoro"),
		),
		FocusGoals: key.NewBinding(
			key.WithKeys("O"),
			key.WithHelp("O", "metas/pausas"),
		),
		DailyReview: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "resumen"),
		),
		Reports: key.NewBinding(
			key.WithKeys("T"),
			key.WithHelp("T", "reportes"),
		),
		Agenda: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "agenda"),
		),
		Eisenhower: key.NewBinding(
			key.WithKeys("E"),
			key.WithHelp("E", "matriz"),
		),
		NewTask: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "nueva tarea"),
		),
		NewCycle: key.NewBinding(
			key.WithKeys("C"),
			key.WithHelp("C", "nuevo ciclo"),
		),
		NewProject: key.NewBinding(
			key.WithKeys("N"),
			key.WithHelp("N", "nuevo proyecto"),
		),
		Sync: key.NewBinding(
			key.WithKeys("S"),
			key.WithHelp("S", "sync"),
		),
		DeleteTask: key.NewBinding(
			key.WithKeys("x", "delete"),
			key.WithHelp("x", "borrar"),
		),
		SelectToggle: key.NewBinding(
			key.WithKeys("v"),
			key.WithHelp("v", "seleccionar"),
		),
		SelectAll: key.NewBinding(
			key.WithKeys("V"),
			key.WithHelp("V", "sel. todas"),
		),
		BatchCycle: key.NewBinding(
			key.WithKeys("M"),
			key.WithHelp("M", "ciclo lote"),
		),
		BatchLabel: key.NewBinding(
			key.WithKeys("A"),
			key.WithHelp("A", "label lote"),
		),
		MoveProject: key.NewBinding(
			key.WithKeys("m"),
			key.WithHelp("m", "mover proy"),
		),
		CycleStatus: key.NewBinding(
			key.WithKeys("s"),
			key.WithHelp("s", "estado"),
		),
		CyclePriority: key.NewBinding(
			key.WithKeys("p"),
			key.WithHelp("p", "prioridad"),
		),
		MarkDone: key.NewBinding(
			key.WithKeys("d"),
			key.WithHelp("d", "completar"),
		),
		EditTask: key.NewBinding(
			key.WithKeys("i", "enter"),
			key.WithHelp("i", "editar tarea"),
		),
		AddChecklist: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "+paso"),
		),
		ToggleChecklist: key.NewBinding(
			key.WithKeys("v"),
			key.WithHelp("v", "marcar paso"),
		),
		AddNote: key.NewBinding(
			key.WithKeys("b", "N"),
			key.WithHelp("b", "+nota"),
		),
		SwitchSection: key.NewBinding(
			key.WithKeys("tab"),
			key.WithHelp("tab", "sección"),
		),
		AddEntry: key.NewBinding(
			key.WithKeys("a"),
			key.WithHelp("a", "log manual"),
		),
		EditEntry: key.NewBinding(
			key.WithKeys("e"),
			key.WithHelp("e", "editar log"),
		),
		DeleteEntry: key.NewBinding(
			key.WithKeys("x"),
			key.WithHelp("x", "borrar log"),
		),
		ReviewCycle: key.NewBinding(
			key.WithKeys(" ", "enter", "a"),
			key.WithHelp("space/enter", "acción"),
		),
		ReviewBacklog: key.NewBinding(
			key.WithKeys("b"),
			key.WithHelp("b", "backlog"),
		),
		ReviewClose: key.NewBinding(
			key.WithKeys("c", "C"),
			key.WithHelp("c", "cerrar jornada"),
		),
		Help: key.NewBinding(
			key.WithKeys("?"),
			key.WithHelp("?", "ayuda"),
		),
		Quit: key.NewBinding(
			key.WithKeys("q", "ctrl+c"),
			key.WithHelp("q", "salir"),
		),
	}
}

func (k KeyMap) ShortHelp() []key.Binding {
	return []key.Binding{
		k.Up,
		k.Down,
		k.OpenDetail,
		k.ToggleTimer,
		k.TogglePomodoro,
		k.DailyReview,
		k.NewTask,
		k.Palette,
		k.Search,
		k.Help,
		k.Quit,
	}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom, k.PageUp, k.PageDown, k.OpenDetail},
		{k.ToggleTimer, k.TogglePomodoro, k.FocusGoals, k.DailyReview, k.Agenda, k.Reports, k.Eisenhower, k.NewTask, k.Sync, k.DeleteTask, k.MoveProject, k.CycleStatus, k.CyclePriority, k.MarkDone},
		{k.FilterActive, k.FilterAll, k.FilterBacklog, k.CycleFilter, k.ProjectMenu, k.FilterCycle, k.Search, k.Clear},
		{k.EditTask, k.AddChecklist, k.ToggleChecklist, k.AddNote, k.SwitchSection, k.AddEntry, k.EditEntry, k.DeleteEntry, k.Help, k.Quit},
	}
}

type contextualHelpMap struct {
	short []key.Binding
	full  [][]key.Binding
}

func (c contextualHelpMap) ShortHelp() []key.Binding {
	return c.short
}

func (c contextualHelpMap) FullHelp() [][]key.Binding {
	return c.full
}

func (m Model) activeHelpMap() help.KeyMap {
	k := m.keys
	switch {
	case m.mode == modeIdlePrompt:
		return contextualHelpMap{
			short: []key.Binding{k.IdleContinue, k.IdleTrim},
			full:  [][]key.Binding{{k.IdleContinue, k.IdleTrim}},
		}
	case m.mode == modePalette:
		return contextualHelpMap{
			short: []key.Binding{k.Up, k.Down, k.OpenDetail, k.Clear},
			full:  [][]key.Binding{{k.Up, k.Down, k.OpenDetail, k.Clear}},
		}
	case m.mode == modeEisenhower:
		mNav := key.NewBinding(key.WithKeys("h", "j", "k", "l"), key.WithHelp("h/j/k/l", "mover"))
		mTab := key.NewBinding(key.WithKeys("tab"), key.WithHelp("tab", "cuadrante"))
		mFilt := key.NewBinding(key.WithKeys("1", "2", "3", "4"), key.WithHelp("1-4", "filtrar"))
		mCur := key.NewBinding(key.WithKeys("f"), key.WithHelp("f", "filtrar foco"))
		mClr := key.NewBinding(key.WithKeys("0", "c"), key.WithHelp("0", "limpiar"))
		return contextualHelpMap{
			short: []key.Binding{mNav, mTab, mFilt, mCur, mClr, k.OpenDetail, k.Palette, k.Clear},
			full:  [][]key.Binding{{mNav, mTab, mFilt, mCur, mClr, k.OpenDetail, k.Palette, k.Clear, k.Quit}},
		}
	case m.reportOpen:
		repToday := key.NewBinding(key.WithKeys("1"), key.WithHelp("1", "hoy"))
		repYest := key.NewBinding(key.WithKeys("2"), key.WithHelp("2", "ayer"))
		repWeek := key.NewBinding(key.WithKeys("3"), key.WithHelp("3", "semana"))
		repPrev := key.NewBinding(key.WithKeys("left", "h"), key.WithHelp("←/h", "período ant."))
		repNext := key.NewBinding(key.WithKeys("right", "l"), key.WithHelp("→/l", "período sig."))
		repExport := key.NewBinding(key.WithKeys("e"), key.WithHelp("e", "exportar"))
		repBudget := key.NewBinding(key.WithKeys("b"), key.WithHelp("b", "presupuesto"))
		return contextualHelpMap{
			short: []key.Binding{k.Up, k.Down, repToday, repYest, repWeek, repExport, repBudget, k.Palette, k.Clear, k.Quit},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Top, k.Bottom, k.PageUp, k.PageDown},
				{repToday, repYest, repWeek, repPrev, repNext, repExport, repBudget, k.Palette, k.Clear, k.Quit},
			},
		}
	case m.agendaOpen:
		return contextualHelpMap{
			short: []key.Binding{k.Up, k.Down, k.OpenDetail, k.ToggleTimer, k.MarkDone, k.Palette, k.Clear, k.Quit},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Top, k.Bottom, k.PageUp, k.PageDown},
				{k.FilterActive, k.FilterAll, k.FilterBacklog, k.OpenDetail, k.ToggleTimer, k.MarkDone, k.Palette, k.Clear, k.Quit},
			},
		}
	case m.reviewOpen:
		return contextualHelpMap{
			short: []key.Binding{k.Up, k.Down, k.ReviewCycle, k.MarkDone, k.ReviewBacklog, k.ReviewClose, k.Palette, k.Clear},
			full: [][]key.Binding{
				{k.Up, k.Down, k.Top, k.Bottom, k.PageUp, k.PageDown},
				{k.ReviewCycle, k.MarkDone, k.ReviewBacklog, k.ReviewClose, k.Palette, k.Clear, k.Quit},
			},
		}
	case m.detailOpen && (!m.isSplitView() || m.detailFocused):
		navRow := []key.Binding{k.Up, k.Down, k.PageUp, k.PageDown, k.Top, k.Bottom}
		if m.isSplitView() {
			navRow = append(navRow, k.FocusList)
		}
		short := []key.Binding{k.Up, k.Down, k.EditTask, k.AddChecklist, k.ToggleChecklist, k.AddNote, k.AddEntry, k.DeleteEntry, k.ToggleTimer, k.Clear, k.Help}
		if m.isSplitView() {
			short = []key.Binding{k.FocusList, k.Up, k.Down, k.EditTask, k.AddChecklist, k.ToggleChecklist, k.AddNote, k.AddEntry, k.DeleteEntry, k.Clear, k.Help}
		}
		return contextualHelpMap{
			short: short,
			full: [][]key.Binding{
				navRow,
				{k.EditTask, k.AddChecklist, k.ToggleChecklist, k.AddNote, k.SwitchSection, k.AddEntry, k.EditEntry, k.DeleteEntry},
				{k.ToggleTimer, k.CycleStatus, k.CyclePriority, k.MoveProject, k.MarkDone, k.TogglePomodoro, k.Clear, k.Help, k.Quit},
			},
		}
	default:
		if len(m.selectedTaskIDs) > 0 {
			return contextualHelpMap{
				short: []key.Binding{k.SelectToggle, k.SelectAll, k.MoveProject, k.CycleStatus, k.CyclePriority, k.MarkDone, k.BatchCycle, k.BatchLabel, k.DeleteTask, k.Palette, k.Clear},
				full: [][]key.Binding{
					{k.SelectToggle, k.SelectAll, k.Up, k.Down, k.Clear},
					{k.MoveProject, k.CycleStatus, k.CyclePriority, k.MarkDone, k.BatchCycle, k.BatchLabel, k.DeleteTask, k.Palette},
				},
			}
		}
		short := []key.Binding{k.Up, k.Down, k.OpenDetail, k.ToggleTimer, k.SelectToggle, k.NewTask, k.DeleteTask, k.ResumeLast, k.Palette, k.Search, k.DailyReview, k.Help, k.Quit}
		if m.isSplitView() {
			short = []key.Binding{k.Up, k.Down, k.FocusDetail, k.ToggleTimer, k.SelectToggle, k.NewTask, k.DeleteTask, k.ResumeLast, k.Palette, k.Search, k.DailyReview, k.Help, k.Quit}
		}
		row1 := []key.Binding{k.Up, k.Down, k.Top, k.Bottom, k.PageUp, k.PageDown, k.OpenDetail}
		if m.isSplitView() {
			row1 = append(row1, k.FocusDetail)
		}
		return contextualHelpMap{
			short: short,
			full: [][]key.Binding{
				row1,
				{k.ToggleTimer, k.ResumeLast, k.TogglePomodoro, k.FocusGoals, k.DailyReview, k.Agenda, k.Reports, k.Eisenhower, k.SelectToggle, k.SelectAll, k.NewTask, k.NewCycle, k.NewProject, k.Sync, k.MoveProject, k.DeleteTask, k.CycleStatus, k.CyclePriority, k.MarkDone},
				{k.FilterActive, k.FilterAll, k.FilterBacklog, k.CycleFilter, k.ProjectMenu, k.FilterCycle, k.DueFilter, k.LabelFilter, k.Palette, k.Search, k.Clear},
				{k.Help, k.Quit},
			},
		}
	}
}
