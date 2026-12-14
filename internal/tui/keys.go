package tui

import "github.com/charmbracelet/bubbles/key"

type KeyMap struct {
	Up             key.Binding
	Down           key.Binding
	Top            key.Binding
	Bottom         key.Binding
	PageUp         key.Binding
	PageDown       key.Binding
	FilterActive   key.Binding
	FilterAll      key.Binding
	FilterBacklog  key.Binding
	CycleFilter    key.Binding
	CycleProject   key.Binding
	FilterCycle    key.Binding
	Search         key.Binding
	Clear          key.Binding
	OpenDetail     key.Binding
	ToggleTimer    key.Binding
	TogglePomodoro key.Binding
	DailyReview    key.Binding
	NewTask        key.Binding
	CycleStatus    key.Binding
	CyclePriority  key.Binding
	MarkDone       key.Binding
	EditTask       key.Binding
	AddEntry       key.Binding
	EditEntry      key.Binding
	DeleteEntry    key.Binding
	Help           key.Binding
	Quit           key.Binding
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
		CycleProject: key.NewBinding(
			key.WithKeys("P"),
			key.WithHelp("P", "proyecto"),
		),
		FilterCycle: key.NewBinding(
			key.WithKeys("c"),
			key.WithHelp("c", "ciclo activo"),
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
		DailyReview: key.NewBinding(
			key.WithKeys("r"),
			key.WithHelp("r", "resumen"),
		),
		NewTask: key.NewBinding(
			key.WithKeys("n"),
			key.WithHelp("n", "nueva tarea"),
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
			key.WithKeys("i", "E", "enter"),
			key.WithHelp("i", "editar tarea"),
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
		k.Search,
		k.Help,
		k.Quit,
	}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom, k.PageUp, k.PageDown, k.OpenDetail},
		{k.ToggleTimer, k.TogglePomodoro, k.DailyReview, k.NewTask, k.CycleStatus, k.CyclePriority, k.MarkDone},
		{k.FilterActive, k.FilterAll, k.FilterBacklog, k.CycleFilter, k.CycleProject, k.FilterCycle, k.Search, k.Clear},
		{k.EditTask, k.AddEntry, k.EditEntry, k.DeleteEntry, k.Help, k.Quit},
	}
}
