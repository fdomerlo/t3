package service

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

// BudgetService manages time budgets per project/cycle and calculates
// estimated-vs-actual summaries and burn-down series.
type BudgetService struct {
	budgets  domain.TimeBudgetRepository
	projects domain.ProjectRepository
	cycles   domain.CycleRepository
	tasks    domain.TaskRepository
	reports  domain.ReportRepository
	now      Clock
	loc      *time.Location
}

type BudgetOption func(*BudgetService)

func WithBudgetClock(clock Clock) BudgetOption {
	return func(s *BudgetService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithBudgetLocation(loc *time.Location) BudgetOption {
	return func(s *BudgetService) {
		if loc != nil {
			s.loc = loc
		}
	}
}

func NewBudgetService(
	budgets domain.TimeBudgetRepository,
	projects domain.ProjectRepository,
	cycles domain.CycleRepository,
	tasks domain.TaskRepository,
	reports domain.ReportRepository,
	opts ...BudgetOption,
) *BudgetService {
	svc := &BudgetService{
		budgets:  budgets,
		projects: projects,
		cycles:   cycles,
		tasks:    tasks,
		reports:  reports,
		now:      defaultClock,
		loc:      time.Local,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

type BudgetScopeInput struct {
	ProjectKey string
	CycleID    *int64
}

type SetBudgetInput struct {
	ProjectKey    string
	CycleID       *int64
	TargetMinutes int
}

// BurnDownPoint represents a single day on a cycle burn-down chart.
type BurnDownPoint struct {
	Date             string   `json:"date"`
	DayIndex         int      `json:"day_index"`
	IdealMinutes     float64  `json:"ideal_minutes"`
	ActualTrackedMin float64  `json:"actual_tracked_minutes"`
	RemainingMinutes *float64 `json:"remaining_minutes,omitempty"`
	IsFuture         bool     `json:"is_future"`
}

// BudgetSummary combines configured target, task estimates, tracked time, and
// optional cycle burn-down points for a project, cycle, or project+cycle scope.
type BudgetSummary struct {
	ProjectKey           string
	ProjectName          string
	Cycle                *domain.Cycle
	ScopeLabel           string
	HasTarget            bool
	TargetMinutes        int
	Target               time.Duration
	EstimatedMinutes     int
	Estimated            time.Duration
	TaskCount            int
	EstimatedTaskCount   int
	UnestimatedTaskCount int
	CompletedTaskCount   int
	Tracked              time.Duration
	Remaining            time.Duration
	PercentUsed          float64
	EstimatedPercent     float64
	OverBudget           bool
	OverEstimate         bool
	BurnDownBaselineMin  int
	BurnDownSource       string // "target", "estimate", or ""
	BurnDown             []BurnDownPoint
	UpdatedAt            *time.Time
}

func (s *BudgetService) resolveScope(ctx context.Context, projectKey string, cycleID *int64) (*domain.Project, *domain.Cycle, error) {
	normKey := domain.NormalizeProjectKey(projectKey)
	if normKey == "" && cycleID == nil {
		return nil, nil, fmt.Errorf("%w: specify a project and/or cycle", domain.ErrInvalidInput)
	}

	var proj *domain.Project
	if normKey != "" {
		p, err := s.projects.GetProjectByKey(ctx, normKey)
		if err != nil {
			return nil, nil, err
		}
		proj = &p
	}

	var cycle *domain.Cycle
	if cycleID != nil {
		if *cycleID <= 0 {
			return nil, nil, fmt.Errorf("%w: cycle_id must be positive", domain.ErrInvalidInput)
		}
		c, err := s.cycles.GetCycleByID(ctx, *cycleID)
		if err != nil {
			return nil, nil, err
		}
		cycle = &c
	}
	return proj, cycle, nil
}

// Set configures a time budget for a scope. Passing TargetMinutes == 0 clears
// any existing budget for that scope and returns the updated summary.
func (s *BudgetService) Set(ctx context.Context, input SetBudgetInput) (BudgetSummary, error) {
	if input.TargetMinutes < 0 {
		return BudgetSummary{}, fmt.Errorf("%w: target_minutes cannot be negative", domain.ErrInvalidInput)
	}
	proj, cycle, err := s.resolveScope(ctx, input.ProjectKey, input.CycleID)
	if err != nil {
		return BudgetSummary{}, err
	}

	var projID, cycleID *int64
	if proj != nil {
		id := proj.ID
		projID = &id
	}
	if cycle != nil {
		id := cycle.ID
		cycleID = &id
	}

	if input.TargetMinutes == 0 {
		if err := s.budgets.DeleteBudgetByScope(ctx, projID, cycleID); err != nil && !errors.Is(err, domain.ErrBudgetNotFound) {
			return BudgetSummary{}, err
		}
		return s.computeSummary(ctx, proj, cycle, nil, s.loc)
	}

	saved, err := s.budgets.UpsertBudget(ctx, domain.TimeBudget{
		ProjectID:     projID,
		CycleID:       cycleID,
		TargetMinutes: input.TargetMinutes,
		UpdatedAt:     s.now().UTC(),
	})
	if err != nil {
		return BudgetSummary{}, err
	}
	return s.computeSummary(ctx, proj, cycle, &saved, s.loc)
}

// Delete removes a configured time budget for the given scope.
func (s *BudgetService) Delete(ctx context.Context, input BudgetScopeInput) error {
	proj, cycle, err := s.resolveScope(ctx, input.ProjectKey, input.CycleID)
	if err != nil {
		return err
	}
	var projID, cycleID *int64
	if proj != nil {
		id := proj.ID
		projID = &id
	}
	if cycle != nil {
		id := cycle.ID
		cycleID = &id
	}
	return s.budgets.DeleteBudgetByScope(ctx, projID, cycleID)
}

// Summary computes budget status and burn-down for a project, cycle, or both.
// It works even when no target budget is explicitly configured (HasTarget=false).
func (s *BudgetService) Summary(ctx context.Context, input BudgetScopeInput, loc *time.Location) (BudgetSummary, error) {
	if loc == nil {
		loc = s.loc
	}
	if loc == nil {
		loc = time.Local
	}
	proj, cycle, err := s.resolveScope(ctx, input.ProjectKey, input.CycleID)
	if err != nil {
		return BudgetSummary{}, err
	}
	var projID, cycleID *int64
	if proj != nil {
		id := proj.ID
		projID = &id
	}
	if cycle != nil {
		id := cycle.ID
		cycleID = &id
	}
	var target *domain.TimeBudget
	if b, err := s.budgets.GetBudgetByScope(ctx, projID, cycleID); err == nil {
		target = &b
	} else if !errors.Is(err, domain.ErrBudgetNotFound) {
		return BudgetSummary{}, err
	}
	return s.computeSummary(ctx, proj, cycle, target, loc)
}

// List returns summaries for every configured time budget, sorted deterministically.
func (s *BudgetService) List(ctx context.Context, loc *time.Location) ([]BudgetSummary, error) {
	if loc == nil {
		loc = s.loc
	}
	if loc == nil {
		loc = time.Local
	}
	raw, err := s.budgets.ListBudgets(ctx)
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 {
		return []BudgetSummary{}, nil
	}

	projects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	projByID := make(map[int64]domain.Project, len(projects))
	for _, p := range projects {
		projByID[p.ID] = p
	}
	cycles, err := s.cycles.ListCycles(ctx)
	if err != nil {
		return nil, err
	}
	cycleByID := make(map[int64]domain.Cycle, len(cycles))
	for _, c := range cycles {
		cycleByID[c.ID] = c
	}

	out := make([]BudgetSummary, 0, len(raw))
	for i := range raw {
		b := raw[i]
		var proj *domain.Project
		if b.ProjectID != nil {
			p, ok := projByID[*b.ProjectID]
			if !ok {
				continue
			}
			proj = &p
		}
		var cycle *domain.Cycle
		if b.CycleID != nil {
			c, ok := cycleByID[*b.CycleID]
			if !ok {
				continue
			}
			cycle = &c
		}
		if proj == nil && cycle == nil {
			continue
		}
		sum, err := s.computeSummary(ctx, proj, cycle, &b, loc)
		if err != nil {
			return nil, err
		}
		out = append(out, sum)
	}

	sort.Slice(out, func(i, j int) bool {
		if out[i].ScopeLabel != out[j].ScopeLabel {
			return out[i].ScopeLabel < out[j].ScopeLabel
		}
		return out[i].TargetMinutes < out[j].TargetMinutes
	})
	return out, nil
}

func (s *BudgetService) computeSummary(
	ctx context.Context,
	proj *domain.Project,
	cycle *domain.Cycle,
	budget *domain.TimeBudget,
	loc *time.Location,
) (BudgetSummary, error) {
	if loc == nil {
		loc = time.Local
	}
	nowUTC := s.now().UTC()

	sum := BudgetSummary{
		Cycle: cycle,
	}
	var labelParts []string
	var filterProjKey string
	var filterCycleID *int64

	if proj != nil {
		sum.ProjectKey = proj.Key
		sum.ProjectName = proj.Name
		filterProjKey = proj.Key
		labelParts = append(labelParts, "project:"+proj.Key)
	}
	if cycle != nil {
		id := cycle.ID
		filterCycleID = &id
		labelParts = append(labelParts, "cycle:"+cycle.Name)
	}
	sum.ScopeLabel = strings.Join(labelParts, " + ")

	if budget != nil && budget.TargetMinutes > 0 {
		sum.HasTarget = true
		sum.TargetMinutes = budget.TargetMinutes
		sum.Target = time.Duration(budget.TargetMinutes) * time.Minute
		u := budget.UpdatedAt.UTC()
		sum.UpdatedAt = &u
	}

	tasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{
		ProjectKey: filterProjKey,
		CycleID:    filterCycleID,
	})
	if err != nil {
		return BudgetSummary{}, err
	}

	canceledIDs := make(map[int64]bool)
	for _, t := range tasks {
		if t.Status == domain.StatusCanceled {
			canceledIDs[t.ID] = true
			continue
		}
		sum.TaskCount++
		if t.Status == domain.StatusDone {
			sum.CompletedTaskCount++
		}
		if t.EstimateMinutes > 0 {
			sum.EstimatedMinutes += t.EstimateMinutes
			sum.EstimatedTaskCount++
		} else {
			sum.UnestimatedTaskCount++
		}
	}
	sum.Estimated = time.Duration(sum.EstimatedMinutes) * time.Minute

	allRows, err := s.reports.ListTimeEntriesInRange(ctx, domain.ReportFilter{
		ProjectKey: filterProjKey,
		CycleID:    filterCycleID,
	})
	if err != nil {
		return BudgetSummary{}, err
	}

	rows := make([]domain.ReportTimeRow, 0, len(allRows))
	var totalTracked time.Duration
	for _, row := range allRows {
		if canceledIDs[row.Task.ID] || row.Task.Status == domain.StatusCanceled {
			continue
		}
		rows = append(rows, row)
		totalTracked += row.Entry.Duration(nowUTC)
	}
	sum.Tracked = totalTracked

	if sum.HasTarget {
		sum.Remaining = sum.Target - sum.Tracked
		pct := (sum.Tracked.Seconds() / sum.Target.Seconds()) * 100.0
		sum.PercentUsed = round1(pct)
		sum.OverBudget = sum.Tracked > sum.Target
	}
	if sum.Estimated > 0 {
		pct := (sum.Tracked.Seconds() / sum.Estimated.Seconds()) * 100.0
		sum.EstimatedPercent = round1(pct)
		sum.OverEstimate = sum.Tracked > sum.Estimated
	}

	if sum.HasTarget {
		sum.BurnDownBaselineMin = sum.TargetMinutes
		sum.BurnDownSource = "target"
	} else if sum.EstimatedMinutes > 0 {
		sum.BurnDownBaselineMin = sum.EstimatedMinutes
		sum.BurnDownSource = "estimate"
	}

	if cycle != nil && sum.BurnDownBaselineMin > 0 {
		sum.BurnDown = computeCycleBurnDown(*cycle, rows, sum.BurnDownBaselineMin, nowUTC, loc)
	}

	return sum, nil
}

func computeCycleBurnDown(
	cycle domain.Cycle,
	rows []domain.ReportTimeRow,
	baselineMinutes int,
	nowUTC time.Time,
	loc *time.Location,
) []BurnDownPoint {
	startDay := time.Date(cycle.StartDate.Year(), cycle.StartDate.Month(), cycle.StartDate.Day(), 0, 0, 0, 0, loc)
	endDay := time.Date(cycle.EndDate.Year(), cycle.EndDate.Month(), cycle.EndDate.Day(), 0, 0, 0, 0, loc)
	if endDay.Before(startDay) {
		return nil
	}

	localNow := nowUTC.In(loc)
	today := time.Date(localNow.Year(), localNow.Month(), localNow.Day(), 0, 0, 0, 0, loc)

	startCal := time.Date(startDay.Year(), startDay.Month(), startDay.Day(), 0, 0, 0, 0, time.UTC)
	endCal := time.Date(endDay.Year(), endDay.Month(), endDay.Day(), 0, 0, 0, 0, time.UTC)
	totalDays := int(endCal.Sub(startCal).Hours()/24) + 1
	if totalDays <= 0 {
		return nil
	}

	// Accumulate tracked duration per day bucket inside [startDay, endDay].
	// Entries before startDay count as day 0 baseline progress; entries after
	// endDay are clamped into the final day for closed/late-logged cycles.
	dailyTracked := make([]time.Duration, totalDays)
	var preCycleTracked time.Duration

	for _, row := range rows {
		entryStart := row.Entry.StartedAt.UTC()
		entryEnd := nowUTC
		if row.Entry.EndedAt != nil {
			entryEnd = row.Entry.EndedAt.UTC()
		}
		if !entryEnd.After(entryStart) {
			continue
		}

		// Clip against startDay for pre-cycle accumulation.
		cycleStartUTC := startDay.UTC()
		cycleEndExclUTC := endDay.AddDate(0, 0, 1).UTC()
		if entryStart.Before(cycleStartUTC) {
			preEnd := entryEnd
			if cycleStartUTC.Before(preEnd) {
				preEnd = cycleStartUTC
			}
			if preEnd.After(entryStart) {
				preCycleTracked += preEnd.Sub(entryStart)
			}
		}

		for i := 0; i < totalDays; i++ {
			dayStartUTC := startDay.AddDate(0, 0, i).UTC()
			dayEndUTC := startDay.AddDate(0, 0, i+1).UTC()
			s := entryStart
			if dayStartUTC.After(s) {
				s = dayStartUTC
			}
			e := entryEnd
			if dayEndUTC.Before(e) {
				e = dayEndUTC
			}
			if e.After(s) {
				dailyTracked[i] += e.Sub(s)
			}
		}

		// Time logged after cycle end counts on the final day so totals match.
		if entryEnd.After(cycleEndExclUTC) {
			postStart := entryStart
			if cycleEndExclUTC.After(postStart) {
				postStart = cycleEndExclUTC
			}
			if entryEnd.After(postStart) {
				dailyTracked[totalDays-1] += entryEnd.Sub(postStart)
			}
		}
	}

	points := make([]BurnDownPoint, 0, totalDays)
	cumTracked := preCycleTracked
	baseline := float64(baselineMinutes)

	for i := 0; i < totalDays; i++ {
		day := startDay.AddDate(0, 0, i)
		cumTracked += dailyTracked[i]

		var ideal float64
		if totalDays == 1 {
			ideal = 0
		} else {
			ideal = baseline * float64(totalDays-1-i) / float64(totalDays-1)
		}

		isFuture := cycle.Status != domain.CycleStatusClosed && day.After(today)
		pt := BurnDownPoint{
			Date:             day.Format(time.DateOnly),
			DayIndex:         i + 1,
			IdealMinutes:     round1(ideal),
			ActualTrackedMin: round1(cumTracked.Minutes()),
			IsFuture:         isFuture,
		}
		if !isFuture {
			rem := round1(baseline - cumTracked.Minutes())
			pt.RemainingMinutes = &rem
		}
		points = append(points, pt)
	}
	return points
}

func round1(v float64) float64 {
	return math.Round(v*10) / 10
}
