package tui

import (
	"fmt"
	"time"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const doubleClickWindow = 400 * time.Millisecond

func (m Model) updateMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.mode != modeNormal && m.mode != modeIdlePrompt {
		return m, nil
	}
	if m.mode == modeIdlePrompt {
		return m, nil
	}

	m.lastActivity = m.currentTime()

	// Wheel scrolling across active overlays or main panes.
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		up := msg.Button == tea.MouseButtonWheelUp
		return m.handleMouseWheel(msg, up)
	}

	if msg.Action != tea.MouseActionPress {
		return m, nil
	}

	if m.reviewOpen || m.reportOpen || m.agendaOpen {
		return m, nil
	}

	// Header filter tabs click (Y == 0).
	if msg.Y == 0 && msg.Button == tea.MouseButtonLeft {
		if filterMode, ok := m.hitTestHeaderTab(msg.X); ok {
			m.filterMode = filterMode
			m.applyFilter(0)
			return m, nil
		}
		return m, nil
	}

	// Single-pane detail view: ignore table row hits.
	if m.detailOpen && !m.isSplitView() {
		return m, nil
	}

	// Split View right-pane click focuses the detail panel.
	if m.isSplitView() {
		leftW, _ := m.splitWidths()
		if msg.X >= leftW {
			m.detailFocused = true
			m.syncWidgets()
			return m, nil
		}
	}

	topY := m.tableStartY()
	// Table header is at topY; task rows begin at topY + 1.
	relRow := msg.Y - (topY + 1)
	if relRow < 0 || relRow >= m.visibleTaskRows() {
		return m, nil
	}
	idx := m.scrollOffset + relRow
	if idx < 0 || idx >= len(m.filteredTasks) {
		return m, nil
	}

	m.detailFocused = false
	task := m.filteredTasks[idx]

	switch {
	case msg.Button == tea.MouseButtonRight || (msg.Button == tea.MouseButtonLeft && msg.Ctrl):
		m.cursor = idx
		m.toggleTaskSelection(task.ID)
		m.adjustScroll()
		return m, m.syncSplitPreviewAfterMove()

	case msg.Button == tea.MouseButtonLeft && msg.Shift:
		start := m.cursor
		end := idx
		if start > end {
			start, end = end, start
		}
		if start < 0 {
			start = 0
		}
		if end >= len(m.filteredTasks) {
			end = len(m.filteredTasks) - 1
		}
		for i := start; i <= end; i++ {
			if m.selectedTaskIDs == nil {
				m.selectedTaskIDs = make(map[int64]bool)
			}
			m.selectedTaskIDs[m.filteredTasks[i].ID] = true
		}
		m.cursor = idx
		m.adjustScroll()
		return m, m.syncSplitPreviewAfterMove()

	case msg.Button == tea.MouseButtonLeft:
		now := m.currentTime()
		isDoubleClick := !m.lastClickTime.IsZero() &&
			m.lastClickTaskID == task.ID &&
			now.Sub(m.lastClickTime) <= doubleClickWindow
		m.cursor = idx
		m.adjustScroll()
		if isDoubleClick {
			m.lastClickTime = time.Time{}
			m.lastClickTaskID = 0
			return m, m.openDetail(task)
		}
		m.lastClickTime = now
		m.lastClickTaskID = task.ID
		m.syncWidgets()
		return m, m.syncSplitPreviewAfterMove()
	}

	return m, nil
}

func (m Model) handleMouseWheel(msg tea.MouseMsg, up bool) (tea.Model, tea.Cmd) {
	switch {
	case m.reviewOpen:
		if up {
			m.reviewViewport.LineUp(3)
		} else {
			m.reviewViewport.LineDown(3)
		}
		return m, nil
	case m.reportOpen:
		if up {
			m.reportViewport.LineUp(3)
		} else {
			m.reportViewport.LineDown(3)
		}
		return m, nil
	case m.agendaOpen:
		if up {
			m.agendaViewport.LineUp(3)
		} else {
			m.agendaViewport.LineDown(3)
		}
		return m, nil
	case m.detailOpen && !m.isSplitView():
		if up {
			m.detailViewport.LineUp(3)
		} else {
			m.detailViewport.LineDown(3)
		}
		return m, nil
	case m.isSplitView():
		leftW, _ := m.splitWidths()
		if msg.X >= leftW {
			if up {
				m.detailViewport.LineUp(3)
			} else {
				m.detailViewport.LineDown(3)
			}
			return m, nil
		}
	}

	if len(m.filteredTasks) == 0 {
		return m, nil
	}
	if up && m.cursor > 0 {
		m.cursor--
		m.adjustScroll()
		return m, m.syncSplitPreviewAfterMove()
	}
	if !up && m.cursor < len(m.filteredTasks)-1 {
		m.cursor++
		m.adjustScroll()
		return m, m.syncSplitPreviewAfterMove()
	}
	return m, nil
}

func (m Model) hitTestHeaderTab(x int) (FilterMode, bool) {
	w := m.effectiveWidth()
	compact := w < 64
	leadSep := "  "
	if compact {
		leadSep = " "
	}

	curX := lipgloss.Width(m.styles.AppTitle.Render("t3") + leadSep)
	tabs := []struct {
		mode  FilterMode
		short string
		full  string
	}{
		{FilterActive, fmt.Sprintf("Act(%d)", m.countByFilter(FilterActive)), fmt.Sprintf("Activas (%d)", m.countByFilter(FilterActive))},
		{FilterAll, fmt.Sprintf("Tod(%d)", m.countByFilter(FilterAll)), fmt.Sprintf("Todas (%d)", m.countByFilter(FilterAll))},
		{FilterBacklog, fmt.Sprintf("Bkl(%d)", m.countByFilter(FilterBacklog)), fmt.Sprintf("Backlog (%d)", m.countByFilter(FilterBacklog))},
	}

	for _, tab := range tabs {
		label := tab.full
		if compact {
			label = tab.short
		}
		var rendered string
		if m.filterMode == tab.mode {
			rendered = m.styles.TabActive.Render(label)
		} else {
			rendered = m.styles.TabInactive.Render(label)
		}
		tabW := lipgloss.Width(rendered)
		if x >= curX && x < curX+tabW {
			return tab.mode, true
		}
		curX += tabW + 1 // " " separator between tabs
	}
	return 0, false
}
