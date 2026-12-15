package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/tui-task-traker/internal/service"
)

type agendaLoadedMsg struct {
	agenda   *service.DailyAgenda
	date     string
	feedback string
	err      error
}

type agendaRow struct {
	section string // "overdue", "planned", "unscheduled"
	item    service.AgendaTaskItem
}

func (m Model) loadAgendaCmd(dateRaw, feedback string) tea.Cmd {
	if strings.TrimSpace(dateRaw) == "" {
		dateRaw = "today"
	}
	projectKey := m.selectedProjectKey
	var cycleID *int64
	if m.filterActiveCycle && m.activeCycle != nil {
		id := m.activeCycle.ID
		cycleID = &id
	}
	loc := m.location
	return func() tea.Msg {
		if m.agendaSvc == nil {
			return agendaLoadedMsg{err: fmt.Errorf("agenda service not configured")}
		}
		ag, err := m.agendaSvc.BuildAgenda(m.ctx, service.AgendaInput{
			Date:       dateRaw,
			ProjectKey: projectKey,
			CycleID:    cycleID,
			Location:   loc,
		})
		if err != nil {
			return agendaLoadedMsg{err: err}
		}
		return agendaLoadedMsg{agenda: &ag, date: dateRaw, feedback: feedback}
	}
}

func (m *Model) openAgenda(dateRaw string) tea.Cmd {
	if strings.TrimSpace(dateRaw) == "" {
		dateRaw = m.agendaDate
	}
	if strings.TrimSpace(dateRaw) == "" {
		dateRaw = "today"
	}
	m.agendaOpen = true
	m.agendaDate = dateRaw
	m.agendaCursor = 0
	m.agendaViewport.GotoTop()
	m.syncAgendaViewport()
	return m.loadAgendaCmd(dateRaw, "")
}

func (m Model) agendaSelectableRows() []agendaRow {
	if m.agendaData == nil {
		return nil
	}
	rows := make([]agendaRow, 0, len(m.agendaData.OverdueTasks)+len(m.agendaData.PlannedTasks)+len(m.agendaData.UnscheduledTasks))
	for _, it := range m.agendaData.OverdueTasks {
		rows = append(rows, agendaRow{section: "overdue", item: it})
	}
	for _, it := range m.agendaData.PlannedTasks {
		rows = append(rows, agendaRow{section: "planned", item: it})
	}
	for _, it := range m.agendaData.UnscheduledTasks {
		rows = append(rows, agendaRow{section: "unscheduled", item: it})
	}
	return rows
}

func (m *Model) syncAgendaViewport() {
	boxW := maxInt(m.effectiveWidth()-2, 24)
	innerW := maxInt(boxW-2, 20)
	m.agendaViewport.Width = innerW
	m.agendaViewport.Height = m.viewportBodyHeight()
	content, focusLine := m.renderAgendaContent(innerW)
	m.agendaViewport.SetContent(content)
	if focusLine >= 0 {
		if focusLine < m.agendaViewport.YOffset {
			m.agendaViewport.SetYOffset(focusLine)
		} else if focusLine >= m.agendaViewport.YOffset+m.agendaViewport.Height {
			m.agendaViewport.SetYOffset(focusLine - m.agendaViewport.Height + 1)
		}
	}
}

func (m Model) planTasksCmd(refs []string, target, agendaDate string) tea.Cmd {
	return func() tea.Msg {
		if m.agendaSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("agenda service not configured")}
		}
		updated, err := m.agendaSvc.PlanTasks(m.ctx, refs, target)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		label := target
		switch target {
		case "today":
			label = "Hoy"
		case "tomorrow":
			label = "Mañana"
		case "none":
			label = "sin fecha"
		}
		feedback := fmt.Sprintf("%d tarea(s) planificada(s) → %s", len(updated), label)
		if len(updated) == 1 {
			feedback = fmt.Sprintf("%s → %s", updated[0].Code, label)
		}
		if agendaDate != "" {
			ag, err := m.agendaSvc.BuildAgenda(m.ctx, service.AgendaInput{
				Date:       agendaDate,
				ProjectKey: m.selectedProjectKey,
				Location:   m.location,
			})
			if err == nil {
				return agendaLoadedMsg{agenda: &ag, date: agendaDate, feedback: feedback}
			}
		}
		var selectID int64
		if len(updated) == 1 {
			selectID = updated[0].ID
		}
		return m.loadDataCmd(selectID, feedback)()
	}
}

func (m Model) updateAgendaMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case key.Matches(msg, m.keys.Quit):
		return m, tea.Quit
	case key.Matches(msg, m.keys.Help):
		m.showFullHelp = !m.showFullHelp
		m.help.ShowAll = m.showFullHelp
		m.syncAgendaViewport()
		return m, nil
	case key.Matches(msg, m.keys.Clear), key.Matches(msg, m.keys.Agenda):
		m.agendaOpen = false
		m.agendaData = nil
		m.syncWidgets()
		return m, m.loadDataCmd(0, "")
	case key.Matches(msg, m.keys.Down):
		rows := m.agendaSelectableRows()
		if len(rows) > 0 && m.agendaCursor < len(rows)-1 {
			m.agendaCursor++
			m.syncAgendaViewport()
		} else {
			m.agendaViewport.LineDown(1)
		}
		return m, nil
	case key.Matches(msg, m.keys.Up):
		rows := m.agendaSelectableRows()
		if len(rows) > 0 && m.agendaCursor > 0 {
			m.agendaCursor--
			m.syncAgendaViewport()
		} else {
			m.agendaViewport.LineUp(1)
		}
		return m, nil
	case key.Matches(msg, m.keys.PageDown):
		m.agendaViewport.HalfViewDown()
		return m, nil
	case key.Matches(msg, m.keys.PageUp):
		m.agendaViewport.HalfViewUp()
		return m, nil
	case key.Matches(msg, m.keys.Top):
		m.agendaCursor = 0
		m.agendaViewport.GotoTop()
		m.syncAgendaViewport()
		return m, nil
	case key.Matches(msg, m.keys.Bottom):
		rows := m.agendaSelectableRows()
		if len(rows) > 0 {
			m.agendaCursor = len(rows) - 1
		}
		m.agendaViewport.GotoBottom()
		m.syncAgendaViewport()
		return m, nil
	}

	switch msg.String() {
	case "1":
		return m, m.openAgenda("today")
	case "2":
		return m, m.openAgenda("tomorrow")
	case "3":
		return m, m.openAgenda("yesterday")
	case "left":
		return m, m.openAgenda(stepAgendaDate(m.agendaDate, -1))
	case "right", "tab":
		return m, m.openAgenda(stepAgendaDate(m.agendaDate, 1))
	}

	rows := m.agendaSelectableRows()
	if len(rows) == 0 {
		return m, nil
	}
	if m.agendaCursor < 0 {
		m.agendaCursor = 0
	}
	if m.agendaCursor >= len(rows) {
		m.agendaCursor = len(rows) - 1
	}
	selected := rows[m.agendaCursor].item.Task

	switch msg.String() {
	case "h":
		return m, m.planTasksCmd([]string{selected.Code}, "today", m.agendaDate)
	case "m":
		return m, m.planTasksCmd([]string{selected.Code}, "tomorrow", m.agendaDate)
	case "u":
		return m, m.planTasksCmd([]string{selected.Code}, "none", m.agendaDate)
	case "t", " ":
		m.agendaOpen = false
		return m, m.toggleTimerCmd(selected)
	case "d":
		m.agendaOpen = false
		return m, m.markDoneCmd(selected)
	case "enter":
		m.agendaOpen = false
		m.agendaData = nil
		return m, m.openDetail(selected)
	}
	return m, nil
}

func stepAgendaDate(cur string, step int) string {
	dates := []string{"today", "tomorrow", "yesterday"}
	idx := 0
	for i, d := range dates {
		if d == cur {
			idx = i
			break
		}
	}
	return dates[(idx+step+len(dates))%len(dates)]
}

func (m Model) renderAgendaView(w int) string {
	boxW := maxInt(w-2, 24)
	innerW := maxInt(boxW-2, 20)

	hint := "1 Hoy · 2 Mañana · 3 Ayer · ↑↓ sel · h hoy · m mañana · u quitar · t timer · Enter detalle · Esc volver"
	if m.agendaViewport.TotalLineCount() > m.agendaViewport.VisibleLineCount() {
		hint = fmt.Sprintf("%3.0f%% · %s", m.agendaViewport.ScrollPercent()*100, hint)
	}

	body := m.agendaViewport.View() + "\n" +
		m.styles.Divider.Render(strings.Repeat("─", innerW)) + "\n" +
		m.styles.ModalHint.Render(truncateText(hint, innerW))

	return m.styles.DetailBox.BorderForeground(m.styles.ModalTitle.GetForeground()).Width(boxW).Render(body)
}

func (m Model) renderAgendaContent(innerW int) (string, int) {
	var lines []string
	focusLine := -1

	dayTab := func(keyLabel, dateKey, title string) string {
		label := fmt.Sprintf("[%s] %s", keyLabel, title)
		if m.agendaDate == dateKey {
			return m.styles.TabActive.Render(label)
		}
		return m.styles.TabInactive.Render(label)
	}
	lines = append(lines, strings.Join([]string{
		dayTab("1", "today", "Hoy"),
		dayTab("2", "tomorrow", "Mañana"),
		dayTab("3", "yesterday", "Ayer"),
	}, " "))

	if m.agendaData == nil {
		lines = append(lines, m.styles.EmptyState.Render("Cargando agenda diaria..."))
		return strings.Join(lines, "\n"), -1
	}

	ag := m.agendaData
	lines = append(lines, m.styles.SectionTitle.Render(truncateText(fmt.Sprintf("Agenda diaria: %s", ag.Date.Format(time.DateOnly)), innerW)))
	lines = append(lines, truncateText(
		fmt.Sprintf(
			"Planificado: %s  ·  Trabajado: %s  ·  Vencidas: %d (%s)  ·  Completadas: %d",
			formatEstimate(ag.PlannedMinutes),
			formatHMS(ag.TrackedOnDay),
			len(ag.OverdueTasks),
			formatEstimate(ag.OverdueMinutes),
			len(ag.CompletedTasks),
		),
		innerW,
	))

	rowIdx := 0
	renderGroup := func(title string, emptyMsg string, items []service.AgendaTaskItem, highlightOverdue bool) {
		lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
		lines = append(lines, m.styles.SectionTitle.Render(fmt.Sprintf("%s (%d)", title, len(items))))
		if len(items) == 0 {
			lines = append(lines, m.styles.EmptyState.Render(truncateText(emptyMsg, innerW)))
			return
		}
		for _, it := range items {
			isSel := rowIdx == m.agendaCursor
			prefix := "  "
			if isSel {
				prefix = "▶ "
				focusLine = len(lines)
			}
			recurTag := ""
			if it.Task.Recurrence != "" {
				recurTag = " ↻" + it.Task.Recurrence
			}
			row := fmt.Sprintf(
				"%s%s  [%s/%s]  est:%s  día:%s%s  %s",
				prefix,
				it.Task.Code,
				it.Task.Status,
				it.Task.Priority.String(),
				formatEstimate(it.Task.EstimateMinutes),
				formatHMS(it.TrackedOnDay),
				recurTag,
				it.Task.Title,
			)
			row = truncateText(row, innerW)
			switch {
			case isSel:
				lines = append(lines, m.styles.RowSelected.Width(innerW).Render(row))
			case highlightOverdue:
				lines = append(lines, m.styles.StatusCanceled.Render(row))
			default:
				lines = append(lines, m.styles.RowNormal.Render(row))
			}
			rowIdx++
		}
	}

	if ag.IsToday || len(ag.OverdueTasks) > 0 {
		renderGroup("Vencidas", "Sin tareas vencidas.", ag.OverdueTasks, true)
	}
	renderGroup("Planificadas para "+ag.Date.Format("02/01"), "Sin tareas planificadas para este día (pulsa 'h' sobre una tarea para moverla a Hoy).", ag.PlannedTasks, false)

	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
	lines = append(lines, m.styles.SectionTitle.Render(fmt.Sprintf("Timeline del día (%d bloques)", len(ag.Timeline))))
	if len(ag.Timeline) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin bloques de tiempo registrados en esta fecha.", innerW)))
	} else {
		for _, b := range ag.Timeline {
			note := ""
			if strings.TrimSpace(b.Note) != "" {
				note = " — " + b.Note
			}
			activeSuffix := ""
			if b.Active {
				activeSuffix = " ● en curso"
			}
			row := fmt.Sprintf(
				"  %s–%s  [%s]  %s  %s%s%s",
				b.StartLocal.Format("15:04"),
				b.EndLocal.Format("15:04"),
				formatHMS(b.Duration),
				b.TaskCode,
				b.TaskTitle,
				activeSuffix,
				note,
			)
			row = truncateText(row, innerW)
			if b.Active {
				lines = append(lines, m.styles.RowActiveTimer.Render(row))
			} else {
				lines = append(lines, row)
			}
		}
	}

	renderGroup("Sin fecha (disponibles para planificar)", "Todas las tareas abiertas ya tienen fecha.", ag.UnscheduledTasks, false)

	if len(ag.CompletedTasks) > 0 {
		lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", innerW)))
		lines = append(lines, m.styles.SectionTitle.Render(fmt.Sprintf("Completadas (%d)", len(ag.CompletedTasks))))
		for _, t := range ag.CompletedTasks {
			lines = append(lines, m.styles.Muted.Render(truncateText(fmt.Sprintf("  ✓ %s — %s", t.Code, t.Title), innerW)))
		}
	}

	return strings.Join(lines, "\n"), focusLine
}
