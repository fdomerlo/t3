package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

var batchStatuses = []domain.TaskStatus{
	domain.StatusBacklog,
	domain.StatusTodo,
	domain.StatusInProgress,
	domain.StatusDone,
	domain.StatusCanceled,
}

var batchPriorities = []domain.Priority{
	domain.PriorityNone,
	domain.PriorityLow,
	domain.PriorityMedium,
	domain.PriorityHigh,
	domain.PriorityUrgent,
}

func toggleIDInSet(set *map[int64]bool, id int64) {
	if *set == nil {
		*set = make(map[int64]bool)
	}
	if (*set)[id] {
		delete(*set, id)
	} else {
		(*set)[id] = true
	}
}

func toggleAllIDsInSet(set *map[int64]bool, ids []int64) {
	if len(ids) == 0 {
		return
	}
	if *set == nil {
		*set = make(map[int64]bool, len(ids))
	}
	allSelected := true
	for _, id := range ids {
		if !(*set)[id] {
			allSelected = false
			break
		}
	}
	if allSelected {
		for _, id := range ids {
			delete(*set, id)
		}
		return
	}
	for _, id := range ids {
		(*set)[id] = true
	}
}

func selectIDRangeInSet(set *map[int64]bool, ids []int64, fromIdx, toIdx int) {
	if len(ids) == 0 {
		return
	}
	if fromIdx > toIdx {
		fromIdx, toIdx = toIdx, fromIdx
	}
	if fromIdx < 0 {
		fromIdx = 0
	}
	if toIdx >= len(ids) {
		toIdx = len(ids) - 1
	}
	if *set == nil {
		*set = make(map[int64]bool, toIdx-fromIdx+1)
	}
	for i := fromIdx; i <= toIdx; i++ {
		(*set)[ids[i]] = true
	}
}

func clearIDSet(set map[int64]bool) {
	for id := range set {
		delete(set, id)
	}
}

func pruneIDSet(set map[int64]bool, validIDs []int64) {
	if len(set) == 0 {
		return
	}
	exists := make(map[int64]bool, len(validIDs))
	for _, id := range validIDs {
		exists[id] = true
	}
	for id := range set {
		if !exists[id] {
			delete(set, id)
		}
	}
}

func (m *Model) toggleTaskSelection(taskID int64) {
	toggleIDInSet(&m.selectedTaskIDs, taskID)
}

func (m *Model) toggleSelectAllFiltered() {
	ids := make([]int64, len(m.filteredTasks))
	for i, t := range m.filteredTasks {
		ids[i] = t.ID
	}
	toggleAllIDsInSet(&m.selectedTaskIDs, ids)
}

func (m *Model) clearTaskSelection() {
	clearIDSet(m.selectedTaskIDs)
}

func (m Model) selectedTaskRefs() []string {
	if len(m.selectedTaskIDs) == 0 {
		return nil
	}
	refs := make([]string, 0, len(m.selectedTaskIDs))
	for _, t := range m.allTasks {
		if m.selectedTaskIDs[t.ID] {
			refs = append(refs, t.Code)
		}
	}
	return refs
}

func (m *Model) pruneSelectedTaskIDs() {
	if len(m.selectedTaskIDs) == 0 {
		return
	}
	exists := make(map[int64]bool, len(m.allTasks))
	for _, t := range m.allTasks {
		exists[t.ID] = true
	}
	for id := range m.selectedTaskIDs {
		if !exists[id] {
			delete(m.selectedTaskIDs, id)
		}
	}
}

func (m *Model) startBatchStatusMode() {
	m.mode = modeBatchStatus
	m.batchStatusIdx = 1 // default to todo
	if sel, ok := m.SelectedTask(); ok {
		for i, st := range batchStatuses {
			if st == sel.Status {
				m.batchStatusIdx = i
				break
			}
		}
	}
}

func (m Model) updateBatchStatusMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyUp, tea.KeyShiftTab:
		m.batchStatusIdx = (m.batchStatusIdx + len(batchStatuses) - 1) % len(batchStatuses)
		return m, nil
	case tea.KeyRight, tea.KeyDown, tea.KeyTab, tea.KeySpace:
		m.batchStatusIdx = (m.batchStatusIdx + 1) % len(batchStatuses)
		return m, nil
	case tea.KeyEnter:
		return m.applyBatchStatus(batchStatuses[m.batchStatusIdx])
	}
	switch msg.String() {
	case "h":
		m.batchStatusIdx = (m.batchStatusIdx + len(batchStatuses) - 1) % len(batchStatuses)
	case "l":
		m.batchStatusIdx = (m.batchStatusIdx + 1) % len(batchStatuses)
	case "1", "2", "3", "4", "5":
		idx := int(msg.String()[0] - '1')
		if idx >= 0 && idx < len(batchStatuses) {
			return m.applyBatchStatus(batchStatuses[idx])
		}
	}
	return m, nil
}

func (m Model) applyBatchStatus(status domain.TaskStatus) (tea.Model, tea.Cmd) {
	refs := m.selectedTaskRefs()
	m.mode = modeNormal
	m.clearTaskSelection()
	m.syncWidgets()
	if len(refs) == 0 {
		return m, nil
	}
	return m, m.batchUpdateCmd(service.BatchUpdateInput{
		Refs:   refs,
		Status: &status,
	}, fmt.Sprintf("%d tarea(s) → %s", len(refs), status))
}

func (m *Model) startBatchPriorityMode() {
	m.mode = modeBatchPriority
	m.batchPriorityIdx = 2 // medium
	if sel, ok := m.SelectedTask(); ok {
		for i, p := range batchPriorities {
			if p == sel.Priority {
				m.batchPriorityIdx = i
				break
			}
		}
	}
}

func (m Model) updateBatchPriorityMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyUp, tea.KeyShiftTab:
		m.batchPriorityIdx = (m.batchPriorityIdx + len(batchPriorities) - 1) % len(batchPriorities)
		return m, nil
	case tea.KeyRight, tea.KeyDown, tea.KeyTab, tea.KeySpace:
		m.batchPriorityIdx = (m.batchPriorityIdx + 1) % len(batchPriorities)
		return m, nil
	case tea.KeyEnter:
		return m.applyBatchPriority(batchPriorities[m.batchPriorityIdx])
	}
	switch msg.String() {
	case "h":
		m.batchPriorityIdx = (m.batchPriorityIdx + len(batchPriorities) - 1) % len(batchPriorities)
	case "l":
		m.batchPriorityIdx = (m.batchPriorityIdx + 1) % len(batchPriorities)
	case "0", "1", "2", "3", "4":
		idx := int(msg.String()[0] - '0')
		if idx >= 0 && idx < len(batchPriorities) {
			return m.applyBatchPriority(batchPriorities[idx])
		}
	}
	return m, nil
}

func (m Model) applyBatchPriority(prio domain.Priority) (tea.Model, tea.Cmd) {
	refs := m.selectedTaskRefs()
	m.mode = modeNormal
	m.clearTaskSelection()
	m.syncWidgets()
	if len(refs) == 0 {
		return m, nil
	}
	return m, m.batchUpdateCmd(service.BatchUpdateInput{
		Refs:     refs,
		Priority: &prio,
	}, fmt.Sprintf("%d tarea(s) prioridad → %s", len(refs), prio.String()))
}

func (m *Model) startBatchCycleMode() {
	m.mode = modeBatchCycle
	if m.activeCycle != nil {
		id := m.activeCycle.ID
		m.batchCycleID = &id
	} else {
		m.batchCycleID = nil
	}
}

func (m Model) updateBatchCycleMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyUp, tea.KeyShiftTab:
		m.batchCycleID = m.cycleCycleSelection(m.batchCycleID, -1)
		return m, nil
	case tea.KeyRight, tea.KeyDown, tea.KeyTab, tea.KeySpace:
		m.batchCycleID = m.cycleCycleSelection(m.batchCycleID, 1)
		return m, nil
	case tea.KeyEnter:
		refs := m.selectedTaskRefs()
		var cycleID *int64
		clearCycle := m.batchCycleID == nil
		if m.batchCycleID != nil {
			id := *m.batchCycleID
			cycleID = &id
		}
		cycleLabel := m.cycleName(m.batchCycleID)
		m.mode = modeNormal
		m.clearTaskSelection()
		m.syncWidgets()
		if len(refs) == 0 {
			return m, nil
		}
		return m, m.batchUpdateCmd(service.BatchUpdateInput{
			Refs:       refs,
			CycleID:    cycleID,
			ClearCycle: clearCycle,
		}, fmt.Sprintf("%d tarea(s) → %s", len(refs), cycleLabel))
	}
	switch msg.String() {
	case "h":
		m.batchCycleID = m.cycleCycleSelection(m.batchCycleID, -1)
	case "l":
		m.batchCycleID = m.cycleCycleSelection(m.batchCycleID, 1)
	}
	return m, nil
}

func (m *Model) startBatchLabelMode() tea.Cmd {
	m.mode = modeBatchLabel
	m.batchLabelPicker.init(m.labels, nil, "filtrar o crear (coma para varios)...")
	if len(m.batchLabelPicker.options) == 0 {
		m.batchLabelPicker.typing = true
		return m.batchLabelPicker.input.Focus()
	}
	m.batchLabelPicker.typing = false
	return nil
}

func (m Model) applyBatchLabels(labels []string) (tea.Model, tea.Cmd) {
	refs := m.selectedTaskRefs()
	m.mode = modeNormal
	m.batchLabelPicker.input.Reset()
	m.batchLabelPicker.input.Blur()
	m.batchLabelPicker.typing = false
	m.clearTaskSelection()
	m.syncWidgets()
	if len(refs) == 0 {
		return m, nil
	}
	return m, m.batchUpdateCmd(service.BatchUpdateInput{
		Refs:      refs,
		AddLabels: labels,
	}, fmt.Sprintf("Labels añadidos a %d tarea(s)", len(refs)))
}

func (m Model) updateBatchLabelMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.batchLabelPicker.typing {
		switch msg.Type {
		case tea.KeyEsc:
			if len(m.batchLabelPicker.options) > 0 {
				m.batchLabelPicker.typing = false
				m.batchLabelPicker.input.SetValue("")
				m.batchLabelPicker.input.Blur()
				m.batchLabelPicker.clampCursor()
				m.syncWidgets()
				return m, nil
			}
			m.mode = modeNormal
			m.batchLabelPicker.input.Reset()
			m.batchLabelPicker.input.Blur()
			m.batchLabelPicker.typing = false
			m.syncWidgets()
			return m, nil
		case tea.KeyUp:
			m.batchLabelPicker.move(-1)
			return m, nil
		case tea.KeyDown:
			m.batchLabelPicker.move(1)
			return m, nil
		case tea.KeyTab:
			m.batchLabelPicker.toggleCurrent()
			return m, nil
		case tea.KeyEnter:
			added := m.batchLabelPicker.addFromInput()
			if len(m.labels) == 0 && len(added) > 0 {
				return m.applyBatchLabels(m.batchLabelPicker.selectedList())
			}
			if len(added) > 0 {
				m.batchLabelPicker.typing = false
				m.batchLabelPicker.input.Blur()
				m.syncWidgets()
				return m, nil
			}
			if sel := m.batchLabelPicker.selectedList(); len(sel) > 0 {
				return m.applyBatchLabels(sel)
			}
			m.setFeedback("Seleccioná o creá al menos un label", true)
			m.syncWidgets()
			return m, nil
		}
		var cmd tea.Cmd
		m.batchLabelPicker.input, cmd = m.batchLabelPicker.input.Update(msg)
		m.batchLabelPicker.clampCursor()
		return m, cmd
	}

	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.batchLabelPicker.input.Reset()
		m.batchLabelPicker.input.Blur()
		m.syncWidgets()
		return m, nil
	case tea.KeyUp:
		m.batchLabelPicker.move(-1)
		return m, nil
	case tea.KeyDown:
		m.batchLabelPicker.move(1)
		return m, nil
	case tea.KeySpace:
		m.batchLabelPicker.toggleCurrent()
		return m, nil
	case tea.KeyEnter:
		labels := m.batchLabelPicker.selectedList()
		if len(labels) == 0 {
			m.setFeedback("Seleccioná o creá al menos un label", true)
			m.syncWidgets()
			return m, nil
		}
		return m.applyBatchLabels(labels)
	}
	switch msg.String() {
	case "j":
		m.batchLabelPicker.move(1)
	case "k":
		m.batchLabelPicker.move(-1)
	case "/", "+", "n":
		m.batchLabelPicker.typing = true
		cmd := m.batchLabelPicker.input.Focus()
		m.syncWidgets()
		return m, cmd
	}
	return m, nil
}

func (m *Model) startMoveProjectMode() {
	if len(m.projects) == 0 {
		m.setFeedback("No hay proyectos disponibles", true)
		return
	}
	refs := m.selectedTaskRefs()
	var currentProjectID int64
	if len(refs) == 0 {
		sel, ok := m.SelectedTask()
		if !ok {
			m.setFeedback("No hay tarea seleccionada para mover", true)
			return
		}
		refs = []string{sel.Code}
		currentProjectID = sel.ProjectID
	} else {
		for _, t := range m.allTasks {
			if m.selectedTaskIDs[t.ID] {
				currentProjectID = t.ProjectID
				break
			}
		}
	}

	m.moveProjectRefs = refs
	m.mode = modeBatchProject
	m.batchProjectIdx = 0
	if len(m.projects) > 1 {
		for i, p := range m.projects {
			if p.ID != currentProjectID {
				m.batchProjectIdx = i
				break
			}
		}
	}
}

func (m Model) updateBatchProjectMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if len(m.projects) == 0 {
		m.mode = modeNormal
		m.moveProjectRefs = nil
		m.syncWidgets()
		return m, nil
	}
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.moveProjectRefs = nil
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyUp, tea.KeyShiftTab:
		m.batchProjectIdx = (m.batchProjectIdx + len(m.projects) - 1) % len(m.projects)
		return m, nil
	case tea.KeyRight, tea.KeyDown, tea.KeyTab, tea.KeySpace:
		m.batchProjectIdx = (m.batchProjectIdx + 1) % len(m.projects)
		return m, nil
	case tea.KeyEnter:
		if len(m.projects) == 0 {
			m.mode = modeNormal
			m.moveProjectRefs = nil
			m.syncWidgets()
			return m, nil
		}
		if m.batchProjectIdx < 0 || m.batchProjectIdx >= len(m.projects) {
			m.batchProjectIdx = 0
		}
		return m.applyMoveProject(m.projects[m.batchProjectIdx])
	}
	switch s := msg.String(); {
	case s == "h":
		m.batchProjectIdx = (m.batchProjectIdx + len(m.projects) - 1) % len(m.projects)
	case s == "l":
		m.batchProjectIdx = (m.batchProjectIdx + 1) % len(m.projects)
	case len(s) == 1 && s[0] >= '1' && s[0] <= '9':
		idx := int(s[0] - '1')
		if idx >= 0 && idx < len(m.projects) {
			return m.applyMoveProject(m.projects[idx])
		}
	}
	return m, nil
}

func (m Model) applyMoveProject(proj domain.Project) (tea.Model, tea.Cmd) {
	refs := m.moveProjectRefs
	m.mode = modeNormal
	m.moveProjectRefs = nil
	m.clearTaskSelection()
	m.syncWidgets()
	if len(refs) == 0 {
		return m, nil
	}
	feedback := fmt.Sprintf("%d tarea(s) movida(s) a %s", len(refs), proj.Key)
	if len(refs) == 1 {
		feedback = fmt.Sprintf("%s movida a %s", refs[0], proj.Key)
	}
	return m, m.batchUpdateCmd(service.BatchUpdateInput{
		Refs:       refs,
		ProjectKey: proj.Key,
	}, feedback)
}

func (m Model) projectKeyByID(projectID int64) string {
	for _, p := range m.projects {
		if p.ID == projectID {
			return p.Key
		}
	}
	return ""
}

func (m Model) cycleProjectSelection(currentID int64, delta int) int64 {
	if len(m.projects) == 0 {
		return currentID
	}
	idx := 0
	for i, p := range m.projects {
		if p.ID == currentID {
			idx = i
			break
		}
	}
	next := (idx + delta + len(m.projects)) % len(m.projects)
	return m.projects[next].ID
}

func (m Model) batchUpdateCmd(input service.BatchUpdateInput, successMsg string) tea.Cmd {
	return func() tea.Msg {
		if _, err := m.taskSvc.BatchUpdate(m.ctx, input); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, successMsg)()
	}
}

func (m Model) batchDeleteCmd(refs []string) tea.Cmd {
	return func() tea.Msg {
		deleted, err := m.taskSvc.BatchDelete(m.ctx, refs)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		msg := fmt.Sprintf("%d tarea(s) eliminada(s)", len(deleted))
		if len(deleted) == 1 {
			msg = fmt.Sprintf("Tarea %s eliminada", deleted[0].Code)
		}
		return m.loadDataCmd(0, msg)()
	}
}

func (m Model) renderBatchStatusModal(innerW int) string {
	var pills []string
	for i, st := range batchStatuses {
		label := fmt.Sprintf("[%d] %s", i+1, st)
		if i == m.batchStatusIdx {
			pills = append(pills, m.styles.TabActive.Render(label))
		} else {
			pills = append(pills, m.styles.TabInactive.Render(label))
		}
	}
	return strings.Join([]string{
		m.styles.ModalTitle.Render(fmt.Sprintf("Cambiar estado (%d seleccionadas)", len(m.selectedTaskIDs))),
		truncateText(strings.Join(pills, " "), innerW),
		m.styles.ModalHint.Render(truncateText("1-5 elegir directo · ←/→ mover · Enter aplicar · Esc cancelar", innerW)),
	}, "\n")
}

func (m Model) renderBatchPriorityModal(innerW int) string {
	var pills []string
	for i, p := range batchPriorities {
		label := fmt.Sprintf("[%d] %s", i, p.String())
		if i == m.batchPriorityIdx {
			pills = append(pills, m.styles.TabActive.Render(label))
		} else {
			pills = append(pills, m.styles.TabInactive.Render(label))
		}
	}
	return strings.Join([]string{
		m.styles.ModalTitle.Render(fmt.Sprintf("Cambiar prioridad (%d seleccionadas)", len(m.selectedTaskIDs))),
		truncateText(strings.Join(pills, " "), innerW),
		m.styles.ModalHint.Render(truncateText("0-4 elegir directo · ←/→ mover · Enter aplicar · Esc cancelar", innerW)),
	}, "\n")
}

func (m Model) renderBatchCycleModal(innerW int) string {
	return strings.Join([]string{
		m.styles.ModalTitle.Render(fmt.Sprintf("Asignar ciclo (%d seleccionadas)", len(m.selectedTaskIDs))),
		truncateText("Ciclo: "+m.cycleName(m.batchCycleID), innerW),
		m.styles.ModalHint.Render(truncateText("←/→ cambiar ciclo · Enter aplicar · Esc cancelar", innerW)),
	}, "\n")
}

func (m Model) renderBatchLabelModal(innerW int) string {
	lines := []string{
		m.styles.ModalTitle.Render(fmt.Sprintf("Agregar labels (%d seleccionadas)", len(m.selectedTaskIDs))),
	}
	lines = append(lines, m.batchLabelPicker.renderRows(m.styles, innerW, 6, true)...)
	hint := "j/k mover · Space marcar · / filtrar/nueva · Enter aplicar · Esc cancelar"
	if m.batchLabelPicker.typing {
		if len(m.batchLabelPicker.options) == 0 {
			hint = "Separados por coma (ej: backend,urgente) · Enter aplicar · Esc cancelar"
		} else {
			hint = "Filtrar o crear (coma varios) · Tab marcar · Enter añadir/aplicar · Esc volver"
		}
	}
	lines = append(lines, m.styles.ModalHint.Render(truncateText(hint, innerW)))
	return strings.Join(lines, "\n")
}

func (m Model) renderBatchProjectModal(innerW int) string {
	title := fmt.Sprintf("Mover a proyecto (%d seleccionadas)", len(m.moveProjectRefs))
	if len(m.moveProjectRefs) == 1 {
		title = fmt.Sprintf("Mover %s a proyecto", m.moveProjectRefs[0])
	}
	var pills []string
	for i, p := range m.projects {
		label := fmt.Sprintf("[%d] %s", i+1, p.Key)
		if i == m.batchProjectIdx {
			pills = append(pills, m.styles.TabActive.Render(label))
		} else {
			pills = append(pills, m.styles.TabInactive.Render(label))
		}
	}
	return strings.Join([]string{
		m.styles.ModalTitle.Render(title),
		truncateText(strings.Join(pills, " "), innerW),
		m.styles.ModalHint.Render(truncateText("1-9 elegir directo · ←/→ mover · Enter aplicar · Esc cancelar", innerW)),
	}, "\n")
}
