package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type relationDoneMsg struct {
	feedback string
	err      error
}

func (m Model) relationSubjectTask() (domain.Task, bool) {
	if m.detailOpen {
		if t, ok := m.DetailTask(); ok {
			return t, true
		}
	}
	return m.SelectedTask()
}

func (m *Model) startRelationForm(remove bool) tea.Cmd {
	if m.relationSvc == nil {
		m.setFeedback("Relaciones no disponibles en este modo", true)
		return nil
	}
	if _, ok := m.relationSubjectTask(); !ok {
		m.setFeedback("No hay tarea seleccionada", true)
		return nil
	}
	m.mode = modeRelation
	m.relationRemove = remove
	m.relationKindIdx = 0
	m.relationTargetInput.SetValue("")
	m.focusRelationField(1)
	return nil
}

func (m *Model) focusRelationField(idx int) {
	m.relationFieldIdx = idx
	m.relationTargetInput.Blur()
	if idx == 1 {
		m.relationTargetInput.Focus()
	}
}

func relationKindByIdx(idx int) domain.RelationKind {
	if idx == 1 {
		return domain.RelationRelated
	}
	return domain.RelationBlockedBy
}

func (m Model) updateRelationMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusRelationField(-1)
		m.syncWidgets()
		return m, nil
	case tea.KeyTab, tea.KeyDown, tea.KeyShiftTab, tea.KeyUp:
		m.focusRelationField((m.relationFieldIdx + 1) % 2)
		m.syncWidgets()
		return m, nil
	case tea.KeyLeft, tea.KeyRight, tea.KeySpace:
		if m.relationFieldIdx == 0 {
			m.relationKindIdx = (m.relationKindIdx + 1) % 2
			m.syncWidgets()
			return m, nil
		}
	case tea.KeyEnter:
		sel, ok := m.relationSubjectTask()
		target := strings.TrimSpace(m.relationTargetInput.Value())
		if !ok || target == "" {
			m.setFeedback("Indicá el código de la tarea destino (ej. T3-12)", true)
			m.syncWidgets()
			return m, nil
		}
		kind := relationKindByIdx(m.relationKindIdx)
		remove := m.relationRemove
		m.mode = modeNormal
		m.focusRelationField(-1)
		m.syncWidgets()
		return m, m.relationCmd(sel.Code, kind, target, remove)
	}
	if m.relationFieldIdx == 1 {
		var cmd tea.Cmd
		m.relationTargetInput, cmd = m.relationTargetInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) relationCmd(code string, kind domain.RelationKind, target string, remove bool) tea.Cmd {
	return func() tea.Msg {
		if m.relationSvc == nil {
			return relationDoneMsg{err: fmt.Errorf("relation service not configured")}
		}
		if remove {
			if err := m.relationSvc.Remove(m.ctx, code, string(kind), target); err != nil {
				return relationDoneMsg{err: err}
			}
			return relationDoneMsg{feedback: fmt.Sprintf("Relación eliminada: %s %s %s", code, kind, strings.ToUpper(target))}
		}
		item, err := m.relationSvc.Add(m.ctx, code, string(kind), target)
		if err != nil {
			return relationDoneMsg{err: err}
		}
		return relationDoneMsg{feedback: fmt.Sprintf("Relación creada: %s %s %s", item.SourceCode, item.Kind, item.TargetCode)}
	}
}

func (m Model) renderRelationForm(innerW int) string {
	title := "Agregar relación"
	if m.relationRemove {
		title = "Quitar relación"
	}
	src := ""
	if sel, ok := m.relationSubjectTask(); ok {
		src = sel.Code
	}
	field := func(idx int, label, value string) string {
		prefix := "  "
		if m.relationFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-9s %s", prefix, label, value), innerW)
	}
	kind := fmt.Sprintf("%s  (←/→: blocked_by | related)", relationKindByIdx(m.relationKindIdx))
	return strings.Join([]string{
		m.styles.ModalTitle.Render(truncateText(title+" · "+src, innerW)),
		field(0, "Tipo", kind),
		field(1, "Destino", m.relationTargetInput.View()),
		m.styles.ModalHint.Render(truncateText("blocked_by: la tarea actual queda bloqueada por el destino · Tab mover · Enter guardar · Esc cancelar", innerW)),
	}, "\n")
}

// relationBadge returns a compact list indicator for a task's relations.
func relationBadge(sum service.TaskRelationSummary) string {
	var parts []string
	if sum.OpenBlockedBy > 0 {
		parts = append(parts, fmt.Sprintf("⛔%d", sum.OpenBlockedBy))
	}
	if sum.Blocks > 0 {
		parts = append(parts, fmt.Sprintf("⇢%d", sum.Blocks))
	}
	if sum.Related > 0 {
		parts = append(parts, fmt.Sprintf("~%d", sum.Related))
	}
	if len(parts) == 0 {
		return ""
	}
	return " " + strings.Join(parts, " ")
}

func (m Model) renderDetailRelations(innerW int) []string {
	if len(m.detailRelations) == 0 {
		return nil
	}
	lines := []string{m.styles.SectionTitle.Render(fmt.Sprintf("Relaciones (%d)", len(m.detailRelations)))}
	for _, r := range m.detailRelations {
		label := map[string]string{"blocked_by": "bloqueada por", "blocks": "bloquea a", "related": "relacionada"}[r.Direction]
		row := truncateText(fmt.Sprintf("  %s %s [%s] %s", label, r.OtherCode, r.OtherStatus, r.OtherTitle), innerW)
		if r.IsBlocking {
			lines = append(lines, m.styles.StatusCanceled.Render(row))
		} else {
			lines = append(lines, m.styles.Muted.Render(row))
		}
	}
	return lines
}
