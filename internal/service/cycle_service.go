package service

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

type CycleService struct {
	cycles domain.CycleRepository
	tasks  domain.TaskRepository
	now    Clock
	loc    *time.Location
}

type CycleOption func(*CycleService)

func WithCycleClock(clock Clock) CycleOption {
	return func(s *CycleService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithCycleLocation(loc *time.Location) CycleOption {
	return func(s *CycleService) {
		if loc != nil {
			s.loc = loc
		}
	}
}

func NewCycleService(cycles domain.CycleRepository, tasks domain.TaskRepository, opts ...CycleOption) *CycleService {
	svc := &CycleService{
		cycles: cycles,
		tasks:  tasks,
		now:    defaultClock,
		loc:    time.Local,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

type CreateCycleInput struct {
	Name      string
	StartDate time.Time
	EndDate   time.Time
	Active    bool
}

func (s *CycleService) Create(ctx context.Context, input CreateCycleInput) (domain.Cycle, error) {
	loc := s.loc
	if loc == nil {
		loc = time.Local
	}
	now := s.now().In(loc)
	today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)

	start := input.StartDate
	if start.IsZero() {
		start = today
	} else {
		start = time.Date(start.Year(), start.Month(), start.Day(), 0, 0, 0, 0, time.UTC)
	}

	end := input.EndDate
	if end.IsZero() {
		end = start.AddDate(0, 0, 14)
	} else {
		end = time.Date(end.Year(), end.Month(), end.Day(), 0, 0, 0, 0, time.UTC)
	}

	status := domain.CycleStatusUpcoming
	if input.Active {
		status = domain.CycleStatusActive
	}

	cycle := domain.Cycle{
		Name:      strings.TrimSpace(input.Name),
		StartDate: start,
		EndDate:   end,
		Status:    status,
	}
	if err := cycle.Validate(); err != nil {
		return domain.Cycle{}, err
	}
	return s.cycles.CreateCycle(ctx, cycle)
}

func (s *CycleService) List(ctx context.Context) ([]domain.Cycle, error) {
	return s.cycles.ListCycles(ctx)
}

func (s *CycleService) GetActive(ctx context.Context) (domain.Cycle, error) {
	return s.cycles.GetActiveCycle(ctx)
}

func (s *CycleService) GetByID(ctx context.Context, id int64) (domain.Cycle, error) {
	return s.cycles.GetCycleByID(ctx, id)
}

func (s *CycleService) Activate(ctx context.Context, cycleID int64) (domain.Cycle, error) {
	if cycleID <= 0 {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	cycle, err := s.cycles.GetCycleByID(ctx, cycleID)
	if err != nil {
		return domain.Cycle{}, err
	}
	if cycle.Status == domain.CycleStatusClosed {
		return domain.Cycle{}, fmt.Errorf("%w: cannot activate a closed cycle", domain.ErrInvalidInput)
	}
	if cycle.Status == domain.CycleStatusActive {
		return cycle, nil
	}
	return s.cycles.UpdateCycleStatus(ctx, cycleID, domain.CycleStatusActive)
}

func (s *CycleService) Close(ctx context.Context, cycleID int64, nextCycleID *int64) (domain.CloseCycleOutcome, error) {
	if cycleID <= 0 {
		return domain.CloseCycleOutcome{}, domain.ErrCycleNotFound
	}
	return s.cycles.CloseCycle(ctx, cycleID, nextCycleID, s.now().UTC())
}

func (s *CycleService) AssignTask(ctx context.Context, taskRef string, cycleID *int64) (domain.Task, error) {
	if cycleID != nil {
		c, err := s.cycles.GetCycleByID(ctx, *cycleID)
		if err != nil {
			return domain.Task{}, err
		}
		if c.Status == domain.CycleStatusClosed {
			return domain.Task{}, fmt.Errorf("%w: cannot assign task to closed cycle %q", domain.ErrInvalidInput, c.Name)
		}
	}
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.Task{}, err
	}
	return s.tasks.AssignTaskToCycle(ctx, task.ID, cycleID, s.now().UTC())
}

type UpdateCycleInput struct {
	ID        int64
	Name      string
	StartDate time.Time
	EndDate   time.Time
}

func (s *CycleService) Update(ctx context.Context, input UpdateCycleInput) (domain.Cycle, error) {
	if input.ID <= 0 {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	existing, err := s.cycles.GetCycleByID(ctx, input.ID)
	if err != nil {
		return domain.Cycle{}, err
	}

	if name := strings.TrimSpace(input.Name); name != "" {
		existing.Name = name
	}
	if !input.StartDate.IsZero() {
		existing.StartDate = time.Date(input.StartDate.Year(), input.StartDate.Month(), input.StartDate.Day(), 0, 0, 0, 0, time.UTC)
	}
	if !input.EndDate.IsZero() {
		existing.EndDate = time.Date(input.EndDate.Year(), input.EndDate.Month(), input.EndDate.Day(), 0, 0, 0, 0, time.UTC)
	}
	if err := existing.Validate(); err != nil {
		return domain.Cycle{}, err
	}
	return s.cycles.UpdateCycle(ctx, existing)
}

func (s *CycleService) Delete(ctx context.Context, cycleID int64) error {
	if cycleID <= 0 {
		return domain.ErrCycleNotFound
	}
	return s.cycles.DeleteCycle(ctx, cycleID)
}

// ResolveFilter parses a cycle filter string ("active", "none", or a positive cycle ID).
func (s *CycleService) ResolveFilter(ctx context.Context, raw string) (*int64, bool, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return nil, false, nil
	}

	switch strings.ToLower(trimmed) {
	case "active":
		activeCycle, err := s.GetActive(ctx)
		if err != nil {
			return nil, false, err
		}
		id := activeCycle.ID
		return &id, false, nil
	case "none":
		return nil, true, nil
	default:
		id, err := strconv.ParseInt(trimmed, 10, 64)
		if err != nil || id <= 0 {
			return nil, false, fmt.Errorf("%w: invalid cycle filter %q (use active, none, or cycle id)", domain.ErrInvalidInput, raw)
		}
		return &id, false, nil
	}
}
