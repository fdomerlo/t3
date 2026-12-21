package tui

import (
	"fmt"
	"os"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
)

type snapshotCreatedMsg struct {
	path      string
	sizeBytes int64
	keepModal bool
	err       error
}

func (m *Model) startSnapshotCreateForm() {
	if m.snapshotFn == nil {
		m.setFeedback("Snapshots locales no disponibles en este modo", true)
		return
	}
	m.mode = modeSnapshotCreate
	m.snapshotFieldIdx = 0
	m.snapshotOverwrite = false
	stamp := m.currentTime().In(m.location).Format("20060102-150405")
	defaultName := fmt.Sprintf("t3-snapshot-%s.db", stamp)
	m.snapshotPathInput.SetValue(defaultName)
	m.snapshotPathInput.CursorEnd()
	m.focusSnapshotField(0)
}

func (m *Model) focusSnapshotField(idx int) {
	m.snapshotFieldIdx = idx
	m.snapshotPathInput.Blur()
	if idx == 0 {
		m.snapshotPathInput.Focus()
	}
}

func (m Model) updateSnapshotCreateMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	const fieldCount = 2
	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.focusSnapshotField(-1)
		m.syncWidgets()
		return m, nil

	case tea.KeyTab, tea.KeyDown:
		m.focusSnapshotField((m.snapshotFieldIdx + 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyShiftTab, tea.KeyUp:
		m.focusSnapshotField((m.snapshotFieldIdx + fieldCount - 1) % fieldCount)
		m.syncWidgets()
		return m, nil

	case tea.KeyLeft, tea.KeyRight, tea.KeySpace:
		if m.snapshotFieldIdx == 1 {
			m.snapshotOverwrite = !m.snapshotOverwrite
			m.syncWidgets()
			return m, nil
		}

	case tea.KeyEnter:
		destPath := strings.TrimSpace(m.snapshotPathInput.Value())
		if destPath == "" {
			m.setFeedback("La ruta de destino del snapshot es obligatoria", true)
			m.syncWidgets()
			return m, nil
		}
		overwrite := m.snapshotOverwrite
		m.setFeedback("Creando snapshot local...", false)
		m.syncWidgets()
		return m, m.createSnapshotCmd(destPath, overwrite)
	}

	if m.snapshotFieldIdx == 0 {
		var cmd tea.Cmd
		m.snapshotPathInput, cmd = m.snapshotPathInput.Update(msg)
		return m, cmd
	}
	return m, nil
}

func (m Model) createSnapshotCmd(destPath string, overwrite bool) tea.Cmd {
	fn := m.snapshotFn
	return func() tea.Msg {
		if fn == nil {
			return snapshotCreatedMsg{err: fmt.Errorf("snapshot function not configured")}
		}
		if info, err := os.Stat(destPath); err == nil {
			if info.IsDir() {
				return snapshotCreatedMsg{
					keepModal: true,
					err:       fmt.Errorf("El destino es un directorio: %s", destPath),
				}
			}
			if !overwrite {
				return snapshotCreatedMsg{
					keepModal: true,
					err:       fmt.Errorf("El archivo ya existe: activá 'Sobrescribir' (Tab → Espacio) o elegí otra ruta"),
				}
			}
		}
		size, err := fn(m.ctx, destPath, overwrite)
		return snapshotCreatedMsg{path: destPath, sizeBytes: size, err: err}
	}
}

func (m Model) renderSnapshotCreateForm(innerW int) string {
	overwriteLabel := "[ ] No"
	if m.snapshotOverwrite {
		overwriteLabel = "[x] Sí"
	}
	field := func(idx int, label, value string) string {
		prefix := "  "
		if m.snapshotFieldIdx == idx {
			prefix = "▶ "
		}
		return truncateText(fmt.Sprintf("%s%-13s %s", prefix, label, value), innerW)
	}
	lines := []string{
		m.styles.ModalTitle.Render("Snapshot local (VACUUM INTO)"),
		field(0, "Destino", m.snapshotPathInput.View()),
		field(1, "Sobrescribir", overwriteLabel+"  (Espacio/←/→)"),
		m.styles.Muted.Render(truncateText("Para restaurar, cerrá la TUI y ejecutá: t3 snapshot restore <ruta>", innerW)),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · Enter crear · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}
