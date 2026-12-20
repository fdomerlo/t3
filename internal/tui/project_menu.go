package tui

import (
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
)

const projectMenuMaxVisible = 8

type projectMenuItem struct {
	Key         string
	Name        string
	Count       int
	All         bool
	ActiveTimer bool
}

func (m Model) projectMenuItems() []projectMenuItem {
	counts := make(map[int64]int, len(m.projects))
	for _, t := range m.allTasks {
		counts[t.ProjectID]++
	}
	var activeProjectID int64
	if m.activeTimer.Active && m.activeTimer.Task != nil {
		activeProjectID = m.activeTimer.Task.ProjectID
	}

	items := make([]projectMenuItem, 0, len(m.projects)+1)
	items = append(items, projectMenuItem{
		Name:  "Todos los proyectos",
		Count: len(m.allTasks),
		All:   true,
	})
	for _, p := range m.projects {
		items = append(items, projectMenuItem{
			Key:         p.Key,
			Name:        p.Name,
			Count:       counts[p.ID],
			ActiveTimer: p.ID == activeProjectID,
		})
	}
	return items
}

func (m Model) normalizedProjectMenuCursor(total int) int {
	if total <= 0 {
		return 0
	}
	cursor := m.projectMenuCursor
	if cursor < 0 {
		return 0
	}
	if cursor >= total {
		return total - 1
	}
	return cursor
}

func (m Model) projectMenuVisibleRange(total int) (start, end int) {
	if total <= 0 {
		return 0, 0
	}
	if total <= projectMenuMaxVisible {
		return 0, total
	}
	cursor := m.normalizedProjectMenuCursor(total)
	start = 0
	if cursor >= projectMenuMaxVisible {
		start = cursor - projectMenuMaxVisible + 1
	}
	end = start + projectMenuMaxVisible
	if end > total {
		end = total
		start = end - projectMenuMaxVisible
	}
	return start, end
}

func (m Model) openProjectMenu() (Model, tea.Cmd) {
	m.closeViewOverlays()
	m.mode = modeProjectMenu
	m.projectMenuCursor = 0
	for i, p := range m.projects {
		if p.Key == m.selectedProjectKey {
			m.projectMenuCursor = i + 1
			break
		}
	}
	m.syncWidgets()
	return m, nil
}

func (m Model) updateProjectMenuMode(msg tea.KeyMsg) (Model, tea.Cmd) {
	items := m.projectMenuItems()
	total := len(items)
	cursor := m.normalizedProjectMenuCursor(total)

	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case tea.KeyUp, tea.KeyShiftTab:
		if total > 0 {
			m.projectMenuCursor = (cursor + total - 1) % total
		}
		return m, nil
	case tea.KeyDown, tea.KeyTab:
		if total > 0 {
			m.projectMenuCursor = (cursor + 1) % total
		}
		return m, nil
	case tea.KeyEnter:
		if total > 0 {
			return m.execProjectMenuSelection(items[cursor])
		}
		return m, nil
	}

	switch msg.String() {
	case "k":
		if total > 0 {
			m.projectMenuCursor = (cursor + total - 1) % total
		}
	case "j":
		if total > 0 {
			m.projectMenuCursor = (cursor + 1) % total
		}
	case "a", "A", "0":
		if total > 0 {
			return m.execProjectMenuSelection(items[0])
		}
	case "r", "R":
		if total > 0 {
			if items[cursor].All {
				m.setFeedback("Elegí un proyecto para renombrar", true)
				m.syncWidgets()
				return m, nil
			}
			return m.startRenameProjectForm(items[cursor])
		}
	case "1", "2", "3", "4", "5", "6", "7", "8", "9":
		// Digit 1 selects the first project (item 0 is ALL).
		idx := int(msg.String()[0]-'1') + 1
		if idx < total {
			return m.execProjectMenuSelection(items[idx])
		}
	}
	return m, nil
}

func (m Model) execProjectMenuSelection(item projectMenuItem) (Model, tea.Cmd) {
	m.mode = modeNormal
	m.markUserNav()
	m.selectedProjectKey = item.Key
	m.applyFilter(0)
	label := "ALL"
	if item.Key != "" {
		label = item.Key
	}
	m.setFeedback("Proyecto: "+label, false)
	m.syncWidgets()
	return m, m.syncSplitPreviewAfterMove()
}

func (m Model) renderProjectMenu(innerW int) string {
	items := m.projectMenuItems()
	cursor := m.normalizedProjectMenuCursor(len(items))
	start, end := m.projectMenuVisibleRange(len(items))

	title := "Proyectos"
	if len(items)-1 > 0 {
		title = fmt.Sprintf("Proyectos (%d)", len(items)-1)
	}
	if end-start < len(items) {
		title = fmt.Sprintf("Proyectos %d-%d/%d", start+1, end, len(items))
	}

	lines := []string{m.styles.ModalTitle.Render(truncateText(title, innerW))}
	if len(items) == 0 {
		lines = append(lines, m.styles.EmptyState.Render(truncateText("Sin proyectos disponibles.", innerW)))
	} else {
		for i := start; i < end; i++ {
			item := items[i]
			cursorMarker := "  "
			if i == cursor {
				cursorMarker = "▶ "
			}
			check := " "
			if (item.All && m.selectedProjectKey == "") || (!item.All && item.Key == m.selectedProjectKey) {
				check = "✓"
			}
			key := item.Key
			if item.All {
				key = "ALL"
			}
			timer := " "
			if item.ActiveTimer {
				timer = "●"
			}

			prefix := fmt.Sprintf("%s%s %-7s ", cursorMarker, check, truncateText(key, 7))
			suffix := fmt.Sprintf(" %4d %s", item.Count, timer)
			nameW := innerW - lipgloss.Width(prefix) - lipgloss.Width(suffix)
			if nameW < 4 {
				nameW = 4
			}
			line := truncateText(prefix+padRight(truncateText(item.Name, nameW), nameW)+suffix, innerW)
			switch {
			case i == cursor:
				line = m.styles.RowSelected.Render(padRight(line, innerW))
			case check == "✓":
				line = m.styles.SectionTitle.Render(line)
			default:
				line = m.styles.RowNormal.Render(line)
			}
			lines = append(lines, line)
		}
	}

	hint := "↑↓/j/k mover · 1-9 proyecto · r renombrar · 0/a todos · Enter aplicar · Esc cancelar"
	lines = append(lines, m.styles.ModalHint.Render(truncateText(hint, innerW)))
	return strings.Join(lines, "\n")
}

func (m Model) startRenameProjectForm(item projectMenuItem) (Model, tea.Cmd) {
	m.mode = modeRenameProject
	m.renameProjectKey = item.Key
	m.projectNameInput.SetValue(item.Name)
	m.projectNameInput.CursorEnd()
	m.projectNameInput.Focus()
	m.syncWidgets()
	return m, nil
}

func (m Model) updateRenameProjectMode(msg tea.KeyMsg) (Model, tea.Cmd) {
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeProjectMenu
		m.projectNameInput.Blur()
		m.renameProjectKey = ""
		m.syncWidgets()
		return m, nil
	case tea.KeyEnter:
		name := strings.TrimSpace(m.projectNameInput.Value())
		if name == "" {
			m.setFeedback("El nombre del proyecto no puede estar vacío", true)
			m.syncWidgets()
			return m, nil
		}
		key := m.renameProjectKey
		m.mode = modeNormal
		m.projectNameInput.Blur()
		m.renameProjectKey = ""
		m.syncWidgets()
		return m, m.renameProjectCmd(key, name)
	}
	var cmd tea.Cmd
	m.projectNameInput, cmd = m.projectNameInput.Update(msg)
	return m, cmd
}

func (m Model) renameProjectCmd(key, name string) tea.Cmd {
	return func() tea.Msg {
		if m.projectSvc == nil {
			return dataLoadedMsg{err: fmt.Errorf("project service not configured")}
		}
		project, err := m.projectSvc.Update(m.ctx, key, name)
		if err != nil {
			return dataLoadedMsg{err: err}
		}
		return m.loadDataCmd(0, fmt.Sprintf("Proyecto renombrado: %s (%s)", project.Key, project.Name))()
	}
}

func (m Model) renderRenameProjectForm(innerW int) string {
	title := "Renombrar proyecto"
	if m.renameProjectKey != "" {
		title = fmt.Sprintf("Renombrar proyecto · %s", m.renameProjectKey)
	}
	lines := []string{
		m.styles.ModalTitle.Render(truncateText(title, innerW)),
		truncateText(fmt.Sprintf("▶ %-7s %s", "Nombre", m.projectNameInput.View()), innerW),
		m.styles.ModalHint.Render(truncateText("Enter guardar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m Model) projectMenuFirstItemY() int {
	// header (0) + blank (1) + contextBar (2) + optional search pill + ModalBox top border + title.
	y := 5
	if m.searchQuery != "" && !m.detailOpen {
		y++
	}
	return y
}

func (m Model) handleProjectMenuMouse(msg tea.MouseMsg) (tea.Model, tea.Cmd) {
	if msg.Button != tea.MouseButtonLeft {
		return m, nil
	}
	items := m.projectMenuItems()
	start, end := m.projectMenuVisibleRange(len(items))
	idx := msg.Y - m.projectMenuFirstItemY()
	if idx >= 0 && start+idx < end {
		selected := start + idx
		m.projectMenuCursor = selected
		return m.execProjectMenuSelection(items[selected])
	}
	// Clicking outside the project list closes the selector cleanly.
	m.mode = modeNormal
	m.syncWidgets()
	return m, nil
}
