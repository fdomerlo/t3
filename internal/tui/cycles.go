package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

const manageModalMaxVisible = 8

func clampListWindow(cursor, total, maxVisible int) (clamped, start, end int) {
	if total <= 0 {
		return 0, 0, 0
	}
	if cursor < 0 {
		cursor = 0
	}
	if cursor >= total {
		cursor = total - 1
	}
	if total <= maxVisible {
		return cursor, 0, total
	}
	start = 0
	if cursor >= maxVisible {
		start = cursor - maxVisible + 1
	}
	end = start + maxVisible
	if end > total {
		end = total
		start = end - maxVisible
	}
	return cursor, start, end
}

func (m *Model) openCycleManager() {
	m.closeViewOverlays()
	m.mode = modeCycleManager
	m.cyclePendingAction = ""
	m.cycleCloseNextID = nil
	m.cycleManagerCursor = 0
	if m.activeCycle != nil {
		for i, c := range m.cycles {
			if c.ID == m.activeCycle.ID {
				m.cycleManagerCursor = i
				break
			}
		}
	}
	m.clampCycleManagerCursor()
}

func (m *Model) clampCycleManagerCursor() {
	if len(m.cycles) == 0 {
		m.cycleManagerCursor = 0
		m.cyclePendingAction = ""
		m.cycleCloseNextID = nil
		return
	}
	if m.cycleManagerCursor < 0 {
		m.cycleManagerCursor = 0
	}
	if m.cycleManagerCursor >= len(m.cycles) {
		m.cycleManagerCursor = len(m.cycles) - 1
	}
}

func (m Model) cycleTaskCounts() map[int64]int {
	counts := make(map[int64]int, len(m.cycles))
	for _, t := range m.allTasks {
		if t.CycleID != nil {
			counts[*t.CycleID]++
		}
	}
	return counts
}

func (m Model) cycleCloseCandidates(closingID int64) []*int64 {
	out := []*int64{nil}
	for _, c := range m.cycles {
		if c.ID == closingID || c.Status == domain.CycleStatusClosed {
			continue
		}
		id := c.ID
		out = append(out, &id)
	}
	return out
}

func (m Model) stepCloseNextCycle(closingID int64, cur *int64, step int) *int64 {
	cands := m.cycleCloseCandidates(closingID)
	if len(cands) <= 1 {
		return nil
	}
	idx := 0
	if cur != nil {
		for i, cid := range cands {
			if cid != nil && *cid == *cur {
				idx = i
				break
			}
		}
	}
	next := (idx + step + len(cands)) % len(cands)
	return cands[next]
}

func (m *Model) startEditCycleForm(c domain.Cycle) {
	m.mode = modeEditCycle
	m.editingCycleID = c.ID
	m.cyclePendingAction = ""
	m.cycleFieldIdx = 0
	m.cycleNameInput.SetValue(c.Name)
	m.cycleNameInput.CursorEnd()
	m.cycleStartInput.SetValue(c.StartDate.Format("2006-01-02"))
	m.cycleStartInput.CursorEnd()
	m.cycleEndInput.SetValue(c.EndDate.Format("2006-01-02"))
	m.cycleEndInput.CursorEnd()
	m.focusNewCycleField(0)
}

func (m Model) updateCycleManagerMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.clampCycleManagerCursor()
	if m.cyclePendingAction != "" && len(m.cycles) > 0 {
		target := m.cycles[m.cycleManagerCursor]
		switch msg.Type {
		case tea.KeyEsc:
			m.cyclePendingAction = ""
			m.cycleCloseNextID = nil
			m.syncWidgets()
			return m, nil
		case tea.KeyLeft:
			if m.cyclePendingAction == "close" {
				m.cycleCloseNextID = m.stepCloseNextCycle(target.ID, m.cycleCloseNextID, -1)
				return m, nil
			}
		case tea.KeyRight:
			if m.cyclePendingAction == "close" {
				m.cycleCloseNextID = m.stepCloseNextCycle(target.ID, m.cycleCloseNextID, 1)
				return m, nil
			}
		case tea.KeyEnter:
			action := m.cyclePendingAction
			nextID := m.cycleCloseNextID
			m.cyclePendingAction = ""
			m.cycleCloseNextID = nil
			m.syncWidgets()
			if action == "close" {
				return m, m.closeCycleCmd(target.ID, nextID)
			}
			return m, m.deleteCycleCmd(target.ID, target.Name)
		}
		switch strings.ToLower(msg.String()) {
		case "y", "s":
			action := m.cyclePendingAction
			nextID := m.cycleCloseNextID
			m.cyclePendingAction = ""
			m.cycleCloseNextID = nil
			m.syncWidgets()
			if action == "close" {
				return m, m.closeCycleCmd(target.ID, nextID)
			}
			return m, m.deleteCycleCmd(target.ID, target.Name)
		case "n":
			m.cyclePendingAction = ""
			m.cycleCloseNextID = nil
			m.syncWidgets()
			return m, nil
		case "h":
			if m.cyclePendingAction == "close" {
				m.cycleCloseNextID = m.stepCloseNextCycle(target.ID, m.cycleCloseNextID, -1)
			}
		case "l":
			if m.cyclePendingAction == "close" {
				m.cycleCloseNextID = m.stepCloseNextCycle(target.ID, m.cycleCloseNextID, 1)
			}
		}
		return m, nil
	}

	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyUp:
		if len(m.cycles) > 0 {
			m.cycleManagerCursor = (m.cycleManagerCursor + len(m.cycles) - 1) % len(m.cycles)
		}
		return m, nil
	case tea.KeyDown:
		if len(m.cycles) > 0 {
			m.cycleManagerCursor = (m.cycleManagerCursor + 1) % len(m.cycles)
		}
		return m, nil
	case tea.KeyEnter:
		if len(m.cycles) > 0 {
			m.startEditCycleForm(m.cycles[m.cycleManagerCursor])
			m.syncWidgets()
		}
		return m, nil
	case tea.KeyDelete:
		if len(m.cycles) > 0 {
			m.cyclePendingAction = "delete"
			m.syncWidgets()
		}
		return m, nil
	}

	switch msg.String() {
	case "q":
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case "k":
		if len(m.cycles) > 0 {
			m.cycleManagerCursor = (m.cycleManagerCursor + len(m.cycles) - 1) % len(m.cycles)
		}
	case "j":
		if len(m.cycles) > 0 {
			m.cycleManagerCursor = (m.cycleManagerCursor + 1) % len(m.cycles)
		}
	case "n":
		m.startNewCycleForm()
		m.syncWidgets()
	case "e":
		if len(m.cycles) > 0 {
			m.startEditCycleForm(m.cycles[m.cycleManagerCursor])
			m.syncWidgets()
		}
	case "a":
		if len(m.cycles) > 0 {
			target := m.cycles[m.cycleManagerCursor]
			if target.Status == domain.CycleStatusActive {
				m.setFeedback("El ciclo ya está activo: "+target.Name, false)
				m.syncWidgets()
				return m, nil
			}
			return m, m.activateCycleCmd(target.ID)
		}
	case "c":
		if len(m.cycles) > 0 {
			target := m.cycles[m.cycleManagerCursor]
			if target.Status == domain.CycleStatusClosed {
				m.setFeedback("El ciclo ya está cerrado: "+target.Name, false)
				m.syncWidgets()
				return m, nil
			}
			m.cyclePendingAction = "close"
			m.cycleCloseNextID = nil
			m.syncWidgets()
		}
	case "x":
		if len(m.cycles) > 0 {
			m.cyclePendingAction = "delete"
			m.syncWidgets()
		}
	}
	return m, nil
}

func (m Model) updateEditCycleMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 3
	switch msg.Type {
	case tea.KeyEsc:
		m.focusNewCycleField(-1)
		m.editingCycleID = 0
		m.mode = modeCycleManager
		m.syncWidgets()
		return m, nil
	case tea.KeyTab, tea.KeyDown:
		m.focusNewCycleField((m.cycleFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil
	case tea.KeyShiftTab, tea.KeyUp:
		m.focusNewCycleField((m.cycleFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil
	case tea.KeyEnter:
		name := strings.TrimSpace(m.cycleNameInput.Value())
		if name == "" {
			m.setFeedback("El nombre del ciclo no puede estar vacío", true)
			m.syncWidgets()
			return m, nil
		}
		start, err := parseCycleDate(m.cycleStartInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		end, err := parseCycleDate(m.cycleEndInput.Value())
		if err != nil {
			m.setFeedback(err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if !start.IsZero() && !end.IsZero() && end.Before(start) {
			m.setFeedback("La fecha de fin no puede ser anterior al inicio", true)
			m.syncWidgets()
			return m, nil
		}
		id := m.editingCycleID
		m.focusNewCycleField(-1)
		m.editingCycleID = 0
		m.mode = modeCycleManager
		m.syncWidgets()
		return m, m.updateCycleCmd(service.UpdateCycleInput{
			ID:        id,
			Name:      name,
			StartDate: start,
			EndDate:   end,
		})
	}

	var cmd tea.Cmd
	switch m.cycleFieldIdx {
	case 0:
		m.cycleNameInput, cmd = m.cycleNameInput.Update(msg)
	case 1:
		m.cycleStartInput, cmd = m.cycleStartInput.Update(msg)
	case 2:
		m.cycleEndInput, cmd = m.cycleEndInput.Update(msg)
	}
	return m, cmd
}

func (m Model) updateCycleCmd(input service.UpdateCycleInput) tea.Cmd {
	return func() tea.Msg {
		if m.cycleSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("cycle service not configured")}
		}
		updated, err := m.cycleSvc.Update(m.ctx, input)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		msg := fmt.Sprintf("Ciclo actualizado: %s (%s..%s)", updated.Name, updated.StartDate.Format("2006-01-02"), updated.EndDate.Format("2006-01-02"))
		return m.loadDataCmd(0, msg)()
	}
}

func (m Model) activateCycleCmd(id int64) tea.Cmd {
	return func() tea.Msg {
		if m.cycleSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("cycle service not configured")}
		}
		activated, err := m.cycleSvc.Activate(m.ctx, id)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Ciclo activado: %s", activated.Name))()
	}
}

func (m Model) closeCycleCmd(id int64, nextID *int64) tea.Cmd {
	return func() tea.Msg {
		if m.cycleSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("cycle service not configured")}
		}
		outcome, err := m.cycleSvc.Close(m.ctx, id, nextID)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		msg := fmt.Sprintf("Ciclo cerrado: %s", outcome.Cycle.Name)
		if outcome.MigratedTasks > 0 {
			msg = fmt.Sprintf("Ciclo cerrado: %s (%d migrada(s))", outcome.Cycle.Name, outcome.MigratedTasks)
		}
		return m.loadDataCmd(0, msg)()
	}
}

func (m Model) deleteCycleCmd(id int64, name string) tea.Cmd {
	return func() tea.Msg {
		if m.cycleSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("cycle service not configured")}
		}
		if err := m.cycleSvc.Delete(m.ctx, id); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Ciclo eliminado: %s", name))()
	}
}

func (m Model) renderCycleManagerModal(innerW int) string {
	lines := []string{m.styles.ModalTitle.Render("Gestionar ciclos")}
	if len(m.cycles) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin ciclos creados. Pulsa 'n' para crear uno.", innerW)))
		lines = append(lines, m.styles.ModalHint.Render(truncateText("n nuevo · Esc cerrar", innerW)))
		return strings.Join(lines, "\n")
	}

	counts := m.cycleTaskCounts()
	cursor, start, end := clampListWindow(m.cycleManagerCursor, len(m.cycles), manageModalMaxVisible)
	for i := start; i < end; i++ {
		c := m.cycles[i]
		prefix := "  "
		if i == cursor {
			prefix = "▶ "
		}
		row := fmt.Sprintf(
			"%s#%-2d %-10s %s..%s  (%d)  %s",
			prefix,
			c.ID,
			"["+string(c.Status)+"]",
			c.StartDate.Format("2006-01-02"),
			c.EndDate.Format("2006-01-02"),
			counts[c.ID],
			c.Name,
		)
		row = truncateText(row, innerW)
		if i == cursor {
			lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
		} else {
			lines = append(lines, m.styles.RowNormal.Render(row))
		}
	}

	if m.cyclePendingAction == "delete" {
		target := m.cycles[cursor]
		lines = append(lines, m.styles.FeedbackErr.Render(truncateText(fmt.Sprintf("¿Eliminar ciclo '%s'? (y/Enter confirmar · n/Esc cancelar)", target.Name), innerW)))
	} else if m.cyclePendingAction == "close" {
		target := m.cycles[cursor]
		nextName := "No migrar"
		if m.cycleCloseNextID != nil {
			nextName = m.cycleName(m.cycleCloseNextID)
		}
		lines = append(lines, m.styles.StatusInProgress.Render(truncateText(fmt.Sprintf("¿Cerrar '%s'? Migrar pendientes → %s  (←/→ · y/Enter · n/Esc)", target.Name, nextName), innerW)))
	} else {
		hint := "j/k mover · e/Enter editar · a activar · c cerrar · x borrar · n nuevo · Esc volver"
		lines = append(lines, m.styles.ModalHint.Render(truncateText(hint, innerW)))
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderEditCycleForm(innerW int) string {
	fieldLabel := func(idx int, label, value string) string {
		prefix := "  "
		if m.cycleFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-7s %s", prefix, label, value), innerW)
	}
	lines := []string{
		m.styles.ModalTitle.Render(fmt.Sprintf("Editar ciclo #%d", m.editingCycleID)),
		fieldLabel(0, "Nombre", m.cycleNameInput.View()),
		fieldLabel(1, "Inicio", m.cycleStartInput.View()),
		fieldLabel(2, "Fin", m.cycleEndInput.View()),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · Enter guardar · Esc volver", innerW)),
	}
	return strings.Join(lines, "\n")
}

// --- Delete Global Label ---

func (m *Model) openDeleteLabelModal() {
	if m.labelSvc == nil {
		m.setFeedback("Servicio de labels no disponible", true)
		return
	}
	m.closeViewOverlays()
	m.mode = modeDeleteLabel
	m.deleteLabelCursor = 0
	m.deleteLabelConfirm = false
}

func (m *Model) clampDeleteLabelCursor() {
	if len(m.labels) == 0 {
		m.deleteLabelCursor = 0
		m.deleteLabelConfirm = false
		return
	}
	if m.deleteLabelCursor < 0 {
		m.deleteLabelCursor = 0
	}
	if m.deleteLabelCursor >= len(m.labels) {
		m.deleteLabelCursor = len(m.labels) - 1
	}
}

func (m Model) labelTaskCounts() map[string]int {
	counts := make(map[string]int, len(m.labels))
	for _, t := range m.allTasks {
		for _, lbl := range t.Labels {
			counts[domain.NormalizeLabel(lbl)]++
		}
	}
	return counts
}

func (m Model) updateDeleteLabelMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.clampDeleteLabelCursor()
	if m.deleteLabelConfirm && len(m.labels) > 0 {
		target := m.labels[m.deleteLabelCursor]
		switch msg.Type {
		case tea.KeyEsc:
			m.deleteLabelConfirm = false
			m.syncWidgets()
			return m, nil
		case tea.KeyEnter:
			m.deleteLabelConfirm = false
			m.syncWidgets()
			return m, m.deleteLabelCmd(target.Name)
		}
		switch strings.ToLower(msg.String()) {
		case "y", "s":
			m.deleteLabelConfirm = false
			m.syncWidgets()
			return m, m.deleteLabelCmd(target.Name)
		case "n":
			m.deleteLabelConfirm = false
			m.syncWidgets()
			return m, nil
		}
		return m, nil
	}

	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyUp:
		if len(m.labels) > 0 {
			m.deleteLabelCursor = (m.deleteLabelCursor + len(m.labels) - 1) % len(m.labels)
		}
		return m, nil
	case tea.KeyDown:
		if len(m.labels) > 0 {
			m.deleteLabelCursor = (m.deleteLabelCursor + 1) % len(m.labels)
		}
		return m, nil
	case tea.KeyEnter, tea.KeyDelete:
		if len(m.labels) > 0 {
			m.deleteLabelConfirm = true
			m.syncWidgets()
		}
		return m, nil
	}
	switch msg.String() {
	case "q":
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case "k":
		if len(m.labels) > 0 {
			m.deleteLabelCursor = (m.deleteLabelCursor + len(m.labels) - 1) % len(m.labels)
		}
	case "j":
		if len(m.labels) > 0 {
			m.deleteLabelCursor = (m.deleteLabelCursor + 1) % len(m.labels)
		}
	case "x":
		if len(m.labels) > 0 {
			m.deleteLabelConfirm = true
			m.syncWidgets()
		}
	}
	return m, nil
}

func (m Model) deleteLabelCmd(name string) tea.Cmd {
	return func() tea.Msg {
		if m.labelSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("label service not configured")}
		}
		if err := m.labelSvc.Delete(m.ctx, name); err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Label eliminado: %s", name))()
	}
}

func (m Model) renderDeleteLabelModal(innerW int) string {
	lines := []string{m.styles.ModalTitle.Render("Eliminar etiqueta global")}
	if len(m.labels) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin etiquetas creadas.", innerW)))
		lines = append(lines, m.styles.ModalHint.Render(truncateText("Esc cerrar", innerW)))
		return strings.Join(lines, "\n")
	}

	counts := m.labelTaskCounts()
	cursor, start, end := clampListWindow(m.deleteLabelCursor, len(m.labels), manageModalMaxVisible)
	for i := start; i < end; i++ {
		lbl := m.labels[i]
		prefix := "  "
		if i == cursor {
			prefix = "▶ "
		}
		row := truncateText(fmt.Sprintf("%s%s  (%d tareas)", prefix, lbl.Name, counts[domain.NormalizeLabel(lbl.Name)]), innerW)
		if i == cursor {
			lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
		} else {
			lines = append(lines, m.styles.RowNormal.Render(row))
		}
	}
	if m.deleteLabelConfirm {
		target := m.labels[cursor]
		lines = append(lines, m.styles.FeedbackErr.Render(truncateText(fmt.Sprintf("¿Eliminar label '%s' de %d tarea(s)? (y/Enter · n/Esc)", target.Name, counts[domain.NormalizeLabel(target.Name)]), innerW)))
	} else {
		lines = append(lines, m.styles.ModalHint.Render(truncateText("j/k mover · x/Enter eliminar · Esc volver", innerW)))
	}
	return strings.Join(lines, "\n")
}

// --- Delete Saved View ---

func (m *Model) openDeleteViewModal() {
	m.closeViewOverlays()
	m.mode = modeDeleteView
	m.deleteViewCursor = 0
}

func (m *Model) deleteSavedViewAt(idx int) tea.Cmd {
	if idx < 0 || idx >= len(m.savedViews) {
		return nil
	}
	name := m.savedViews[idx].Name
	m.savedViews = append(m.savedViews[:idx], m.savedViews[idx+1:]...)
	if len(m.savedViews) == 0 {
		m.deleteViewCursor = 0
		m.mode = modeNormal
	} else if m.deleteViewCursor >= len(m.savedViews) {
		m.deleteViewCursor = len(m.savedViews) - 1
	}
	m.setFeedback("Vista eliminada: "+name, false)
	if m.viewStore == nil {
		return nil
	}
	viewsCopy := append([]SavedView(nil), m.savedViews...)
	store := m.viewStore
	return func() tea.Msg {
		return savedViewsSavedMsg{err: store.Save(viewsCopy)}
	}
}

func (m Model) updateDeleteViewMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyUp:
		if len(m.savedViews) > 0 {
			m.deleteViewCursor = (m.deleteViewCursor + len(m.savedViews) - 1) % len(m.savedViews)
		}
		return m, nil
	case tea.KeyDown:
		if len(m.savedViews) > 0 {
			m.deleteViewCursor = (m.deleteViewCursor + 1) % len(m.savedViews)
		}
		return m, nil
	case tea.KeyEnter, tea.KeyDelete:
		cmd := m.deleteSavedViewAt(m.deleteViewCursor)
		m.syncWidgets()
		return m, cmd
	}
	switch msg.String() {
	case "q":
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case "k":
		if len(m.savedViews) > 0 {
			m.deleteViewCursor = (m.deleteViewCursor + len(m.savedViews) - 1) % len(m.savedViews)
		}
	case "j":
		if len(m.savedViews) > 0 {
			m.deleteViewCursor = (m.deleteViewCursor + 1) % len(m.savedViews)
		}
	case "x":
		cmd := m.deleteSavedViewAt(m.deleteViewCursor)
		m.syncWidgets()
		return m, cmd
	}
	return m, nil
}

func (m Model) renderDeleteViewModal(innerW int) string {
	lines := []string{m.styles.ModalTitle.Render("Eliminar vista guardada")}
	if len(m.savedViews) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin vistas guardadas.", innerW)))
		lines = append(lines, m.styles.ModalHint.Render(truncateText("Esc cerrar", innerW)))
		return strings.Join(lines, "\n")
	}

	cursor, start, end := clampListWindow(m.deleteViewCursor, len(m.savedViews), manageModalMaxVisible)
	for i := start; i < end; i++ {
		v := m.savedViews[i]
		prefix := "  "
		if i == cursor {
			prefix = "▶ "
		}
		row := truncateText(fmt.Sprintf("%s%s", prefix, v.Name), innerW)
		if i == cursor {
			lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
		} else {
			lines = append(lines, m.styles.RowNormal.Render(row))
		}
	}
	lines = append(lines, m.styles.ModalHint.Render(truncateText("j/k mover · x/Enter eliminar · Esc volver", innerW)))
	return strings.Join(lines, "\n")
}
