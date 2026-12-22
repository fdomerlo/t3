package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type savedViewsLoadedMsg struct {
	views []SavedView
	err   error
}

type savedViewsSavedMsg struct {
	err error
}

// PaletteItem is a single entry of the Ctrl+K command palette.
type PaletteItem struct {
	Title    string
	Hint     string
	Action   string
	ViewName string
	Target   string
}

const (
	paletteActionNewTask       = "new-task"
	paletteActionResume        = "resume-timer"
	paletteActionSearch        = "search"
	paletteActionDue           = "filter-due"
	paletteActionLabel         = "filter-label"
	paletteActionProject       = "filter-project"
	paletteActionCycle         = "filter-cycle"
	paletteActionReview        = "daily-review"
	paletteActionAgenda        = "daily-agenda"
	paletteActionPlanToday     = "plan-today"
	paletteActionPlanTomorrow  = "plan-tomorrow"
	paletteActionReports       = "reports"
	paletteActionEisenhower    = "eisenhower"
	paletteActionBudget        = "budget"
	paletteActionDoctor          = "doctor"
	paletteActionSnapshot        = "snapshot-create"
	paletteActionSnapshotRestore = "snapshot-restore"
	paletteActionRelAdd          = "relation-add"
	paletteActionRelDel        = "relation-delete"
	paletteActionReportExport  = "export-report"
	paletteActionExport        = "export-tasks"
	paletteActionImport        = "import-tasks"
	paletteActionPomodoro      = "pomodoro"
	paletteActionGoals         = "focus-goals"
	paletteActionNewCycle      = "new-cycle"
	paletteActionManageCycles  = "manage-cycles"
	paletteActionDeleteLabel   = "delete-label"
	paletteActionDeleteView    = "delete-view"
	paletteActionNewProject    = "new-project"
	paletteActionDeleteProject = "delete-project"
	paletteActionSaveView      = "save-view"
	paletteActionClearFilter   = "clear-filters"
	paletteActionSyncNow       = "sync-now"
	paletteActionSyncPull      = "sync-pull"
	paletteActionSyncPush      = "sync-push"
	paletteActionSyncStatus    = "sync-status"
	paletteActionSyncInit      = "sync-init"
	paletteActionView          = "saved-view"
	paletteActionGotoTask      = "goto-task"
	paletteActionGotoProject   = "goto-project"
	paletteActionBatchStatus   = "batch-status"
	paletteActionBatchPrio     = "batch-priority"
	paletteActionBatchCycle    = "batch-cycle"
	paletteActionBatchLabel    = "batch-label"
	paletteActionMoveProject   = "move-project"
	paletteActionBatchDone     = "batch-done"
	paletteActionBatchDelete   = "batch-delete"
	paletteActionBatchClear    = "batch-clear"
)

const paletteMaxVisible = 8

// openPalette switches the model into palette mode and resets its state.
func (m *Model) openPalette() tea.Cmd {
	m.paletteReturnMode = m.mode
	m.mode = modePalette
	m.paletteCursor = 0
	m.paletteInput.SetValue("")
	m.paletteInput.CursorEnd()
	m.paletteItems = m.buildPaletteItems()
	return m.paletteInput.Focus()
}

// closePalette returns to the previous mode.
func (m *Model) closePalette() {
	m.mode = m.paletteReturnMode
	m.paletteReturnMode = modeNormal
	m.paletteInput.Blur()
	m.paletteItems = nil
}

// buildPaletteItems computes the filtered palette entries for the current query.
func (m Model) buildPaletteItems() []PaletteItem {
	var items []PaletteItem
	if n := len(m.selectedTaskIDs); n > 0 {
		items = append(items,
			PaletteItem{Title: fmt.Sprintf("Lote: Cambiar estado (%d)", n), Hint: "s", Action: paletteActionBatchStatus},
			PaletteItem{Title: fmt.Sprintf("Lote: Cambiar prioridad (%d)", n), Hint: "p", Action: paletteActionBatchPrio},
			PaletteItem{Title: fmt.Sprintf("Lote: Asignar ciclo (%d)", n), Hint: "M", Action: paletteActionBatchCycle},
			PaletteItem{Title: fmt.Sprintf("Lote: Agregar label (%d)", n), Hint: "A", Action: paletteActionBatchLabel},
			PaletteItem{Title: fmt.Sprintf("Lote: Mover a proyecto (%d)", n), Hint: "m", Action: paletteActionMoveProject},
			PaletteItem{Title: fmt.Sprintf("Lote: Completar (%d)", n), Hint: "d", Action: paletteActionBatchDone},
			PaletteItem{Title: fmt.Sprintf("Lote: Eliminar (%d)", n), Hint: "x", Action: paletteActionBatchDelete},
			PaletteItem{Title: fmt.Sprintf("Limpiar selección (%d)", n), Hint: "esc", Action: paletteActionBatchClear},
		)
	}
	items = append(items, []PaletteItem{
		{Title: "Nueva tarea", Hint: "n", Action: paletteActionNewTask},
		{Title: "Mover a proyecto", Hint: "m", Action: paletteActionMoveProject},
		{Title: "Reanudar último timer", Hint: "R", Action: paletteActionResume},
		{Title: "Buscar", Hint: "/", Action: paletteActionSearch},
		{Title: "Filtrar por fecha", Hint: "f", Action: paletteActionDue},
		{Title: "Filtrar por label", Hint: "L", Action: paletteActionLabel},
		{Title: "Elegir proyecto", Hint: "P", Action: paletteActionProject},
		{Title: "Alternar ciclo activo", Hint: "c", Action: paletteActionCycle},
		{Title: "Resumen diario", Hint: "r", Action: paletteActionReview},
		{Title: "Agenda diaria (Hoy / Mañana)", Hint: "a", Action: paletteActionAgenda},
		{Title: "Planificar para Hoy", Hint: "hoy", Action: paletteActionPlanToday},
		{Title: "Planificar para Mañana", Hint: "mañana", Action: paletteActionPlanTomorrow},
		{Title: "Reportes de tiempo", Hint: "T", Action: paletteActionReports},
		{Title: "Matriz Eisenhower (2×2)", Hint: "E", Action: paletteActionEisenhower},
		{Title: "Presupuestos de tiempo", Hint: "T→b", Action: paletteActionBudget},
		{Title: "Diagnóstico de salud (doctor)", Hint: "diag", Action: paletteActionDoctor},
		{Title: "Snapshot: Crear copia local", Hint: "snap", Action: paletteActionSnapshot},
		{Title: "Snapshot: Restaurar copia local", Hint: "restore", Action: paletteActionSnapshotRestore},
		{Title: "Relación: vincular tarea (blocked_by / related)", Hint: "rel", Action: paletteActionRelAdd},
		{Title: "Relación: quitar vínculo", Hint: "unlink", Action: paletteActionRelDel},
		{Title: "Exportar tareas (JSON / MD)", Hint: "export", Action: paletteActionExport},
		{Title: "Importar tareas (JSON / MD)", Hint: "import", Action: paletteActionImport},
		{Title: "Exportar reporte de trabajo (MD / JSON)", Hint: "rep", Action: paletteActionReportExport},
		{Title: "Pomodoro", Hint: "o", Action: paletteActionPomodoro},
		{Title: "Metas de foco y pausas", Hint: "O", Action: paletteActionGoals},
		{Title: "Nuevo ciclo", Hint: "C", Action: paletteActionNewCycle},
		{Title: "Ciclos: Gestionar (listar/editar/activar/cerrar/borrar)", Hint: "ciclos", Action: paletteActionManageCycles},
		{Title: "Labels: Eliminar etiqueta global", Hint: "label", Action: paletteActionDeleteLabel},
		{Title: "Vistas: Eliminar vista guardada", Hint: "vista", Action: paletteActionDeleteView},
		{Title: "Nuevo proyecto", Hint: "N", Action: paletteActionNewProject},
		{Title: "Eliminar proyecto vacío", Hint: "proy", Action: paletteActionDeleteProject},
		{Title: "Sync: Sincronizar ahora (pull + push)", Hint: "S", Action: paletteActionSyncNow},
		{Title: "Sync: Pull desde remoto", Hint: "pull", Action: paletteActionSyncPull},
		{Title: "Sync: Push hacia remoto", Hint: "push", Action: paletteActionSyncPush},
		{Title: "Sync: Ver estado", Hint: "status", Action: paletteActionSyncStatus},
		{Title: "Sync: Configurar repositorio Git", Hint: "init", Action: paletteActionSyncInit},
		{Title: "Guardar vista actual", Hint: "saved", Action: paletteActionSaveView},
		{Title: "Limpiar filtros", Hint: "esc", Action: paletteActionClearFilter},
	}...)
	for _, view := range m.savedViews {
		items = append(items, PaletteItem{
			Title:    "Vista: " + view.Name,
			Hint:     "aplicar",
			Action:   paletteActionView,
			ViewName: view.Name,
		})
	}

	query := strings.ToLower(strings.TrimSpace(m.paletteInput.Value()))
	if query == "" {
		return items
	}

	// Jump entries are only offered while searching, to keep the default list short.
	for _, task := range m.allTasks {
		items = append(items, PaletteItem{
			Title:  "Tarea: " + task.Code + "  " + task.Title,
			Hint:   "ir",
			Action: paletteActionGotoTask,
			Target: task.Code,
		})
	}
	for _, project := range m.projects {
		items = append(items, PaletteItem{
			Title:  "Proyecto: " + project.Key + "  " + project.Name,
			Hint:   "filtrar",
			Action: paletteActionGotoProject,
			Target: project.Key,
		})
	}
	filtered := make([]PaletteItem, 0, len(items))
	for _, item := range items {
		haystack := strings.ToLower(item.Title + " " + item.Hint)
		if strings.Contains(haystack, query) {
			filtered = append(filtered, item)
		}
	}
	return filtered
}

func (m *Model) movePaletteCursor(delta int) {
	if len(m.paletteItems) == 0 {
		m.paletteCursor = 0
		return
	}
	m.paletteCursor += delta
	if m.paletteCursor < 0 {
		m.paletteCursor = len(m.paletteItems) - 1
	}
	if m.paletteCursor >= len(m.paletteItems) {
		m.paletteCursor = 0
	}
}

// executePaletteItem applies the entry under the cursor.
func (m Model) executePaletteItem() (Model, tea.Cmd) {
	if len(m.paletteItems) == 0 {
		m.closePalette()
		m.syncWidgets()
		return m, nil
	}
	if m.paletteCursor < 0 || m.paletteCursor >= len(m.paletteItems) {
		m.paletteCursor = 0
	}
	item := m.paletteItems[m.paletteCursor]
	m.closePalette()
	m.paletteInput.Blur()

	switch item.Action {
	case paletteActionNewTask:
		m.closeViewOverlays()
		m.mode = modeNewTask
		m.newTaskInput.Reset()
		cmd := m.newTaskInput.Focus()
		m.syncWidgets()
		return m, cmd
	case paletteActionResume:
		m.syncWidgets()
		return m, m.resumeLastTimerCmd()
	case paletteActionSearch:
		m.closeViewOverlays()
		m.mode = modeSearch
		m.searchInput.SetValue(m.searchQuery)
		m.searchInput.CursorEnd()
		cmd := m.searchInput.Focus()
		m.syncWidgets()
		return m, cmd
	case paletteActionNewCycle:
		m.startNewCycleForm()
		m.syncWidgets()
		return m, nil
	case paletteActionManageCycles:
		m.openCycleManager()
		m.syncWidgets()
		return m, nil
	case paletteActionDeleteLabel:
		m.openDeleteLabelModal()
		m.syncWidgets()
		return m, nil
	case paletteActionDeleteView:
		m.openDeleteViewModal()
		m.syncWidgets()
		return m, nil
	case paletteActionNewProject:
		m.startNewProjectForm()
		m.syncWidgets()
		return m, nil
	case paletteActionDeleteProject:
		m.startDeleteProjectMode()
		m.syncWidgets()
		return m, nil
	case paletteActionReview:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.reviewOpen = true
		m.reviewViewport.GotoTop()
		m.syncReviewViewport(false)
		return m, m.loadDailyReviewCmd()
	case paletteActionAgenda:
		m.closeViewOverlays()
		m.mode = modeNormal
		return m, m.openAgenda("")
	case paletteActionPlanToday, paletteActionPlanTomorrow:
		target := "today"
		if item.Action == paletteActionPlanTomorrow {
			target = "tomorrow"
		}
		refs := m.selectedTaskRefs()
		if len(refs) == 0 {
			if sel, ok := m.SelectedTask(); ok {
				refs = []string{sel.Code}
			}
		}
		if len(refs) == 0 {
			m.setFeedback("No hay tarea seleccionada para planificar", true)
			m.syncWidgets()
			return m, nil
		}
		m.closeViewOverlays()
		m.mode = modeNormal
		m.clearTaskSelection()
		m.syncWidgets()
		return m, m.planTasksCmd(refs, target, "")
	case paletteActionReports:
		m.closeViewOverlays()
		m.mode = modeNormal
		return m, m.openReports("")
	case paletteActionReportExport:
		m.startReportExportForm(m.reportPeriod, m.selectedProjectKey != "" || (m.filterActiveCycle && m.activeCycle != nil))
		m.syncWidgets()
		return m, nil
	case paletteActionEisenhower:
		m.openEisenhower()
		m.syncWidgets()
		return m, nil
	case paletteActionBudget:
		cmd := m.startBudgetForm(m.reportOpen)
		m.syncWidgets()
		return m, cmd
	case paletteActionDoctor:
		cmd := m.openDoctorModal()
		m.syncWidgets()
		return m, cmd
	case paletteActionRelAdd, paletteActionRelDel:
		cmd := m.startRelationForm(item.Action == paletteActionRelDel)
		m.syncWidgets()
		return m, cmd
	case paletteActionSnapshot:
		m.startSnapshotCreateForm()
		m.syncWidgets()
		return m, nil
	case paletteActionSnapshotRestore:
		m.startSnapshotRestoreForm()
		m.syncWidgets()
		return m, nil
	case paletteActionExport:
		m.startExportForm()
		m.syncWidgets()
		return m, nil
	case paletteActionImport:
		m.startImportForm()
		m.syncWidgets()
		return m, nil
	case paletteActionBatchStatus:
		m.closeViewOverlays()
		m.startBatchStatusMode()
		m.syncWidgets()
		return m, nil
	case paletteActionBatchPrio:
		m.closeViewOverlays()
		m.startBatchPriorityMode()
		m.syncWidgets()
		return m, nil
	case paletteActionBatchCycle:
		m.closeViewOverlays()
		m.startBatchCycleMode()
		m.syncWidgets()
		return m, nil
	case paletteActionBatchLabel:
		m.closeViewOverlays()
		cmd := m.startBatchLabelMode()
		m.syncWidgets()
		return m, cmd
	case paletteActionMoveProject:
		m.closeViewOverlays()
		m.startMoveProjectMode()
		m.syncWidgets()
		return m, nil
	case paletteActionBatchDone:
		m.closeViewOverlays()
		m.mode = modeNormal
		refs := m.selectedTaskRefs()
		m.clearTaskSelection()
		m.syncWidgets()
		if len(refs) == 0 {
			return m, nil
		}
		doneSt := domain.StatusDone
		return m, m.batchUpdateCmd(service.BatchUpdateInput{Refs: refs, Status: &doneSt}, fmt.Sprintf("%d tarea(s) completada(s)", len(refs)))
	case paletteActionBatchDelete:
		refs := m.selectedTaskRefs()
		if len(refs) == 0 {
			return m, nil
		}
		m.closeViewOverlays()
		m.mode = modeConfirmDeleteTask
		m.deletingTaskRefs = refs
		m.deletingTaskID = 0
		m.deletingTaskCode = ""
		m.syncWidgets()
		return m, nil
	case paletteActionBatchClear:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.clearTaskSelection()
		m.syncWidgets()
		return m, nil
	case paletteActionPomodoro:
		m.togglePomodoro()
		m.syncWidgets()
		return m, nil
	case paletteActionGoals:
		m.startFocusGoalsForm()
		m.syncWidgets()
		return m, nil
	case paletteActionDue:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.dueFilter = m.dueFilter.Next()
		m.applyFilter(0)
		if m.dueFilter == domain.DueAny {
			m.setFeedback("Filtro de fechas: todas", false)
		} else {
			m.setFeedback("Filtro de fechas: "+m.dueFilter.String(), false)
		}
		m.syncWidgets()
		return m, nil
	case paletteActionLabel:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.cycleLabelFilter()
		m.applyFilter(0)
		m.syncWidgets()
		return m, nil
	case paletteActionProject:
		m.closeViewOverlays()
		m.mode = modeNormal
		return m.openProjectMenu()
	case paletteActionCycle:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.toggleActiveCycleFilter()
		m.syncWidgets()
		return m, nil
	case paletteActionClearFilter:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.clearFilters()
		m.syncWidgets()
		return m, nil
	case paletteActionSyncNow:
		return m.triggerSyncNow()
	case paletteActionSyncPull:
		return m.triggerSyncPull()
	case paletteActionSyncPush:
		return m.triggerSyncPush()
	case paletteActionSyncStatus:
		if m.syncSvc == nil {
			m.setFeedback("Sync no disponible", true)
			m.syncWidgets()
			return m, nil
		}
		m.setFeedback("Consultando estado de sync...", false)
		m.syncWidgets()
		return m, m.syncStatusCmd(true, true)
	case paletteActionSyncInit:
		m.startSyncInitForm()
		m.syncWidgets()
		return m, nil
	case paletteActionSaveView:
		m.closeViewOverlays()
		m.mode = modeSaveView
		m.saveViewInput.SetValue("")
		m.saveViewInput.CursorEnd()
		cmd := m.saveViewInput.Focus()
		m.syncWidgets()
		return m, cmd
	case paletteActionView:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.applySavedView(item.ViewName)
		m.syncWidgets()
		return m, nil
	case paletteActionGotoTask:
		for _, task := range m.allTasks {
			if !strings.EqualFold(task.Code, item.Target) {
				continue
			}
			m.closeViewOverlays()
			m.mode = modeNormal
			m.filterMode = FilterAll
			m.dueFilter = domain.DueAny
			m.labelFilter = ""
			m.searchQuery = ""
			m.searchInput.Reset()
			m.selectedProjectKey = ""
			m.filterActiveCycle = false
			m.applyFilter(task.ID)
			return m, m.openDetail(task)
		}
		m.setFeedback("Tarea no encontrada: "+item.Target, true)
		m.syncWidgets()
		return m, nil
	case paletteActionGotoProject:
		m.closeViewOverlays()
		m.mode = modeNormal
		m.selectedProjectKey = item.Target
		m.applyFilter(0)
		m.setFeedback("Proyecto: "+item.Target, false)
		m.syncWidgets()
		return m, nil
	}
	m.syncWidgets()
	return m, nil
}

// toggleActiveCycleFilter flips the "only active cycle" filter.
func (m *Model) toggleActiveCycleFilter() {
	if m.activeCycle == nil {
		m.filterActiveCycle = false
		m.setFeedback("No hay ciclo activo", true)
		return
	}
	m.filterActiveCycle = !m.filterActiveCycle
	m.applyFilter(0)
	if m.filterActiveCycle {
		m.setFeedback("Filtro ciclo activo: "+m.activeCycle.Name, false)
	} else {
		m.setFeedback("Mostrando todos los ciclos", false)
	}
}

// clearFilters resets every view filter and the search query.
func (m *Model) clearFilters() {
	m.filterMode = FilterActive
	m.dueFilter = domain.DueAny
	m.selectedProjectKey = ""
	m.filterActiveCycle = false
	m.labelFilter = ""
	m.matrixFilter = MatrixAll
	m.searchQuery = ""
	m.searchInput.Reset()
	m.applyFilter(0)
	m.setFeedback("Filtros limpiados", false)
}

// currentSavedView snapshots the active filter combination.
func (m Model) currentSavedView(name string) SavedView {
	return SavedView{
		Name:        name,
		FilterMode:  int(m.filterMode),
		DueFilter:   int(m.dueFilter),
		ProjectKey:  m.selectedProjectKey,
		ActiveCycle: m.filterActiveCycle,
		Label:       m.labelFilter,
		Search:      m.searchQuery,
	}
}

// applySavedView restores a saved filter combination by name.
func (m *Model) applySavedView(name string) {
	for _, view := range m.savedViews {
		if !strings.EqualFold(view.Name, name) {
			continue
		}
		filterMode := FilterMode(view.FilterMode)
		switch filterMode {
		case FilterActive, FilterAll, FilterBacklog:
		default:
			filterMode = FilterActive
		}
		dueFilter := domain.DueFilter(view.DueFilter)
		if !dueFilter.Valid() {
			dueFilter = domain.DueAny
		}
		m.filterMode = filterMode
		m.dueFilter = dueFilter
		m.selectedProjectKey = view.ProjectKey
		m.filterActiveCycle = view.ActiveCycle
		m.labelFilter = view.Label
		m.matrixFilter = MatrixAll
		m.searchQuery = view.Search
		m.searchInput.SetValue(view.Search)
		m.applyFilter(0)
		m.setFeedback("Vista aplicada: "+view.Name, false)
		return
	}
	m.setFeedback("Vista no encontrada: "+name, true)
}

// saveCurrentView persists the current filters under the given name.
func (m *Model) saveCurrentView(name string) tea.Cmd {
	name = strings.TrimSpace(name)
	view := m.currentSavedView(name)
	replaced := false
	for i := range m.savedViews {
		if strings.EqualFold(m.savedViews[i].Name, name) {
			m.savedViews[i] = view
			replaced = true
			break
		}
	}
	if !replaced {
		m.savedViews = append(m.savedViews, view)
	}
	if m.viewStore != nil {
		viewsCopy := append([]SavedView(nil), m.savedViews...)
		store := m.viewStore
		if replaced {
			m.setFeedback("Vista actualizada: "+name, false)
		} else {
			m.setFeedback("Vista guardada: "+name, false)
		}
		return func() tea.Msg {
			return savedViewsSavedMsg{err: store.Save(viewsCopy)}
		}
	}
	if replaced {
		m.setFeedback("Vista actualizada: "+name, false)
	} else {
		m.setFeedback("Vista guardada: "+name, false)
	}
	return nil
}

func (m Model) updatePaletteMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.closePalette()
		m.syncWidgets()
		return m, nil
	case tea.KeyUp, tea.KeyCtrlP:
		m.movePaletteCursor(-1)
		return m, nil
	case tea.KeyDown, tea.KeyCtrlN:
		m.movePaletteCursor(1)
		return m, nil
	case tea.KeyEnter:
		return m.executePaletteItem()
	}

	var cmd tea.Cmd
	m.paletteInput, cmd = m.paletteInput.Update(msg)
	m.paletteItems = m.buildPaletteItems()
	m.paletteCursor = 0
	return m, cmd
}

func (m Model) updateSaveViewMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.saveViewInput.Blur()
		m.syncWidgets()
		return m, nil
	case tea.KeyEnter:
		name := strings.TrimSpace(m.saveViewInput.Value())
		if name == "" {
			m.setFeedback("El nombre de la vista es obligatorio", true)
			return m, nil
		}
		saveCmd := m.saveCurrentView(name)
		m.mode = modeNormal
		m.saveViewInput.Blur()
		m.syncWidgets()
		return m, saveCmd
	}

	var cmd tea.Cmd
	m.saveViewInput, cmd = m.saveViewInput.Update(msg)
	return m, cmd
}
