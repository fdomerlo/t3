package service

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

type AgendaInput struct {
	Date       string
	ProjectKey string
	CycleID    *int64
	Location   *time.Location
}

type AgendaTaskItem struct {
	Task         domain.Task
	ProjectKey   string
	TrackedOnDay time.Duration
	TrackedTotal time.Duration
}

type TimelineBlock struct {
	EntryID    int64
	TaskID     int64
	TaskCode   string
	TaskTitle  string
	ProjectKey string
	Note       string
	StartLocal time.Time
	EndLocal   time.Time
	Duration   time.Duration
	Active     bool
}

type CalendarEvent struct {
	UID        string
	Summary    string
	Location   string
	StartLocal time.Time
	EndLocal   time.Time
	AllDay     bool
}

// CalendarProvider supplies optional read-only calendar events overlapping [from, to).
type CalendarProvider interface {
	ListCalendarEvents(ctx context.Context, from, to time.Time) ([]CalendarEvent, error)
}

type DailyAgenda struct {
	Date             time.Time
	IsToday          bool
	Location         *time.Location
	PlannedMinutes   int
	OverdueMinutes   int
	TrackedOnDay     time.Duration
	OverdueTasks     []AgendaTaskItem
	PlannedTasks     []AgendaTaskItem
	UnscheduledTasks []AgendaTaskItem
	CompletedTasks   []domain.Task
	Timeline         []TimelineBlock
	CalendarEvents   []CalendarEvent
	CalendarError    string
}

type AgendaService struct {
	tasks    domain.TaskRepository
	timers   domain.TimeEntryRepository
	projects domain.ProjectRepository
	reports  domain.ReportRepository
	calendar CalendarProvider
	now      Clock
	loc      *time.Location
}

type AgendaOption func(*AgendaService)

func WithAgendaClock(clock Clock) AgendaOption {
	return func(s *AgendaService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithAgendaLocation(loc *time.Location) AgendaOption {
	return func(s *AgendaService) {
		if loc != nil {
			s.loc = loc
		}
	}
}

func WithAgendaCalendarProvider(provider CalendarProvider) AgendaOption {
	return func(s *AgendaService) {
		s.calendar = provider
	}
}

func NewAgendaService(
	tasks domain.TaskRepository,
	timers domain.TimeEntryRepository,
	projects domain.ProjectRepository,
	reports domain.ReportRepository,
	opts ...AgendaOption,
) *AgendaService {
	svc := &AgendaService{
		tasks:    tasks,
		timers:   timers,
		projects: projects,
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

func (s *AgendaService) BuildAgenda(ctx context.Context, input AgendaInput) (DailyAgenda, error) {
	loc := input.Location
	if loc == nil {
		loc = s.loc
	}
	if loc == nil {
		loc = time.Local
	}

	nowUTC := s.now().UTC()
	today := domain.TodayIn(nowUTC, loc)
	targetDate := today
	if trimmed := strings.TrimSpace(input.Date); trimmed != "" {
		parsed, err := domain.ParseDueDate(trimmed, nowUTC, loc)
		if err != nil {
			return DailyAgenda{}, err
		}
		if parsed != nil {
			targetDate = *parsed
		}
	}

	dayStartLocal := time.Date(targetDate.Year(), targetDate.Month(), targetDate.Day(), 0, 0, 0, 0, loc)
	dayEndLocal := dayStartLocal.AddDate(0, 0, 1)
	fromUTC := dayStartLocal.UTC()
	toUTC := dayEndLocal.UTC()

	normProject := domain.NormalizeProjectKey(input.ProjectKey)
	reportFilter := domain.ReportFilter{
		From:       fromUTC,
		To:         toUTC,
		ProjectKey: normProject,
		CycleID:    input.CycleID,
	}

	rows, err := s.reports.ListTimeEntriesInRange(ctx, reportFilter)
	if err != nil {
		return DailyAgenda{}, err
	}
	completed, err := s.reports.ListCompletedTasksInRange(ctx, reportFilter)
	if err != nil {
		return DailyAgenda{}, err
	}
	openTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{
		ProjectKey: normProject,
		CycleID:    input.CycleID,
		OnlyOpen:   true,
	})
	if err != nil {
		return DailyAgenda{}, err
	}
	projects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return DailyAgenda{}, err
	}
	projectKeys := make(map[int64]string, len(projects))
	for _, p := range projects {
		projectKeys[p.ID] = p.Key
	}

	totals, err := s.timers.TotalDurationsByTask(ctx, nowUTC)
	if err != nil {
		return DailyAgenda{}, err
	}

	trackedDayByTask := make(map[int64]time.Duration)
	var trackedOnDay time.Duration
	var timeline []TimelineBlock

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

		dur := effEnd.Sub(effStart)
		trackedOnDay += dur
		trackedDayByTask[row.Task.ID] += dur
		timeline = append(timeline, TimelineBlock{
			EntryID:    row.Entry.ID,
			TaskID:     row.Task.ID,
			TaskCode:   row.Task.Code,
			TaskTitle:  row.Task.Title,
			ProjectKey: row.ProjectKey,
			Note:       row.Entry.Note,
			StartLocal: effStart.In(loc),
			EndLocal:   effEnd.In(loc),
			Duration:   dur,
			Active:     row.Entry.IsActive(),
		})
	}

	isToday := targetDate.Equal(today)
	var overdueTasks, plannedTasks, unscheduledTasks []AgendaTaskItem
	plannedMinutes := 0
	overdueMinutes := 0

	for _, t := range openTasks {
		item := AgendaTaskItem{
			Task:         t,
			ProjectKey:   projectKeys[t.ProjectID],
			TrackedOnDay: trackedDayByTask[t.ID],
			TrackedTotal: totals[t.ID],
		}
		if t.DueDate == nil {
			unscheduledTasks = append(unscheduledTasks, item)
			continue
		}
		dueDay := domain.DateOnly(*t.DueDate)
		switch {
		case isToday && dueDay.Before(targetDate):
			overdueTasks = append(overdueTasks, item)
			overdueMinutes += t.EstimateMinutes
		case dueDay.Equal(targetDate):
			plannedTasks = append(plannedTasks, item)
			plannedMinutes += t.EstimateMinutes
		}
	}

	sortAgendaTasks(overdueTasks)
	sortAgendaTasks(plannedTasks)
	sortAgendaTasks(unscheduledTasks)

	var (
		calEvents []CalendarEvent
		calErr    string
	)
	if s.calendar != nil {
		if err := ctx.Err(); err != nil {
			return DailyAgenda{}, err
		}
		evs, err := s.calendar.ListCalendarEvents(ctx, fromUTC, toUTC)
		if err != nil {
			if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
				return DailyAgenda{}, err
			}
			calErr = err.Error()
		} else {
			targetStr := targetDate.Format(time.DateOnly)
			calEvents = make([]CalendarEvent, 0, len(evs))
			for _, ev := range evs {
				if ev.AllDay {
					startDay := ev.StartLocal.UTC().Format(time.DateOnly)
					endDay := ev.EndLocal.UTC().Format(time.DateOnly)
					// Skip all-day events belonging solely to adjacent UTC days in non-UTC timezones.
					if targetStr < startDay || targetStr >= endDay {
						continue
					}
					calEvents = append(calEvents, ev)
					continue
				}
				ev.StartLocal = ev.StartLocal.In(loc)
				ev.EndLocal = ev.EndLocal.In(loc)
				calEvents = append(calEvents, ev)
			}
		}
	}

	return DailyAgenda{
		Date:             targetDate,
		IsToday:          isToday,
		Location:         loc,
		PlannedMinutes:   plannedMinutes,
		OverdueMinutes:   overdueMinutes,
		TrackedOnDay:     trackedOnDay,
		OverdueTasks:     overdueTasks,
		PlannedTasks:     plannedTasks,
		UnscheduledTasks: unscheduledTasks,
		CompletedTasks:   completed,
		Timeline:         timeline,
		CalendarEvents:   calEvents,
		CalendarError:    calErr,
	}, nil
}

// PlanTasks sets or clears the target due date across one or more task references.
// target accepts today, tomorrow, YYYY-MM-DD, +Nd, or none/clear.
func (s *AgendaService) PlanTasks(ctx context.Context, refs []string, target string) ([]domain.Task, error) {
	if len(refs) == 0 {
		return nil, fmt.Errorf("%w: at least one task reference is required", domain.ErrInvalidInput)
	}
	norm := strings.ToLower(strings.TrimSpace(target))
	if norm == "" {
		norm = "today"
	}
	var parsedDue *time.Time
	if norm != "none" && norm != "clear" && norm != "-" {
		d, err := domain.ParseDueDate(norm, s.now().UTC(), s.loc)
		if err != nil {
			return nil, err
		}
		parsedDue = d
	}

	seen := make(map[int64]bool, len(refs))
	resolved := make([]domain.Task, 0, len(refs))
	for _, ref := range refs {
		t, err := resolveTaskRef(ctx, s.tasks, ref)
		if err != nil {
			return nil, err
		}
		if seen[t.ID] {
			continue
		}
		seen[t.ID] = true
		resolved = append(resolved, t)
	}

	now := s.now().UTC()
	out := make([]domain.Task, 0, len(resolved))
	for _, task := range resolved {
		if parsedDue != nil {
			due := domain.DateOnly(*parsedDue)
			task.DueDate = &due
		} else {
			task.DueDate = nil
		}
		task.UpdatedAt = now
		updated, err := s.tasks.UpdateTask(ctx, task)
		if err != nil {
			return nil, err
		}
		out = append(out, updated)
	}
	return out, nil
}

func sortAgendaTasks(items []AgendaTaskItem) {
	sort.Slice(items, func(i, j int) bool {
		a, b := items[i].Task, items[j].Task
		aActive := a.Status == domain.StatusInProgress
		bActive := b.Status == domain.StatusInProgress
		if aActive != bActive {
			return aActive
		}
		if a.Priority != b.Priority {
			return a.Priority > b.Priority
		}
		if (a.DueDate != nil) != (b.DueDate != nil) {
			return a.DueDate != nil
		}
		if a.DueDate != nil && b.DueDate != nil && !a.DueDate.Equal(*b.DueDate) {
			return a.DueDate.Before(*b.DueDate)
		}
		return a.ID < b.ID
	})
}
