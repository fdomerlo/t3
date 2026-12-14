package service

import (
	"context"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

const (
	PeriodToday     = "today"
	PeriodYesterday = "yesterday"
	PeriodWeek      = "week"
	PeriodCustom    = "custom"
)

type ReportService struct {
	reports domain.ReportRepository
	now     Clock
	loc     *time.Location
}

type ReportOption func(*ReportService)

func WithReportClock(clock Clock) ReportOption {
	return func(s *ReportService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithReportLocation(loc *time.Location) ReportOption {
	return func(s *ReportService) {
		if loc != nil {
			s.loc = loc
		}
	}
}

func NewReportService(reports domain.ReportRepository, opts ...ReportOption) *ReportService {
	svc := &ReportService{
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

type ReportInput struct {
	Period     string
	From       string
	To         string
	ProjectKey string
	CycleID    *int64
	Location   *time.Location
}

type ProjectReportItem struct {
	ProjectKey  string
	ProjectName string
	Duration    time.Duration
	TaskCount   int
}

type TaskReportItem struct {
	Task              domain.Task
	ProjectKey        string
	Duration          time.Duration
	EstimateMinutes   int
	CompliancePercent float64
	HasEstimate       bool
}

type Report struct {
	Period         string
	From           time.Time // inclusive start in target location
	To             time.Time // exclusive end in target location
	Location       *time.Location
	TotalDuration  time.Duration
	ByProject      []ProjectReportItem
	ByTask         []TaskReportItem
	CompletedTasks []domain.Task
}

func (s *ReportService) Generate(ctx context.Context, input ReportInput) (Report, error) {
	loc := input.Location
	if loc == nil {
		loc = s.loc
	}
	if loc == nil {
		loc = time.Local
	}

	nowUTC := s.now().UTC()
	fromLocal, toLocal, resolvedPeriod, err := ResolveReportRange(nowUTC, loc, input.Period, input.From, input.To)
	if err != nil {
		return Report{}, err
	}

	filter := domain.ReportFilter{
		From:       fromLocal.UTC(),
		To:         toLocal.UTC(),
		ProjectKey: domain.NormalizeProjectKey(input.ProjectKey),
		CycleID:    input.CycleID,
	}

	rows, err := s.reports.ListTimeEntriesInRange(ctx, filter)
	if err != nil {
		return Report{}, err
	}

	completedTasks, err := s.reports.ListCompletedTasksInRange(ctx, filter)
	if err != nil {
		return Report{}, err
	}

	type projAgg struct {
		key   string
		name  string
		dur   time.Duration
		tasks map[int64]struct{}
	}
	type taskAgg struct {
		task       domain.Task
		projectKey string
		dur        time.Duration
	}

	projMap := make(map[string]*projAgg)
	taskMap := make(map[int64]*taskAgg)
	var totalDuration time.Duration

	fromUTC := filter.From
	toUTC := filter.To

	for _, row := range rows {
		startUTC := row.Entry.StartedAt.UTC()
		endUTC := nowUTC
		if row.Entry.EndedAt != nil {
			endUTC = row.Entry.EndedAt.UTC()
		}

		effStart := startUTC
		if fromUTC.After(effStart) {
			effStart = fromUTC
		}
		effEnd := endUTC
		if toUTC.Before(effEnd) {
			effEnd = toUTC
		}

		if !effEnd.After(effStart) {
			continue
		}
		overlap := effEnd.Sub(effStart)
		totalDuration += overlap

		pa, ok := projMap[row.ProjectKey]
		if !ok {
			pa = &projAgg{
				key:   row.ProjectKey,
				name:  row.ProjectName,
				tasks: make(map[int64]struct{}),
			}
			projMap[row.ProjectKey] = pa
		}
		pa.dur += overlap
		pa.tasks[row.Task.ID] = struct{}{}

		ta, ok := taskMap[row.Task.ID]
		if !ok {
			ta = &taskAgg{
				task:       row.Task,
				projectKey: row.ProjectKey,
			}
			taskMap[row.Task.ID] = ta
		}
		ta.dur += overlap
	}

	byProject := make([]ProjectReportItem, 0, len(projMap))
	for _, pa := range projMap {
		byProject = append(byProject, ProjectReportItem{
			ProjectKey:  pa.key,
			ProjectName: pa.name,
			Duration:    pa.dur,
			TaskCount:   len(pa.tasks),
		})
	}
	sort.Slice(byProject, func(i, j int) bool {
		if byProject[i].Duration != byProject[j].Duration {
			return byProject[i].Duration > byProject[j].Duration
		}
		return byProject[i].ProjectKey < byProject[j].ProjectKey
	})

	byTask := make([]TaskReportItem, 0, len(taskMap))
	for _, ta := range taskMap {
		item := TaskReportItem{
			Task:            ta.task,
			ProjectKey:      ta.projectKey,
			Duration:        ta.dur,
			EstimateMinutes: ta.task.EstimateMinutes,
			HasEstimate:     ta.task.EstimateMinutes > 0,
		}
		if item.HasEstimate {
			pct := (ta.dur.Minutes() / float64(ta.task.EstimateMinutes)) * 100.0
			item.CompliancePercent = math.Round(pct*10) / 10
		}
		byTask = append(byTask, item)
	}
	sort.Slice(byTask, func(i, j int) bool {
		if byTask[i].Duration != byTask[j].Duration {
			return byTask[i].Duration > byTask[j].Duration
		}
		return byTask[i].Task.Code < byTask[j].Task.Code
	})

	return Report{
		Period:         resolvedPeriod,
		From:           fromLocal,
		To:             toLocal,
		Location:       loc,
		TotalDuration:  totalDuration,
		ByProject:      byProject,
		ByTask:         byTask,
		CompletedTasks: completedTasks,
	}, nil
}

// ResolveReportRange computes the inclusive start and exclusive end instants in loc.
func ResolveReportRange(
	nowUTC time.Time,
	loc *time.Location,
	period string,
	fromStr string,
	toStr string,
) (time.Time, time.Time, string, error) {
	if loc == nil {
		loc = time.Local
	}
	period = strings.ToLower(strings.TrimSpace(period))
	fromStr = strings.TrimSpace(fromStr)
	toStr = strings.TrimSpace(toStr)

	if fromStr != "" || toStr != "" {
		if period != "" && period != PeriodCustom {
			return time.Time{}, time.Time{}, "", fmt.Errorf("%w: cannot combine --period with --from/--to", domain.ErrInvalidInput)
		}
		if fromStr == "" {
			fromStr = toStr
		}
		if toStr == "" {
			toStr = fromStr
		}
		fromDate, err := time.ParseInLocation(time.DateOnly, fromStr, loc)
		if err != nil {
			return time.Time{}, time.Time{}, "", fmt.Errorf("%w: invalid --from date %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, fromStr)
		}
		toDate, err := time.ParseInLocation(time.DateOnly, toStr, loc)
		if err != nil {
			return time.Time{}, time.Time{}, "", fmt.Errorf("%w: invalid --to date %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, toStr)
		}
		if toDate.Before(fromDate) {
			return time.Time{}, time.Time{}, "", fmt.Errorf("%w: --to cannot be before --from", domain.ErrInvalidInput)
		}
		return fromDate, toDate.AddDate(0, 0, 1), PeriodCustom, nil
	}

	if period == "" {
		period = PeriodToday
	}

	localNow := nowUTC.In(loc)
	todayStart := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	switch period {
	case PeriodToday:
		return todayStart, todayStart.AddDate(0, 0, 1), PeriodToday, nil
	case PeriodYesterday:
		return todayStart.AddDate(0, 0, -1), todayStart, PeriodYesterday, nil
	case PeriodWeek:
		// ISO week starts on Monday.
		offset := (int(localNow.Weekday()) + 6) % 7
		weekStart := todayStart.AddDate(0, 0, -offset)
		return weekStart, weekStart.AddDate(0, 0, 7), PeriodWeek, nil
	default:
		return time.Time{}, time.Time{}, "", fmt.Errorf("%w: invalid period %q (use today, yesterday, or week)", domain.ErrInvalidInput, period)
	}
}
