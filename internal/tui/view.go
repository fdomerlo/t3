package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"
)

func (m Model) View() string {
	w := m.width
	if w < 24 {
		w = 24
	}

	var sections []string
	sections = append(sections, m.renderHeader(w))
	sections = append(sections, m.renderContextBar(w))

	if m.mode == modeSearch {
		sections = append(sections, m.styles.SearchBox.Width(maxInt(w-2, 18)).Render(m.searchInput.View()))
	} else if m.searchQuery != "" && !m.detailOpen {
		pill := fmt.Sprintf("Filtro: %q  (Esc para limpiar)", m.searchQuery)
		sections = append(sections, m.styles.Muted.Render(truncateText(pill, w)))
	}

	if m.mode == modeNewTask {
		modalContent := m.styles.ModalTitle.Render("Nueva tarea") + "\n" +
			m.newTaskInput.View() + "\n" +
			m.styles.ModalHint.Render("Enter guardar · Esc cancelar")
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(modalContent))
	}

	sections = append(sections, m.styles.Divider.Render(strings.Repeat("─", w)))

	switch {
	case m.reviewOpen:
		sections = append(sections, m.renderDailyReview(w))
	case m.isSplitView():
		leftW := (w * 52) / 100
		if leftW < 44 {
			leftW = 44
		}
		rightW := w - leftW - 3
		if rightW < 36 {
			rightW = 36
		}
		leftPane := lipgloss.NewStyle().Width(leftW).Render(m.renderTable(leftW))
		rightPane := m.renderDetailPanel(rightW)
		sep := m.styles.Divider.Render(" │ ")
		sections = append(sections, lipgloss.JoinHorizontal(lipgloss.Top, leftPane, sep, rightPane))
	case m.detailOpen:
		sections = append(sections, m.renderDetailPanel(w))
	default:
		sections = append(sections, m.renderTable(w))
	}

	if m.pomodoroAlert != "" {
		sections = append(sections, lipgloss.NewStyle().MaxWidth(w).Render(m.styles.PomodoroAlert.Render(truncateText(m.pomodoroAlert, maxInt(w-2, 10)))))
	}

	if m.feedback != "" {
		msg := truncateText(m.feedback, w)
		if m.feedbackIsErr {
			sections = append(sections, m.styles.FeedbackErr.Render(msg))
		} else {
			sections = append(sections, m.styles.FeedbackOK.Render(msg))
		}
	}

	sections = append(sections, m.styles.Divider.Render(strings.Repeat("─", w)))
	sections = append(sections, m.renderFooter(w))
	sections = append(sections, m.help.View(m.keys))

	return strings.Join(sections, "\n")
}

func (m Model) renderHeader(w int) string {
	activeCnt := m.countByFilter(FilterActive)
	allCnt := m.countByFilter(FilterAll)
	backlogCnt := m.countByFilter(FilterBacklog)

	tabs := []struct {
		mode  FilterMode
		short string
		full  string
	}{
		{FilterActive, fmt.Sprintf("[1]Act(%d)", activeCnt), fmt.Sprintf("[1] Activas (%d)", activeCnt)},
		{FilterAll, fmt.Sprintf("[2]Tod(%d)", allCnt), fmt.Sprintf("[2] Todas (%d)", allCnt)},
		{FilterBacklog, fmt.Sprintf("[3]Bkl(%d)", backlogCnt), fmt.Sprintf("[3] Backlog (%d)", backlogCnt)},
	}

	compact := w < 58
	var renderedTabs []string
	for _, tab := range tabs {
		label := tab.full
		if compact {
			label = tab.short
		}
		if m.filterMode == tab.mode {
			renderedTabs = append(renderedTabs, m.styles.TabActive.Render(label))
		} else {
			renderedTabs = append(renderedTabs, m.styles.TabInactive.Render(label))
		}
	}

	sep := "  "
	if compact {
		sep = " "
	}
	line := m.styles.AppTitle.Render("t3") + sep + strings.Join(renderedTabs, sep)
	return lipgloss.NewStyle().MaxWidth(w).Render(line)
}

func (m Model) renderContextBar(w int) string {
	projLabel := "ALL"
	if m.selectedProjectKey != "" {
		projLabel = m.selectedProjectKey
	}
	projPill := m.styles.ContextPill.Render("Proyecto: " + projLabel)
	if m.selectedProjectKey != "" {
		projPill = m.styles.ContextActive.Render("Proyecto: " + projLabel)
	}

	cycleLabel := "Sin ciclo activo"
	if m.activeCycle != nil {
		cycleLabel = m.activeCycle.Name
		if m.filterActiveCycle {
			cycleLabel += " [ON]"
		}
	}
	var cyclePill string
	if m.filterActiveCycle && m.activeCycle != nil {
		cyclePill = m.styles.ContextActive.Render("Ciclo: " + cycleLabel)
	} else {
		cyclePill = m.styles.ContextPill.Render("Ciclo: " + cycleLabel)
	}

	line := projPill + " " + cyclePill
	if w >= 72 {
		line += "  " + m.styles.HeaderMeta.Render("(P proyecto · c ciclo · Enter/e detalle)")
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(line)
}

func (m Model) renderTable(w int) string {
	showPrio := w >= 68
	showEst := w >= 80
	showTime := w >= 48
	compactStatus := w < 56

	codeWidth := 8
	for _, t := range m.filteredTasks {
		if lw := lipgloss.Width(t.Code); lw > codeWidth {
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

	const (
		markerWidth = 2
		prioWidth   = 6
		estWidth    = 5
		timeWidth   = 8
	)

	fixed := markerWidth + 1 + codeWidth + 1 + statusWidth + 1
	if showPrio {
		fixed += prioWidth + 1
	}
	if showEst {
		fixed += estWidth + 1
	}
	if showTime {
		fixed += timeWidth + 1
	}

	titleWidth := w - fixed
	if titleWidth < 8 {
		titleWidth = 8
	}

	var hdrParts []string
	hdrParts = append(hdrParts, "  ")
	hdrParts = append(hdrParts, padRight("CÓDIGO", codeWidth))
	if compactStatus {
		hdrParts = append(hdrParts, "E")
	} else {
		hdrParts = append(hdrParts, padRight("ESTADO", statusWidth))
	}
	if showPrio {
		hdrParts = append(hdrParts, padRight("PRIO", prioWidth))
	}
	hdrParts = append(hdrParts, padRight("TÍTULO", titleWidth))
	if showEst {
		hdrParts = append(hdrParts, padRight("EST", estWidth))
	}
	if showTime {
		hdrParts = append(hdrParts, padRight("TIEMPO", timeWidth))
	}

	var lines []string
	lines = append(lines, m.styles.TableHeader.Render(strings.Join(hdrParts, " ")))

	rowsBudget := m.visibleTaskRows()
	if len(m.filteredTasks) == 0 {
		emptyMsg := "Sin tareas en esta vista. Pulsa 'n' para crear una."
		if m.searchQuery != "" || m.filterActiveCycle || m.selectedProjectKey != "" {
			emptyMsg = "Sin tareas con los filtros actuales."
		}
		lines = append(lines, m.styles.EmptyState.Render(truncateText(emptyMsg, w)))
		for i := 1; i < rowsBudget; i++ {
			lines = append(lines, "")
		}
		return strings.Join(lines, "\n")
	}

	start := m.scrollOffset
	if start < 0 {
		start = 0
	}
	end := start + rowsBudget
	if end > len(m.filteredTasks) {
		end = len(m.filteredTasks)
	}

	var activeTaskID int64
	if m.activeTimer.Active && m.activeTimer.Task != nil {
		activeTaskID = m.activeTimer.Task.ID
	}

	for idx := start; idx < end; idx++ {
		t := m.filteredTasks[idx]
		isSelected := idx == m.cursor
		isActive := t.ID == activeTaskID

		marker := "  "
		switch {
		case isSelected && isActive:
			marker = "▶●"
		case isSelected:
			marker = "▶ "
		case isActive:
			marker = " ●"
		}

		codeStr := padRight(truncateText(t.Code, codeWidth), codeWidth)
		statusStr := renderStatusBadge(t.Status, compactStatus, m.styles)
		titleStr := padRight(truncateText(t.Title, titleWidth), titleWidth)

		var rowParts []string
		rowParts = append(rowParts, marker)
		if isSelected {
			rowParts = append(rowParts, codeStr)
		} else {
			rowParts = append(rowParts, m.styles.Code.Render(codeStr))
		}
		rowParts = append(rowParts, statusStr)
		if showPrio {
			rowParts = append(rowParts, renderPriorityBadge(t.Priority, m.styles))
		}
		rowParts = append(rowParts, titleStr)
		if showEst {
			rowParts = append(rowParts, padRight(formatEstimate(t.EstimateMinutes), estWidth))
		}
		if showTime {
			rowParts = append(rowParts, formatHMS(m.TaskDuration(t.ID)))
		}

		row := strings.Join(rowParts, " ")
		switch {
		case isSelected:
			row = m.styles.RowSelected.Width(w).Render(row)
		case isActive:
			row = m.styles.RowActiveTimer.Render(row)
		default:
			row = m.styles.RowNormal.Render(row)
		}
		lines = append(lines, row)
	}

	for len(lines)-1 < rowsBudget {
		lines = append(lines, "")
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderDetailPanel(w int) string {
	task, ok := m.DetailTask()
	if !ok {
		return m.styles.EmptyState.Render(truncateText("Selecciona una tarea para ver su detalle.", w))
	}

	innerW := maxInt(w-4, 20)
	var lines []string

	// Title header line.
	header := fmt.Sprintf("%s  %s", m.styles.Code.Render(task.Code), m.styles.SectionTitle.Render(truncateText(task.Title, maxInt(innerW-len(task.Code)-2, 8))))
	lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(header))
	lines = append(lines, m.styles.Muted.Render(truncateText(fmt.Sprintf("Proyecto: %s  ·  Ciclo: %s", m.projectName(task.ProjectID), m.cycleName(task.CycleID)), innerW)))

	meta := fmt.Sprintf(
		"%s  %s  Est: %s  Real: %s",
		renderStatusBadge(task.Status, false, m.styles),
		renderPriorityBadge(task.Priority, m.styles),
		formatEstimate(task.EstimateMinutes),
		formatHMS(m.TaskDuration(task.ID)),
	)
	lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(meta))
	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))

	switch m.mode {
	case modeEditTask:
		lines = append(lines, m.renderEditTaskForm(innerW)...)
	default:
		lines = append(lines, m.styles.SectionTitle.Render("Descripción"))
		descLines := wrapText(task.Description, innerW)
		if len(descLines) == 0 {
			lines = append(lines, m.styles.EmptyState.Render(truncateText("(Sin descripción)", innerW)))
		} else {
			for _, dl := range descLines {
				lines = append(lines, dl)
			}
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.SectionTitle.Render(fmt.Sprintf("Time Entries (%d)", len(m.detailEntries))))

	switch m.mode {
	case modeAddEntry, modeEditEntry:
		lines = append(lines, m.renderEntryForm(innerW)...)
	case modeConfirmDeleteEntry:
		lines = append(lines, m.styles.FeedbackErr.Render(truncateText(fmt.Sprintf("¿Eliminar registro #%d? (y/Enter confirmar, n/Esc cancelar)", m.deletingEntryID), innerW)))
	}

	if len(m.detailEntries) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin sesiones registradas. Pulsa 'a' para agregar.", innerW)))
	} else {
		for idx, entry := range m.detailEntries {
			cursor := "  "
			if idx == m.detailEntryCursor {
				cursor = "▶ "
			}
			ts := entry.StartedAt.Local().Format("2006-01-02 15:04")
			durStr := formatHMS(entry.Duration(m.now))
			statusSuffix := ""
			if entry.IsActive() {
				statusSuffix = " ● en curso"
			}
			noteStr := ""
			if strings.TrimSpace(entry.Note) != "" {
				noteStr = " — " + entry.Note
			}
			row := fmt.Sprintf("%s#%d %s [%s]%s%s", cursor, entry.ID, ts, durStr, statusSuffix, noteStr)
			row = truncateText(row, innerW)
			if idx == m.detailEntryCursor {
				lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
			} else if entry.IsActive() {
				lines = append(lines, m.styles.RowActiveTimer.Render(row))
			} else {
				lines = append(lines, m.styles.RowNormal.Render(row))
			}
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	hint := "i editar tarea · a log manual · e editar log · x borrar log · t timer · Esc volver"
	lines = append(lines, m.styles.ModalHint.Render(truncateText(hint, innerW)))

	content := strings.Join(lines, "\n")
	return m.styles.DetailBox.Width(maxInt(w-2, 20)).Render(content)
}

func (m Model) renderEditTaskForm(innerW int) []string {
	fieldLabel := func(idx int, label, value string) string {
		prefix := "  "
		if m.editFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%s: %s", prefix, label, value), innerW)
	}

	cycleLabel := m.cycleName(m.editCycleID) + "  (←/→ cambiar)"
	return []string{
		m.styles.ModalTitle.Render("Editar tarea (Tab/↑↓ mover · Enter guardar · Esc cancelar)"),
		fieldLabel(0, "Título", m.editTitleInput.View()),
		fieldLabel(1, "Desc  ", m.editDescInput.View()),
		fieldLabel(2, "Est   ", m.editEstInput.View()),
		fieldLabel(3, "Ciclo ", cycleLabel),
	}
}

func (m Model) renderEntryForm(innerW int) []string {
	title := "Agregar registro manual"
	if m.mode == modeEditEntry {
		title = fmt.Sprintf("Editar registro #%d", m.editingEntryID)
	}
	durPrefix := "▶ "
	notePrefix := "  "
	if m.entryFieldIdx == 1 {
		durPrefix = "  "
		notePrefix = "▶ "
	}
	return []string{
		m.styles.ModalTitle.Render(truncateText(title+" (Tab cambiar · Enter guardar · Esc cancelar)", innerW)),
		truncateText(durPrefix+"Duración: "+m.entryDurInput.View(), innerW),
		truncateText(notePrefix+"Nota    : "+m.entryNoteInput.View(), innerW),
	}
}

func (m Model) renderDailyReview(w int) string {
	innerW := maxInt(w-4, 24)
	var lines []string

	if m.reviewReport == nil {
		lines = append(lines, m.styles.SectionTitle.Render("Resumen Diario"))
		lines = append(lines, m.styles.EmptyState.Render("Cargando resumen de hoy..."))
		lines = append(lines, m.styles.ModalHint.Render("Esc / r cerrar"))
		return m.styles.DetailBox.Width(maxInt(w-2, 24)).Render(strings.Join(lines, "\n"))
	}

	rep := m.reviewReport
	loc := rep.Location
	if loc == nil {
		loc = m.location
	}
	dateStr := rep.From.In(loc).Format("2006-01-02")

	lines = append(lines, m.styles.SectionTitle.Render(truncateText(fmt.Sprintf("Resumen Diario — %s (%s)", dateStr, loc.String()), innerW)))
	lines = append(lines, truncateText(
		fmt.Sprintf("Tiempo total trabajado hoy: %s  ·  Tareas completadas hoy: %d", formatHMS(rep.TotalDuration), len(rep.CompletedTasks)),
		innerW,
	))
	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))

	lines = append(lines, m.styles.SectionTitle.Render("Desglose por proyecto"))
	if len(rep.ByProject) == 0 {
		lines = append(lines, m.styles.EmptyState.Render("Sin tiempo registrado hoy."))
	} else {
		for _, p := range rep.ByProject {
			row := fmt.Sprintf("  %s (%s): %s · %d tarea(s)", p.ProjectKey, p.ProjectName, formatHMS(p.Duration), p.TaskCount)
			lines = append(lines, truncateText(row, innerW))
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.SectionTitle.Render("Tareas completadas hoy"))
	if len(rep.CompletedTasks) == 0 {
		lines = append(lines, m.styles.EmptyState.Render("Ninguna tarea completada hoy."))
	} else {
		for _, t := range rep.CompletedTasks {
			lines = append(lines, truncateText(fmt.Sprintf("  ✓ %s — %s", t.Code, t.Title), innerW))
		}
	}

	if len(rep.ByTask) > 0 {
		lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
		lines = append(lines, m.styles.SectionTitle.Render("Tareas trabajadas hoy (Est vs Real)"))
		for _, bt := range rep.ByTask {
			est := formatEstimate(bt.EstimateMinutes)
			comp := "-"
			if bt.HasEstimate {
				comp = fmt.Sprintf("%.0f%%", bt.CompliancePercent)
			}
			row := fmt.Sprintf("  %s  est:%s  real:%s (%s)  %s", bt.Task.Code, est, formatHMS(bt.Duration), comp, bt.Task.Title)
			lines = append(lines, truncateText(row, innerW))
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.ModalHint.Render(truncateText("Esc / r volver a la lista", innerW)))

	return m.styles.DetailBox.Width(maxInt(w-2, 24)).Render(strings.Join(lines, "\n"))
}

func (m Model) renderFooter(w int) string {
	var pomoBadge string
	if m.pomodoroEnabled {
		rem := formatMMSS(m.pomodoroRemaining)
		if m.pomodoroPhase == pomodoroBreak {
			pomoBadge = m.styles.PomodoroBreak.Render(fmt.Sprintf("☕ DESCANSO %s", rem))
		} else if m.activeTimer.Active {
			pomoBadge = m.styles.PomodoroFocus.Render(fmt.Sprintf("🍅 FOCO %s", rem))
		} else {
			pomoBadge = m.styles.PomodoroFocus.Render(fmt.Sprintf("🍅 FOCO %s (pausa)", rem))
		}
	}

	var left string
	pomoW := lipgloss.Width(pomoBadge)
	availLeft := w
	if pomoW > 0 {
		availLeft = w - pomoW - 2
	}
	if availLeft < 10 {
		availLeft = w
	}

	if !m.activeTimer.Active || m.activeTimer.Task == nil {
		left = m.styles.FooterIdle.Render(truncateText("○ Sin timer activo", availLeft))
	} else {
		code := m.activeTimer.Task.Code
		elapsed := formatHMS(m.ActiveElapsed())
		prefix := fmt.Sprintf("● %s — ", code)
		suffix := fmt.Sprintf(" [%s]", elapsed)
		availTitle := availLeft - lipgloss.Width(prefix) - lipgloss.Width(suffix)

		var line string
		if availTitle >= 4 {
			line = prefix + truncateText(m.activeTimer.Task.Title, availTitle) + suffix
		} else {
			line = truncateText(fmt.Sprintf("● %s [%s]", code, elapsed), availLeft)
		}
		left = m.styles.FooterActive.Render(line)
	}

	if pomoBadge == "" {
		return left
	}
	if lipgloss.Width(left)+2+pomoW > w {
		return lipgloss.NewStyle().MaxWidth(w).Render(pomoBadge + " " + left)
	}
	gap := strings.Repeat(" ", w-lipgloss.Width(left)-pomoW)
	return left + gap + pomoBadge
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
