package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

var _ domain.FocusGoalRepository = (*Store)(nil)

func (s *Store) GetFocusSettings(ctx context.Context) (domain.FocusSettings, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT daily_goal_minutes, weekly_goal_minutes, break_every_minutes, updated_at
		 FROM focus_settings
		 WHERE id = 1`,
	)
	var (
		out        domain.FocusSettings
		updatedStr string
	)
	err := row.Scan(&out.DailyGoalMinutes, &out.WeeklyGoalMinutes, &out.BreakEveryMinutes, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.FocusSettings{}, nil
	}
	if err != nil {
		return domain.FocusSettings{}, fmt.Errorf("get focus settings: %w", err)
	}
	out.UpdatedAt, err = parseTime(updatedStr)
	if err != nil {
		return domain.FocusSettings{}, fmt.Errorf("parse focus settings updated_at: %w", err)
	}
	return out, nil
}

func (s *Store) SaveFocusSettings(ctx context.Context, settings domain.FocusSettings) (domain.FocusSettings, error) {
	if err := settings.Validate(); err != nil {
		return domain.FocusSettings{}, err
	}
	updatedAt := settings.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}
	settings.UpdatedAt = updatedAt

	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO focus_settings (id, daily_goal_minutes, weekly_goal_minutes, break_every_minutes, updated_at)
		 VALUES (1, ?, ?, ?, ?)
		 ON CONFLICT(id) DO UPDATE SET
			daily_goal_minutes = excluded.daily_goal_minutes,
			weekly_goal_minutes = excluded.weekly_goal_minutes,
			break_every_minutes = excluded.break_every_minutes,
			updated_at = excluded.updated_at`,
		settings.DailyGoalMinutes,
		settings.WeeklyGoalMinutes,
		settings.BreakEveryMinutes,
		formatTime(updatedAt),
	); err != nil {
		return domain.FocusSettings{}, fmt.Errorf("save focus settings: %w", err)
	}
	return s.GetFocusSettings(ctx)
}
