package tui

import "github.com/charmbracelet/bubbles/key"

type KeyMap struct {
	Up            key.Binding
	Down          key.Binding
	Top           key.Binding
	Bottom        key.Binding
	FilterActive  key.Binding
	FilterAll     key.Binding
	FilterBacklog key.Binding
	CycleFilter   key.Binding
	Search        key.Binding
	Clear         key.Binding
	ToggleTimer   key.Binding
	NewTask       key.Binding
	CycleStatus   key.Binding
	CyclePriority key.Binding
	MarkDone      key.Binding
	Help          key.Binding
	Quit          key.Binding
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
		Search: key.NewBinding(
			key.WithKeys("/"),
			key.WithHelp("/", "buscar"),
		),
		Clear: key.NewBinding(
			key.WithKeys("esc"),
			key.WithHelp("esc", "limpiar/cerrar"),
		),
		ToggleTimer: key.NewBinding(
			key.WithKeys("t", " "),
			key.WithHelp("t/space", "timer"),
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
		k.ToggleTimer,
		k.NewTask,
		k.CycleStatus,
		k.CyclePriority,
		k.Search,
		k.Help,
		k.Quit,
	}
}

func (k KeyMap) FullHelp() [][]key.Binding {
	return [][]key.Binding{
		{k.Up, k.Down, k.Top, k.Bottom},
		{k.ToggleTimer, k.NewTask, k.CycleStatus, k.CyclePriority, k.MarkDone},
		{k.FilterActive, k.FilterAll, k.FilterBacklog, k.CycleFilter, k.Search, k.Clear},
		{k.Help, k.Quit},
	}
}
