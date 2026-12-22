package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func (m Model) renderTopChrome(w int) []string {
	var sections []string
	sections = append(sections, m.renderHeader(w))
	sections = append(sections, "")
	sections = append(sections, m.renderContextBar(w))

	if m.mode == modeSearch {
		sections = append(sections, m.styles.SearchBox.Width(maxInt(w-2, 18)).Render(m.searchInput.View()))
	} else if m.searchQuery != "" && !m.detailOpen {
		pill := fmt.Sprintf("Filtro: %q  (Esc para limpiar)", m.searchQuery)
		sections = append(sections, m.styles.Muted.Render(truncateText(pill, w)))
	}

	if m.mode == modeNewTask {
		modalInner := maxInt(w-6, 16)
		modalContent := m.styles.ModalTitle.Render("Nueva tarea") + "\n" +
			m.newTaskInput.View() + "\n" +
			m.styles.ModalHint.Render(truncateText("Tokens: @PROJ !prio ~30m #backlog due:hoy recur:daily +tag · Enter guardar · Esc cancelar", modalInner))
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(modalContent))
	}
	if m.mode == modeNewCycle {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderNewCycleForm(maxInt(w-6, 16))))
	}
	if m.mode == modeCycleManager {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderCycleManagerModal(maxInt(w-6, 16))))
	}
	if m.mode == modeEditCycle {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderEditCycleForm(maxInt(w-6, 16))))
	}
	if m.mode == modeDeleteLabel {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderDeleteLabelModal(maxInt(w-6, 16))))
	}
	if m.mode == modeDeleteView {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderDeleteViewModal(maxInt(w-6, 16))))
	}
	if m.mode == modeNewProject {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderNewProjectForm(maxInt(w-6, 16))))
	}
	if m.mode == modeDeleteProject {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderDeleteProjectModal(maxInt(w-6, 16))))
	}
	if m.mode == modeRenameProject {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderRenameProjectForm(maxInt(w-6, 16))))
	}
	if m.mode == modePalette {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderPalette(maxInt(w-6, 16))))
	}
	if m.mode == modeSaveView {
		modalInner := maxInt(w-6, 16)
		modalContent := m.styles.ModalTitle.Render("Guardar vista") + "\n" +
			m.saveViewInput.View() + "\n" +
			m.styles.ModalHint.Render(truncateText("Guardará filtros, proyecto, ciclo, label y búsqueda · Enter guardar · Esc cancelar", modalInner))
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(modalContent))
	}
	if m.mode == modeIdlePrompt {
		taskLabel := "la tarea actual"
		if m.activeTimer.Active && m.activeTimer.Task != nil {
			taskLabel = m.activeTimer.Task.Code
		}
		modalInner := maxInt(w-6, 16)
		modalContent := m.styles.ModalTitle.Render("¿Seguís trabajando?") + "\n" +
			truncateText(fmt.Sprintf("El timer de %s lleva un rato sin actividad.", taskLabel), modalInner) + "\n" +
			m.styles.ModalHint.Render(truncateText("s/Enter seguir · t recortar hasta la última actividad · Esc seguir", modalInner))
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(modalContent))
	}
	if m.mode == modeConfirmDeleteTask {
		msg := fmt.Sprintf("¿Eliminar tarea %s? (y/Enter confirmar, n/Esc cancelar)", m.deletingTaskCode)
		if len(m.deletingTaskRefs) > 1 {
			msg = fmt.Sprintf("¿Eliminar %d tareas seleccionadas? (y/Enter confirmar, n/Esc cancelar)", len(m.deletingTaskRefs))
		}
		sections = append(sections, m.styles.FeedbackErr.Render(truncateText(msg, w)))
	}
	if m.mode == modeExport {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderExportForm(maxInt(w-6, 16))))
	}
	if m.mode == modeReportExport {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderReportExportForm(maxInt(w-6, 16))))
	}
	if m.mode == modeImport {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderImportForm(maxInt(w-6, 16))))
	}
	if m.mode == modeBatchStatus {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderBatchStatusModal(maxInt(w-6, 16))))
	}
	if m.mode == modeBatchPriority {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderBatchPriorityModal(maxInt(w-6, 16))))
	}
	if m.mode == modeBatchCycle {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderBatchCycleModal(maxInt(w-6, 16))))
	}
	if m.mode == modeBatchLabel {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderBatchLabelModal(maxInt(w-6, 16))))
	}
	if m.mode == modeBatchProject {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderBatchProjectModal(maxInt(w-6, 16))))
	}
	if m.mode == modeFocusGoals {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderFocusGoalsForm(maxInt(w-6, 16))))
	}
	if m.mode == modeBudget {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderBudgetForm(maxInt(w-6, 16))))
	}
	if m.mode == modeDoctor {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderDoctorModal(maxInt(w-6, 16))))
	}
	if m.mode == modeSnapshotCreate {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderSnapshotCreateForm(maxInt(w-6, 16))))
	}
	if m.mode == modeSnapshotRestore {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderSnapshotRestoreForm(maxInt(w-6, 16))))
	}
	if m.mode == modeRelation {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderRelationForm(maxInt(w-6, 16))))
	}
	if m.mode == modeSyncMenu {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderSyncMenu(maxInt(w-6, 16))))
	}
	if m.mode == modeSyncInit {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderSyncInitForm(maxInt(w-6, 16))))
	}
	if m.mode == modeProjectMenu {
		sections = append(sections, m.styles.ModalBox.Width(maxInt(w-2, 20)).Render(m.renderProjectMenu(maxInt(w-6, 16))))
	}

	sections = append(sections, m.styles.Divider.Render(strings.Repeat("─", w)))
	return sections
}

func (m Model) tableStartY() int {
	top := strings.Join(m.renderTopChrome(m.effectiveWidth()), "\n")
	return len(strings.Split(top, "\n"))
}

func (m Model) View() string {
	w := m.effectiveWidth()

	sections := m.renderTopChrome(w)

	switch {
	case m.mode == modeEisenhower:
		sections = append(sections, m.renderEisenhowerView(w))
	case m.reviewOpen:
		sections = append(sections, m.renderDailyReview(w))
	case m.reportOpen:
		sections = append(sections, m.renderReportsView(w))
	case m.agendaOpen:
		sections = append(sections, m.renderAgendaView(w))
	case m.isSplitView():
		leftW, rightW := m.splitWidths()
		leftPane := lipgloss.NewStyle().Width(leftW).MaxWidth(leftW).Render(m.renderTable(leftW))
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
	} else {
		sections = append(sections, "")
	}

	sections = append(sections, m.styles.Divider.Render(strings.Repeat("─", w)))
	sections = append(sections, m.renderFooter(w))
	sections = append(sections, m.help.View(m.activeHelpMap()))

	// Final guard: never emit lines wider than the terminal, otherwise the
	// renderer wraps them and the layout (header, modal, table) gets shifted.
	lines := strings.Split(strings.Join(sections, "\n"), "\n")
	for i, line := range lines {
		lines[i] = truncateText(line, w)
	}
	if m.height > 0 {
		if len(lines) > m.height {
			lines = lines[:m.height]
		} else {
			for len(lines) < m.height {
				lines = append(lines, "")
			}
		}
	}
	return strings.Join(lines, "\n")
}

type headerTargetKind int

const (
	headerTargetFilter headerTargetKind = iota
	headerTargetAgenda
	headerTargetReview
	headerTargetReports
	headerTargetEisenhower
	headerTargetSync
)

type headerHit struct {
	startX     int
	endX       int
	kind       headerTargetKind
	filterMode FilterMode
}

type contextTargetKind int

const (
	contextTargetProject contextTargetKind = iota
	contextTargetCycle
	contextTargetDue
	contextTargetLabel
	contextTargetOverdue
)

type contextHit struct {
	startX int
	endX   int
	kind   contextTargetKind
}

func (m Model) buildHeader(w int) (string, []headerHit) {
	activeCnt := m.countByFilter(FilterActive)
	allCnt := m.countByFilter(FilterAll)
	backlogCnt := m.countByFilter(FilterBacklog)

	tabs := []struct {
		mode  FilterMode
		short string
		full  string
	}{
		{FilterActive, fmt.Sprintf("Act(%d)", activeCnt), fmt.Sprintf("Activas (%d)", activeCnt)},
		{FilterAll, fmt.Sprintf("Tod(%d)", allCnt), fmt.Sprintf("Todas (%d)", allCnt)},
		{FilterBacklog, fmt.Sprintf("Bkl(%d)", backlogCnt), fmt.Sprintf("Backlog (%d)", backlogCnt)},
	}

	compact := w < 64
	overlayOpen := m.agendaOpen || m.reviewOpen || m.reportOpen || m.mode == modeEisenhower

	buildTabs := func(useCompact bool) (string, []headerHit, int) {
		var tParts []string
		var tHits []headerHit
		sepLead := "  "
		if useCompact {
			sepLead = " "
		}
		prefix := m.styles.AppTitle.Render("t3") + sepLead
		tParts = append(tParts, prefix)
		tX := lipgloss.Width(prefix)
		for i, tab := range tabs {
			if i > 0 {
				tParts = append(tParts, " ")
				tX++
			}
			label := tab.full
			if useCompact {
				label = tab.short
			}
			var rendered string
			if !overlayOpen && m.mode != modeSyncMenu && m.mode != modeSyncInit && m.mode != modeProjectMenu && m.mode != modeRenameProject && m.filterMode == tab.mode {
				rendered = m.styles.TabActive.Render(label)
			} else {
				rendered = m.styles.TabInactive.Render(label)
			}
			tabW := lipgloss.Width(rendered)
			tParts = append(tParts, rendered)
			tHits = append(tHits, headerHit{
				startX:     tX,
				endX:       tX + tabW,
				kind:       headerTargetFilter,
				filterMode: tab.mode,
			})
			tX += tabW
		}
		return strings.Join(tParts, ""), tHits, tX
	}

	tabsStr, hits, curX := buildTabs(compact)

	syncFull, syncShort := m.syncHeaderLabel()
	viewButtons := []struct {
		kind   headerTargetKind
		full   string
		short  string
		active bool
	}{
		{headerTargetAgenda, "a Agenda", "a Agd", m.agendaOpen},
		{headerTargetReview, "r Resumen", "r Res", m.reviewOpen},
		{headerTargetReports, "T Reportes", "T Rep", m.reportOpen},
		{headerTargetEisenhower, "E Matriz", "E Mat", m.mode == modeEisenhower},
		{headerTargetSync, syncFull, syncShort, m.mode == modeSyncMenu || m.mode == modeSyncInit},
	}

	renderViewSet := func(useShort bool) (string, []headerHit, int) {
		var vParts []string
		var vHits []headerHit
		vX := 0
		for i, vb := range viewButtons {
			if i > 0 {
				vParts = append(vParts, " ")
				vX++
			}
			label := vb.full
			if useShort {
				label = vb.short
			}
			var rendered string
			if vb.active {
				rendered = m.styles.ViewTabActive.Render(label)
			} else {
				rendered = m.styles.ViewTabInactive.Render(label)
			}
			vw := lipgloss.Width(rendered)
			vParts = append(vParts, rendered)
			vHits = append(vHits, headerHit{
				startX: vX,
				endX:   vX + vw,
				kind:   vb.kind,
			})
			vX += vw
		}
		return strings.Join(vParts, ""), vHits, vX
	}

	parts := []string{tabsStr}
	sep := "   "
	sepW := lipgloss.Width(sep)

	viewStr, viewHits, viewW := renderViewSet(false)
	if curX+sepW+viewW > w {
		viewStr, viewHits, viewW = renderViewSet(true)
		if curX+sepW+viewW > w && curX+2+viewW <= w {
			sep = "  "
			sepW = 2
		}
	}
	if curX+sepW+viewW > w && !compact {
		// Fall back to compact filter tabs so all top-bar view/sync buttons stay visible on 80-col terminals.
		tabsStr, hits, curX = buildTabs(true)
		parts = []string{tabsStr}
		sep = "  "
		sepW = 2
		viewStr, viewHits, viewW = renderViewSet(false)
		if curX+sepW+viewW > w {
			viewStr, viewHits, viewW = renderViewSet(true)
		}
	}
	if curX+sepW+viewW <= w {
		parts = append(parts, sep, viewStr)
		viewOffset := curX + sepW
		for _, vh := range viewHits {
			vh.startX += viewOffset
			vh.endX += viewOffset
			hits = append(hits, vh)
		}
	}

	line := strings.Join(parts, "")
	if ver := strings.TrimSpace(m.version); ver != "" {
		verBadge := m.styles.HeaderMeta.Render(ver)
		if gap := w - lipgloss.Width(line) - lipgloss.Width(verBadge); gap >= 2 {
			line += strings.Repeat(" ", gap) + verBadge
		}
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(line), hits
}

func (m Model) renderHeader(w int) string {
	line, _ := m.buildHeader(w)
	return line
}

func (m Model) buildContextBar(w int) (string, []contextHit) {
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
			if m.filterMode == FilterBacklog {
				cycleLabel += " (omitido en backlog)"
			} else {
				cycleLabel += " [ON]"
			}
		}
	}
	var cyclePill string
	if m.filterActiveCycle && m.activeCycle != nil && m.filterMode != FilterBacklog {
		cyclePill = m.styles.ContextActive.Render("Ciclo: " + cycleLabel)
	} else {
		cyclePill = m.styles.ContextPill.Render("Ciclo: " + cycleLabel)
	}

	type pillSpec struct {
		rendered  string
		kind      contextTargetKind
		clickable bool
	}
	pills := []pillSpec{
		{rendered: projPill, kind: contextTargetProject, clickable: true},
		{rendered: cyclePill, kind: contextTargetCycle, clickable: true},
	}
	if m.dueFilter != domain.DueAny {
		pills = append(pills, pillSpec{
			rendered:  m.styles.ContextActive.Render("Vence: " + m.dueFilter.String()),
			kind:      contextTargetDue,
			clickable: true,
		})
	}
	if m.labelFilter != "" {
		pills = append(pills, pillSpec{
			rendered:  m.styles.ContextActive.Render("Label: " + m.labelFilter),
			kind:      contextTargetLabel,
			clickable: true,
		})
	}
	if m.matrixFilter != MatrixAll {
		pills = append(pills, pillSpec{
			rendered:  m.styles.ContextActive.Render("Matriz: " + m.matrixFilter.String()),
			clickable: false,
		})
	}
	if len(m.selectedTaskIDs) > 0 {
		pills = append(pills, pillSpec{
			rendered:  m.styles.ContextActive.Render(fmt.Sprintf("☑ %d sel.", len(m.selectedTaskIDs))),
			clickable: false,
		})
	}

	var leftParts []string
	var hits []contextHit
	curX := 0
	for i, p := range pills {
		if i > 0 {
			leftParts = append(leftParts, "   ")
			curX += 3
		}
		pw := lipgloss.Width(p.rendered)
		leftParts = append(leftParts, p.rendered)
		if p.clickable && curX < w {
			hits = append(hits, contextHit{
				startX: curX,
				endX:   minInt(curX+pw, w),
				kind:   p.kind,
			})
		}
		curX += pw
	}
	left := strings.Join(leftParts, "")
	if w < 72 {
		return lipgloss.NewStyle().MaxWidth(w).Render(left), hits
	}

	now := m.now
	if now.IsZero() {
		now = m.currentTime()
	}

	var totalContext, doneContext, overdueContext int
	var totalDuration time.Duration
	for _, t := range m.allTasks {
		if !m.matchesContext(t) {
			continue
		}
		totalContext++
		if t.Status == domain.StatusDone {
			doneContext++
		}
		if domain.DueOverdue.MatchesDue(t.DueDate, t.Status, now, m.location) {
			overdueContext++
		}
		totalDuration += m.TaskDuration(t.ID)
	}

	overdueRendered := ""
	if overdueContext > 0 {
		overdueRendered = m.styles.ContextWarn.Render(fmt.Sprintf("⚠ %d venc.", overdueContext))
	}

	summaryText := fmt.Sprintf("✓ %d/%d · ⏱ %s", doneContext, totalContext, formatHMS(totalDuration))
	goalPart := ""
	if m.focusProgress.Settings.DailyGoalMinutes > 0 {
		todayDur := m.liveTodayFocusDuration()
		pct := (todayDur.Seconds() / (time.Duration(m.focusProgress.Settings.DailyGoalMinutes) * time.Minute).Seconds()) * 100.0
		goalPart = fmt.Sprintf("🎯 %s/%s (%.0f%%)", formatEstimate(int(todayDur/time.Minute)), formatEstimate(m.focusProgress.Settings.DailyGoalMinutes), pct)
		if pct >= 100 {
			goalPart += " ✓"
		}
	}

	composeRight := func(withGoal, withSummary bool) string {
		var segs []string
		if overdueRendered != "" {
			segs = append(segs, overdueRendered)
		}
		var metaSegs []string
		if withGoal && goalPart != "" {
			metaSegs = append(metaSegs, goalPart)
		}
		if withSummary {
			metaSegs = append(metaSegs, summaryText)
		}
		if len(metaSegs) > 0 {
			segs = append(segs, m.styles.HeaderMeta.Render(strings.Join(metaSegs, " · ")))
		}
		return strings.Join(segs, m.styles.HeaderMeta.Render(" · "))
	}

	candidates := []string{
		composeRight(true, true),
		composeRight(false, true),
	}
	if overdueRendered != "" {
		candidates = append(candidates, composeRight(false, false))
	}

	leftW := safeDisplayWidth(left)
	for _, right := range candidates {
		if right == "" {
			continue
		}
		gap := w - leftW - safeDisplayWidth(right)
		if gap >= 2 {
			if overdueRendered != "" {
				overdueStart := lipgloss.Width(left) + gap
				hits = append(hits, contextHit{
					startX: overdueStart,
					endX:   overdueStart + lipgloss.Width(overdueRendered),
					kind:   contextTargetOverdue,
				})
			}
			return left + strings.Repeat(" ", gap) + right, hits
		}
	}
	return lipgloss.NewStyle().MaxWidth(w).Render(left), hits
}

func (m Model) renderContextBar(w int) string {
	line, _ := m.buildContextBar(w)
	return line
}

func (m Model) renderTable(w int) string {
	rowsBudget := m.visibleTaskRows()
	layout := m.computeTableLayout(w)

	statusTitle := "ESTADO"
	if layout.compactStatus {
		statusTitle = "E"
	}
	headerParts := []string{
		padRight("  ", layout.markerWidth),
		padRight("CÓDIGO", layout.codeWidth),
		padRight(statusTitle, layout.statusWidth),
	}
	if layout.showPrio {
		headerParts = append(headerParts, padRight("PRIO", layout.prioWidth))
	}
	headerParts = append(headerParts, padRight("TÍTULO", layout.titleWidth))
	if layout.showEst {
		headerParts = append(headerParts, padRight("EST", layout.estWidth))
	}
	if layout.showCycle {
		headerParts = append(headerParts, padRight("CICLO", layout.cycleWidth))
	}
	if layout.showDue {
		headerParts = append(headerParts, padRight("VENCE", layout.dueWidth))
	}
	if layout.showTime {
		headerParts = append(headerParts, padRight("TIEMPO", layout.timeWidth))
	}
	headerLine := m.styles.TableHeader.Render(strings.Join(headerParts, " "))

	if len(m.filteredTasks) > rowsBudget {
		start := m.scrollOffset + 1
		end := minInt(m.scrollOffset+rowsBudget, len(m.filteredTasks))
		pageBadge := m.styles.Muted.Render(fmt.Sprintf("%d-%d/%d", start, end, len(m.filteredTasks)))
		if gap := w - lipgloss.Width(headerLine) - lipgloss.Width(pageBadge); gap >= 1 {
			headerLine += strings.Repeat(" ", gap) + pageBadge
		}
	}
	headerLine = lipgloss.NewStyle().MaxWidth(w).Render(headerLine)

	if len(m.filteredTasks) == 0 {
		emptyMsg := "Sin tareas en esta vista. Pulsa 'n' para crear una, 'Ctrl+K' comandos o '?' ayuda."
		if m.searchQuery != "" || m.filterActiveCycle || m.selectedProjectKey != "" || m.matrixFilter != MatrixAll {
			emptyMsg = "Sin tareas con los filtros actuales. Pulsa 'Esc' para limpiar o 'n' para crear."
		}
		lines := []string{
			headerLine,
			m.styles.EmptyState.Render(truncateText(emptyMsg, w)),
		}
		for i := 1; i < rowsBudget; i++ {
			lines = append(lines, "")
		}
		return strings.Join(lines, "\n")
	}

	var activeTaskID int64
	if m.activeTimer.Active && m.activeTimer.Task != nil {
		activeTaskID = m.activeTimer.Task.ID
	}

	start := m.scrollOffset
	if start < 0 {
		start = 0
	}
	if start >= len(m.filteredTasks) {
		start = len(m.filteredTasks) - 1
	}
	end := minInt(start+rowsBudget, len(m.filteredTasks))

	lines := make([]string, 0, rowsBudget+1)
	lines = append(lines, headerLine)

	selBg := m.styles.RowSelected.GetBackground()
	for idx := start; idx < end; idx++ {
		t := m.filteredTasks[idx]
		isSelected := idx == m.cursor
		isChecked := m.selectedTaskIDs[t.ID]
		isActive := t.ID == activeTaskID

		baseStyle := m.styles.RowNormal
		if isActive && !isSelected {
			baseStyle = m.styles.RowActiveTimer
		}
		if isSelected {
			baseStyle = m.styles.RowSelected
		}

		marker := "  "
		if layout.markerWidth >= 3 {
			cursorCh := " "
			if isSelected {
				cursorCh = "▶"
			}
			checkCh := " "
			if isChecked {
				checkCh = "✓"
			}
			activeCh := " "
			if isActive {
				activeCh = "●"
			}
			marker = cursorCh + checkCh + activeCh
		} else {
			switch {
			case isSelected && isActive:
				marker = "▶●"
			case isSelected && isChecked:
				marker = "▶✓"
			case isSelected:
				marker = "▶ "
			case isChecked:
				marker = " ✓"
			case isActive:
				marker = " ●"
			}
		}

		codeStyle := m.styles.Code
		if isSelected {
			codeStyle = codeStyle.Background(selBg)
		}

		markerStyle := baseStyle
		if isChecked && !isSelected {
			markerStyle = m.styles.Code
		} else if isActive && !isSelected {
			markerStyle = m.styles.RowActiveTimer
		} else if isActive && isSelected {
			markerStyle = m.styles.RowActiveTimer.Background(selBg)
		} else if isChecked && isSelected {
			markerStyle = m.styles.Code.Background(selBg)
		}

		sep := " "
		if isSelected {
			sep = lipgloss.NewStyle().Background(selBg).Render(" ")
		}

		cells := []string{
			markerStyle.Render(padRight(marker, layout.markerWidth)),
			codeStyle.Render(padRight(truncateText(t.Code, layout.codeWidth), layout.codeWidth)),
			renderStatusBadgeStyled(t.Status, layout.compactStatus, m.styles, isSelected),
		}
		if layout.showPrio {
			cells = append(cells, renderPriorityBadgeStyled(t.Priority, m.styles, isSelected))
		}

		titleDisplay := t.Title
		if t.Recurrence != "" {
			titleDisplay += " ↻"
		}
		if t.Checklist.Total > 0 {
			titleDisplay = fmt.Sprintf("%s [%d/%d]", titleDisplay, t.Checklist.Done, t.Checklist.Total)
		}
		titleDisplay += relationBadge(m.relationSummary[t.ID])
		titleText := padRight(truncateText(titleDisplay, layout.titleWidth), layout.titleWidth)
		titleStyle := baseStyle
		if !isSelected && !isActive {
			switch domain.ClassifyDue(t.DueDate, m.now, m.location) {
			case domain.DueStateOverdue:
				titleStyle = m.styles.StatusCanceled
			case domain.DueStateToday:
				titleStyle = m.styles.StatusInProgress
			}
		}
		cells = append(cells, titleStyle.Render(titleText))

		if layout.showEst {
			estStyle := baseStyle
			if !isSelected && !isActive {
				estStyle = m.styles.Muted
			}
			cells = append(cells, estStyle.Render(padRight(formatEstimate(t.EstimateMinutes), layout.estWidth)))
		}
		if layout.showCycle {
			cycleStyle := baseStyle
			if !isSelected && !isActive {
				cycleStyle = m.styles.Muted
			}
			cycleLabel := truncateText(m.cycleColumnLabel(t.CycleID), layout.cycleWidth)
			cells = append(cells, cycleStyle.Render(padRight(cycleLabel, layout.cycleWidth)))
		}
		if layout.showDue {
			dueLabel := "-"
			if t.DueDate != nil {
				dueLabel = domain.FormatDueDate(t.DueDate)
			}
			dueStyle := baseStyle
			if !isSelected && !isActive {
				dueStyle = m.styles.Muted
				switch domain.ClassifyDue(t.DueDate, m.now, m.location) {
				case domain.DueStateOverdue:
					dueStyle = m.styles.StatusCanceled
				case domain.DueStateToday:
					dueStyle = m.styles.StatusInProgress
				}
			}
			cells = append(cells, dueStyle.Render(padRight(dueLabel, layout.dueWidth)))
		}
		if layout.showTime {
			dur := m.TaskDuration(t.ID)
			timeStyle := baseStyle
			if isActive {
				timeStyle = m.styles.RowActiveTimer
				if isSelected {
					timeStyle = timeStyle.Background(selBg)
				}
			} else if t.EstimateMinutes > 0 && dur > time.Duration(t.EstimateMinutes)*time.Minute {
				timeStyle = m.styles.StatusOverEst
				if isSelected {
					timeStyle = timeStyle.Background(selBg)
				}
			}
			cells = append(cells, timeStyle.Render(padRight(formatHMS(dur), layout.timeWidth)))
		}

		row := strings.Join(cells, sep)
		if rowW := lipgloss.Width(row); rowW < w {
			pad := strings.Repeat(" ", w-rowW)
			if isSelected {
				pad = lipgloss.NewStyle().Background(selBg).Render(pad)
			}
			row += pad
		} else if rowW > w {
			row = lipgloss.NewStyle().MaxWidth(w).Render(row)
		}
		lines = append(lines, row)
	}

	for len(lines) < rowsBudget+1 {
		lines = append(lines, "")
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderDetailPanel(w int) string {
	if _, ok := m.DetailTask(); !ok {
		return m.styles.EmptyState.Render(truncateText("Selecciona una tarea para ver su detalle.", w))
	}

	boxW := maxInt(w-2, 20)
	innerW := maxInt(boxW-2, 18)

	hint := "c +paso · v check · Tab sección · b +nota · x borrar · i editar · a log · e editar log · t timer · Esc volver"
	if m.isSplitView() {
		if m.detailFocused {
			hint = "←/h lista · " + hint
		} else {
			hint = "→/l enfocar detalle · " + hint
		}
	}
	if m.detailViewport.TotalLineCount() > m.detailViewport.VisibleLineCount() {
		hint = fmt.Sprintf("%3.0f%% · %s", m.detailViewport.ScrollPercent()*100, hint)
	}

	body := m.detailViewport.View() + "\n" +
		m.styles.Divider.Render(strings.Repeat("─", innerW)) + "\n" +
		m.styles.ModalHint.Render(truncateText(hint, innerW))

	boxStyle := m.styles.DetailBox
	if !m.isSplitView() || m.detailFocused {
		boxStyle = boxStyle.BorderForeground(m.styles.ModalTitle.GetForeground())
	}
	return boxStyle.Width(boxW).Render(body)
}

type detailContentLayout struct {
	content             string
	focusLine           int
	checklistHeaderLine int
	checklistRowLines   []int
	notesHeaderLine     int
	noteRowLines        map[int]int
	entriesHeaderLine   int
	entryRowLines       []int
}

func (m Model) buildDetailContent(innerW int) detailContentLayout {
	task, ok := m.DetailTask()
	if !ok {
		return detailContentLayout{
			content:             m.styles.EmptyState.Render(truncateText("Selecciona una tarea para ver su detalle.", innerW)),
			checklistHeaderLine: -1,
			notesHeaderLine:     -1,
			entriesHeaderLine:   -1,
		}
	}

	var lines []string
	focusLine := 0

	// Title header line.
	header := fmt.Sprintf("%s  %s", m.styles.Code.Render(task.Code), m.styles.SectionTitle.Render(truncateText(task.Title, maxInt(innerW-len(task.Code)-2, 8))))
	lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(header))
	lines = append(lines, m.styles.Muted.Render(truncateText(fmt.Sprintf("Proyecto: %s  ·  Ciclo: %s", m.projectName(task.ProjectID), m.cycleName(task.CycleID)), innerW)))

	dueLabel := "sin fecha"
	if task.DueDate != nil {
		dueLabel = domain.FormatDueDate(task.DueDate)
		switch domain.ClassifyDue(task.DueDate, m.now, m.location) {
		case domain.DueStateOverdue:
			dueLabel += " (vencida)"
		case domain.DueStateToday:
			dueLabel += " (hoy)"
		}
	}
	meta := fmt.Sprintf(
		"%s  %s  Est: %s  Real: %s  Vence: %s",
		renderStatusBadge(task.Status, false, m.styles),
		renderPriorityBadge(task.Priority, m.styles),
		formatEstimate(task.EstimateMinutes),
		formatHMS(m.TaskDuration(task.ID)),
		dueLabel,
	)
	lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(meta))
	if task.Recurrence != "" {
		lines = append(lines, m.styles.Muted.Render(truncateText("Recurrencia: ↻ "+task.Recurrence, innerW)))
	}
	if len(task.Labels) > 0 {
		lines = append(lines, m.styles.Muted.Render(truncateText("Labels: "+strings.Join(task.Labels, ", "), innerW)))
	}
	lines = append(lines, m.renderDetailRelations(innerW)...)
	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))

	switch m.mode {
	case modeEditTask:
		focusLine = len(lines)
		lines = append(lines, m.renderEditTaskForm(innerW)...)
	default:
		lines = append(lines, m.styles.SectionTitle.Render("Descripción"))
		descLines := wrapText(task.Description, innerW)
		if len(descLines) == 0 {
			lines = append(lines, m.styles.EmptyState.Render(truncateText("(Sin descripción)", innerW)))
		} else {
			lines = append(lines, descLines...)
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	checklistTitle := fmt.Sprintf("Checklist (%d/%d)", task.Checklist.Done, task.Checklist.Total)
	if m.detailSection == detailSecChecklist {
		checklistTitle = "▸ " + checklistTitle
	}
	checklistHeaderLine := len(lines)
	lines = append(lines, m.styles.SectionTitle.Render(checklistTitle))

	switch m.mode {
	case modeAddChecklist:
		focusLine = len(lines)
		lines = append(lines, m.styles.ModalTitle.Render(truncateText("Nuevo paso (Enter guardar · Esc cancelar)", innerW)))
		lines = append(lines, truncateText("▶ "+m.checklistInput.View(), innerW))
	case modeConfirmDeleteChecklist:
		focusLine = len(lines)
		lines = append(lines, m.styles.FeedbackErr.Render(truncateText(fmt.Sprintf("¿Eliminar paso #%d? (y/Enter confirmar, n/Esc cancelar)", m.deletingChecklistID), innerW)))
	}

	checklistRowLines := make([]int, 0, len(m.detailChecklist))
	if len(m.detailChecklist) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin pasos. Pulsa 'c' para agregar.", innerW)))
	} else {
		for idx, item := range m.detailChecklist {
			cursor := "  "
			isSelectedItem := m.detailSection == detailSecChecklist && idx == m.detailChecklistCursor
			if isSelectedItem {
				cursor = "▶ "
				if m.mode == modeNormal {
					focusLine = len(lines)
				}
			}
			checklistRowLines = append(checklistRowLines, len(lines))
			box := "[ ]"
			if item.Done {
				box = "[✓]"
			}
			row := truncateText(fmt.Sprintf("%s%s %s", cursor, box, item.Title), innerW)
			if isSelectedItem {
				lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
			} else if item.Done {
				lines = append(lines, m.styles.Muted.Render(row))
			} else {
				lines = append(lines, m.styles.RowNormal.Render(row))
			}
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	notesHeaderLine := len(lines)
	noteRowLines := make(map[int]int, len(m.detailNotes)*2)
	if len(m.detailNotes) == 0 && m.mode != modeAddNote && m.mode != modeConfirmDeleteNote {
		titlePrefix := ""
		if m.detailSection == detailSecNotes {
			titlePrefix = "▸ "
		}
		header := fmt.Sprintf("%s %s", m.styles.SectionTitle.Render(titlePrefix+"Bitácora (0)"), m.styles.EmptyState.Render("— pulsa 'b' para agregar"))
		lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(header))
	} else {
		notesTitle := fmt.Sprintf("Bitácora (%d)", len(m.detailNotes))
		if m.detailSection == detailSecNotes {
			notesTitle = "▸ " + notesTitle
		}
		lines = append(lines, m.styles.SectionTitle.Render(notesTitle))

		switch m.mode {
		case modeAddNote:
			focusLine = len(lines)
			kindBadge := renderNoteKindBadge(noteKindByIndex(m.noteKindIdx), m.styles)
			lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(fmt.Sprintf("%s  %s", m.styles.ModalTitle.Render("Nueva nota (Tab tipo · Enter guardar · Esc cancelar)"), kindBadge)))
			lines = append(lines, truncateText("▶ "+m.noteInput.View(), innerW))
		case modeConfirmDeleteNote:
			focusLine = len(lines)
			lines = append(lines, m.styles.FeedbackErr.Render(truncateText(fmt.Sprintf("¿Eliminar nota #%d? (y/Enter confirmar, n/Esc cancelar)", m.deletingNoteID), innerW)))
		}

		if len(m.detailNotes) == 0 {
			lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin notas en bitácora. Pulsa 'b' para agregar.", innerW)))
		} else {
			loc := m.location
			if loc == nil {
				loc = time.Local
			}
			for idx, note := range m.detailNotes {
				cursor := "  "
				isSelectedNote := m.detailSection == detailSecNotes && idx == m.detailNoteCursor
				if isSelectedNote {
					cursor = "▶ "
					if m.mode == modeNormal {
						focusLine = len(lines)
					}
				}
				noteRowLines[len(lines)] = idx
				ts := note.CreatedAt.In(loc).Format("2006-01-02 15:04")
				badge := renderNoteKindBadge(note.Kind, m.styles)
				metaLine := fmt.Sprintf("%s%s %s (%s)", cursor, badge, m.styles.Muted.Render(ts), m.styles.HeaderMeta.Render(note.Author))
				if isSelectedNote {
					lines = append(lines, m.styles.RowSelected.Width(innerW).Render(truncateText(ansi.Strip(metaLine), innerW)))
				} else {
					lines = append(lines, lipgloss.NewStyle().MaxWidth(innerW).Render(metaLine))
				}
				bodyLines := wrapText(note.Body, maxInt(innerW-4, 12))
				for _, bl := range bodyLines {
					noteRowLines[len(lines)] = idx
					lines = append(lines, "    "+m.styles.RowNormal.Render(bl))
				}
			}
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	entriesTitle := fmt.Sprintf("Time Entries (%d)", len(m.detailEntries))
	if m.detailSection == detailSecEntries {
		entriesTitle = "▸ " + entriesTitle
	}
	entriesHeaderLine := len(lines)
	lines = append(lines, m.styles.SectionTitle.Render(entriesTitle))

	switch m.mode {
	case modeAddEntry, modeEditEntry:
		focusLine = len(lines)
		lines = append(lines, m.renderEntryForm(innerW)...)
	case modeConfirmDeleteEntry:
		focusLine = len(lines)
		lines = append(lines, m.styles.FeedbackErr.Render(truncateText(fmt.Sprintf("¿Eliminar registro #%d? (y/Enter confirmar, n/Esc cancelar)", m.deletingEntryID), innerW)))
	}

	entryRowLines := make([]int, 0, len(m.detailEntries))
	if len(m.detailEntries) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin sesiones registradas. Pulsa 'a' para agregar.", innerW)))
	} else {
		for idx, entry := range m.detailEntries {
			cursor := "  "
			isSelectedEntry := m.detailSection == detailSecEntries && idx == m.detailEntryCursor
			if isSelectedEntry {
				cursor = "▶ "
				if m.mode == modeNormal {
					focusLine = len(lines)
				}
			}
			entryRowLines = append(entryRowLines, len(lines))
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
			if isSelectedEntry {
				lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
			} else if entry.IsActive() {
				lines = append(lines, m.styles.RowActiveTimer.Render(row))
			} else {
				lines = append(lines, m.styles.RowNormal.Render(row))
			}
		}
	}

	return detailContentLayout{
		content:             strings.Join(lines, "\n"),
		focusLine:           focusLine,
		checklistHeaderLine: checklistHeaderLine,
		checklistRowLines:   checklistRowLines,
		notesHeaderLine:     notesHeaderLine,
		noteRowLines:        noteRowLines,
		entriesHeaderLine:   entriesHeaderLine,
		entryRowLines:       entryRowLines,
	}
}

func (m Model) renderDeleteProjectModal(innerW int) string {
	candidates := m.deletableEmptyProjects()
	idx := m.deleteProjectIdx
	if idx < 0 || idx >= len(candidates) {
		idx = 0
	}
	title := "Eliminar proyecto vacío"
	var pills []string
	for i, p := range candidates {
		label := fmt.Sprintf("[%d] %s", i+1, p.Key)
		if i == idx {
			pills = append(pills, m.styles.TabActive.Render(label))
			title = fmt.Sprintf("Eliminar proyecto vacío · %s (%s)", p.Key, p.Name)
		} else {
			pills = append(pills, m.styles.TabInactive.Render(label))
		}
	}
	return strings.Join([]string{
		m.styles.ModalTitle.Render(truncateText(title, innerW)),
		truncateText(strings.Join(pills, " "), innerW),
		m.styles.ModalHint.Render(truncateText("1-9 elegir directo · ←/→ mover · Enter eliminar · Esc cancelar", innerW)),
	}, "\n")
}

func (m Model) renderNewProjectForm(innerW int) string {
	fieldLabel := func(idx int, label, value string) string {
		prefix := "  "
		if m.projectFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-7s %s", prefix, label, value), innerW)
	}
	lines := []string{
		m.styles.ModalTitle.Render("Nuevo proyecto"),
		fieldLabel(0, "Clave", m.projectKeyInput.View()),
		fieldLabel(1, "Nombre", m.projectNameInput.View()),
		m.styles.ModalHint.Render(truncateText("Clave 2-8 (A-Z, 0-9) · Tab/↑↓ mover · Enter crear · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) syncMenuStatusLine(innerW int) string {
	if m.syncBusy {
		return m.styles.FeedbackOK.Render(truncateText("Estado: sincronización en curso...", innerW))
	}
	if m.syncSvc == nil {
		return m.styles.Muted.Render(truncateText("Estado: servicio de sincronización no disponible", innerW))
	}
	if m.syncStatus == nil || !m.syncStatus.Configured {
		return m.styles.Muted.Render(truncateText("Estado: sin configurar (conecta un repositorio Git)", innerW))
	}
	if m.syncStatus.Backend != "git" {
		return m.styles.HeaderMeta.Render(truncateText(fmt.Sprintf("Estado: %s · %s", m.syncStatus.Backend, m.syncStatus.Remote), innerW))
	}
	statusText := fmt.Sprintf(
		"Estado: %s (%s) · ↑%d ↓%d · %s",
		m.syncStatus.Git.State,
		m.syncStatus.Git.Branch,
		m.syncStatus.Git.Ahead,
		m.syncStatus.Git.Behind,
		m.syncStatus.Remote,
	)
	return m.styles.HeaderMeta.Render(truncateText(statusText, innerW))
}

func (m Model) renderSyncMenu(innerW int) string {
	items := m.syncMenuItems()
	lines := []string{
		m.styles.ModalTitle.Render("Sincronización"),
		m.syncMenuStatusLine(innerW),
	}
	for i, item := range items {
		label := fmt.Sprintf("  [%d] %s", i+1, item.Title)
		if item.Hint != "" {
			label = fmt.Sprintf("  [%d] %-36s %s", i+1, item.Title, item.Hint)
		}
		line := truncateText(label, innerW)
		if i == m.syncMenuCursor {
			line = m.styles.RowSelected.Render(padRight(line, innerW))
		}
		lines = append(lines, line)
	}
	hint := "↑/↓ mover · 1-5/Enter ejecutar · S sync · Esc cerrar"
	if m.syncStatus == nil || !m.syncStatus.Configured {
		hint = "Enter configurar · Esc cerrar"
	}
	lines = append(lines, m.styles.ModalHint.Render(truncateText(hint, innerW)))
	return strings.Join(lines, "\n")
}

func (m Model) renderSyncInitForm(innerW int) string {
	fieldLabel := func(idx int, label, value string) string {
		prefix := "  "
		if m.syncFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-8s %s", prefix, label, value), innerW)
	}
	toggle := "No"
	if m.syncIncludeViews {
		toggle = "Sí"
	}

	lines := []string{
		m.styles.ModalTitle.Render("Configurar Sync (Git)"),
		fieldLabel(0, "Remote", m.syncRemoteInput.View()),
		fieldLabel(1, "Branch", m.syncBranchInput.View()),
		fieldLabel(2, "Vistas", toggle+"  (←/→ incluir views.json)"),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · ←/→ cambiar · Enter conectar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) renderNewCycleForm(innerW int) string {
	fieldLabel := func(idx int, label, value string) string {
		prefix := "  "
		if m.cycleFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-7s %s", prefix, label, value), innerW)
	}
	toggle := func(on bool) string {
		if on {
			return "Sí"
		}
		return "No"
	}

	lines := []string{
		m.styles.ModalTitle.Render("Nuevo ciclo"),
		fieldLabel(0, "Nombre", m.cycleNameInput.View()),
		fieldLabel(1, "Inicio", m.cycleStartInput.View()),
		fieldLabel(2, "Fin", m.cycleEndInput.View()),
		fieldLabel(3, "Activar", toggle(m.cycleActivate)+"  (←/→)"),
	}
	if m.activeCycle != nil {
		label := "Cerrar"
		lines = append(lines, fieldLabel(4, label, fmt.Sprintf("%s y migrar tareas a este ciclo  (←/→)", toggle(m.cycleCloseActive))))
	} else {
		lines = append(lines, m.styles.Muted.Render(truncateText("  Cerrar ciclo activo: — (no hay ciclo activo)", innerW)))
	}
	lines = append(lines, m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · ←/→ cambiar · Enter crear · Esc cancelar", innerW)))
	return strings.Join(lines, "\n")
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
	statusLabel := renderStatusBadge(m.editStatus, false, m.styles) + "  (←/→)"
	prioLabel := renderPriorityBadge(m.editPriority, m.styles) + "  (←/→)"
	projLabel := m.projectName(m.editProjectID) + "  (←/→ cambiar)"
	selectedLabels := m.editLabelPicker.selectedList()
	labelsSummary := "(ninguno)"
	if len(selectedLabels) > 0 {
		labelsSummary = strings.Join(selectedLabels, ", ")
	}
	lines := []string{
		m.styles.ModalTitle.Render(truncateText("Editar tarea (Tab/↑↓ mover · Enter guardar · Esc cancelar)", innerW)),
		fieldLabel(0, "Título", m.editTitleInput.View()),
		fieldLabel(1, "Desc  ", m.editDescInput.View()),
		fieldLabel(2, "Est   ", m.editEstInput.View()),
		fieldLabel(3, "Vence ", m.editDueInput.View()),
		fieldLabel(4, "Recur ", m.editRecurInput.View()),
		fieldLabel(5, "Labels", labelsSummary),
	}
	if m.editFieldIdx == 5 {
		lines = append(lines, m.editLabelPicker.renderRows(m.styles, innerW, 5, true)...)
		hint := "  j/k/←→ mover · Space marcar · / filtrar/nueva · Tab sig."
		if m.editLabelPicker.typing {
			hint = "  Escribí para filtrar o crear · Enter añadir · Esc volver"
		}
		lines = append(lines, m.styles.ModalHint.Render(truncateText(hint, innerW)))
	}
	lines = append(lines,
		fieldLabel(6, "Ciclo ", cycleLabel),
		fieldLabel(7, "Estado", statusLabel),
		fieldLabel(8, "Prio  ", prioLabel),
		fieldLabel(9, "Proy  ", projLabel),
	)
	return lines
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

type reviewContentLayout struct {
	content   string
	focusLine int
	rowLines  []int
}

func listSelectionMarker(isCursor, isChecked bool) string {
	switch {
	case isCursor && isChecked:
		return "▶✓"
	case isCursor:
		return "▶ "
	case isChecked:
		return " ✓"
	default:
		return "  "
	}
}

func (m Model) renderDailyReview(w int) string {
	boxW := maxInt(w-2, 24)
	innerW := maxInt(boxW-2, 20)

	hint := "↑↓/click sel · v/V multi · Space/Enter acción · d done · b backlog · c cerrar · Esc volver"
	if len(m.reviewSelectedIDs) > 0 {
		hint = fmt.Sprintf("☑ %d sel. · %s", len(m.reviewSelectedIDs), hint)
	}
	if m.reviewViewport.TotalLineCount() > m.reviewViewport.VisibleLineCount() {
		hint = fmt.Sprintf("%3.0f%% · %s", m.reviewViewport.ScrollPercent()*100, hint)
	}

	body := m.reviewViewport.View() + "\n" +
		m.styles.Divider.Render(strings.Repeat("─", innerW)) + "\n" +
		m.styles.ModalHint.Render(truncateText(hint, innerW))

	return m.styles.DetailBox.Width(boxW).Render(body)
}

func (m Model) buildDailyReviewContent(innerW int) reviewContentLayout {
	var lines []string
	focusLine := 0

	if m.reviewReport == nil {
		lines = append(lines, m.styles.SectionTitle.Render("Resumen Diario"))
		lines = append(lines, m.styles.EmptyState.Render("Cargando resumen de hoy..."))
		return reviewContentLayout{content: strings.Join(lines, "\n"), focusLine: 0}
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
	if m.activeTimer.Active && m.activeTimer.Task != nil {
		timerWarn := fmt.Sprintf("⏱ Timer activo en %s [%s] (se detendrá al cerrar jornada con 'c')", m.activeTimer.Task.Code, formatHMS(m.ActiveElapsed()))
		lines = append(lines, m.styles.PomodoroAlert.Render(truncateText(timerWarn, innerW)))
	}
	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))

	lines = append(lines, m.styles.SectionTitle.Render(fmt.Sprintf("Pendientes — Arrastre al día siguiente (%d)", len(m.reviewPending))))
	rowLines := make([]int, 0, len(m.reviewPending))
	if len(m.reviewPending) == 0 {
		lines = append(lines, m.styles.EmptyState.Render("Sin tareas pendientes (todo / in_progress)."))
	} else {
		for idx, item := range m.reviewPending {
			isCursor := idx == m.reviewCursor
			isChecked := m.reviewSelectedIDs[item.Task.ID]
			if isCursor {
				focusLine = len(lines)
			}
			rowLines = append(rowLines, len(lines))
			cursor := listSelectionMarker(isCursor, isChecked)
			action := m.ReviewAction(item.Task.ID)
			badge := formatCarryOverBadge(action)
			spent := ""
			if item.HasTimeLogs {
				spent = fmt.Sprintf(" [%s]", formatHMS(item.TodaySpent))
			}
			row := fmt.Sprintf("%s%s %s (%s)%s — %s", cursor, badge, item.Task.Code, item.Task.Status, spent, item.Task.Title)
			row = truncateText(row, innerW)
			switch {
			case isCursor:
				lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
			case isChecked:
				lines = append(lines, m.styles.Code.Render(row))
			default:
				lines = append(lines, m.styles.RowNormal.Render(row))
			}
		}
	}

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

	return reviewContentLayout{
		content:   strings.Join(lines, "\n"),
		focusLine: focusLine,
		rowLines:  rowLines,
	}
}

func formatCarryOverBadge(action service.CarryOverAction) string {
	switch action {
	case service.ActionCarryOver:
		return "[→ Mañana]"
	case service.ActionBacklog:
		return "[○ Backlog]"
	case service.ActionDone:
		return "[✓ Done]"
	case service.ActionKeep:
		return "[· Mantener]"
	default:
		return "[→ Mañana]"
	}
}

func (m Model) renderFooter(w int) string {
	var rightParts []string
	if syncText := m.syncStatusBadge(); syncText != "" {
		rightParts = append(rightParts, m.styles.StatusMetaPill.Render(syncText))
	}
	if m.pomodoroEnabled {
		rem := formatMMSS(m.pomodoroRemaining)
		if m.pomodoroPhase == pomodoroBreak {
			rightParts = append(rightParts, m.styles.PomodoroBreak.Render(fmt.Sprintf("☕ DESCANSO %s", rem)))
		} else if m.activeTimer.Active {
			rightParts = append(rightParts, m.styles.PomodoroFocus.Render(fmt.Sprintf("🍅 FOCO %s", rem)))
		} else {
			rightParts = append(rightParts, m.styles.PomodoroFocus.Render(fmt.Sprintf("🍅 FOCO %s (pausa)", rem)))
		}
	}
	rightBadge := strings.Join(rightParts, " ")

	var left string
	rightW := lipgloss.Width(rightBadge)
	availLeft := w
	if rightW > 0 {
		availLeft = w - rightW - 2
	}
	if availLeft < 10 {
		availLeft = w
	}

	if !m.activeTimer.Active || m.activeTimer.Task == nil {
		idleBadge := m.styles.FooterIdle.Render(truncateText("○ Sin timer activo", availLeft))
		hint := ""
		if availLeft-lipgloss.Width(idleBadge) >= 24 {
			hint = " " + m.styles.Muted.Render("t timer · n nueva · ? ayuda")
		}
		left = idleBadge + hint
	} else {
		code := m.activeTimer.Task.Code
		elapsed := formatHMS(m.ActiveElapsed())
		prefix := fmt.Sprintf("● %s — ", code)
		suffix := fmt.Sprintf(" [%s]", elapsed)
		maxPillW := availLeft
		estPill := ""
		if m.activeTimer.Task.EstimateMinutes > 0 {
			candidate := m.styles.StatusMetaPill.Render("est " + formatEstimate(m.activeTimer.Task.EstimateMinutes))
			if maxPillW-lipgloss.Width(candidate)-1 >= 22 {
				estPill = " " + candidate
				maxPillW -= lipgloss.Width(estPill)
			}
		}

		// Account for FooterActive horizontal padding (2 cells).
		innerBudget := maxInt(maxPillW-2, 8)
		availTitle := innerBudget - lipgloss.Width(prefix) - lipgloss.Width(suffix)

		var line string
		if availTitle >= 4 {
			line = prefix + truncateText(m.activeTimer.Task.Title, availTitle) + suffix
		} else {
			line = truncateText(fmt.Sprintf("● %s [%s]", code, elapsed), innerBudget)
		}
		left = m.styles.FooterActive.Render(line) + estPill
	}

	if rightBadge == "" {
		return left
	}
	safeLeftW := safeDisplayWidth(left)
	safeRightW := safeDisplayWidth(rightBadge)
	if safeLeftW+2+safeRightW > w {
		return lipgloss.NewStyle().MaxWidth(w).Render(rightBadge + " " + left)
	}
	gap := strings.Repeat(" ", w-safeLeftW-safeRightW)
	return left + gap + rightBadge
}

func maxInt(a, b int) int {
	if a > b {
		return a
	}
	return b
}

func minInt(a, b int) int {
	if a < b {
		return a
	}
	return b
}

func (m Model) renderPalette(innerW int) string {
	lines := []string{m.styles.ModalTitle.Render("Comandos")}
	lines = append(lines, m.paletteInput.View())
	if len(m.paletteItems) == 0 {
		lines = append(lines, m.styles.Muted.Render("Sin coincidencias"))
	} else {
		start := 0
		if m.paletteCursor >= paletteMaxVisible {
			start = m.paletteCursor - paletteMaxVisible + 1
		}
		end := minInt(start+paletteMaxVisible, len(m.paletteItems))
		for i := start; i < end; i++ {
			item := m.paletteItems[i]
			line := truncateText(fmt.Sprintf("  %s   %s", item.Title, item.Hint), innerW)
			if i == m.paletteCursor {
				line = m.styles.RowSelected.Render(padRight(line, innerW))
			}
			lines = append(lines, line)
		}
	}
	lines = append(lines, m.styles.ModalHint.Render("↑/↓ mover · Enter ejecutar · Esc cancelar"))
	return strings.Join(lines, "\n")
}
