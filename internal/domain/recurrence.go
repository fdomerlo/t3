package domain

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

const (
	RecurrenceNone     = ""
	RecurrenceDaily    = "daily"
	RecurrenceWeekdays = "weekdays"
	RecurrenceWeekly   = "weekly"
	RecurrenceMonthly  = "monthly"
)

// ParseRecurrence validates and normalizes a recurrence specification.
// Accepted values: "", "none", "-", "daily", "weekdays", "weekly", "monthly",
// and custom intervals "<N>d", "<N>w", "<N>m" (1..365).
func ParseRecurrence(raw string) (string, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "", "none", "-":
		return RecurrenceNone, nil
	case "daily", "diaria", "diario", "1d":
		return RecurrenceDaily, nil
	case "weekdays", "laborables", "mon-fri":
		return RecurrenceWeekdays, nil
	case "weekly", "semanal", "1w":
		return RecurrenceWeekly, nil
	case "monthly", "mensual", "1m":
		return RecurrenceMonthly, nil
	}

	if len(norm) >= 2 {
		unit := norm[len(norm)-1]
		numRaw := norm[:len(norm)-1]
		if unit == 'd' || unit == 'w' || unit == 'm' {
			n, err := strconv.Atoi(numRaw)
			if err == nil && n >= 1 && n <= 365 {
				if n == 1 {
					switch unit {
					case 'd':
						return RecurrenceDaily, nil
					case 'w':
						return RecurrenceWeekly, nil
					case 'm':
						return RecurrenceMonthly, nil
					}
				}
				return fmt.Sprintf("%d%c", n, unit), nil
			}
		}
	}

	return "", fmt.Errorf("%w: invalid recurrence %q (use daily, weekdays, weekly, monthly, Nd, Nw, Nm, or none)", ErrInvalidInput, raw)
}

// NextOccurrenceDate calculates the next date-only due date for a recurring task
// completed at completedAt. If currentDue is still in the future relative to the
// completion day, the next date advances from currentDue; otherwise from today.
func NextOccurrenceDate(rule string, completedAt time.Time, currentDue *time.Time, loc *time.Location) (*time.Time, error) {
	norm, err := ParseRecurrence(rule)
	if err != nil {
		return nil, err
	}
	if norm == RecurrenceNone {
		return nil, nil
	}

	if completedAt.IsZero() {
		completedAt = time.Now().UTC()
	}
	base := TodayIn(completedAt, loc)
	if currentDue != nil && !currentDue.IsZero() {
		dueDay := DateOnly(*currentDue)
		if dueDay.After(base) {
			base = dueDay
		}
	}

	var next time.Time
	switch norm {
	case RecurrenceDaily:
		next = base.AddDate(0, 0, 1)
	case RecurrenceWeekly:
		next = base.AddDate(0, 0, 7)
	case RecurrenceMonthly:
		next = addMonthsClamped(base, 1)
	case RecurrenceWeekdays:
		next = base.AddDate(0, 0, 1)
		for next.Weekday() == time.Saturday || next.Weekday() == time.Sunday {
			next = next.AddDate(0, 0, 1)
		}
	default:
		unit := norm[len(norm)-1]
		n, _ := strconv.Atoi(norm[:len(norm)-1])
		switch unit {
		case 'd':
			next = base.AddDate(0, 0, n)
		case 'w':
			next = base.AddDate(0, 0, 7*n)
		case 'm':
			next = addMonthsClamped(base, n)
		}
	}

	d := DateOnly(next)
	return &d, nil
}

func addMonthsClamped(d time.Time, months int) time.Time {
	year, month, day := d.Date()
	totalMonths := (year*12 + int(month) - 1) + months
	targetYear := totalMonths / 12
	targetMonth := time.Month(totalMonths%12 + 1)
	lastDay := daysInMonth(targetYear, targetMonth)
	if day > lastDay {
		day = lastDay
	}
	return time.Date(targetYear, targetMonth, day, 0, 0, 0, 0, time.UTC)
}

func daysInMonth(year int, month time.Month) int {
	return time.Date(year, month+1, 0, 0, 0, 0, 0, time.UTC).Day()
}
