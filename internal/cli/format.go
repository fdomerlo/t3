package cli

import (
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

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
