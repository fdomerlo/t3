package domain

import (
	"fmt"
	"time"
)

// FocusSettings holds user-configurable daily/weekly focus time targets and
// continuous-work break reminder intervals. Zero disables a rule.
type FocusSettings struct {
	DailyGoalMinutes  int
	WeeklyGoalMinutes int
	BreakEveryMinutes int
	UpdatedAt         time.Time
}

func (s FocusSettings) Validate() error {
	if s.DailyGoalMinutes < 0 {
		return fmt.Errorf("%w: daily_goal_minutes cannot be negative", ErrInvalidInput)
	}
	if s.WeeklyGoalMinutes < 0 {
		return fmt.Errorf("%w: weekly_goal_minutes cannot be negative", ErrInvalidInput)
	}
	if s.BreakEveryMinutes < 0 {
		return fmt.Errorf("%w: break_every_minutes cannot be negative", ErrInvalidInput)
	}
	return nil
}
