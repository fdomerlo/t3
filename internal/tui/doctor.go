package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/key"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/fdomerlo/t3/internal/doctor"
)

type doctorLoadedMsg struct {
	seq    uint64
	report doctor.Report
}

func (m *Model) nextDoctorSeq() uint64 {
	if m.doctorSeq == nil {
		return 0
	}
	return m.doctorSeq.Add(1)
}

func (m *Model) openDoctorModal() tea.Cmd {
	if m.doctorRunner == nil {
		m.setFeedback("Diagnóstico no disponible en este modo", true)
		return nil
	}
	m.mode = modeDoctor
	m.doctorLoading = true
	m.doctorReport = nil
	m.doctorViewport.GotoTop()
	m.syncDoctorViewport()
	return m.runDoctorCmd(m.nextDoctorSeq())
}

func (m Model) runDoctorCmd(seq uint64) tea.Cmd {
	runner := m.doctorRunner
	return func() tea.Msg {
		if runner == nil {
			return doctorLoadedMsg{
				seq: seq,
				report: doctor.Report{
					Status:      doctor.StatusFail,
					FailedCount: 1,
					Checks: []doctor.Check{{
						Name:    "doctor",
						Status:  doctor.StatusFail,
						Message: "doctor runner not configured",
					}},
				},
			}
		}
		return doctorLoadedMsg{seq: seq, report: runner(m.ctx)}
	}
}

func (m *Model) syncDoctorViewport() {
	boxW := maxInt(m.effectiveWidth()-2, 24)
	innerW := maxInt(boxW-6, 18)
	vpH := minInt(maxInt(m.viewportBodyHeight()-4, 6), 18)
	m.doctorViewport.Width = innerW
	m.doctorViewport.Height = vpH
	m.doctorViewport.SetContent(m.renderDoctorContent(innerW))
}

func (m Model) updateDoctorMode(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch {
	case msg.Type == tea.KeyCtrlC:
		return m, tea.Quit
	case msg.Type == tea.KeyEsc || msg.Type == tea.KeyEnter:
		m.nextDoctorSeq()
		m.mode = modeNormal
		m.doctorLoading = false
		m.syncWidgets()
		return m, nil
	case key.Matches(msg, m.keys.Down):
		m.doctorViewport.ScrollDown(1)
		return m, nil
	case key.Matches(msg, m.keys.Up):
		m.doctorViewport.ScrollUp(1)
		return m, nil
	case key.Matches(msg, m.keys.PageDown):
		m.doctorViewport.HalfPageDown()
		return m, nil
	case key.Matches(msg, m.keys.PageUp):
		m.doctorViewport.HalfPageUp()
		return m, nil
	}

	switch msg.String() {
	case "q":
		m.nextDoctorSeq()
		m.mode = modeNormal
		m.doctorLoading = false
		m.syncWidgets()
		return m, nil
	case "r":
		m.doctorLoading = true
		m.syncDoctorViewport()
		return m, m.runDoctorCmd(m.nextDoctorSeq())
	}
	return m, nil
}

func (m Model) renderDoctorModal(innerW int) string {
	ver := m.version
	if m.commit != "" && m.commit != "unknown" {
		ver += " (" + m.commit + ")"
	}
	title := fmt.Sprintf("Diagnóstico de salud (t3 doctor) · %s", ver)
	hint := "r re-ejecutar · ↑↓ scroll · Esc/Enter cerrar"
	return strings.Join([]string{
		m.styles.ModalTitle.Render(truncateText(title, innerW)),
		m.doctorViewport.View(),
		m.styles.ModalHint.Render(truncateText(hint, innerW)),
	}, "\n")
}

func (m Model) renderDoctorContent(innerW int) string {
	if m.doctorLoading && m.doctorReport == nil {
		return m.styles.EmptyState.Render("Ejecutando verificaciones de salud...")
	}
	if m.doctorReport == nil {
		return m.styles.EmptyState.Render("Sin resultados.")
	}

	rep := *m.doctorReport
	statusStyle := m.styles.StatusDone
	switch rep.Status {
	case doctor.StatusWarn:
		statusStyle = m.styles.StatusInProgress
	case doctor.StatusFail:
		statusStyle = m.styles.StatusOverEst
	}

	header := fmt.Sprintf(
		"Estado: %s  (fail=%d, warn=%d)",
		statusStyle.Render(strings.ToUpper(string(rep.Status))),
		rep.FailedCount,
		rep.WarnCount,
	)
	lines := []string{truncateText(header, innerW)}
	if rep.DBPath != "" {
		lines = append(lines, m.styles.Muted.Render(truncateText("DB: "+doctor.RedactSecrets(rep.DBPath), innerW)))
	}
	lines = append(lines, m.styles.Divider.Render(strings.Repeat("─", maxInt(innerW, 8))))

	for _, c := range rep.Checks {
		var badge string
		switch c.Status {
		case doctor.StatusOK:
			badge = m.styles.StatusDone.Render("[OK]  ")
		case doctor.StatusWarn:
			badge = m.styles.StatusInProgress.Render("[WARN]")
		default:
			badge = m.styles.StatusOverEst.Render("[FAIL]")
		}
		msg := doctor.RedactSecrets(c.Message)
		lines = append(lines, truncateText(fmt.Sprintf("%s  %-15s  %s", badge, c.Name, msg), innerW))
		if strings.TrimSpace(c.Detail) != "" {
			lines = append(lines, m.styles.Muted.Render(truncateText("          "+doctor.RedactSecrets(c.Detail), innerW)))
		}
	}

	if rep.FailedCount > 0 {
		lines = append(lines, "")
		lines = append(lines, m.styles.StatusOverEst.Render(truncateText("Recuperación: restaurá un snapshot, .pre-migration.*.bak o .pre-sync.*.bak con 't3 snapshot restore <ruta>'.", innerW)))
	}
	return strings.Join(lines, "\n")
}
