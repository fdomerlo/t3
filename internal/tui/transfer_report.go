package tui

import (
	"bytes"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type reportLoadedMsg struct {
	report  *service.Report
	budget  *service.BudgetSummary
	budgets []service.BudgetSummary
	period  string
	err     error
}

type transferDoneMsg struct {
	feedback string
	reload   bool
	err      error
}

func (m Model) loadReportCmd(period string) tea.Cmd {
	if period == "" {
		period = service.PeriodToday
	}
	projectKey := m.selectedProjectKey
	var cycleID *int64
	if m.filterActiveCycle && m.activeCycle != nil {
		id := m.activeCycle.ID
		cycleID = &id
	}
	loc := m.location
	return func() tea.Msg {
		if m.reportSvc == nil {
			return reportLoadedMsg{err: fmt.Errorf("report service not configured")}
		}
		rep, err := m.reportSvc.Generate(m.ctx, service.ReportInput{
			Period:     period,
			ProjectKey: projectKey,
			CycleID:    cycleID,
			Location:   loc,
		})
		if err != nil {
			return reportLoadedMsg{err: err}
		}
		var (
			budgetSum  *service.BudgetSummary
			budgetList []service.BudgetSummary
		)
		if m.budgetSvc != nil {
			if strings.TrimSpace(projectKey) != "" || cycleID != nil {
				if bs, berr := m.budgetSvc.Summary(m.ctx, service.BudgetScopeInput{
					ProjectKey: projectKey,
					CycleID:    cycleID,
				}, loc); berr == nil {
					budgetSum = &bs
				}
			} else {
				if items, berr := m.budgetSvc.List(m.ctx, loc); berr == nil {
					budgetList = items
				}
			}
		}
		return reportLoadedMsg{report: &rep, budget: budgetSum, budgets: budgetList, period: period}
	}
}

func (m *Model) openReports(period string) tea.Cmd {
	if period == "" {
		period = m.reportPeriod
	}
	if period == "" {
		period = service.PeriodToday
	}
	m.reportOpen = true
	m.reportPeriod = period
	m.reportViewport.GotoTop()
	m.syncReportViewport()
	return m.loadReportCmd(period)
}

func (m *Model) syncReportViewport() {
	boxW := maxInt(m.effectiveWidth()-2, 24)
	innerW := maxInt(boxW-2, 20)
	m.reportViewport.Width = innerW
	m.reportViewport.Height = m.viewportBodyHeight()
	m.reportViewport.SetContent(m.renderReportsContent(innerW))
}

func (m Model) updateReportsMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Palette):
		cmd := m.openPalette()
		m.syncWidgets()
		return m, cmd
	case key.Matches(msg, m.keys.Help):
		m.showFullHelp = !m.showFullHelp
		m.help.ShowAll = m.showFullHelp
		m.syncReportViewport()
		return m, nil
	case key.Matches(msg, m.keys.Clear), key.Matches(msg, m.keys.Reports):
		m.reportOpen = false
		m.reportData = nil
		m.reportBudget = nil
		m.reportBudgets = nil
		m.syncWidgets()
		return m, nil
	case key.Matches(msg, m.keys.Down):
		m.reportViewport.ScrollDown(1)
		return m, nil
	case key.Matches(msg, m.keys.Up):
		m.reportViewport.ScrollUp(1)
		return m, nil
	case key.Matches(msg, m.keys.PageDown):
		m.reportViewport.HalfPageDown()
		return m, nil
	case key.Matches(msg, m.keys.PageUp):
		m.reportViewport.HalfPageUp()
		return m, nil
	case key.Matches(msg, m.keys.Top):
		m.reportViewport.GotoTop()
		return m, nil
	case key.Matches(msg, m.keys.Bottom):
		m.reportViewport.GotoBottom()
		return m, nil
	}

	switch msg.String() {
	case "1":
		return m, m.openReports(service.PeriodToday)
	case "2":
		return m, m.openReports(service.PeriodYesterday)
	case "3":
		return m, m.openReports(service.PeriodWeek)
	case "left", "h":
		return m, m.openReports(stepReportPeriod(m.reportPeriod, -1))
	case "right", "l", "tab":
		return m, m.openReports(stepReportPeriod(m.reportPeriod, 1))
	case "b":
		cmd := m.startBudgetForm(true)
		m.syncWidgets()
		return m, cmd
	case "e":
		scoped := m.selectedProjectKey != "" || (m.filterActiveCycle && m.activeCycle != nil)
		m.startReportExportForm(m.reportPeriod, scoped)
		m.syncWidgets()
		return m, nil
	}
	return m, nil
}

func stepReportPeriod(cur string, step int) string {
	periods := []string{service.PeriodToday, service.PeriodYesterday, service.PeriodWeek}
	idx := 0
	for i, p := range periods {
		if p == cur {
			idx = i
			break
		}
	}
	next := (idx + step + len(periods)) % len(periods)
	return periods[next]
}

func (m Model) renderReportsView(w int) string {
	boxW := maxInt(w-2, 24)
	innerW := maxInt(boxW-2, 20)

	hint := "1 Hoy · 2 Ayer · 3 Semana · ←/→ período · e exportar · b presupuesto · Ctrl+K comandos · Esc volver"
	if m.reportViewport.TotalLineCount() > m.reportViewport.VisibleLineCount() {
		hint = fmt.Sprintf("%3.0f%% · %s", m.reportViewport.ScrollPercent()*100, hint)
	}

	body := m.reportViewport.View() + "\n" +
		m.styles.Divider.Render(strings.Repeat("─", innerW)) + "\n" +
		m.styles.ModalHint.Render(truncateText(hint, innerW))

	return m.styles.DetailBox.BorderForeground(m.styles.ModalTitle.GetForeground()).Width(boxW).Render(body)
}

type reportPeriodTabHit struct {
	startX int
	endX   int
	period string
}

func (m Model) reportPeriodTabs() (string, []reportPeriodTabHit) {
	specs := []struct {
		keyLabel string
		period   string
		title    string
	}{
		{"1", service.PeriodToday, "Hoy"},
		{"2", service.PeriodYesterday, "Ayer"},
		{"3", service.PeriodWeek, "Semana"},
	}
	parts := make([]string, 0, len(specs))
	hits := make([]reportPeriodTabHit, 0, len(specs))
	curX := 0
	for i, sp := range specs {
		if i > 0 {
			curX++
		}
		label := fmt.Sprintf("[%s] %s", sp.keyLabel, sp.title)
		var rendered string
		if m.reportPeriod == sp.period {
			rendered = m.styles.TabActive.Render(label)
		} else {
			rendered = m.styles.TabInactive.Render(label)
		}
		w := lipgloss.Width(rendered)
		parts = append(parts, rendered)
		hits = append(hits, reportPeriodTabHit{
			startX: curX,
			endX:   curX + w,
			period: sp.period,
		})
		curX += w
	}
	return strings.Join(parts, " "), hits
}

func (m Model) renderReportsContent(innerW int) string {
	var lines []string
	tabsLine, _ := m.reportPeriodTabs()
	lines = append(lines, tabsLine)

	if m.reportData == nil {
		lines = append(lines, m.styles.EmptyState.Render("Generando reporte..."))
		return strings.Join(lines, "\n")
	}

	rep := m.reportData
	loc := rep.Location
	if loc == nil {
		loc = m.location
	}
	fromLabel := rep.From.In(loc).Format(time.DateOnly)
	toLabel := rep.To.AddDate(0, 0, -1).In(loc).Format(time.DateOnly)

	scope := "Todos los proyectos"
	if m.selectedProjectKey != "" {
		scope = "Proyecto: " + m.selectedProjectKey
	}
	if m.filterActiveCycle && m.activeCycle != nil {
		scope += " · Ciclo: " + m.activeCycle.Name
	}

	lines = append(lines, m.styles.SectionTitle.Render(truncateText(fmt.Sprintf("Reporte (%s): %s .. %s", rep.Period, fromLabel, toLabel), innerW)))
	lines = append(lines, m.styles.Muted.Render(truncateText(fmt.Sprintf("%s · Zona: %s", scope, loc.String()), innerW)))
	lines = append(lines, truncateText(
		fmt.Sprintf("Tiempo total: %s  ·  Completadas: %d  ·  Proyectos: %d", formatHMS(rep.TotalDuration), len(rep.CompletedTasks), len(rep.ByProject)),
		innerW,
	))
	if s := m.focusProgress.Settings; s.DailyGoalMinutes > 0 || s.WeeklyGoalMinutes > 0 || s.BreakEveryMinutes > 0 {
		lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
		lines = append(lines, m.styles.SectionTitle.Render("Metas de foco"))
		barW := reportBarWidth(innerW)
		if s.DailyGoalMinutes > 0 {
			todayDur := m.liveTodayFocusDuration()
			pct := durationGoalPercent(todayDur, s.DailyGoalMinutes)
			lines = append(lines, truncateText(m.renderGoalProgressRow("Diaria ", todayDur, s.DailyGoalMinutes, pct, barW), innerW))
		}
		if s.WeeklyGoalMinutes > 0 {
			weekDur := m.liveWeekFocusDuration()
			pct := durationGoalPercent(weekDur, s.WeeklyGoalMinutes)
			lines = append(lines, truncateText(m.renderGoalProgressRow("Semanal", weekDur, s.WeeklyGoalMinutes, pct, barW), innerW))
		}
		if s.BreakEveryMinutes > 0 {
			lines = append(lines, m.styles.Muted.Render(truncateText(fmt.Sprintf("  Pausa sugerida cada: %s", formatEstimate(s.BreakEveryMinutes)), innerW)))
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.renderBudgetSection(innerW)...)

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.SectionTitle.Render("Desglose por proyecto"))
	if len(rep.ByProject) == 0 {
		lines = append(lines, m.styles.EmptyState.Render("Sin registros de tiempo en este período."))
	} else {
		barW := reportBarWidth(innerW)
		maxLabelW := 0
		labels := make([]string, len(rep.ByProject))
		for i, p := range rep.ByProject {
			labels[i] = fmt.Sprintf("%s (%s)", p.ProjectKey, p.ProjectName)
			if lw := lipgloss.Width(labels[i]); lw > maxLabelW {
				maxLabelW = lw
			}
		}
		labelBudget := minInt(maxLabelW, maxInt(innerW-(barW+28), 14))
		for i, p := range rep.ByProject {
			pct := 0.0
			if rep.TotalDuration > 0 {
				pct = (p.Duration.Seconds() / rep.TotalDuration.Seconds()) * 100.0
			}
			bar := m.renderProgressBar(pct, barW, m.styles.Code, m.styles.Muted)
			lbl := padRight(truncateText(labels[i], labelBudget), labelBudget)
			row := fmt.Sprintf("  %s  %s %3.0f%%  %s · %d tarea(s)", lbl, bar, pct, formatHMS(p.Duration), p.TaskCount)
			lines = append(lines, truncateText(row, innerW))
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.SectionTitle.Render("Tareas trabajadas (Estimado vs Real)"))
	if len(rep.ByTask) == 0 {
		lines = append(lines, m.styles.EmptyState.Render("Sin sesiones registradas en este período."))
	} else {
		for _, bt := range rep.ByTask {
			est := formatEstimate(bt.EstimateMinutes)
			comp := "-"
			if bt.HasEstimate {
				comp = fmt.Sprintf("%.0f%%", bt.CompliancePercent)
			}
			row := fmt.Sprintf("  %s  est:%s  real:%s (%s)  %s", bt.Task.Code, est, formatHMS(bt.Duration), comp, bt.Task.Title)
			rendered := truncateText(row, innerW)
			if bt.HasEstimate && bt.CompliancePercent > 100 {
				rendered = m.styles.StatusOverEst.Render(rendered)
			}
			lines = append(lines, rendered)
		}
	}

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.SectionTitle.Render(fmt.Sprintf("Tareas completadas (%d)", len(rep.CompletedTasks))))
	if len(rep.CompletedTasks) == 0 {
		lines = append(lines, m.styles.EmptyState.Render("Ninguna tarea completada en este período."))
	} else {
		for _, t := range rep.CompletedTasks {
			lines = append(lines, truncateText(fmt.Sprintf("  ✓ %s — %s", t.Code, t.Title), innerW))
		}
	}

	return strings.Join(lines, "\n")
}

func (m Model) renderBudgetSection(innerW int) []string {
	lines := []string{m.styles.SectionTitle.Render("Presupuesto y burn-down")}
	barW := reportBarWidth(innerW)

	if m.reportBudget != nil {
		b := m.reportBudget
		if !b.HasTarget && b.EstimatedMinutes == 0 && b.Tracked == 0 {
			lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin presupuesto ni estimaciones. Pulsa 'b' (o Ctrl+K → Presupuestos) para configurar.", innerW)))
			return lines
		}

		if b.HasTarget {
			fillStyle := m.styles.Code
			statusTag := ""
			if b.OverBudget {
				fillStyle = m.styles.StatusOverEst
				statusTag = m.styles.StatusOverEst.Render(" [excedido]")
			} else if b.TaskCount > 0 && b.CompletedTaskCount == b.TaskCount {
				fillStyle = m.styles.StatusDone
			}
			bar := m.renderProgressBar(b.PercentUsed, barW, fillStyle, m.styles.Muted)
			row := fmt.Sprintf("  %s  %s %3.0f%%  real:%s / obj:%s%s", b.ScopeLabel, bar, b.PercentUsed, formatHMS(b.Tracked), formatEstimate(b.TargetMinutes), statusTag)
			lines = append(lines, truncateText(row, innerW))
			remLabel := "Restante"
			remVal := formatHMS(b.Remaining)
			if b.OverBudget {
				remLabel = "Excedido"
				remVal = "-" + formatHMS(-b.Remaining)
			}
			lines = append(lines, m.styles.Muted.Render(truncateText(
				fmt.Sprintf("  Estimado: %s (%d/%d tareas estimadas) · %s: %s", formatEstimate(b.EstimatedMinutes), b.EstimatedTaskCount, b.TaskCount, remLabel, remVal),
				innerW,
			)))
		} else {
			lines = append(lines, m.styles.Muted.Render(truncateText(
				fmt.Sprintf("  Sin objetivo fijado · Estimado: %s (%d/%d tareas) · Real: %s", formatEstimate(b.EstimatedMinutes), b.EstimatedTaskCount, b.TaskCount, formatHMS(b.Tracked)),
				innerW,
			)))
			lines = append(lines, m.styles.Muted.Render(truncateText("  Fijá uno con 'b' (o Ctrl+K → Presupuestos).", innerW)))
		}

		if len(b.BurnDown) > 0 && b.BurnDownBaselineMin > 0 {
			src := "estimado"
			if b.BurnDownSource == "target" {
				src = "objetivo"
			}
			lines = append(lines, m.styles.Muted.Render(truncateText(
				fmt.Sprintf("  Burn-down (base %s: %s)", src, formatEstimate(b.BurnDownBaselineMin)),
				innerW,
			)))
			bdBarW := minInt(barW, 12)
			for _, pt := range b.BurnDown {
				shortDate := pt.Date
				if len(shortDate) >= 10 {
					shortDate = shortDate[5:10]
				}
				if pt.IsFuture || pt.RemainingMinutes == nil {
					empty := m.styles.Muted.Render(strings.Repeat("·", bdBarW))
					row := fmt.Sprintf("    D%-2d %s  [%s]  - / ideal %.0fm", pt.DayIndex, shortDate, empty, pt.IdealMinutes)
					lines = append(lines, truncateText(row, innerW))
					continue
				}
				rem := *pt.RemainingMinutes
				pctLeft := (rem / float64(b.BurnDownBaselineMin)) * 100.0
				fillStyle := m.styles.Code
				extra := ""
				if rem < 0 {
					pctLeft = 100
					fillStyle = m.styles.StatusOverEst
					extra = m.styles.StatusOverEst.Render(" [over]")
				}
				bar := m.renderProgressBar(pctLeft, bdBarW, fillStyle, m.styles.Muted)
				row := fmt.Sprintf("    D%-2d %s  %s  %.0fm / ideal %.0fm%s", pt.DayIndex, shortDate, bar, rem, pt.IdealMinutes, extra)
				lines = append(lines, truncateText(row, innerW))
			}
		}
		return lines
	}

	if len(m.reportBudgets) > 0 {
		for _, b := range m.reportBudgets {
			fillStyle := m.styles.Code
			tag := ""
			if b.OverBudget {
				fillStyle = m.styles.StatusOverEst
				tag = m.styles.StatusOverEst.Render(" [excedido]")
			}
			bar := m.renderProgressBar(b.PercentUsed, barW, fillStyle, m.styles.Muted)
			row := fmt.Sprintf("  %s  %s %3.0f%%  %s / %s%s", b.ScopeLabel, bar, b.PercentUsed, formatHMS(b.Tracked), formatEstimate(b.TargetMinutes), tag)
			lines = append(lines, truncateText(row, innerW))
		}
		return lines
	}

	lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin presupuestos configurados. Pulsa 'b' (o Ctrl+K → Presupuestos) para crear uno.", innerW)))
	return lines
}

func reportBarWidth(innerW int) int {
	switch {
	case innerW >= 80:
		return 16
	case innerW >= 56:
		return 12
	default:
		return 8
	}
}

func durationGoalPercent(tracked time.Duration, goalMinutes int) float64 {
	if goalMinutes <= 0 {
		return 0
	}
	return (tracked.Seconds() / (time.Duration(goalMinutes) * time.Minute).Seconds()) * 100.0
}

func (m Model) renderGoalProgressRow(label string, tracked time.Duration, goalMinutes int, pct float64, barW int) string {
	fillStyle := m.styles.Code
	doneMark := ""
	if pct >= 100 {
		fillStyle = m.styles.StatusDone
		doneMark = m.styles.StatusDone.Render(" ✓")
	}
	bar := m.renderProgressBar(pct, barW, fillStyle, m.styles.Muted)
	return fmt.Sprintf("  %s  %s %3.0f%%  %s / %s%s", label, bar, pct, formatHMS(tracked), formatEstimate(goalMinutes), doneMark)
}

func (m Model) renderProgressBar(pct float64, width int, fillStyle, emptyStyle lipgloss.Style) string {
	if width < 4 {
		width = 4
	}
	clamped := pct
	if clamped < 0 {
		clamped = 0
	}
	if clamped > 100 {
		clamped = 100
	}
	filled := int(math.Round((clamped / 100.0) * float64(width)))
	if filled < 0 {
		filled = 0
	}
	if filled > width {
		filled = width
	}
	empty := width - filled
	return "[" + fillStyle.Render(strings.Repeat("█", filled)) + emptyStyle.Render(strings.Repeat("░", empty)) + "]"
}

func (m *Model) startReportExportForm(period string, scoped bool) {
	m.mode = modeReportExport
	m.reportExportFieldIdx = 0
	if period == "" {
		period = m.reportPeriod
	}
	if period == "" {
		period = service.PeriodToday
	}
	m.reportExportPeriod = period
	if m.reportExportFormat == "" {
		m.reportExportFormat = service.FormatMarkdown
	}
	m.reportExportOnlyScoped = scoped
	m.reportExportPathInput.SetValue(defaultReportExportPath(m.reportExportPeriod, m.reportExportFormat))
	m.reportExportPathInput.CursorEnd()
	m.focusReportExportField(2)
}

func defaultReportExportPath(period string, format service.TransferFormat) string {
	if period == "" {
		period = service.PeriodToday
	}
	ext := "md"
	if format == service.FormatJSON {
		ext = "json"
	}
	return fmt.Sprintf("t3-reporte-%s.%s", period, ext)
}

func (m *Model) focusReportExportField(idx int) {
	m.reportExportFieldIdx = idx
	if idx == 2 {
		m.reportExportPathInput.Focus()
	} else {
		m.reportExportPathInput.Blur()
	}
}

func (m Model) updateReportExportMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 4
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusReportExportField(-1)
		m.syncWidgets()
		return m, nil
	case tea.KeyTab, tea.KeyDown:
		m.focusReportExportField((m.reportExportFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil
	case tea.KeyShiftTab, tea.KeyUp:
		m.focusReportExportField((m.reportExportFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyRight, tea.KeySpace:
		step := 1
		if msg.Type == tea.KeyLeft {
			step = -1
		}
		switch m.reportExportFieldIdx {
		case 0:
			prevDefault := defaultReportExportPath(m.reportExportPeriod, m.reportExportFormat)
			m.reportExportPeriod = stepReportPeriod(m.reportExportPeriod, step)
			curPath := strings.TrimSpace(m.reportExportPathInput.Value())
			if curPath == "" || curPath == prevDefault {
				m.reportExportPathInput.SetValue(defaultReportExportPath(m.reportExportPeriod, m.reportExportFormat))
				m.reportExportPathInput.CursorEnd()
			}
			m.syncWidgets()
			return m, nil
		case 1:
			prevDefault := defaultReportExportPath(m.reportExportPeriod, m.reportExportFormat)
			if m.reportExportFormat == service.FormatMarkdown {
				m.reportExportFormat = service.FormatJSON
			} else {
				m.reportExportFormat = service.FormatMarkdown
			}
			curPath := strings.TrimSpace(m.reportExportPathInput.Value())
			if curPath == "" || curPath == prevDefault {
				m.reportExportPathInput.SetValue(defaultReportExportPath(m.reportExportPeriod, m.reportExportFormat))
				m.reportExportPathInput.CursorEnd()
			}
			m.syncWidgets()
			return m, nil
		case 3:
			m.reportExportOnlyScoped = !m.reportExportOnlyScoped
			m.syncWidgets()
			return m, nil
		}
	case tea.KeyEnter:
		outPath := strings.TrimSpace(m.reportExportPathInput.Value())
		if outPath == "" {
			m.setFeedback("Indicá una ruta de destino", true)
			m.syncWidgets()
			return m, nil
		}
		period := m.reportExportPeriod
		format := m.reportExportFormat
		onlyScoped := m.reportExportOnlyScoped
		m.mode = modeNormal
		m.focusReportExportField(-1)
		m.syncWidgets()
		return m, m.exportWorkReportCmd(period, format, outPath, onlyScoped)
	}

	if m.reportExportFieldIdx == 2 {
		var cmd tea.Cmd
		m.reportExportPathInput, cmd = m.reportExportPathInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) renderReportExportForm(innerW int) string {
	field := func(idx int, label, val string) string {
		prefix := "  "
		if m.reportExportFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%s: %s", prefix, label, val), innerW)
	}
	periodLabel := m.reportExportPeriod
	switch periodLabel {
	case service.PeriodToday:
		periodLabel = "today (Hoy)"
	case service.PeriodYesterday:
		periodLabel = "yesterday (Ayer)"
	case service.PeriodWeek:
		periodLabel = "week (Semana)"
	}
	scopeLabel := "Todo (proyectos y ciclos)"
	if m.reportExportOnlyScoped {
		parts := []string{}
		if m.selectedProjectKey != "" {
			parts = append(parts, "proyecto "+m.selectedProjectKey)
		}
		if m.filterActiveCycle && m.activeCycle != nil {
			parts = append(parts, "ciclo "+m.activeCycle.Name)
		}
		if len(parts) > 0 {
			scopeLabel = "Contexto actual (" + strings.Join(parts, ", ") + ")"
		} else {
			scopeLabel = "Contexto actual (sin filtro)"
		}
	}
	lines := []string{
		m.styles.ModalTitle.Render("Exportar reporte de trabajo"),
		field(0, "Período", periodLabel+"  (←/→)"),
		field(1, "Formato", string(m.reportExportFormat)+"  (←/→ md|json)"),
		field(2, "Archivo", m.reportExportPathInput.View()),
		field(3, "Alcance", scopeLabel+"  (←/→)"),
		m.styles.ModalHint.Render(truncateText("Incluye completadas, pendientes, tiempos y presupuestos · Tab/↑↓ mover · Enter exportar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) exportWorkReportCmd(period string, format service.TransferFormat, outPath string, onlyScoped bool) tea.Cmd {
	input := service.ReportInput{
		Period:   period,
		Location: m.location,
	}
	if onlyScoped {
		input.ProjectKey = m.selectedProjectKey
		if m.filterActiveCycle && m.activeCycle != nil {
			id := m.activeCycle.ID
			input.CycleID = &id
		}
	}
	deps := service.WorkReportDeps{
		Report:   m.reportSvc,
		Tasks:    m.taskSvc,
		Timers:   m.timerSvc,
		Projects: m.projectSvc,
		Cycles:   m.cycleSvc,
		Budget:   m.budgetSvc,
		Now:      m.clock,
	}
	return func() tea.Msg {
		wr, err := service.BuildWorkReport(m.ctx, deps, input)
		if err != nil {
			return transferDoneMsg{err: err}
		}
		payload, err := service.EncodeWorkReport(wr, format)
		if err != nil {
			return transferDoneMsg{err: err}
		}
		if parent := filepath.Dir(outPath); parent != "" && parent != "." {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return transferDoneMsg{err: fmt.Errorf("create report export directory: %w", err)}
			}
		}
		if err := os.WriteFile(outPath, payload, 0o644); err != nil {
			return transferDoneMsg{err: fmt.Errorf("write report export file: %w", err)}
		}
		return transferDoneMsg{
			feedback: fmt.Sprintf(
				"Reporte exportado (%s, %d comp., %d pend., %d presup.) → %s",
				format,
				len(wr.Report.CompletedTasks),
				len(wr.PendingTasks),
				len(wr.Budgets),
				outPath,
			),
		}
	}
}

func (m *Model) startExportForm() {
	m.mode = modeExport
	m.exportFieldIdx = 0
	if m.exportFormat == "" {
		m.exportFormat = service.FormatJSON
	}
	if strings.TrimSpace(m.exportPathInput.Value()) == "" {
		m.exportPathInput.SetValue(defaultExportPath(m.exportFormat))
	}
	m.exportPathInput.CursorEnd()
	m.focusExportField(0)
}

func defaultExportPath(format service.TransferFormat) string {
	if format == service.FormatMarkdown {
		return "t3-export.md"
	}
	return "t3-export.json"
}

func (m *Model) focusExportField(idx int) {
	m.exportFieldIdx = idx
	if idx == 1 {
		m.exportPathInput.Focus()
	} else {
		m.exportPathInput.Blur()
	}
}

func (m Model) updateExportMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusExportField(-1)
		m.syncWidgets()
		return m, nil
	case tea.KeyTab, tea.KeyDown:
		m.focusExportField((m.exportFieldIdx + 1) % 3)
		m.syncWidgets()
		return m, nil
	case tea.KeyShiftTab, tea.KeyUp:
		m.focusExportField((m.exportFieldIdx + 2) % 3)
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyRight, tea.KeySpace:
		switch m.exportFieldIdx {
		case 0:
			prevDefault := defaultExportPath(m.exportFormat)
			if m.exportFormat == service.FormatJSON {
				m.exportFormat = service.FormatMarkdown
			} else {
				m.exportFormat = service.FormatJSON
			}
			curPath := strings.TrimSpace(m.exportPathInput.Value())
			if curPath == "" || curPath == prevDefault {
				m.exportPathInput.SetValue(defaultExportPath(m.exportFormat))
				m.exportPathInput.CursorEnd()
			}
			m.syncWidgets()
			return m, nil
		case 2:
			m.exportOnlyFiltered = !m.exportOnlyFiltered
			m.syncWidgets()
			return m, nil
		}
	case tea.KeyEnter:
		outPath := strings.TrimSpace(m.exportPathInput.Value())
		if outPath == "" {
			m.setFeedback("Indicá una ruta de destino", true)
			m.syncWidgets()
			return m, nil
		}
		format := m.exportFormat
		onlyFiltered := m.exportOnlyFiltered
		m.mode = modeNormal
		m.focusExportField(-1)
		m.syncWidgets()
		return m, m.exportTasksCmd(format, outPath, onlyFiltered)
	}

	if m.exportFieldIdx == 1 {
		var cmd tea.Cmd
		m.exportPathInput, cmd = m.exportPathInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) renderExportForm(innerW int) string {
	field := func(idx int, label, val string) string {
		prefix := "  "
		if m.exportFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%s: %s", prefix, label, val), innerW)
	}
	scopeLabel := "Todas las tareas"
	if m.exportOnlyFiltered {
		scopeLabel = "Contexto actual (proyecto/ciclo)"
	}
	lines := []string{
		m.styles.ModalTitle.Render("Exportar tareas"),
		field(0, "Formato", string(m.exportFormat)+"  (←/→ cambiar)"),
		field(1, "Archivo", m.exportPathInput.View()),
		field(2, "Alcance", scopeLabel+"  (←/→)"),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · Enter exportar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) exportTasksCmd(format service.TransferFormat, outPath string, onlyFiltered bool) tea.Cmd {
	input := service.ExportInput{Format: format}
	if onlyFiltered {
		input.ProjectKey = m.selectedProjectKey
		if m.filterActiveCycle && m.activeCycle != nil {
			id := m.activeCycle.ID
			input.CycleID = &id
		}
		if m.filterMode == FilterBacklog {
			st := domain.StatusBacklog
			input.Status = &st
		}
	}
	return func() tea.Msg {
		if m.transferSvc == nil {
			return transferDoneMsg{err: fmt.Errorf("transfer service not configured")}
		}
		bundle, payload, err := m.transferSvc.Export(m.ctx, input)
		if err != nil {
			return transferDoneMsg{err: err}
		}
		if parent := filepath.Dir(outPath); parent != "" && parent != "." {
			if err := os.MkdirAll(parent, 0o755); err != nil {
				return transferDoneMsg{err: fmt.Errorf("create export directory: %w", err)}
			}
		}
		if err := os.WriteFile(outPath, payload, 0o644); err != nil {
			return transferDoneMsg{err: fmt.Errorf("write export file: %w", err)}
		}
		return transferDoneMsg{
			feedback: fmt.Sprintf("Exportadas %d tareas (%s) → %s", len(bundle.Tasks), format, outPath),
		}
	}
}

func (m *Model) startImportForm() {
	m.mode = modeImport
	m.importFieldIdx = 0
	if m.importConflict == "" {
		m.importConflict = service.ConflictSkip
	}
	m.importPathInput.CursorEnd()
	m.focusImportField(0)
}

func (m *Model) focusImportField(idx int) {
	m.importFieldIdx = idx
	if idx == 0 {
		m.importPathInput.Focus()
	} else {
		m.importPathInput.Blur()
	}
}

func stepConflictStrategy(cur service.ConflictStrategy, step int) service.ConflictStrategy {
	all := []service.ConflictStrategy{service.ConflictSkip, service.ConflictUpdate, service.ConflictNew}
	idx := 0
	for i, s := range all {
		if s == cur {
			idx = i
			break
		}
	}
	next := (idx + step + len(all)) % len(all)
	return all[next]
}

func (m Model) updateImportMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusImportField(-1)
		m.syncWidgets()
		return m, nil
	case tea.KeyTab, tea.KeyDown:
		m.focusImportField((m.importFieldIdx + 1) % 2)
		m.syncWidgets()
		return m, nil
	case tea.KeyShiftTab, tea.KeyUp:
		m.focusImportField((m.importFieldIdx + 1) % 2)
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft:
		if m.importFieldIdx == 1 {
			m.importConflict = stepConflictStrategy(m.importConflict, -1)
			m.syncWidgets()
			return m, nil
		}
	case tea.KeyRight, tea.KeySpace:
		if m.importFieldIdx == 1 {
			m.importConflict = stepConflictStrategy(m.importConflict, 1)
			m.syncWidgets()
			return m, nil
		}
	case tea.KeyEnter:
		srcPath := strings.TrimSpace(m.importPathInput.Value())
		if srcPath == "" {
			m.setFeedback("Indicá la ruta del archivo a importar", true)
			m.syncWidgets()
			return m, nil
		}
		strategy := m.importConflict
		m.mode = modeNormal
		m.focusImportField(-1)
		m.syncWidgets()
		return m, m.importTasksCmd(srcPath, strategy)
	}

	if m.importFieldIdx == 0 {
		var cmd tea.Cmd
		m.importPathInput, cmd = m.importPathInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) renderImportForm(innerW int) string {
	field := func(idx int, label, val string) string {
		prefix := "  "
		if m.importFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%s: %s", prefix, label, val), innerW)
	}
	lines := []string{
		m.styles.ModalTitle.Render("Importar tareas (JSON / Markdown)"),
		field(0, "Archivo   ", m.importPathInput.View()),
		field(1, "Conflictos", string(m.importConflict)+"  (←/→ skip|update|new)"),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · Enter importar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) importTasksCmd(srcPath string, strategy service.ConflictStrategy) tea.Cmd {
	defaultProj := m.selectedProjectKey
	return func() tea.Msg {
		if m.transferSvc == nil {
			return transferDoneMsg{err: fmt.Errorf("transfer service not configured")}
		}
		data, err := os.ReadFile(srcPath)
		if err != nil {
			return transferDoneMsg{err: fmt.Errorf("read import file %q: %w", srcPath, err)}
		}
		format := detectTransferFormat(srcPath, data)
		out, err := m.transferSvc.Import(m.ctx, service.ImportInput{
			Format:            format,
			Data:              data,
			DefaultProjectKey: defaultProj,
			OnConflict:        strategy,
		})
		if err != nil {
			return transferDoneMsg{err: err}
		}
		return transferDoneMsg{
			reload: true,
			feedback: fmt.Sprintf(
				"Importado (%s): +%d tareas, %d act., %d omit., +%d logs",
				out.Format,
				out.TasksCreated,
				out.TasksUpdated,
				out.TasksSkipped,
				out.TimeEntriesCreated,
			),
		}
	}
}

func detectTransferFormat(srcPath string, data []byte) service.TransferFormat {
	switch strings.ToLower(filepath.Ext(strings.TrimSpace(srcPath))) {
	case ".md", ".markdown":
		return service.FormatMarkdown
	case ".json":
		return service.FormatJSON
	}
	trimmed := bytes.TrimSpace(data)
	if len(trimmed) > 0 && (trimmed[0] == '{' || trimmed[0] == '[') {
		return service.FormatJSON
	}
	return service.FormatMarkdown
}
