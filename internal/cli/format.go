package cli

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

func resolveCycleIDOnly(ctx context.Context, svcs runtimeServices, raw string) (*int64, error) {
	id, onlyNoCycle, err := svcs.cycle.ResolveFilter(ctx, raw)
	if err != nil {
		return nil, err
	}
	if onlyNoCycle {
		return nil, fmt.Errorf("%w: invalid --cycle filter %q (use active or cycle id)", domain.ErrInvalidInput, raw)
	}
	return id, nil
}

func writeJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetIndent("", "  ")
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func writeCompactJSON(w io.Writer, v any) error {
	enc := json.NewEncoder(w)
	enc.SetEscapeHTML(false)
	return enc.Encode(v)
}

func FormatDurationHMS(d time.Duration) string {
	return service.FormatDurationHMS(d)
}

func ParseEstimateMinutes(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return 0, nil
	}

	if mins, err := strconv.Atoi(trimmed); err == nil {
		if mins < 0 {
			return 0, fmt.Errorf("%w: estimate cannot be negative: %q", domain.ErrInvalidInput, raw)
		}
		return mins, nil
	}

	d, err := time.ParseDuration(trimmed)
	if err != nil {
		return 0, fmt.Errorf("%w: invalid estimate %q (use e.g. 30m, 1h30m, or minutes)", domain.ErrInvalidInput, raw)
	}
	if d < 0 {
		return 0, fmt.Errorf("%w: estimate cannot be negative: %q", domain.ErrInvalidInput, raw)
	}
	if d > 0 && d < time.Minute {
		return 0, fmt.Errorf("%w: estimate must be at least 1 minute when non-zero: %q", domain.ErrInvalidInput, raw)
	}
	return int(d / time.Minute), nil
}

func FormatEstimate(minutes int) string {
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

// parseDueFlag parses a --due flag value using the runtime clock and location.
func parseDueFlag(raw string, rt *appRuntime) (*time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	now := time.Now().UTC()
	if rt != nil && rt.clock != nil {
		now = rt.clock().UTC()
	}
	loc := time.Local
	if rt != nil && rt.location != nil {
		loc = rt.location
	}
	return domain.ParseDueDate(raw, now, loc)
}

func formatDueLabel(due *time.Time) string {
	if due == nil {
		return "-"
	}
	return domain.FormatDueDate(due)
}

// dueFilter translates the --due flag into inclusive date-only bounds plus a
// flag that limits "overdue" to open tasks.
type dueFilter struct {
	From     *time.Time
	To       *time.Time
	OnlyOpen bool
}

func dueRangeFlag(raw string, rt *appRuntime) (dueFilter, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "all" {
		return dueFilter{}, nil
	}
	now := time.Now().UTC()
	if rt != nil && rt.clock != nil {
		now = rt.clock().UTC()
	}
	loc := time.Local
	if rt != nil && rt.location != nil {
		loc = rt.location
	}
	today := domain.TodayIn(now, loc)
	switch trimmed {
	case "today", "hoy":
		d := today
		return dueFilter{From: &d, To: &d}, nil
	case "upcoming", "proximas", "próximas", "next":
		from := today.AddDate(0, 0, 1)
		to := today.AddDate(0, 0, 7)
		return dueFilter{From: &from, To: &to}, nil
	case "overdue", "vencidas":
		to := today.AddDate(0, 0, -1)
		return dueFilter{To: &to, OnlyOpen: true}, nil
	}
	due, err := domain.ParseDueDate(trimmed, now, loc)
	if err != nil {
		return dueFilter{}, err
	}
	return dueFilter{From: due, To: due}, nil
}

func formatLabels(labels []string) string {
	if len(labels) == 0 {
		return "-"
	}
	return strings.Join(labels, ",")
}
