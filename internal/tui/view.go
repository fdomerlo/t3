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

	if m.mode == modeSearch {
		sections = append(sections, m.styles.SearchBox.Width(maxInt(w-2, 18)).Render(m.searchInput.View()))
	} else if m.searchQuery != "" {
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
	sections = append(sections, m.renderTable(w))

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

	// Calculate fixed columns + spaces between columns.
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
		if m.searchQuery != "" {
			emptyMsg = "Sin coincidencias para la búsqueda. Pulsa 'Esc' para limpiar."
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

func (m Model) renderFooter(w int) string {
	if !m.activeTimer.Active || m.activeTimer.Task == nil {
		return m.styles.FooterIdle.Render(truncateText("○ Sin timer activo", w))
	}

	code := m.activeTimer.Task.Code
	elapsed := formatHMS(m.ActiveElapsed())
	prefix := fmt.Sprintf("● %s — ", code)
	suffix := fmt.Sprintf(" [%s]", elapsed)
	availTitle := w - lipgloss.Width(prefix) - lipgloss.Width(suffix)

	var line string
	if availTitle >= 4 {
		line = prefix + truncateText(m.activeTimer.Task.Title, availTitle) + suffix
	} else {
		line = truncateText(fmt.Sprintf("● %s [%s]", code, elapsed), w)
	}
	return m.styles.FooterActive.Render(line)
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}
