package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/service"
)

type budgetScopeOption struct {
	key             string
	projectKey      string
	cycleID         *int64
	label           string
	existingMinutes int
}

type budgetListLoadedMsg struct {
	budgets []service.BudgetSummary
	err     error
}

type budgetSavedMsg struct {
	feedback        string
	reloadReports   bool
	reportPeriod    string
	err             error
}

func budgetScopeKey(projectKey string, cycleID *int64) string {
	pk := strings.ToUpper(strings.TrimSpace(projectKey))
	var cid int64
	if cycleID != nil {
		cid = *cycleID
	}
	return fmt.Sprintf("%s#%d", pk, cid)
}

func (m Model) buildBudgetScopeOptions() []budgetScopeOption {
	seen := make(map[string]bool)
	var opts []budgetScopeOption
	add := func(projectKey string, cycleID *int64, label string) {
		k := budgetScopeKey(projectKey, cycleID)
		if seen[k] {
			return
		}
		seen[k] = true
		var cidCopy *int64
		if cycleID != nil {
			id := *cycleID
			cidCopy = &id
		}
		opts = append(opts, budgetScopeOption{
			key:        k,
			projectKey: strings.ToUpper(strings.TrimSpace(projectKey)),
			cycleID:    cidCopy,
			label:      label,
		})
	}

	if m.selectedProjectKey != "" && m.filterActiveCycle && m.activeCycle != nil {
		add(m.selectedProjectKey, &m.activeCycle.ID, fmt.Sprintf("Proyecto %s + Ciclo %s", m.selectedProjectKey, m.activeCycle.Name))
	}
	if m.activeCycle != nil {
		add("", &m.activeCycle.ID, fmt.Sprintf("Ciclo activo: %s", m.activeCycle.Name))
	}
	for _, p := range m.projects {
		add(p.Key, nil, fmt.Sprintf("Proyecto: %s (%s)", p.Key, p.Name))
	}
	for _, c := range m.cycles {
		if m.activeCycle != nil && c.ID == m.activeCycle.ID {
			continue
		}
		add("", &c.ID, fmt.Sprintf("Ciclo: %s", c.Name))
	}
	return opts
}

func (m *Model) applyBudgetTargetsToScopes(budgets []service.BudgetSummary) {
	targets := make(map[string]int, len(budgets))
	for _, b := range budgets {
		if !b.HasTarget {
			continue
		}
		var cid *int64
		if b.Cycle != nil {
			id := b.Cycle.ID
			cid = &id
		}
		targets[budgetScopeKey(b.ProjectKey, cid)] = b.TargetMinutes
	}
	for i := range m.budgetScopes {
		m.budgetScopes[i].existingMinutes = targets[m.budgetScopes[i].key]
	}
}

func (m *Model) syncBudgetTargetInput() {
	if len(m.budgetScopes) == 0 || m.budgetScopeIdx < 0 || m.budgetScopeIdx >= len(m.budgetScopes) {
		m.budgetTargetInput.SetValue("")
		return
	}
	mins := m.budgetScopes[m.budgetScopeIdx].existingMinutes
	if mins > 0 {
		m.budgetTargetInput.SetValue(formatEstimate(mins))
	} else {
		m.budgetTargetInput.SetValue("")
	}
	m.budgetTargetInput.CursorEnd()
}

func (m *Model) startBudgetForm(fromReports bool) tea.Cmd {
	if m.budgetSvc == nil {
		m.setFeedback("Servicio de presupuestos no disponible", true)
		return nil
	}
	opts := m.buildBudgetScopeOptions()
	if len(opts) == 0 {
		m.setFeedback("No hay proyectos ni ciclos disponibles para presupuestar", true)
		return nil
	}

	m.mode = modeBudget
	m.budgetReturnToReports = fromReports
	m.budgetScopes = opts
	m.budgetScopeIdx = 0

	// Pre-select current context filter when opening from list/reports.
	var wantCycle *int64
	if m.filterActiveCycle && m.activeCycle != nil {
		id := m.activeCycle.ID
		wantCycle = &id
	}
	if m.selectedProjectKey != "" || wantCycle != nil {
		wantKey := budgetScopeKey(m.selectedProjectKey, wantCycle)
		for i, opt := range m.budgetScopes {
			if opt.key == wantKey {
				m.budgetScopeIdx = i
				break
			}
		}
	}

	if m.reportBudget != nil && m.reportBudget.HasTarget {
		m.applyBudgetTargetsToScopes([]service.BudgetSummary{*m.reportBudget})
	}
	if len(m.reportBudgets) > 0 {
		m.applyBudgetTargetsToScopes(m.reportBudgets)
	}
	m.syncBudgetTargetInput()
	m.budgetTargetDirty = false
	m.focusBudgetField(1)
	return m.loadBudgetListCmd()
}

func (m Model) loadBudgetListCmd() tea.Cmd {
	loc := m.location
	return func() tea.Msg {
		if m.budgetSvc == nil {
			return budgetListLoadedMsg{err: fmt.Errorf("budget service not configured")}
		}
		items, err := m.budgetSvc.List(m.ctx, loc)
		return budgetListLoadedMsg{budgets: items, err: err}
	}
}

func (m *Model) focusBudgetField(idx int) {
	m.budgetFieldIdx = idx
	m.budgetTargetInput.Blur()
	if idx == 1 {
		m.budgetTargetInput.Focus()
	}
}

func (m *Model) stepBudgetScope(delta int) {
	if len(m.budgetScopes) == 0 {
		return
	}
	n := len(m.budgetScopes)
	m.budgetScopeIdx = (m.budgetScopeIdx + delta + n) % n
	m.budgetTargetDirty = false
	m.syncBudgetTargetInput()
}

func (m Model) updateBudgetMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 2
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.budgetReturnToReports = false
		m.focusBudgetField(-1)
		m.syncWidgets()
		return m, nil

	case tea.KeyTab:
		m.focusBudgetField((m.budgetFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyShiftTab:
		m.focusBudgetField((m.budgetFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyUp:
		m.focusBudgetField((m.budgetFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyDown:
		m.focusBudgetField((m.budgetFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyLeft:
		if m.budgetFieldIdx == 0 {
			m.stepBudgetScope(-1)
			m.syncWidgets()
			return m, nil
		}

	case tea.KeyRight:
		if m.budgetFieldIdx == 0 {
			m.stepBudgetScope(1)
			m.syncWidgets()
			return m, nil
		}

	case tea.KeyEnter:
		if len(m.budgetScopes) == 0 {
			m.mode = modeNormal
			m.focusBudgetField(-1)
			return m, nil
		}
		mins, err := parseGoalInput(m.budgetTargetInput.Value())
		if err != nil {
			m.setFeedback("Presupuesto inválido: "+err.Error(), true)
			m.syncWidgets()
			return m, nil
		}
		if m.budgetScopeIdx < 0 || m.budgetScopeIdx >= len(m.budgetScopes) {
			m.budgetScopeIdx = 0
		}
		scope := m.budgetScopes[m.budgetScopeIdx]
		reloadReports := m.reportOpen || m.budgetReturnToReports
		period := m.reportPeriod
		m.mode = modeNormal
		m.budgetReturnToReports = false
		m.focusBudgetField(-1)
		m.syncWidgets()
		return m, m.saveBudgetCmd(scope, mins, reloadReports, period)
	}

	if m.budgetFieldIdx == 0 {
		switch msg.String() {
		case "h":
			m.stepBudgetScope(-1)
			return m, nil
		case "l":
			m.stepBudgetScope(1)
			return m, nil
		}
		return m, nil
	}

	prev := m.budgetTargetInput.Value()
	var cmd tea.Cmd
	m.budgetTargetInput, cmd = m.budgetTargetInput.Update(msg)
	if m.budgetTargetInput.Value() != prev || msg.Type == tea.KeyBackspace || msg.Type == tea.KeyDelete || msg.Type == tea.KeyCtrlU || msg.Type == tea.KeyCtrlW || msg.Type == tea.KeyRunes {
		m.budgetTargetDirty = true
	}
	return m, cmd
}

func (m Model) saveBudgetCmd(scope budgetScopeOption, targetMinutes int, reloadReports bool, period string) tea.Cmd {
	return func() tea.Msg {
		if m.budgetSvc == nil {
			return budgetSavedMsg{err: fmt.Errorf("budget service not configured")}
		}
		_, err := m.budgetSvc.Set(m.ctx, service.SetBudgetInput{
			ProjectKey:    scope.projectKey,
			CycleID:       scope.cycleID,
			TargetMinutes: targetMinutes,
		})
		if err != nil {
			return budgetSavedMsg{err: err}
		}
		feedback := fmt.Sprintf("Presupuesto guardado: %s = %s", scope.label, formatEstimate(targetMinutes))
		if targetMinutes == 0 {
			feedback = fmt.Sprintf("Presupuesto eliminado: %s", scope.label)
		}
		return budgetSavedMsg{
			feedback:      feedback,
			reloadReports: reloadReports,
			reportPeriod:  period,
		}
	}
}

func (m Model) renderBudgetForm(innerW int) string {
	scopeLabel := "(ninguno)"
	existingHint := ""
	if len(m.budgetScopes) > 0 && m.budgetScopeIdx >= 0 && m.budgetScopeIdx < len(m.budgetScopes) {
		opt := m.budgetScopes[m.budgetScopeIdx]
		scopeLabel = fmt.Sprintf("%s (%d/%d)", opt.label, m.budgetScopeIdx+1, len(m.budgetScopes))
		if opt.existingMinutes > 0 {
			existingHint = fmt.Sprintf("  [actual: %s]", formatEstimate(opt.existingMinutes))
		}
	}
	field := func(idx int, label, value string) string {
		prefix := "  "
		if m.budgetFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-10s %s", prefix, label, value), innerW)
	}
	lines := []string{
		m.styles.ModalTitle.Render("Presupuesto de tiempo"),
		field(0, "Ámbito", scopeLabel+existingHint+"  (←/→)"),
		field(1, "Objetivo", m.budgetTargetInput.View()),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · ←/→ cambiar ámbito · 0 o vacío borra · Enter guardar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}
