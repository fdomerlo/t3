package service

import (
	"context"
	"math"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

type GoalService struct {
	repo    domain.FocusGoalRepository
	reports *ReportService
	now     Clock
	loc     *time.Location
}

type GoalOption func(*GoalService)

func WithGoalClock(clock Clock) GoalOption {
	return func(s *GoalService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithGoalLocation(loc *time.Location) GoalOption {
	return func(s *GoalService) {
		if loc != nil {
			s.loc = loc
		}
	}
}

func NewGoalService(repo domain.FocusGoalRepository, reports *ReportService, opts ...GoalOption) *GoalService {
	svc := &GoalService{
		repo:    repo,
		reports: reports,
		now:     defaultClock,
		loc:     time.Local,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

func (s *GoalService) GetSettings(ctx context.Context) (domain.FocusSettings, error) {
	return s.repo.GetFocusSettings(ctx)
}

type SetGoalsInput struct {
	DailyGoalMinutes  *int
	WeeklyGoalMinutes *int
	BreakEveryMinutes *int
}

func (s *GoalService) SetGoals(ctx context.Context, input SetGoalsInput) (domain.FocusSettings, error) {
	cur, err := s.repo.GetFocusSettings(ctx)
	if err != nil {
		return domain.FocusSettings{}, err
	}
	if input.DailyGoalMinutes != nil {
		cur.DailyGoalMinutes = *input.DailyGoalMinutes
	}
	if input.WeeklyGoalMinutes != nil {
		cur.WeeklyGoalMinutes = *input.WeeklyGoalMinutes
	}
	if input.BreakEveryMinutes != nil {
		cur.BreakEveryMinutes = *input.BreakEveryMinutes
	}
	cur.UpdatedAt = s.now().UTC()
	return s.repo.SaveFocusSettings(ctx, cur)
}

type FocusProgress struct {
	Settings      domain.FocusSettings
	TodayTracked  time.Duration
	WeekTracked   time.Duration
	DailyGoal     time.Duration
	WeeklyGoal    time.Duration
	DailyPercent  float64
	WeeklyPercent float64
	DailyMet      bool
	WeeklyMet     bool
}

func (s *GoalService) Progress(ctx context.Context, loc *time.Location) (FocusProgress, error) {
	if loc == nil {
		loc = s.loc
	}
	if loc == nil {
		loc = time.Local
	}
	settings, err := s.repo.GetFocusSettings(ctx)
	if err != nil {
		return FocusProgress{}, err
	}

	var todayTracked, weekTracked time.Duration
	if s.reports != nil {
		todayRep, err := s.reports.Generate(ctx, ReportInput{
			Period:   PeriodToday,
			Location: loc,
		})
		if err != nil {
			return FocusProgress{}, err
		}
		weekRep, err := s.reports.Generate(ctx, ReportInput{
			Period:   PeriodWeek,
			Location: loc,
		})
		if err != nil {
			return FocusProgress{}, err
		}
		todayTracked = todayRep.TotalDuration
		weekTracked = weekRep.TotalDuration
	}

	dailyGoal := time.Duration(settings.DailyGoalMinutes) * time.Minute
	weeklyGoal := time.Duration(settings.WeeklyGoalMinutes) * time.Minute

	out := FocusProgress{
		Settings:     settings,
		TodayTracked: todayTracked,
		WeekTracked:  weekTracked,
		DailyGoal:    dailyGoal,
		WeeklyGoal:   weeklyGoal,
	}
	if dailyGoal > 0 {
		pct := (todayTracked.Seconds() / dailyGoal.Seconds()) * 100.0
		out.DailyPercent = math.Round(pct*10) / 10
		out.DailyMet = todayTracked >= dailyGoal
	}
	if weeklyGoal > 0 {
		pct := (weekTracked.Seconds() / weeklyGoal.Seconds()) * 100.0
		out.WeeklyPercent = math.Round(pct*10) / 10
		out.WeeklyMet = weekTracked >= weeklyGoal
	}
	return out, nil
}
