package service

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

type TimerService struct {
	tasks  domain.TaskRepository
	timers domain.TimeEntryRepository
	now    Clock
}

type TimerOption func(*TimerService)

func WithTimerClock(clock Clock) TimerOption {
	return func(s *TimerService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func NewTimerService(
	tasks domain.TaskRepository,
	timers domain.TimeEntryRepository,
	opts ...TimerOption,
) *TimerService {
	svc := &TimerService{
		tasks:  tasks,
		timers: timers,
		now:    defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

type TimerStatus struct {
	Active  bool
	Entry   *domain.TimeEntry
	Task    *domain.Task
	Elapsed time.Duration
}

func (s *TimerService) StartTimer(ctx context.Context, taskRef string, note string) (domain.StartTimerOutcome, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.StartTimerOutcome{}, err
	}
	if task.Status == domain.StatusDone || task.Status == domain.StatusCanceled {
		return domain.StartTimerOutcome{}, fmt.Errorf("%w: cannot start timer on %s task %s", domain.ErrInvalidInput, task.Status, task.Code)
	}
	return s.timers.StartTimer(ctx, task.ID, strings.TrimSpace(note), s.now().UTC())
}

func (s *TimerService) StopTimer(ctx context.Context) (domain.ActiveTimer, error) {
	return s.timers.StopActiveTimer(ctx, s.now().UTC())
}

func (s *TimerService) Status(ctx context.Context) (TimerStatus, error) {
	active, err := s.timers.GetActiveTimer(ctx)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return TimerStatus{Active: false}, nil
	}
	if err != nil {
		return TimerStatus{}, err
	}

	entry := active.Entry
	task := active.Task
	return TimerStatus{
		Active:  true,
		Entry:   &entry,
		Task:    &task,
		Elapsed: entry.Duration(s.now().UTC()),
	}, nil
}

func (s *TimerService) ListTimeEntries(ctx context.Context, taskRef string) ([]domain.TimeEntry, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return nil, err
	}
	return s.timers.ListTimeEntriesByTask(ctx, task.ID)
}

type ToggleTimerResult struct {
	Started       bool
	Task          domain.Task
	Entry         domain.TimeEntry
	PreviousEntry *domain.TimeEntry
}

func (s *TimerService) ToggleTimer(ctx context.Context, taskRef string) (ToggleTimerResult, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return ToggleTimerResult{}, err
	}

	active, err := s.timers.GetActiveTimer(ctx)
	if err == nil && active.Task.ID == task.ID {
		stopped, err := s.StopTimer(ctx)
		if err != nil {
			return ToggleTimerResult{}, err
		}
		return ToggleTimerResult{
			Started: false,
			Task:    stopped.Task,
			Entry:   stopped.Entry,
		}, nil
	}
	if err != nil && !errors.Is(err, domain.ErrNoActiveTimer) {
		return ToggleTimerResult{}, err
	}

	out, err := s.StartTimer(ctx, taskRef, "")
	if err != nil {
		return ToggleTimerResult{}, err
	}
	return ToggleTimerResult{
		Started:       true,
		Task:          out.Task,
		Entry:         out.Entry,
		PreviousEntry: out.PreviousEntry,
	}, nil
}

func (s *TimerService) TotalDuration(ctx context.Context, taskRef string) (time.Duration, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return 0, err
	}
	return s.timers.TotalDurationByTask(ctx, task.ID, s.now().UTC())
}

func (s *TimerService) TotalDurations(ctx context.Context) (map[int64]time.Duration, error) {
	return s.timers.TotalDurationsByTask(ctx, s.now().UTC())
}

func (s *TimerService) CreateManualTimeEntry(
	ctx context.Context,
	taskRef string,
	duration time.Duration,
	note string,
) (domain.TimeEntry, error) {
	if duration <= 0 {
		return domain.TimeEntry{}, fmt.Errorf("%w: duration must be positive", domain.ErrInvalidInput)
	}
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.TimeEntry{}, err
	}

	endedAt := s.now().UTC()
	startedAt := endedAt.Add(-duration)
	return s.timers.CreateManualTimeEntry(ctx, domain.TimeEntry{
		TaskID:    task.ID,
		StartedAt: startedAt,
		EndedAt:   &endedAt,
		Note:      strings.TrimSpace(note),
	})
}

func (s *TimerService) UpdateTimeEntry(
	ctx context.Context,
	entryID int64,
	duration time.Duration,
	note string,
) (domain.TimeEntry, error) {
	if duration <= 0 {
		return domain.TimeEntry{}, fmt.Errorf("%w: duration must be positive", domain.ErrInvalidInput)
	}
	existing, err := s.timers.GetTimeEntryByID(ctx, entryID)
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if existing.EndedAt == nil {
		return domain.TimeEntry{}, fmt.Errorf("%w: cannot edit active time entry; stop the timer first", domain.ErrInvalidInput)
	}
	if err := existing.Validate(); err != nil {
		return domain.TimeEntry{}, err
	}

	newEnded := existing.StartedAt.UTC().Add(duration)
	return s.timers.UpdateTimeEntry(ctx, domain.TimeEntry{
		ID:        existing.ID,
		TaskID:    existing.TaskID,
		StartedAt: existing.StartedAt.UTC(),
		EndedAt:   &newEnded,
		Note:      strings.TrimSpace(note),
	})
}

func (s *TimerService) DeleteTimeEntry(ctx context.Context, entryID int64) error {
	return s.timers.DeleteTimeEntry(ctx, entryID)
}

// ResumeLast starts a new timer on the task of the most recent time entry.
// If that task already has an active timer running, it returns the active timer without splitting it.
func (s *TimerService) ResumeLast(ctx context.Context) (domain.StartTimerOutcome, error) {
	entry, err := s.timers.GetLatestTimeEntry(ctx)
	if err != nil {
		return domain.StartTimerOutcome{}, err
	}
	if entry.EndedAt == nil {
		task, err := s.tasks.GetTaskByID(ctx, entry.TaskID)
		if err != nil {
			return domain.StartTimerOutcome{}, err
		}
		return domain.StartTimerOutcome{Entry: entry, Task: task}, nil
	}
	task, err := s.tasks.GetTaskByID(ctx, entry.TaskID)
	if err != nil {
		return domain.StartTimerOutcome{}, err
	}
	if task.Status == domain.StatusDone || task.Status == domain.StatusCanceled {
		return domain.StartTimerOutcome{}, fmt.Errorf("%w: cannot resume timer on %s task %s", domain.ErrInvalidInput, task.Status, task.Code)
	}
	return s.timers.StartTimer(ctx, task.ID, "", s.now().UTC())
}

// TrimActiveTimer closes the active entry at endAt (used by idle detection).
func (s *TimerService) TrimActiveTimer(ctx context.Context, endAt time.Time) (domain.ActiveTimer, error) {
	if endAt.IsZero() {
		return domain.ActiveTimer{}, fmt.Errorf("%w: trim timestamp is required", domain.ErrInvalidInput)
	}
	endUTC := endAt.UTC()
	if endUTC.After(s.now().UTC()) {
		return domain.ActiveTimer{}, fmt.Errorf("%w: trim timestamp cannot be in the future", domain.ErrInvalidInput)
	}
	return s.timers.TrimActiveTimer(ctx, endUTC)
}
