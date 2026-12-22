package tui

import (
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/fdomerlo/t3/internal/domain"
)

// EisenhowerQuadrant represents a derived quadrant in the Eisenhower matrix.
// Urgency is derived from DueDate (overdue or today).
// Importance is derived from Priority (high or urgent).
type EisenhowerQuadrant int

const (
	MatrixAll EisenhowerQuadrant = iota
	MatrixQ1                     // Hacer: Urgente + Importante
	MatrixQ2                     // Planificar: NO Urgente + Importante
	MatrixQ3                     // Delegar: Urgente + NO Importante
	MatrixQ4                     // Diferir: NO Urgente + NO Importante
)

func (q EisenhowerQuadrant) String() string {
	switch q {
	case MatrixQ1:
		return "Q1 Hacer"
	case MatrixQ2:
		return "Q2 Planificar"
	case MatrixQ3:
		return "Q3 Delegar"
	case MatrixQ4:
		return "Q4 Diferir"
	default:
		return "Todas"
	}
}

// classifyEisenhower derives the Eisenhower quadrant for a task from its due
// date (urgency) and priority (importance).
func classifyEisenhower(t domain.Task, now time.Time, loc *time.Location) EisenhowerQuadrant {
	dueState := domain.ClassifyDue(t.DueDate, now, loc)
	urgent := dueState == domain.DueStateOverdue || dueState == domain.DueStateToday
	important := t.Priority == domain.PriorityHigh || t.Priority == domain.PriorityUrgent

	switch {
	case urgent && important:
		return MatrixQ1
	case !urgent && important:
		return MatrixQ2
	case urgent && !important:
		return MatrixQ3
	default:
		return MatrixQ4
	}
}

func (m Model) buildEisenhowerBuckets() [4][]domain.Task {
	var buckets [4][]domain.Task
	for _, t := range m.allTasks {
		if t.Status == domain.StatusDone || t.Status == domain.StatusCanceled {
			continue
		}
		if !m.matchesContext(t) {
			continue
		}
		q := classifyEisenhower(t, m.now, m.location)
		idx := int(q) - 1
		if idx >= 0 && idx < 4 {
			buckets[idx] = append(buckets[idx], t)
		}
	}
	for i := range buckets {
		sort.Slice(buckets[i], func(a, b int) bool {
			ta, tb := buckets[i][a], buckets[i][b]
			aActive := ta.Status == domain.StatusInProgress
			bActive := tb.Status == domain.StatusInProgress
			if aActive != bActive {
				return aActive
			}
			if ta.Priority != tb.Priority {
				return ta.Priority > tb.Priority
			}
			if (ta.DueDate != nil) != (tb.DueDate != nil) {
				return ta.DueDate != nil
			}
			if ta.DueDate != nil && tb.DueDate != nil && !ta.DueDate.Equal(*tb.DueDate) {
				return ta.DueDate.Before(*tb.DueDate)
			}
			return ta.ID < tb.ID
		})
	}
	return buckets
}

func (m *Model) openEisenhower() {
	m.reviewOpen = false
	m.reportOpen = false
	m.agendaOpen = false
	m.mode = modeEisenhower
	if m.matrixQuadIdx < 0 || m.matrixQuadIdx > 3 {
		m.matrixQuadIdx = 0
	}
	m.matrixRowCursor = 0
	m.clampMatrixCursor()
}

func (m *Model) clampMatrixCursor() {
	buckets := m.buildEisenhowerBuckets()
	if m.matrixQuadIdx < 0 || m.matrixQuadIdx > 3 {
		m.matrixQuadIdx = 0
	}
	items := buckets[m.matrixQuadIdx]
	if len(items) == 0 {
		m.matrixRowCursor = 0
		return
	}
	if m.matrixRowCursor < 0 {
		m.matrixRowCursor = 0
	}
	if m.matrixRowCursor >= len(items) {
		m.matrixRowCursor = len(items) - 1
	}
}

func (m *Model) applyMatrixFilter(q EisenhowerQuadrant) {
	m.matrixFilter = q
	m.mode = modeNormal
	m.applyFilter(0)
	if q == MatrixAll {
		m.setFeedback("Filtro de matriz limpiado", false)
	} else {
		m.setFeedback("Matriz: "+q.String()+" (Esc para limpiar)", false)
	}
}

func (m Model) updateEisenhowerMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	buckets := m.buildEisenhowerBuckets()
	switch {
	case msg.Type == tea.KeyCtrlC:
		return m, tea.Quit
	case key.Matches(msg, m.keys.Palette):
		cmd := m.openPalette()
		m.syncWidgets()
		return m, cmd
	case msg.Type == tea.KeyEsc:
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case msg.Type == tea.KeyTab:
		m.matrixQuadIdx = (m.matrixQuadIdx + 1) % 4
		m.matrixRowCursor = 0
		return m, nil
	case msg.Type == tea.KeyShiftTab:
		m.matrixQuadIdx = (m.matrixQuadIdx + 3) % 4
		m.matrixRowCursor = 0
		return m, nil
	case msg.Type == tea.KeyLeft:
		m.matrixQuadIdx ^= 1 // Q1<->Q2, Q3<->Q4
		m.matrixRowCursor = 0
		return m, nil
	case msg.Type == tea.KeyRight:
		m.matrixQuadIdx ^= 1
		m.matrixRowCursor = 0
		return m, nil
	case msg.Type == tea.KeyDown:
		items := buckets[m.matrixQuadIdx]
		if len(items) > 0 && m.matrixRowCursor < len(items)-1 {
			m.matrixRowCursor++
		} else if m.matrixQuadIdx < 2 {
			m.matrixQuadIdx += 2
			m.matrixRowCursor = 0
		}
		return m, nil
	case msg.Type == tea.KeyUp:
		if m.matrixRowCursor > 0 {
			m.matrixRowCursor--
		} else if m.matrixQuadIdx >= 2 {
			m.matrixQuadIdx -= 2
			m.matrixRowCursor = 0
		}
		return m, nil
	case msg.Type == tea.KeyEnter:
		items := buckets[m.matrixQuadIdx]
		if len(items) == 0 {
			m.applyMatrixFilter(EisenhowerQuadrant(m.matrixQuadIdx + 1))
			m.syncWidgets()
			return m, nil
		}
		m.clampMatrixCursor()
		return m, m.openEisenhowerTask(items[m.matrixRowCursor])
	}

	switch msg.String() {
	case "q", "E":
		m.mode = modeNormal
		m.syncWidgets()
		return m, nil
	case "h":
		m.matrixQuadIdx ^= 1
		m.matrixRowCursor = 0
	case "l":
		m.matrixQuadIdx ^= 1
		m.matrixRowCursor = 0
	case "j":
		items := buckets[m.matrixQuadIdx]
		if len(items) > 0 && m.matrixRowCursor < len(items)-1 {
			m.matrixRowCursor++
		} else if m.matrixQuadIdx < 2 {
			m.matrixQuadIdx += 2
			m.matrixRowCursor = 0
		}
	case "k":
		if m.matrixRowCursor > 0 {
			m.matrixRowCursor--
		} else if m.matrixQuadIdx >= 2 {
			m.matrixQuadIdx -= 2
			m.matrixRowCursor = 0
		}
	case "1":
		m.applyMatrixFilter(MatrixQ1)
		m.syncWidgets()
	case "2":
		m.applyMatrixFilter(MatrixQ2)
		m.syncWidgets()
	case "3":
		m.applyMatrixFilter(MatrixQ3)
		m.syncWidgets()
	case "4":
		m.applyMatrixFilter(MatrixQ4)
		m.syncWidgets()
	case "0", "c":
		m.applyMatrixFilter(MatrixAll)
		m.syncWidgets()
	case "f":
		m.applyMatrixFilter(EisenhowerQuadrant(m.matrixQuadIdx + 1))
		m.syncWidgets()
	}
	return m, nil
}

func (m *Model) openEisenhowerTask(target domain.Task) tea.Cmd {
	m.mode = modeNormal
	m.filterMode = FilterAll
	m.dueFilter = domain.DueAny
	m.labelFilter = ""
	m.searchQuery = ""
	m.searchInput.Reset()
	m.matrixFilter = MatrixAll
	if m.filterActiveCycle && m.activeCycle != nil && (target.CycleID == nil || *target.CycleID != m.activeCycle.ID) {
		m.filterActiveCycle = false
	}
	m.applyFilter(target.ID)
	return m.openDetail(target)
}

type eisenhowerQuadRect struct {
	startX int
	endX   int
	startY int // offset relative to DetailBox top border (m.tableStartY())
	endY   int
}

type eisenhowerLayout struct {
	outerW     int
	innerW     int
	boxW       int
	maxRows    int
	sideBySide bool
	rects      [4]eisenhowerQuadRect
}

func (m Model) computeEisenhowerLayout(w int) eisenhowerLayout {
	outerW := maxInt(w-2, 24)
	innerW := maxInt(outerW-2, 20)
	sideBySide := innerW >= 88
	maxRows := 5
	// modeEisenhower replaces the task table (including its header row), so add 1 row to visibleTaskRows().
	// Inside DetailBox: top border (1) + title (1) + rule (1) + divider (1) + hint (1) + bottom border (1) = 6 lines.
	if gridAvail := (m.visibleTaskRows() + 1) - 6; gridAvail > 0 {
		if sideBySide {
			perHalf := gridAvail / 2
			maxRows = maxInt(perHalf-3, 2)
		} else {
			perQuad := gridAvail / 4
			maxRows = maxInt(perQuad-3, 1)
		}
	}
	boxH := maxRows + 3 // top border + header + maxRows + bottom border
	var boxW int
	var rects [4]eisenhowerQuadRect
	// Inside DetailBox: border (1) + padding (1) = X offset 2; top border + title + rule = Y offset 3.
	const (
		gridX = 2
		gridY = 3
	)
	if sideBySide {
		boxW = maxInt((innerW-6)/2, 20)
		fullBoxW := boxW + 2
		rects[0] = eisenhowerQuadRect{startX: gridX, endX: gridX + fullBoxW, startY: gridY, endY: gridY + boxH}
		rects[1] = eisenhowerQuadRect{startX: gridX + fullBoxW + 2, endX: gridX + fullBoxW*2 + 2, startY: gridY, endY: gridY + boxH}
		rects[2] = eisenhowerQuadRect{startX: gridX, endX: gridX + fullBoxW, startY: gridY + boxH, endY: gridY + boxH*2}
		rects[3] = eisenhowerQuadRect{startX: gridX + fullBoxW + 2, endX: gridX + fullBoxW*2 + 2, startY: gridY + boxH, endY: gridY + boxH*2}
	} else {
		boxW = maxInt(innerW-2, 18)
		fullBoxW := boxW + 2
		for i := 0; i < 4; i++ {
			rects[i] = eisenhowerQuadRect{
				startX: gridX,
				endX:   gridX + fullBoxW,
				startY: gridY + i*boxH,
				endY:   gridY + (i+1)*boxH,
			}
		}
	}
	return eisenhowerLayout{
		outerW:     outerW,
		innerW:     innerW,
		boxW:       boxW,
		maxRows:    maxRows,
		sideBySide: sideBySide,
		rects:      rects,
	}
}

func (m Model) eisenhowerQuadWindow(idx, total, maxRows int) (visibleLimit, start, end int) {
	visibleLimit = maxRows
	if total > maxRows && maxRows > 1 {
		visibleLimit = maxRows - 1
	}
	if idx == m.matrixQuadIdx && m.matrixRowCursor >= visibleLimit {
		start = m.matrixRowCursor - visibleLimit + 1
	}
	end = minInt(start+visibleLimit, total)
	if end-visibleLimit > 0 {
		start = end - visibleLimit
	} else if start > 0 && end-start < visibleLimit {
		start = maxInt(0, end-visibleLimit)
	}
	return visibleLimit, start, end
}

func (m Model) renderEisenhowerView(w int) string {
	buckets := m.buildEisenhowerBuckets()
	layout := m.computeEisenhowerLayout(w)
	outerW, innerW, maxRows, sideBySide := layout.outerW, layout.innerW, layout.maxRows, layout.sideBySide

	type quadMeta struct {
		q      EisenhowerQuadrant
		title  string
		rule   string
		accent lipgloss.TerminalColor
		style  lipgloss.Style
	}
	quads := [4]quadMeta{
		{MatrixQ1, "Q1 HACER", "U✓ I✓", m.styles.StatusCanceled.GetForeground(), m.styles.StatusCanceled},
		{MatrixQ2, "Q2 PLANIFICAR", "U· I✓", m.styles.Code.GetForeground(), m.styles.Code},
		{MatrixQ3, "Q3 DELEGAR", "U✓ I·", m.styles.StatusInProgress.GetForeground(), m.styles.StatusInProgress},
		{MatrixQ4, "Q4 DIFERIR", "U· I·", m.styles.Muted.GetForeground(), m.styles.Muted},
	}

	renderQuad := func(idx int, boxW int) string {
		qm := quads[idx]
		items := buckets[idx]
		// Border sits outside Lip Gloss Width(); Padding(0, 1) consumes 2 columns inside boxW.
		qInner := maxInt(boxW-2, 14)
		focused := idx == m.matrixQuadIdx

		borderColor := m.styles.Divider.GetForeground()
		if focused {
			borderColor = qm.accent
		}
		header := fmt.Sprintf("%s (%d) [%s]", qm.title, len(items), qm.rule)
		if focused {
			header = "▸ " + header
		}
		if m.matrixFilter == qm.q {
			header += " · filtro"
		}

		visibleLimit, start, end := m.eisenhowerQuadWindow(idx, len(items), maxRows)
		if maxRows == 1 && len(items) > 1 {
			header = fmt.Sprintf("%s (%d/%d) [%s]", qm.title, minInt(m.matrixRowCursor+1, len(items)), len(items), qm.rule)
			if focused {
				header = "▸ " + header
			}
		}
		lines := []string{qm.style.Bold(focused).Render(truncateText(header, qInner))}

		if len(items) == 0 {
			lines = append(lines, m.styles.EmptyState.Render(truncateText("(vacío)", qInner)))
		} else {
			for r := start; r < end; r++ {
				t := items[r]
				dueTag := "-"
				if t.DueDate != nil {
					switch domain.ClassifyDue(t.DueDate, m.now, m.location) {
					case domain.DueStateOverdue:
						dueTag = "venc."
					case domain.DueStateToday:
						dueTag = "hoy"
					default:
						dueTag = t.DueDate.UTC().Format("02/01")
					}
				}
				prefix := "  "
				isSel := focused && r == m.matrixRowCursor
				if isSel {
					prefix = "▶ "
				}
				// Reserve space for prefix, code, and dueTag.
				titleBudget := maxInt(qInner-len(t.Code)-len(dueTag)-6, 6)
				row := fmt.Sprintf("%s%s  %s  %s", prefix, t.Code, padRight(truncateText(t.Title, titleBudget), titleBudget), dueTag)
				row = truncateText(row, qInner)
				if isSel {
					lines = append(lines, m.styles.RowSelected.Width(qInner).Render(row))
				} else {
					lines = append(lines, m.styles.RowNormal.Render(row))
				}
			}
			if len(items) > visibleLimit && maxRows > 1 {
				lines = append(lines, m.styles.Muted.Render(truncateText(fmt.Sprintf("  %d-%d/%d ('%d' o 'f' filtrar)", start+1, end, len(items), idx+1), qInner)))
			}
		}

		// Keep all boxes in the same row equal height for clean alignment.
		for len(lines) < maxRows+1 {
			lines = append(lines, "")
		}

		box := lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(borderColor).
			Padding(0, 1).
			Width(boxW).
			Render(strings.Join(lines, "\n"))
		return box
	}

	var grid string
	if sideBySide {
		colW := layout.boxW
		topRow := lipgloss.JoinHorizontal(lipgloss.Top, renderQuad(0, colW), "  ", renderQuad(1, colW))
		botRow := lipgloss.JoinHorizontal(lipgloss.Top, renderQuad(2, colW), "  ", renderQuad(3, colW))
		grid = topRow + "\n" + botRow
	} else {
		qW := layout.boxW
		grid = strings.Join([]string{
			renderQuad(0, qW),
			renderQuad(1, qW),
			renderQuad(2, qW),
			renderQuad(3, qW),
		}, "\n")
	}

	scope := "Todos los proyectos"
	if m.selectedProjectKey != "" {
		scope = "Proyecto: " + m.selectedProjectKey
	}
	if m.filterActiveCycle && m.activeCycle != nil {
		scope += " · Ciclo: " + m.activeCycle.Name
	}

	title := m.styles.ModalTitle.Render(truncateText("Matriz de Eisenhower · "+scope, innerW))
	rule := m.styles.Muted.Render(truncateText("Urgente (U): vencida/hoy · Importante (I): prioridad high/urgent", innerW))
	hint := m.styles.ModalHint.Render(truncateText("h/j/k/l mover · Tab cuadrante · 1-4 filtrar lista · f filtrar foco · 0 limpiar · Enter abrir · Esc volver", innerW))

	content := strings.Join([]string{
		title,
		rule,
		grid,
		m.styles.Divider.Render(strings.Repeat("─", innerW)),
		hint,
	}, "\n")

	return m.styles.DetailBox.BorderForeground(m.styles.ModalTitle.GetForeground()).Width(outerW).Render(content)
}
