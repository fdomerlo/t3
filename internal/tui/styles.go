package tui

import (
	"fmt"
	"strings"
	"time"

	"github.com/charmbracelet/lipgloss"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

type Styles struct {
	AppTitle       lipgloss.Style
	TabActive      lipgloss.Style
	TabInactive    lipgloss.Style
	HeaderMeta     lipgloss.Style
	ContextPill    lipgloss.Style
	ContextActive  lipgloss.Style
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
	accent := lipgloss.AdaptiveColor{Light: "#4338CA", Dark: "#818CF8"}
	onAccent := lipgloss.AdaptiveColor{Light: "#FFFFFF", Dark: "#0B1020"}
	text := lipgloss.AdaptiveColor{Light: "#111827", Dark: "#F8FAFC"}
	textSecondary := lipgloss.AdaptiveColor{Light: "#374151", Dark: "#CBD5E1"}
	subtle := lipgloss.AdaptiveColor{Light: "#4B5563", Dark: "#94A3B8"}
	surface := lipgloss.AdaptiveColor{Light: "#E5E7EB", Dark: "#1E293B"}
	border := lipgloss.AdaptiveColor{Light: "#9CA3AF", Dark: "#475569"}
	selBg := lipgloss.AdaptiveColor{Light: "#DBEAFE", Dark: "#1E3A8A"}
	cyan := lipgloss.AdaptiveColor{Light: "#0369A1", Dark: "#38BDF8"}
	green := lipgloss.AdaptiveColor{Light: "#047857", Dark: "#34D399"}
	amber := lipgloss.AdaptiveColor{Light: "#B45309", Dark: "#FBBF24"}
	blue := lipgloss.AdaptiveColor{Light: "#1D4ED8", Dark: "#60A5FA"}
	red := lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#F87171"}
	badgeBlue := lipgloss.AdaptiveColor{Light: "#1D4ED8", Dark: "#2563EB"}
	badgeGreen := lipgloss.AdaptiveColor{Light: "#047857", Dark: "#059669"}
	badgeRed := lipgloss.AdaptiveColor{Light: "#B91C1C", Dark: "#DC2626"}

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
		HeaderMeta: lipgloss.NewStyle().
			Foreground(textSecondary),
		ContextPill: lipgloss.NewStyle().
			Foreground(text).
			Background(surface).
			Padding(0, 1),
		ContextActive: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(badgeBlue).
			Padding(0, 1),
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
			Foreground(lipgloss.AdaptiveColor{Light: "#065F46", Dark: "#052E16"}).
			Background(lipgloss.AdaptiveColor{Light: "#A7F3D0", Dark: "#34D399"}).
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
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(badgeRed).
			Padding(0, 1),
		PomodoroBreak: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#FFFFFF")).
			Background(badgeGreen).
			Padding(0, 1),
		PomodoroAlert: lipgloss.NewStyle().
			Bold(true).
			Foreground(lipgloss.Color("#111827")).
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
		PriorityHigh:   lipgloss.NewStyle().Bold(true).Foreground(lipgloss.AdaptiveColor{Light: "#C2410C", Dark: "#FB923C"}),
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
	text := fmt.Sprintf("%-13s", icon+" "+label)
	return st.Render(text)
}

func renderPriorityBadge(priority domain.Priority, styles Styles) string {
	return renderPriorityBadgeStyled(priority, styles, false)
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

	runes := []rune(s)
	var b strings.Builder
	curWidth := 0
	target := maxWidth - 1 // reserve 1 cell for ellipsis
	for _, r := range runes {
		rw := lipgloss.Width(string(r))
		if curWidth+rw > target {
			break
		}
		b.WriteRune(r)
		curWidth += rw
	}
	b.WriteRune('…')
	return b.String()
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
