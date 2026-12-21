package tui

import (
	"fmt"
	"time"

	"github.com/charmbracelet/bubbles/viewport"
	tea "github.com/charmbracelet/bubbletea"
)

const doubleClickWindow = 400 * time.Millisecond

func (m Model) updateMouseMsg(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if m.mode != modeNormal && m.mode != modeSyncMenu && m.mode != modeProjectMenu && m.mode != modeDoctor && m.mode != modeEisenhower {
		return m, nil
	}

	m.lastActivity = m.currentTime()

	// Wheel scrolling across active overlays or main panes.
	if msg.Button == tea.MouseButtonWheelUp || msg.Button == tea.MouseButtonWheelDown {
		up := msg.Button == tea.MouseButtonWheelUp
		return m.handleMouseWheel(msg, up)
	}

	if m.mode == modeDoctor {
		return m, nil
	}

	if msg.Action != tea.MouseActionPress {
		return m, nil
	}

	// Header tabs and view buttons click (Y == 0), including from active overlays.
	if msg.Y == 0 && msg.Button == tea.MouseButtonLeft {
		if m.mode == modeProjectMenu {
			m.mode = modeNormal
			m.syncWidgets()
		}
		if hit, ok := m.hitTestHeader(msg.X); ok {
			switch hit.kind {
			case headerTargetFilter:
				if m.mode == modeSyncMenu || m.mode == modeEisenhower {
					m.mode = modeNormal
				}
				m.markUserNav()
				m.closeViewOverlays()
				m.filterMode = hit.filterMode
				m.applyFilter(0)
				m.syncWidgets()
				return m, m.syncSplitPreviewAfterMove()
			case headerTargetAgenda:
				if m.mode == modeSyncMenu || m.mode == modeEisenhower {
					m.mode = modeNormal
				}
				return m, m.toggleAgendaView()
			case headerTargetReview:
				if m.mode == modeSyncMenu || m.mode == modeEisenhower {
					m.mode = modeNormal
				}
				return m, m.toggleDailyReviewView()
			case headerTargetReports:
				if m.mode == modeSyncMenu || m.mode == modeEisenhower {
					m.mode = modeNormal
				}
				return m, m.toggleReportsView()
			case headerTargetEisenhower:
				if m.mode == modeEisenhower {
					m.mode = modeNormal
				} else {
					m.openEisenhower()
				}
				m.syncWidgets()
				return m, nil
			case headerTargetSync:
				return m.toggleSyncMenu()
			}
		}
		if m.mode == modeSyncMenu {
			m.mode = modeNormal
			m.syncWidgets()
		}
		return m, nil
	}

	if m.mode == modeSyncMenu {
		return m.handleSyncMenuMouse(msg)
	}
	if m.mode == modeProjectMenu {
		return m.handleProjectMenuMouse(msg)
	}
	if m.mode == modeEisenhower {
		return m.handleEisenhowerMouse(msg)
	}

	if m.agendaOpen {
		return m.handleAgendaMouse(msg)
	}
	if m.reviewOpen {
		return m.handleDailyReviewMouse(msg)
	}
	if m.reportOpen {
		return m.handleReportsMouse(msg)
	}

	// Single-pane detail view: allow clicking inside detail pane, ignore table/context bar hits.
	if m.detailOpen && !m.isSplitView() {
		boxW := maxInt(m.effectiveWidth()-2, 20)
		innerW := maxInt(boxW-2, 18)
		return m.handleDetailMouse(msg, 0, boxW, innerW)
	}

	// Context bar pills click (Y == 2).
	if msg.Y == 2 && (msg.Button == tea.MouseButtonLeft || msg.Button == tea.MouseButtonRight) {
		if hit, ok := m.hitTestContextBar(msg.X); ok {
			m.markUserNav()
			switch hit.kind {
			case contextTargetProject:
				if msg.Button == tea.MouseButtonRight {
					m.cycleProjectFilterStep(-1)
					return m, m.syncSplitPreviewAfterMove()
				}
				next, cmd := m.openProjectMenu()
				return next, cmd
			case contextTargetCycle:
				if msg.Button == tea.MouseButtonRight {
					m.openCycleManager()
					m.syncWidgets()
					return m, nil
				}
				m.toggleCycleFilter()
				return m, m.syncSplitPreviewAfterMove()
			case contextTargetDue:
				m.cycleDueFilter()
				return m, m.syncSplitPreviewAfterMove()
			case contextTargetLabel:
				m.cycleLabelFilter()
				m.applyFilter(0)
				m.syncWidgets()
				return m, m.syncSplitPreviewAfterMove()
			case contextTargetOverdue:
				m.toggleOverdueFilter()
				return m, m.syncSplitPreviewAfterMove()
			}
		}
		return m, nil
	}

	// Split View right-pane click focuses the detail panel and handles detail interactions.
	if m.isSplitView() {
		leftW, rightW := m.splitWidths()
		if msg.X >= leftW {
			boxW := maxInt(rightW-2, 20)
			innerW := maxInt(boxW-2, 18)
			return m.handleDetailMouse(msg, leftW+3, boxW, innerW)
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

	m.markUserNav()
	m.detailFocused = false
	ids := make([]int64, len(m.filteredTasks))
	for i, t := range m.filteredTasks {
		ids[i] = t.ID
	}
	handled, isDouble := m.applyListRowMouse(msg, idx, &m.cursor, ids, &m.selectedTaskIDs, "task")
	if !handled {
		return m, nil
	}
	m.adjustScroll()
	if isDouble {
		return m, m.openDetail(m.filteredTasks[idx])
	}
	m.syncWidgets()
	return m, m.syncSplitPreviewAfterMove()
}

func (m *Model) applyListRowMouse(msg tea.MouseMsg, idx int, cursor *int, ids []int64, selectedSet *map[int64]bool, scope string) (handled bool, isDouble bool) {
	if idx < 0 || idx >= len(ids) {
		return false, false
	}
	id := ids[idx]
	switch {
	case msg.Button == tea.MouseButtonRight || (msg.Button == tea.MouseButtonLeft && msg.Ctrl):
		*cursor = idx
		toggleIDInSet(selectedSet, id)
		m.resetClickDouble()
		return true, false

	case msg.Button == tea.MouseButtonLeft && msg.Shift:
		selectIDRangeInSet(selectedSet, ids, *cursor, idx)
		*cursor = idx
		m.resetClickDouble()
		return true, false

	case msg.Button == tea.MouseButtonLeft:
		*cursor = idx
		return true, m.consumeClickForDouble(fmt.Sprintf("%s:%d", scope, id))
	}
	return false, false
}

func (m *Model) resetClickDouble() {
	m.lastClickTime = time.Time{}
	m.lastClickTarget = ""
}

func (m *Model) consumeClickForDouble(target string) bool {
	now := m.currentTime()
	if !m.lastClickTime.IsZero() && m.lastClickTarget == target && now.Sub(m.lastClickTime) <= doubleClickWindow {
		m.resetClickDouble()
		return true
	}
	m.lastClickTime = now
	m.lastClickTarget = target
	return false
}

func (m Model) boxContentCoords(msg tea.MouseMsg, boxStartX, boxW int, vp viewport.Model) (contentLine, innerX int, ok bool) {
	if msg.X < boxStartX+1 || msg.X >= boxStartX+boxW+1 {
		return 0, 0, false
	}
	topY := m.tableStartY() + 1 // DetailBox top border is at tableStartY()
	if msg.Y < topY || msg.Y >= topY+vp.Height {
		return 0, 0, false
	}
	return vp.YOffset + (msg.Y - topY), msg.X - (boxStartX + 2), true
}

func (m Model) overlayContentCoords(msg tea.MouseMsg, vp viewport.Model) (contentLine, innerX int, ok bool) {
	boxW := maxInt(m.effectiveWidth()-2, 24)
	return m.boxContentCoords(msg, 0, boxW, vp)
}

func matchRowAtContentLine(rowLines []int, contentLine int) int {
	for idx, line := range rowLines {
		if line == contentLine {
			return idx
		}
	}
	return -1
}

func (m Model) handleDetailMouse(msg tea.MouseMsg, boxStartX, boxW, innerW int) (tea.Model, tea.Cmd) {
	m.detailFocused = true
	if msg.Button != tea.MouseButtonLeft {
		m.syncWidgets()
		return m, nil
	}
	contentLine, innerX, ok := m.boxContentCoords(msg, boxStartX, boxW, m.detailViewport)
	if !ok {
		m.syncWidgets()
		return m, nil
	}
	layout := m.buildDetailContent(innerW)
	if contentLine == layout.checklistHeaderLine {
		m.detailSection = detailSecChecklist
		m.resetClickDouble()
		m.syncDetailViewport(false)
		return m, nil
	}
	if contentLine == layout.notesHeaderLine {
		m.detailSection = detailSecNotes
		m.resetClickDouble()
		m.syncDetailViewport(false)
		return m, nil
	}
	if contentLine == layout.entriesHeaderLine {
		m.detailSection = detailSecEntries
		m.resetClickDouble()
		m.syncDetailViewport(false)
		return m, nil
	}
	if idx := matchRowAtContentLine(layout.checklistRowLines, contentLine); idx >= 0 && idx < len(m.detailChecklist) {
		m.detailSection = detailSecChecklist
		m.detailChecklistCursor = idx
		item := m.detailChecklist[idx]
		onCheckbox := innerX >= 0 && innerX <= 5
		isDouble := m.consumeClickForDouble(fmt.Sprintf("check:%d", item.ID))
		if (onCheckbox || isDouble) && m.checklistSvc != nil {
			m.resetClickDouble()
			if task, ok := m.DetailTask(); ok {
				return m, m.toggleChecklistItemCmd(item.ID, task.ID)
			}
		}
		m.syncDetailViewport(false)
		return m, nil
	}
	if idx, ok := layout.noteRowLines[contentLine]; ok && idx >= 0 && idx < len(m.detailNotes) {
		m.detailSection = detailSecNotes
		m.detailNoteCursor = idx
		m.resetClickDouble()
		m.syncDetailViewport(false)
		return m, nil
	}
	if idx := matchRowAtContentLine(layout.entryRowLines, contentLine); idx >= 0 && idx < len(m.detailEntries) {
		m.detailSection = detailSecEntries
		m.detailEntryCursor = idx
		entry := m.detailEntries[idx]
		if m.consumeClickForDouble(fmt.Sprintf("entry:%d", entry.ID)) {
			if entry.IsActive() {
				m.setFeedback("No se puede editar un timer activo; detenlo primero", true)
				m.syncDetailViewport(false)
				return m, nil
			}
			m.startEditEntryForm(entry)
			m.syncDetailViewport(true)
			return m, nil
		}
		m.syncDetailViewport(false)
		return m, nil
	}
	m.syncWidgets()
	return m, nil
}

func (m Model) handleReportsMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	contentLine, innerX, ok := m.overlayContentCoords(msg, m.reportViewport)
	if !ok || contentLine != 0 {
		return m, nil
	}
	_, tabs := m.reportPeriodTabs()
	for _, tab := range tabs {
		if innerX >= tab.startX && innerX < tab.endX {
			m.resetClickDouble()
			return m, m.openReports(tab.period)
		}
	}
	return m, nil
}

func (m Model) handleEisenhowerMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	relY := msg.Y - m.tableStartY()
	layout := m.computeEisenhowerLayout(m.effectiveWidth())
	buckets := m.buildEisenhowerBuckets()
	for idx, rect := range layout.rects {
		if msg.X < rect.startX || msg.X >= rect.endX || relY < rect.startY || relY >= rect.endY {
			continue
		}
		items := buckets[idx]
		_, start, end := m.eisenhowerQuadWindow(idx, len(items), layout.maxRows)
		localY := relY - rect.startY
		if rowIdx := localY - 2; localY >= 2 && start+rowIdx < end {
			targetIdx := start + rowIdx
			m.matrixQuadIdx = idx
			m.matrixRowCursor = targetIdx
			target := items[targetIdx]
			if m.consumeClickForDouble(fmt.Sprintf("matrix:%d", target.ID)) {
				return m, m.openEisenhowerTask(target)
			}
			m.syncWidgets()
			return m, nil
		}
		m.resetClickDouble()
		if m.matrixQuadIdx != idx {
			m.matrixQuadIdx = idx
			m.matrixRowCursor = 0
			m.clampMatrixCursor()
		}
		m.syncWidgets()
		return m, nil
	}
	return m, nil
}

func (m Model) handleAgendaMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	contentLine, innerX, ok := m.overlayContentCoords(msg, m.agendaViewport)
	if !ok {
		return m, nil
	}
	boxW := maxInt(m.effectiveWidth()-2, 24)
	innerW := maxInt(boxW-2, 20)
	layout := m.buildAgendaContent(innerW)

	if contentLine == 0 && msg.Button == tea.MouseButtonLeft {
		for _, tab := range layout.dateTabs {
			if innerX >= tab.startX && innerX < tab.endX {
				return m, m.openAgenda(tab.dateKey)
			}
		}
		return m, nil
	}

	idx := matchRowAtContentLine(layout.rowLines, contentLine)
	if idx < 0 {
		return m, nil
	}
	rows := m.agendaSelectableRows()
	ids := agendaRowIDs(rows)
	handled, isDouble := m.applyListRowMouse(msg, idx, &m.agendaCursor, ids, &m.agendaSelectedIDs, "agenda")
	if !handled {
		return m, nil
	}
	if isDouble {
		selected := rows[idx].item.Task
		m.agendaOpen = false
		m.agendaData = nil
		clearIDSet(m.agendaSelectedIDs)
		return m, m.openDetail(selected)
	}
	m.syncAgendaViewport()
	return m, nil
}

func (m Model) handleDailyReviewMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	contentLine, _, ok := m.overlayContentCoords(msg, m.reviewViewport)
	if !ok {
		return m, nil
	}
	boxW := maxInt(m.effectiveWidth()-2, 24)
	innerW := maxInt(boxW-2, 20)
	layout := m.buildDailyReviewContent(innerW)

	idx := matchRowAtContentLine(layout.rowLines, contentLine)
	if idx < 0 {
		return m, nil
	}
	ids := m.reviewPendingIDs()
	handled, isDouble := m.applyListRowMouse(msg, idx, &m.reviewCursor, ids, &m.reviewSelectedIDs, "review")
	if !handled {
		return m, nil
	}
	if isDouble {
		id := ids[idx]
		m.reviewActions[id] = m.ReviewAction(id).Next()
	}
	m.syncReviewViewport(false)
	return m, nil
}

func (m Model) handleMouseWheel(msg tea.MouseMsg, up bool) (tea.Model, tea.Cmd) {
	if m.mode == modeEisenhower {
		return m, nil
	}
	if m.mode == modeDoctor {
		if up {
			m.doctorViewport.ScrollUp(3)
		} else {
			m.doctorViewport.ScrollDown(3)
		}
		return m, nil
	}
	if m.mode == modeProjectMenu {
		items := m.projectMenuItems()
		if total := len(items); total > 0 {
			cursor := m.normalizedProjectMenuCursor(total)
			if up {
				if cursor > 0 {
					cursor--
				}
			} else if cursor < total-1 {
				cursor++
			}
			m.projectMenuCursor = cursor
		}
		return m, nil
	}
	switch {
	case m.reviewOpen:
		if up {
			m.reviewViewport.ScrollUp(3)
		} else {
			m.reviewViewport.ScrollDown(3)
		}
		return m, nil
	case m.reportOpen:
		if up {
			m.reportViewport.ScrollUp(3)
		} else {
			m.reportViewport.ScrollDown(3)
		}
		return m, nil
	case m.agendaOpen:
		if up {
			m.agendaViewport.ScrollUp(3)
		} else {
			m.agendaViewport.ScrollDown(3)
		}
		return m, nil
	case m.detailOpen && !m.isSplitView():
		if up {
			m.detailViewport.ScrollUp(3)
		} else {
			m.detailViewport.ScrollDown(3)
		}
		return m, nil
	case m.isSplitView():
		leftW, _ := m.splitWidths()
		if msg.X >= leftW {
			if up {
				m.detailViewport.ScrollUp(3)
			} else {
				m.detailViewport.ScrollDown(3)
			}
			return m, nil
		}
	}

	if len(m.filteredTasks) == 0 {
		return m, nil
	}
	if up && m.cursor > 0 {
		m.markUserNav()
		m.cursor--
		m.adjustScroll()
		return m, m.syncSplitPreviewAfterMove()
	}
	if !up && m.cursor < len(m.filteredTasks)-1 {
		m.markUserNav()
		m.cursor++
		m.adjustScroll()
		return m, m.syncSplitPreviewAfterMove()
	}
	return m, nil
}

func (m Model) syncMenuFirstItemY() int {
	// header (0) + blank (1) + contextBar (2) + optional search pill + ModalBox top border + title + status.
	y := 6
	if m.searchQuery != "" && !m.detailOpen {
		y++
	}
	return y
}

func (m Model) handleSyncMenuMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	items := m.syncMenuItems()
	firstY := m.syncMenuFirstItemY()
	idx := msg.Y - firstY
	if idx >= 0 && idx < len(items) {
		m.syncMenuCursor = idx
		return m.execSyncMenuAction(items[idx].Action)
	}
	// Clicking outside the submenu items closes the submenu cleanly.
	m.mode = modeNormal
	m.syncWidgets()
	return m, nil
}

func (m Model) hitTestHeader(x int) (headerHit, bool) {
	_, hits := m.buildHeader(m.effectiveWidth())
	for _, hit := range hits {
		if x >= hit.startX && x < hit.endX {
			return hit, true
		}
	}
	return headerHit{}, false
}

func (m Model) hitTestContextBar(x int) (contextHit, bool) {
	_, hits := m.buildContextBar(m.effectiveWidth())
	for _, hit := range hits {
		if x >= hit.startX && x < hit.endX {
			return hit, true
		}
	}
	return contextHit{}, false
}
