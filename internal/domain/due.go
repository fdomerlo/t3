package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// DueFilter selects tasks by their due date relative to "today".
type DueFilter int

const (
	DueAny DueFilter = iota
	DueToday
	DueUpcoming
	DueOverdue
)

func (f DueFilter) Valid() bool {
	return f >= DueAny && f <= DueOverdue
}

func (f DueFilter) String() string {
	switch f {
	case DueToday:
		return "Hoy"
	case DueUpcoming:
		return "Próximas"
	case DueOverdue:
		return "Vencidas"
	default:
		return "Todas"
	}
}

func (f DueFilter) Next() DueFilter {
	switch f {
	case DueAny:
		return DueToday
	case DueToday:
		return DueUpcoming
	case DueUpcoming:
		return DueOverdue
	default:
		return DueAny
	}
}

// DateOnly normalizes a timestamp to the UTC midnight of its calendar date.
// Due dates are date-only values and are always compared in UTC to avoid
// timezone shifts when rendering them back to the user.
func DateOnly(t time.Time) time.Time {
	year, month, day := t.Date()
	return time.Date(year, month, day, 0, 0, 0, 0, time.UTC)
}

// TodayIn returns the calendar date of now in loc, expressed as UTC midnight.
func TodayIn(now time.Time, loc *time.Location) time.Time {
	if loc == nil {
		loc = time.UTC
	}
	return DateOnly(now.In(loc))
}

// FormatDueDate renders a date-only value (empty when nil).
func FormatDueDate(due *time.Time) string {
	if due == nil {
		return ""
	}
	return due.UTC().Format(time.DateOnly)
}

// ParseDueDate parses user input into a normalized date-only value.
// Accepted values: YYYY-MM-DD, today, tomorrow, yesterday, +Nd, -Nd, none or empty.
func ParseDueDate(raw string, now time.Time, loc *time.Location) (*time.Time, error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "none" || trimmed == "-" {
		return nil, nil
	}

	today := TodayIn(now, loc)
	switch trimmed {
	case "today", "hoy":
		d := today
		return &d, nil
	case "tomorrow", "mañana", "manana":
		d := today.AddDate(0, 0, 1)
		return &d, nil
	case "yesterday", "ayer":
		d := today.AddDate(0, 0, -1)
		return &d, nil
	}

	if strings.HasPrefix(trimmed, "+") || strings.HasPrefix(trimmed, "-") {
		offset := strings.TrimSuffix(trimmed, "d")
		days, err := strconv.Atoi(offset)
		if err != nil {
			return nil, fmt.Errorf("%w: fecha inválida %q (usa +Nd o -Nd)", ErrInvalidInput, raw)
		}
		d := today.AddDate(0, 0, days)
		return &d, nil
	}

	parsed, err := time.Parse(time.DateOnly, trimmed)
	if err != nil {
		return nil, fmt.Errorf("%w: fecha inválida %q (usa YYYY-MM-DD, today, tomorrow o +Nd)", ErrInvalidInput, raw)
	}
	d := DateOnly(parsed)
	return &d, nil
}

// DueState classifies a due date for presentation.
type DueState string

const (
	DueStateNone    DueState = "none"
	DueStateOverdue DueState = "overdue"
	DueStateToday   DueState = "today"
	DueStateSoon    DueState = "soon"
	DueStateFuture  DueState = "future"
)

// ClassifyDue reports where a due date stands relative to today.
func ClassifyDue(due *time.Time, now time.Time, loc *time.Location) DueState {
	if due == nil {
		return DueStateNone
	}
	d := DateOnly(*due)
	today := TodayIn(now, loc)
	switch {
	case d.Before(today):
		return DueStateOverdue
	case d.Equal(today):
		return DueStateToday
	case d.After(today.AddDate(0, 0, 7)):
		return DueStateFuture
	default:
		return DueStateSoon
	}
}

// MatchesDue reports whether a task with the given due date matches the filter.
// Terminal statuses are excluded from the "overdue" view.
func (f DueFilter) MatchesDue(due *time.Time, status TaskStatus, now time.Time, loc *time.Location) bool {
	switch f {
	case DueAny:
		return true
	case DueToday:
		return ClassifyDue(due, now, loc) == DueStateToday
	case DueUpcoming:
		state := ClassifyDue(due, now, loc)
		return state == DueStateSoon
	case DueOverdue:
		if status == StatusDone || status == StatusCanceled {
			return false
		}
		return ClassifyDue(due, now, loc) == DueStateOverdue
	default:
		return true
	}
}
