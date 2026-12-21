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

type snapshotVerifiedMsg struct {
	path string
	err  error
}

type snapshotRestoredMsg struct {
	path string
	res  SnapshotRestoreResult
	err  error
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
					err:       fmt.Errorf("el destino es un directorio: %s", destPath),
				}
			}
			if !overwrite {
				return snapshotCreatedMsg{
					keepModal: true,
					err:       fmt.Errorf("el archivo ya existe: activá 'Sobrescribir' (Tab → Espacio) o elegí otra ruta"),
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
		m.styles.Muted.Render(truncateText("También podés restaurar desde Ctrl+K → Snapshot: Restaurar copia local", innerW)),
		m.styles.ModalHint.Render(truncateText("Tab/↑↓ mover · Enter crear · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}

func (m *Model) startSnapshotRestoreForm() {
	if m.snapshotRestoreFn == nil {
		m.setFeedback("Restauración de snapshots no disponible en este modo", true)
		return
	}
	m.mode = modeSnapshotRestore
	m.snapshotRestoreConfirm = false
	m.snapshotRestoreVerifiedPath = ""
	m.snapshotRestoreBusy = false
	m.snapshotRestoreInput.SetValue("")
	m.snapshotRestoreInput.CursorEnd()
	m.snapshotRestoreInput.Focus()
}

func (m Model) updateSnapshotRestoreMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	if m.snapshotRestoreBusy {
		if msg.Type == tea.KeyEsc {
			return m, nil
		}
		return m, nil
	}
	if m.snapshotRestoreConfirm {
		switch msg.Type {
		case tea.KeyEsc:
			m.mode = modeNormal
			m.snapshotRestoreConfirm = false
			m.snapshotRestoreVerifiedPath = ""
			m.snapshotRestoreInput.Blur()
			m.syncWidgets()
			return m, nil
		case tea.KeyEnter:
			m.snapshotRestoreBusy = true
			m.setFeedback("Restaurando snapshot local...", false)
			m.syncWidgets()
			return m, m.restoreSnapshotCmd(m.snapshotRestoreVerifiedPath)
		}
		switch strings.ToLower(msg.String()) {
		case "y", "s":
			m.snapshotRestoreBusy = true
			m.setFeedback("Restaurando snapshot local...", false)
			m.syncWidgets()
			return m, m.restoreSnapshotCmd(m.snapshotRestoreVerifiedPath)
		case "n":
			m.mode = modeNormal
			m.snapshotRestoreConfirm = false
			m.snapshotRestoreVerifiedPath = ""
			m.snapshotRestoreInput.Blur()
			m.syncWidgets()
			return m, nil
		}
		return m, nil
	}

	switch msg.Type {
	case tea.KeyEsc:
		m.mode = modeNormal
		m.snapshotRestoreInput.Blur()
		m.syncWidgets()
		return m, nil
	case tea.KeyEnter:
		srcPath := strings.TrimSpace(m.snapshotRestoreInput.Value())
		if srcPath == "" {
			m.setFeedback("La ruta del snapshot es obligatoria", true)
			m.syncWidgets()
			return m, nil
		}
		m.snapshotRestoreBusy = true
		m.setFeedback("Verificando integridad del snapshot...", false)
		m.syncWidgets()
		return m, m.verifySnapshotRestoreCmd(srcPath)
	}

	var cmd tea.Cmd
	m.snapshotRestoreInput, cmd = m.snapshotRestoreInput.Update(msg)
	return m, cmd
}

func (m Model) verifySnapshotRestoreCmd(srcPath string) tea.Cmd {
	verifyFn := m.snapshotVerifyFn
	return func() tea.Msg {
		info, err := os.Stat(srcPath)
		if err != nil {
			return snapshotVerifiedMsg{path: srcPath, err: err}
		}
		if info.IsDir() {
			return snapshotVerifiedMsg{path: srcPath, err: fmt.Errorf("la ruta es un directorio: %s", srcPath)}
		}
		if verifyFn != nil {
			if err := verifyFn(m.ctx, srcPath); err != nil {
				return snapshotVerifiedMsg{path: srcPath, err: err}
			}
		}
		return snapshotVerifiedMsg{path: srcPath}
	}
}

func (m Model) restoreSnapshotCmd(srcPath string) tea.Cmd {
	fn := m.snapshotRestoreFn
	return func() tea.Msg {
		if fn == nil {
			return snapshotRestoredMsg{path: srcPath, err: fmt.Errorf("snapshot restore not configured")}
		}
		res, err := fn(m.ctx, srcPath)
		return snapshotRestoredMsg{path: srcPath, res: res, err: err}
	}
}

func (m Model) renderSnapshotRestoreForm(innerW int) string {
	if m.snapshotRestoreConfirm {
		lines := []string{
			m.styles.ModalTitle.Render("Confirmar restauración de snapshot"),
			truncateText("Origen: "+m.snapshotRestoreVerifiedPath, innerW),
			m.styles.StatusOverEst.Render(truncateText("Integridad OK. Se creará backup de la DB actual y se reemplazará.", innerW)),
			m.styles.ModalHint.Render(truncateText("y/s/Enter restaurar · n/Esc cancelar", innerW)),
		}
		return strings.Join(lines, "\n")
	}
	lines := []string{
		m.styles.ModalTitle.Render("Restaurar snapshot local"),
		truncateText("▶ Origen: "+m.snapshotRestoreInput.View(), innerW),
		m.styles.Muted.Render(truncateText("Se verificará PRAGMA integrity_check antes de confirmar.", innerW)),
		m.styles.ModalHint.Render(truncateText("Enter verificar · Esc cancelar", innerW)),
	}
	return strings.Join(lines, "\n")
}
