package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"
	"github.com/charmbracelet/x/ansi"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

type Styles struct {
	AppTitle       lipgloss.Style
	TabActive       lipgloss.Style
	TabInactive     lipgloss.Style
	ViewTabActive   lipgloss.Style
	ViewTabInactive lipgloss.Style
	HeaderMeta      lipgloss.Style
	ContextPill     lipgloss.Style
	ContextActive   lipgloss.Style
	ContextWarn     lipgloss.Style
	SearchBox      lipgloss.Style
	ModalBox       lipgloss.Style
	DetailBox      lipgloss.Style
	ModalTitle     lipgloss.Style
	ModalHint      lipgloss.Style
	SectionTitle   lipgloss.Style
	TableHeader    lipgloss.Style
	RowNormal      lipgloss.Style
	RowSelected    lipgloss.Style
	RowActiveTimer lipgloss.Style
	Code           lipgloss.Style
	Muted          lipgloss.Style
	EmptyState     lipgloss.Style
	FeedbackOK     lipgloss.Style
	FeedbackErr    lipgloss.Style
	FooterActive   lipgloss.Style
	FooterIdle     lipgloss.Style
	StatusMetaPill lipgloss.Style
	StatusOverEst  lipgloss.Style
	HelpKey        lipgloss.Style
	HelpDesc       lipgloss.Style
	HelpSep        lipgloss.Style
	PomodoroFocus  lipgloss.Style
	PomodoroBreak  lipgloss.Style
	PomodoroAlert  lipgloss.Style
	Divider        lipgloss.Style

	StatusBacklog    lipgloss.Style
	StatusTodo       lipgloss.Style
	StatusInProgress lipgloss.Style
	StatusDone       lipgloss.Style
	StatusCanceled   lipgloss.Style

	PriorityNone   lipgloss.Style
	PriorityLow    lipgloss.Style
	PriorityMedium lipgloss.Style
	PriorityHigh   lipgloss.Style
	PriorityUrgent lipgloss.Style
}

func DefaultStyles() Styles {
	// Calibrated to the init-hud (dark) and init-hud-light (light) palettes.
	accent := lipgloss.AdaptiveColor{Light: "#005f70", Dark: "#2de2e6"}
	onAccent := lipgloss.AdaptiveColor{Light: "#f3f7f9", Dark: "#071017"}
	text := lipgloss.AdaptiveColor{Light: "#0f212b", Dark: "#d8f3f8"}
	textSecondary := lipgloss.AdaptiveColor{Light: "#2c4957", Dark: "#a8ccd6"}
	subtle := lipgloss.AdaptiveColor{Light: "#4f6f7e", Dark: "#6f96a6"}
	surface := lipgloss.AdaptiveColor{Light: "#dde6ec", Dark: "#0d1e2a"}
	border := lipgloss.AdaptiveColor{Light: "#8db2bf", Dark: "#1b4254"}
	selBg := lipgloss.AdaptiveColor{Light: "#c7e4ec", Dark: "#123847"}
	cyan := lipgloss.AdaptiveColor{Light: "#00768a", Dark: "#2de2e6"}
	green := lipgloss.AdaptiveColor{Light: "#0b8057", Dark: "#2ceaa3"}
	onGreen := lipgloss.AdaptiveColor{Light: "#f3f7f9", Dark: "#071017"}
	amber := lipgloss.AdaptiveColor{Light: "#b85600", Dark: "#ff9e2c"}
	onAmber := lipgloss.AdaptiveColor{Light: "#f3f7f9", Dark: "#071017"}
	blue := lipgloss.AdaptiveColor{Light: "#4356b8", Dark: "#7aa2f7"}
	orange := lipgloss.AdaptiveColor{Light: "#9c4700", Dark: "#ffb85c"}
	red := lipgloss.AdaptiveColor{Light: "#cc193b", Dark: "#ff2a4b"}
	badgeTeal := lipgloss.AdaptiveColor{Light: "#00768a", Dark: "#168794"}
	onTeal := lipgloss.AdaptiveColor{Light: "#f3f7f9", Dark: "#d8f3f8"}
	badgeRed := lipgloss.AdaptiveColor{Light: "#cc193b", Dark: "#b81d38"}

	return Styles{
		AppTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(onAccent).
			Background(accent).
			Padding(0, 1),
		TabActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(onAccent).
			Background(accent).
			Padding(0, 1),
		TabInactive: lipgloss.NewStyle().
			Foreground(textSecondary).
			Background(surface).
			Padding(0, 1),
		ViewTabActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(onAccent).
			Background(blue).
			Padding(0, 1),
		ViewTabInactive: lipgloss.NewStyle().
			Foreground(blue).
			Background(surface).
			Padding(0, 1),
		HeaderMeta: lipgloss.NewStyle().
			Foreground(textSecondary),
		ContextPill: lipgloss.NewStyle().
			Foreground(text).
			Background(surface).
			Padding(0, 1),
		ContextActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(onTeal).
			Background(badgeTeal).
			Padding(0, 1),
		ContextWarn: lipgloss.NewStyle().
			Bold(true).
			Foreground(red),
		SearchBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(0, 1),
		ModalBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(accent).
			Padding(0, 1),
		DetailBox: lipgloss.NewStyle().
			Border(lipgloss.RoundedBorder()).
			BorderForeground(border).
			Padding(0, 1),
		ModalTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent),
		ModalHint: lipgloss.NewStyle().
			Foreground(textSecondary),
		SectionTitle: lipgloss.NewStyle().
			Bold(true).
			Foreground(accent),
		TableHeader: lipgloss.NewStyle().
			Bold(true).
			Foreground(textSecondary),
		RowNormal: lipgloss.NewStyle().
			Foreground(text),
		RowSelected: lipgloss.NewStyle().
			Bold(true).
			Foreground(text).
			Background(selBg),
		RowActiveTimer: lipgloss.NewStyle().
			Bold(true).
			Foreground(green),
		Code: lipgloss.NewStyle().
			Bold(true).
			Foreground(cyan),
		Muted: lipgloss.NewStyle().
			Foreground(subtle),
		EmptyState: lipgloss.NewStyle().
			Foreground(subtle).
			Italic(true),
		FeedbackOK: lipgloss.NewStyle().
			Bold(true).
			Foreground(green),
		FeedbackErr: lipgloss.NewStyle().
			Bold(true).
			Foreground(red),
		FooterActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(onGreen).
			Background(green).
			Padding(0, 1),
		FooterIdle: lipgloss.NewStyle().
			Foreground(textSecondary).
			Background(surface).
			Padding(0, 1),
		StatusMetaPill: lipgloss.NewStyle().
			Foreground(text).
			Background(surface).
			Padding(0, 1),
		StatusOverEst: lipgloss.NewStyle().
			Bold(true).
			Foreground(amber),
		HelpKey: lipgloss.NewStyle().
			Bold(true).
			Foreground(cyan),
		HelpDesc: lipgloss.NewStyle().
			Foreground(textSecondary),
		HelpSep: lipgloss.NewStyle().
			Foreground(border),
		PomodoroFocus: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#ffffff")).
			Background(badgeRed).
			Padding(0, 1),
		PomodoroBreak: lipgloss.NewStyle().
			Bold(true).
			Foreground(onGreen).
			Background(green).
			Padding(0, 1),
		PomodoroAlert: lipgloss.NewStyle().
			Bold(true).
			Foreground(onAmber).
			Background(amber).
			Padding(0, 1),
		Divider: lipgloss.NewStyle().
			Foreground(border),

		StatusBacklog:    lipgloss.NewStyle().Foreground(subtle),
		StatusTodo:       lipgloss.NewStyle().Foreground(blue),
		StatusInProgress: lipgloss.NewStyle().Bold(true).Foreground(amber),
		StatusDone:       lipgloss.NewStyle().Foreground(green),
		StatusCanceled:   lipgloss.NewStyle().Foreground(red),

		PriorityNone:   lipgloss.NewStyle().Foreground(subtle),
		PriorityLow:    lipgloss.NewStyle().Foreground(blue),
		PriorityMedium: lipgloss.NewStyle().Foreground(amber),
		PriorityHigh:   lipgloss.NewStyle().Bold(true).Foreground(orange),
		PriorityUrgent: lipgloss.NewStyle().Bold(true).Foreground(red),
	}
}

func renderStatusBadge(status domain.TaskStatus, compact bool, styles Styles) string {
	return renderStatusBadgeStyled(status, compact, styles, false)
}

func renderStatusBadgeStyled(status domain.TaskStatus, compact bool, styles Styles, selected bool) string {
	var icon string
	var label string
	var st lipgloss.Style

	switch status {
	case domain.StatusBacklog:
		icon = "○"
		label = "backlog"
		st = styles.StatusBacklog
	case domain.StatusTodo:
		icon = "○"
		label = "todo"
		st = styles.StatusTodo
	case domain.StatusInProgress:
		icon = "◐"
		label = "in_progress"
		st = styles.StatusInProgress
	case domain.StatusDone:
		icon = "✓"
		label = "done"
		st = styles.StatusDone
	case domain.StatusCanceled:
		icon = "×"
		label = "canceled"
		st = styles.StatusCanceled
	default:
		icon = "?"
		label = string(status)
		st = styles.Muted
	}

	if selected {
		st = st.Background(styles.RowSelected.GetBackground())
	}
	if compact {
		return st.Render(icon)
	}
	text := padRight(icon+" "+label, 13)
	return st.Render(text)
}

func renderPriorityBadge(priority domain.Priority, styles Styles) string {
	return renderPriorityBadgeStyled(priority, styles, false)
}

func renderNoteKindBadge(kind domain.NoteKind, styles Styles) string {
	switch kind {
	case domain.NoteKindDecision:
		return styles.Code.Render("[decision]")
	case domain.NoteKindBlocker:
		return styles.PriorityUrgent.Render("[blocker]")
	case domain.NoteKindHandoff:
		return styles.FeedbackOK.Render("[handoff]")
	default:
		return styles.StatusTodo.Render("[note]")
	}
}

func renderPriorityBadgeStyled(priority domain.Priority, styles Styles, selected bool) string {
	var st lipgloss.Style
	var label string
	switch priority {
	case domain.PriorityNone:
		st, label = styles.PriorityNone, "· none"
	case domain.PriorityLow:
		st, label = styles.PriorityLow, "↓ low "
	case domain.PriorityMedium:
		st, label = styles.PriorityMedium, "═ med "
	case domain.PriorityHigh:
		st, label = styles.PriorityHigh, "↑ high"
	case domain.PriorityUrgent:
		st, label = styles.PriorityUrgent, "! urg "
	default:
		st, label = styles.Muted, fmt.Sprintf("%-6s", priority.String())
	}
	if selected {
		st = st.Background(styles.RowSelected.GetBackground())
	}
	return st.Render(label)
}

func formatHMS(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSeconds := int64(d / time.Second)
	hours := totalSeconds / 3600
	minutes := (totalSeconds % 3600) / 60
	seconds := totalSeconds % 60
	return fmt.Sprintf("%02d:%02d:%02d", hours, minutes, seconds)
}

func formatMMSS(d time.Duration) string {
	if d < 0 {
		d = 0
	}
	totalSeconds := int64(d / time.Second)
	minutes := totalSeconds / 60
	seconds := totalSeconds % 60
	return fmt.Sprintf("%02d:%02d", minutes, seconds)
}

func formatEstimate(minutes int) string {
	if minutes <= 0 {
		return "-"
	}
	h := minutes / 60
	m := minutes % 60
	switch {
	case h > 0 && m > 0:
		return fmt.Sprintf("%dh%dm", h, m)
	case h > 0:
		return fmt.Sprintf("%dh", h)
	default:
		return fmt.Sprintf("%dm", m)
	}
}

// safeDisplayWidth estimates rendered terminal width including +1 safety cell
// for Unicode symbols (⏱, ⚠, ☑) that Go's displaywidth counts as 1 cell but
// GPU terminals like Kitty with emoji/Nerd Font fallback render as 2 cells.
func safeDisplayWidth(s string) int {
	w := lipgloss.Width(s)
	for _, r := range ansi.Strip(s) {
		switch r {
		case '⏱', '⚠', '☑':
			w++
		}
	}
	return w
}

func padRight(s string, width int) string {
	w := lipgloss.Width(s)
	if w >= width {
		return s
	}
	return s + strings.Repeat(" ", width-w)
}

func truncateText(s string, maxWidth int) string {
	if maxWidth <= 0 {
		return ""
	}
	if lipgloss.Width(s) <= maxWidth {
		return s
	}
	if maxWidth == 1 {
		return "…"
	}
	return ansi.Truncate(s, maxWidth, "…")
}

func wrapText(s string, maxWidth int) []string {
	if maxWidth <= 0 {
		return nil
	}
	trimmed := strings.TrimSpace(s)
	if trimmed == "" {
		return nil
	}
	var lines []string
	for _, para := range strings.Split(trimmed, "\n") {
		words := strings.Fields(para)
		if len(words) == 0 {
			lines = append(lines, "")
			continue
		}
		cur := words[0]
		for _, w := range words[1:] {
			if lipgloss.Width(cur)+1+lipgloss.Width(w) <= maxWidth {
				cur += " " + w
			} else {
				lines = append(lines, truncateText(cur, maxWidth))
				cur = w
			}
		}
		lines = append(lines, truncateText(cur, maxWidth))
	}
	return lines
}
