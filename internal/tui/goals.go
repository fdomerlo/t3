package tui

import (
	"fmt"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/tui-task-traker/internal/service"
)

func (m *Model) startFocusGoalsForm() {
	m.mode = modeFocusGoals
	m.goalFieldIdx = 0
	s := m.focusProgress.Settings
	if s.DailyGoalMinutes > 0 {
		m.goalDailyInput.SetValue(formatEstimate(s.DailyGoalMinutes))
	} else {
		m.goalDailyInput.SetValue("")
	}
	m.goalDailyInput.CursorEnd()

	if s.WeeklyGoalMinutes > 0 {
		m.goalWeeklyInput.SetValue(formatEstimate(s.WeeklyGoalMinutes))
	} else {
		m.goalWeeklyInput.SetValue("")
	}
	m.goalWeeklyInput.CursorEnd()

	if s.BreakEveryMinutes > 0 {
		m.goalBreakInput.SetValue(formatEstimate(s.BreakEveryMinutes))
	} else {
		m.goalBreakInput.SetValue("")
	}
	m.goalBreakInput.CursorEnd()

	m.focusGoalsField(0)
}

func (m *Model) focusGoalsField(idx int) {
	m.goalFieldIdx = idx
	m.goalDailyInput.Blur()
	m.goalWeeklyInput.Blur()
	m.goalBreakInput.Blur()
	switch idx {
	case 0:
		m.goalDailyInput.Focus()
	case 1:
		m.goalWeeklyInput.Focus()
	case 2:
		m.goalBreakInput.Focus()
	}
}

func (m Model) updateFocusGoalsMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 3
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusGoalsField(-1)
		m.syncWidgets()
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		m.focusGoalsField((m.goalFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		m.focusGoalsField((m.goalFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyEnter:
		dailyMins, err := parseGoalInput(m.goalDailyInput.Value())
		if err != nil {
			m.setFeedback("Meta diaria inválida: "+err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		weeklyMins, err := parseGoalInput(m.goalWeeklyInput.Value())
		if err != nil {
			m.setFeedback("Meta semanal inválida: "+err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		breakMins, err := parseGoalInput(m.goalBreakInput.Value())
		if err != nil {
			m.setFeedback("Pausa inválida: "+err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		m.mode = modeNormal
		m.focusGoalsField(-1)
		m.syncWidgets()
		return m, m.saveFocusGoalsCmd(dailyMins, weeklyMins, breakMins)
	}

	var cmd tea.Cmd
	switch m.goalFieldIdx {
	case 0:
		m.goalDailyInput, cmd = m.goalDailyInput.Update(msg)
	case 1:
		m.goalWeeklyInput, cmd = m.goalWeeklyInput.Update(msg)
	case 2:
		m.goalBreakInput, cmd = m.goalBreakInput.Update(msg)
	}
	return m, cmd
}

func parseGoalInput(raw string) (int, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" || norm == "0" || norm == "none" || norm == "off" {
		return 0, nil
	}
	return parseEstimateInput(raw)
}

func (m Model) saveFocusGoalsCmd(dailyMins, weeklyMins, breakMins int) tea.Cmd {
	return func() tea.Msg {
		if m.goalSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("goal service not configured")}
		}
		saved, err := m.goalSvc.SetGoals(m.ctx, service.SetGoalsInput{
			DailyGoalMinutes:  &dailyMins,
			WeeklyGoalMinutes: &weeklyMins,
			BreakEveryMinutes: &breakMins,
		})
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		feedback := fmt.Sprintf(
			"Metas actualizadas: diaria %s · semanal %s · pausa %s",
			goalOrOff(saved.DailyGoalMinutes),
			goalOrOff(saved.WeeklyGoalMinutes),
			goalOrOff(saved.BreakEveryMinutes),
		)
		return m.loadDataCmd(0, feedback)()
	}
}

func goalOrOff(mins int) string {
	if mins <= 0 {
		return "off"
	}
	return formatEstimate(mins)
}

func (m Model) renderFocusGoalsForm(innerW int) string {
	field := func(idx int, label, value string) string {
		prefix := "  "
		if m.goalFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-12s %s", prefix, label, value), innerW)
	}
	lines := []string{
		m.styles.ModalTitle.Render("Metas de foco y pausas"),
		field(0, "Meta diaria", m.goalDailyInput.View()),
		field(1, "Meta semanal", m.goalWeeklyInput.View()),
		field(2, "Pausa cada", m.goalBreakInput.View()),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · 0 o vacío desactiva · Enter guardar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) liveActiveDelta() time.Duration {
	if m.activeTimer.Active && m.activeTimer.Task != nil {
		delta := m.ActiveElapsed() - m.activeTimer.Elapsed
		if delta > 0 {
			return delta
		}
	}
	return 0
}

func (m Model) liveTodayFocusDuration() time.Duration {
	return m.focusProgress.TodayTracked + m.liveActiveDelta()
}

func (m Model) liveWeekFocusDuration() time.Duration {
	return m.focusProgress.WeekTracked + m.liveActiveDelta()
}

func (m *Model) checkBreakReminder() tea.Cmd {
	intervalMins := m.focusProgress.Settings.BreakEveryMinutes
	if !m.activeTimer.Active || m.activeTimer.Task == nil || intervalMins <= 0 {
		m.lastBreakEntryID = 0
		m.nextBreakAt = 0
		return nil
	}

	interval := time.Duration(intervalMins) * time.Minute
	elapsed := m.ActiveElapsed()
	entryID := m.activeTimer.Entry.ID

	if entryID != m.lastBreakEntryID {
		m.lastBreakEntryID = entryID
		if elapsed >= interval {
			m.nextBreakAt = interval
		} else {
			m.nextBreakAt = interval
		}
	}
	if m.nextBreakAt <= 0 {
		m.nextBreakAt = interval
	}

	if elapsed < m.nextBreakAt {
		return nil
	}

	m.nextBreakAt = ((elapsed / interval) + 1) * interval
	msg := fmt.Sprintf("☕ Pausa sugerida (%s continuos en %s) · Esc descartar", formatHMS(elapsed), m.activeTimer.Task.Code)
	m.pomodoroAlert = msg
	return m.alertCmd("t3 Pausa", fmt.Sprintf("Llevas %s continuos en %s. ¡Toma un descanso!", formatEstimate(intervalMins), m.activeTimer.Task.Code))
}
