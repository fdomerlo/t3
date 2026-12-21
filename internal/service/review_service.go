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

type CarryOverAction string

const (
	ActionCarryOver CarryOverAction = "carry_over"
	ActionBacklog   CarryOverAction = "backlog"
	ActionDone      CarryOverAction = "done"
	ActionKeep      CarryOverAction = "keep"
)

func (a CarryOverAction) Valid() bool {
	switch a {
	case ActionCarryOver, ActionBacklog, ActionDone, ActionKeep:
		return true
	default:
		return false
	}
}

func (a CarryOverAction) Next() CarryOverAction {
	switch a {
	case ActionCarryOver:
		return ActionBacklog
	case ActionBacklog:
		return ActionDone
	case ActionDone:
		return ActionKeep
	default:
		return ActionCarryOver
	}
}

func ParseCarryOverAction(raw string) (CarryOverAction, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	switch norm {
	case "carry_over", "carry-over", "carry", "tomorrow":
		return ActionCarryOver, nil
	case "backlog":
		return ActionBacklog, nil
	case "done":
		return ActionDone, nil
	case "keep":
		return ActionKeep, nil
	default:
		return "", fmt.Errorf("%w: invalid daily review action %q", domain.ErrInvalidInput, raw)
	}
}

type PendingReviewItem struct {
	Task        domain.Task
	HasTimeLogs bool
	TodaySpent  time.Duration
}

type DailyReview struct {
	Report       Report
	PendingTasks []PendingReviewItem
	ActiveTimer  TimerStatus
}

type DailyReviewInput struct {
	ProjectKey string
	CycleID    *int64
	Location   *time.Location
}

type TaskCloseDecision struct {
	Ref    string
	Action CarryOverAction
}

type CloseDayInput struct {
	Decisions       []TaskCloseDecision
	CarryAllPending bool
	StopActiveTimer bool
	ProjectKey      string
	CycleID         *int64
	Location        *time.Location
}

type CloseDayOutcome struct {
	CarriedOver       []domain.Task
	MovedToBacklog    []domain.Task
	Completed         []domain.Task
	Kept              []domain.Task
	StoppedTimerTask  *domain.Task
	PostCloseSummary  DailyReview
}

type ReviewService struct {
	reports  *ReportService
	tasks    domain.TaskRepository
	taskSvc  *TaskService
	timers   domain.TimeEntryRepository
	projects domain.ProjectRepository
	now      Clock
	loc      *time.Location
}

type ReviewOption func(*ReviewService)

func WithReviewTaskService(taskSvc *TaskService) ReviewOption {
	return func(s *ReviewService) {
		if taskSvc != nil {
			s.taskSvc = taskSvc
		}
	}
}

func WithReviewClock(clock Clock) ReviewOption {
	return func(s *ReviewService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithReviewLocation(loc *time.Location) ReviewOption {
	return func(s *ReviewService) {
		if loc != nil {
			s.loc = loc
		}
	}
}

func NewReviewService(
	reports *ReportService,
	tasks domain.TaskRepository,
	timers domain.TimeEntryRepository,
	projects domain.ProjectRepository,
	opts ...ReviewOption,
) *ReviewService {
	svc := &ReviewService{
		reports:  reports,
		tasks:    tasks,
		timers:   timers,
		projects: projects,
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

func (s *ReviewService) GetDailyReview(ctx context.Context, input DailyReviewInput) (DailyReview, error) {
	loc := input.Location
	if loc == nil {
		loc = s.loc
	}
	if loc == nil {
		loc = time.Local
	}

	rep, err := s.reports.Generate(ctx, ReportInput{
		Period:     PeriodToday,
		ProjectKey: input.ProjectKey,
		CycleID:    input.CycleID,
		Location:   loc,
	})
	if err != nil {
		return DailyReview{}, err
	}

	filter := domain.TaskFilter{
		ProjectKey: domain.NormalizeProjectKey(input.ProjectKey),
		CycleID:    input.CycleID,
	}
	allTasks, err := s.tasks.ListTasks(ctx, filter)
	if err != nil {
		return DailyReview{}, err
	}

	todayByTask := make(map[int64]time.Duration, len(rep.ByTask))
	for _, item := range rep.ByTask {
		todayByTask[item.Task.ID] = item.Duration
	}

	var pending []PendingReviewItem
	for _, t := range allTasks {
		if t.Status != domain.StatusTodo && t.Status != domain.StatusInProgress {
			continue
		}
		spent, ok := todayByTask[t.ID]
		pending = append(pending, PendingReviewItem{
			Task:        t,
			HasTimeLogs: ok,
			TodaySpent:  spent,
		})
	}

	sort.Slice(pending, func(i, j int) bool {
		// in_progress tasks first, then higher priority, then ID.
		ipI := pending[i].Task.Status == domain.StatusInProgress
		ipJ := pending[j].Task.Status == domain.StatusInProgress
		if ipI != ipJ {
			return ipI
		}
		if pending[i].Task.Priority != pending[j].Task.Priority {
			return pending[i].Task.Priority > pending[j].Task.Priority
		}
		return pending[i].Task.ID < pending[j].Task.ID
	})

	activeStatus, err := s.activeTimerStatus(ctx)
	if err != nil {
		return DailyReview{}, err
	}

	return DailyReview{
		Report:       rep,
		PendingTasks: pending,
		ActiveTimer:  activeStatus,
	}, nil
}

func (s *ReviewService) CloseDay(ctx context.Context, input CloseDayInput) (CloseDayOutcome, error) {
	var outcome CloseDayOutcome

	decisions := make([]TaskCloseDecision, 0, len(input.Decisions))
	seenTaskIDs := make(map[int64]struct{})

	for _, dec := range input.Decisions {
		if !dec.Action.Valid() {
			return CloseDayOutcome{}, fmt.Errorf("%w: invalid close-day action %q", domain.ErrInvalidInput, dec.Action)
		}
		task, err := resolveTaskRef(ctx, s.tasks, dec.Ref)
		if err != nil {
			return CloseDayOutcome{}, err
		}
		if _, dup := seenTaskIDs[task.ID]; dup {
			continue
		}
		seenTaskIDs[task.ID] = struct{}{}
		decisions = append(decisions, TaskCloseDecision{
			Ref:    task.Code,
			Action: dec.Action,
		})
	}

	if input.StopActiveTimer && s.timers != nil {
		stopped, err := s.timers.StopActiveTimer(ctx, s.now().UTC())
		if err != nil && !errors.Is(err, domain.ErrNoActiveTimer) {
			return CloseDayOutcome{}, err
		}
		if err == nil {
			t := stopped.Task
			outcome.StoppedTimerTask = &t
		}
	}

	if input.CarryAllPending {
		pendingTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{
			ProjectKey: domain.NormalizeProjectKey(input.ProjectKey),
			CycleID:    input.CycleID,
		})
		if err != nil {
			return CloseDayOutcome{}, err
		}
		for _, t := range pendingTasks {
			if t.Status != domain.StatusTodo && t.Status != domain.StatusInProgress {
				continue
			}
			if _, already := seenTaskIDs[t.ID]; already {
				continue
			}
			seenTaskIDs[t.ID] = struct{}{}
			decisions = append(decisions, TaskCloseDecision{
				Ref:    t.Code,
				Action: ActionCarryOver,
			})
		}
	}

	now := s.now().UTC()
	for _, dec := range decisions {
		task, err := resolveTaskRef(ctx, s.tasks, dec.Ref)
		if err != nil {
			return CloseDayOutcome{}, err
		}

		switch dec.Action {
		case ActionCarryOver:
			// Carry over to tomorrow: reset in_progress back to todo so tomorrow starts with a clean active queue.
			if task.Status == domain.StatusInProgress {
				if s.timers != nil {
					if _, err := s.timers.StopActiveTimerForTask(ctx, task.ID, now); err != nil {
						return CloseDayOutcome{}, err
					}
				}
				task, err = s.tasks.UpdateTaskStatus(ctx, task.ID, domain.StatusTodo, now, nil)
				if err != nil {
					return CloseDayOutcome{}, err
				}
			}
			outcome.CarriedOver = append(outcome.CarriedOver, task)

		case ActionBacklog:
			if task.Status != domain.StatusBacklog {
				if s.timers != nil {
					if _, err := s.timers.StopActiveTimerForTask(ctx, task.ID, now); err != nil {
						return CloseDayOutcome{}, err
					}
				}
				task, err = s.tasks.UpdateTaskStatus(ctx, task.ID, domain.StatusBacklog, now, nil)
				if err != nil {
					return CloseDayOutcome{}, err
				}
			}
			outcome.MovedToBacklog = append(outcome.MovedToBacklog, task)

		case ActionDone:
			if task.Status != domain.StatusDone {
				if s.taskSvc != nil {
					task, err = s.taskSvc.UpdateTaskStatus(ctx, task.Code, domain.StatusDone)
					if err != nil {
						return CloseDayOutcome{}, err
					}
				} else {
					completedAt := now
					task, err = s.tasks.UpdateTaskStatus(ctx, task.ID, domain.StatusDone, now, &completedAt)
					if err != nil {
						return CloseDayOutcome{}, err
					}
					if s.timers != nil {
						if _, err := s.timers.StopActiveTimerForTask(ctx, task.ID, now); err != nil {
							return CloseDayOutcome{}, err
						}
					}
				}
			}
			outcome.Completed = append(outcome.Completed, task)

		case ActionKeep:
			outcome.Kept = append(outcome.Kept, task)
		}
	}

	summary, err := s.GetDailyReview(ctx, DailyReviewInput{
		ProjectKey: input.ProjectKey,
		CycleID:    input.CycleID,
		Location:   input.Location,
	})
	if err != nil {
		return CloseDayOutcome{}, err
	}
	outcome.PostCloseSummary = summary
	return outcome, nil
}

func (s *ReviewService) activeTimerStatus(ctx context.Context) (TimerStatus, error) {
	if s.timers == nil {
		return TimerStatus{}, nil
	}
	active, err := s.timers.GetActiveTimer(ctx)
	if err != nil {
		if errors.Is(err, domain.ErrNoActiveTimer) {
			return TimerStatus{Active: false}, nil
		}
		return TimerStatus{}, err
	}
	entry := active.Entry
	task := active.Task
	return TimerStatus{
		Active:  true,
		Task:    &task,
		Entry:   &entry,
		Elapsed: entry.Duration(s.now().UTC()),
	}, nil
}
