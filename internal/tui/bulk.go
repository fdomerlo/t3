package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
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

func (m *Model) toggleTaskSelection(taskID int64) {
	if m.selectedTaskIDs == nil {
		m.selectedTaskIDs = make(map[int64]bool)
	}
	if m.selectedTaskIDs[taskID] {
		delete(m.selectedTaskIDs, taskID)
	} else {
		m.selectedTaskIDs[taskID] = true
	}
}

func (m *Model) toggleSelectAllFiltered() {
	if len(m.filteredTasks) == 0 {
		return
	}
	if m.selectedTaskIDs == nil {
		m.selectedTaskIDs = make(map[int64]bool, len(m.filteredTasks))
	}
	allSelected := true
	for _, t := range m.filteredTasks {
		if !m.selectedTaskIDs[t.ID] {
			allSelected = false
			break
		}
	}
	if allSelected {
		for _, t := range m.filteredTasks {
			delete(m.selectedTaskIDs, t.ID)
		}
		return
	}
	for _, t := range m.filteredTasks {
		m.selectedTaskIDs[t.ID] = true
	}
}

func (m *Model) clearTaskSelection() {
	for id := range m.selectedTaskIDs {
		delete(m.selectedTaskIDs, id)
	}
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
	m.batchLabelInput.SetValue("")
	return m.batchLabelInput.Focus()
}

func (m Model) updateBatchLabelMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.batchLabelInput.Reset()
		m.batchLabelInput.Blur()
		m.syncWidgets()
		return m, nil
	case tea.KeyEnter:
		raw := strings.TrimSpace(m.batchLabelInput.Value())
		labels := domain.ParseLabels(raw)
		if len(labels) == 0 {
			m.setFeedback("Indicá al menos un label válido", true)
			m.syncWidgets()
			return m, nil
		}
		refs := m.selectedTaskRefs()
		m.mode = modeNormal
		m.batchLabelInput.Reset()
		m.batchLabelInput.Blur()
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
	var cmd tea.Cmd
	m.batchLabelInput, cmd = m.batchLabelInput.Update(msg)
	return m, cmd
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
	return strings.Join([]string{
		m.styles.ModalTitle.Render(fmt.Sprintf("Agregar labels (%d seleccionadas)", len(m.selectedTaskIDs))),
		m.batchLabelInput.View(),
		m.styles.ModalHint.Render(truncateText("Separados por coma (ej: backend,urgente) · Enter aplicar · Esc cancelar", innerW)),
	}, "\n")
}
