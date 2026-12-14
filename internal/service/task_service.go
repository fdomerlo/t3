package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

type TaskService struct {
	projects domain.ProjectRepository
	tasks    domain.TaskRepository
	timers   domain.TimeEntryRepository
	cycles   domain.CycleRepository
	labels   domain.LabelRepository
	now      Clock
}

type TaskOption func(*TaskService)

func WithTaskClock(clock Clock) TaskOption {
	return func(s *TaskService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithCycleRepository(cycles domain.CycleRepository) TaskOption {
	return func(s *TaskService) {
		if cycles != nil {
			s.cycles = cycles
		}
	}
}

func WithLabelRepository(labels domain.LabelRepository) TaskOption {
	return func(s *TaskService) {
		if labels != nil {
			s.labels = labels
		}
	}
}

func NewTaskService(
	projects domain.ProjectRepository,
	tasks domain.TaskRepository,
	timers domain.TimeEntryRepository,
	opts ...TaskOption,
) *TaskService {
	svc := &TaskService{
		projects: projects,
		tasks:    tasks,
		timers:   timers,
		now:      defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

func (s *TaskService) CreateProject(ctx context.Context, key, name string) (domain.Project, error) {
	project := domain.Project{
		Key:       domain.NormalizeProjectKey(key),
		Name:      strings.TrimSpace(name),
		CreatedAt: s.now().UTC(),
	}
	if err := project.Validate(); err != nil {
		return domain.Project{}, err
	}
	return s.projects.CreateProject(ctx, project)
}

func (s *TaskService) ListProjects(ctx context.Context) ([]domain.Project, error) {
	return s.projects.ListProjects(ctx)
}

type CreateTaskInput struct {
	ProjectKey      string
	Title           string
	Description     string
	Status          domain.TaskStatus
	Priority        domain.Priority
	EstimateMinutes int
	CycleID         *int64
	NoCycle         bool
	DueDate         *time.Time
	Labels          []string
}

func (s *TaskService) CreateTask(ctx context.Context, input CreateTaskInput) (domain.Task, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return domain.Task{}, fmt.Errorf("%w: task title is required", domain.ErrInvalidInput)
	}
	if input.EstimateMinutes < 0 {
		return domain.Task{}, fmt.Errorf("%w: estimate_minutes cannot be negative", domain.ErrInvalidInput)
	}

	status := input.Status
	if status == "" {
		status = domain.StatusTodo
	}
	if !status.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, status)
	}
	if !input.Priority.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid priority %d", domain.ErrInvalidInput, input.Priority)
	}

	project, err := s.resolveProject(ctx, input.ProjectKey)
	if err != nil {
		return domain.Task{}, err
	}

	cycleID := input.CycleID
	if cycleID == nil && !input.NoCycle && status != domain.StatusBacklog && s.cycles != nil {
		activeCycle, err := s.cycles.GetActiveCycle(ctx)
		if err == nil {
			id := activeCycle.ID
			cycleID = &id
		} else if !errors.Is(err, domain.ErrCycleNotFound) {
			return domain.Task{}, err
		}
	}

	now := s.now().UTC()
	var completedAt *time.Time
	if status == domain.StatusDone {
		t := now
		completedAt = &t
	}

	task := domain.Task{
		ProjectID:       project.ID,
		CycleID:         cycleID,
		Title:           title,
		Description:     strings.TrimSpace(input.Description),
		Status:          status,
		Priority:        input.Priority,
		EstimateMinutes: input.EstimateMinutes,
		CreatedAt:       now,
		UpdatedAt:       now,
		CompletedAt:     completedAt,
	}
	if input.DueDate != nil {
		due := domain.DateOnly(*input.DueDate)
		task.DueDate = &due
	}
	created, err := s.tasks.CreateTask(ctx, task)
	if err != nil {
		return domain.Task{}, err
	}
	if len(input.Labels) > 0 && s.labels != nil {
		if err := s.labels.SetTaskLabels(ctx, created.ID, input.Labels); err != nil {
			return domain.Task{}, err
		}
		if updated, err := s.tasks.GetTaskByID(ctx, created.ID); err == nil {
			created = updated
		}
	}
	return created, nil
}

func (s *TaskService) resolveProject(ctx context.Context, projectKey string) (domain.Project, error) {
	key := domain.NormalizeProjectKey(projectKey)
	if key != "" {
		return s.projects.GetProjectByKey(ctx, key)
	}

	project, err := s.projects.GetProjectByKey(ctx, domain.DefaultProjectKey)
	if err == nil {
		return project, nil
	}
	if !errors.Is(err, domain.ErrProjectNotFound) {
		return domain.Project{}, err
	}

	projects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return domain.Project{}, err
	}
	if len(projects) == 0 {
		return domain.Project{}, domain.ErrProjectNotFound
	}
	return projects[0], nil
}

func (s *TaskService) GetTask(ctx context.Context, ref string) (domain.Task, error) {
	return resolveTaskRef(ctx, s.tasks, ref)
}

func (s *TaskService) ListTasks(ctx context.Context, filter domain.TaskFilter) ([]domain.Task, error) {
	if filter.Status != nil && !filter.Status.Valid() {
		return nil, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, *filter.Status)
	}
	filter.ProjectKey = domain.NormalizeProjectKey(filter.ProjectKey)
	return s.tasks.ListTasks(ctx, filter)
}

func (s *TaskService) UpdateTaskStatus(ctx context.Context, ref string, status domain.TaskStatus) (domain.Task, error) {
	if !status.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, status)
	}
	task, err := resolveTaskRef(ctx, s.tasks, ref)
	if err != nil {
		return domain.Task{}, err
	}

	now := s.now().UTC()
	var completedAt *time.Time
	if status == domain.StatusDone {
		t := now
		completedAt = &t
	}

	updated, err := s.tasks.UpdateTaskStatus(ctx, task.ID, status, now, completedAt)
	if err != nil {
		return domain.Task{}, err
	}

	if status == domain.StatusDone && s.timers != nil {
		if _, err := s.timers.StopActiveTimerForTask(ctx, updated.ID, now); err != nil {
			return domain.Task{}, err
		}
	}

	return updated, nil
}

func (s *TaskService) CompleteTask(ctx context.Context, ref string) (domain.Task, error) {
	return s.UpdateTaskStatus(ctx, ref, domain.StatusDone)
}

func (s *TaskService) UpdateTaskPriority(ctx context.Context, ref string, priority domain.Priority) (domain.Task, error) {
	if !priority.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid priority %d", domain.ErrInvalidInput, priority)
	}
	task, err := resolveTaskRef(ctx, s.tasks, ref)
	if err != nil {
		return domain.Task{}, err
	}
	return s.tasks.UpdateTaskPriority(ctx, task.ID, priority, s.now().UTC())
}

type UpdateTaskInput struct {
	Ref             string
	Title           string
	Description     string
	EstimateMinutes int
	CycleID         *int64
	DueDate         *time.Time
	Labels          []string
	SetLabels       bool
}

func (s *TaskService) UpdateTask(ctx context.Context, input UpdateTaskInput) (domain.Task, error) {
	title := strings.TrimSpace(input.Title)
	if title == "" {
		return domain.Task{}, fmt.Errorf("%w: task title is required", domain.ErrInvalidInput)
	}
	if input.EstimateMinutes < 0 {
		return domain.Task{}, fmt.Errorf("%w: estimate_minutes cannot be negative", domain.ErrInvalidInput)
	}
	task, err := resolveTaskRef(ctx, s.tasks, input.Ref)
	if err != nil {
		return domain.Task{}, err
	}

	task.Title = title
	task.Description = strings.TrimSpace(input.Description)
	task.EstimateMinutes = input.EstimateMinutes
	task.CycleID = input.CycleID
	if input.DueDate != nil {
		due := domain.DateOnly(*input.DueDate)
		task.DueDate = &due
	} else {
		task.DueDate = nil
	}
	task.UpdatedAt = s.now().UTC()
	updated, err := s.tasks.UpdateTask(ctx, task)
	if err != nil {
		return domain.Task{}, err
	}
	if input.SetLabels && s.labels != nil {
		if err := s.labels.SetTaskLabels(ctx, updated.ID, input.Labels); err != nil {
			return domain.Task{}, err
		}
		if refreshed, err := s.tasks.GetTaskByID(ctx, updated.ID); err == nil {
			updated = refreshed
		}
	}
	return updated, nil
}

type MoveTaskInput struct {
	Ref        string
	Status     *domain.TaskStatus
	CycleID    *int64
	ClearCycle bool
}

func (s *TaskService) MoveTask(ctx context.Context, input MoveTaskInput) (domain.Task, error) {
	if input.Status == nil && input.CycleID == nil && !input.ClearCycle {
		return domain.Task{}, fmt.Errorf("%w: must specify status or cycle to move task", domain.ErrInvalidInput)
	}
	if input.Status != nil && !input.Status.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, *input.Status)
	}
	if input.CycleID != nil && input.ClearCycle {
		return domain.Task{}, fmt.Errorf("%w: cannot both assign and clear cycle", domain.ErrInvalidInput)
	}

	task, err := resolveTaskRef(ctx, s.tasks, input.Ref)
	if err != nil {
		return domain.Task{}, err
	}

	if input.ClearCycle {
		task, err = s.tasks.AssignTaskToCycle(ctx, task.ID, nil, s.now().UTC())
		if err != nil {
			return domain.Task{}, err
		}
	} else if input.CycleID != nil {
		task, err = s.tasks.AssignTaskToCycle(ctx, task.ID, input.CycleID, s.now().UTC())
		if err != nil {
			return domain.Task{}, err
		}
	}

	if input.Status != nil {
		task, err = s.UpdateTaskStatus(ctx, task.Code, *input.Status)
		if err != nil {
			return domain.Task{}, err
		}
	}

	return task, nil
}

func (s *TaskService) DeleteTask(ctx context.Context, ref string) error {
	task, err := resolveTaskRef(ctx, s.tasks, ref)
	if err != nil {
		return err
	}
	return s.tasks.DeleteTask(ctx, task.ID)
}

func resolveTaskRef(ctx context.Context, tasks domain.TaskRepository, ref string) (domain.Task, error) {
	trimmed := strings.TrimSpace(ref)
	if trimmed == "" {
		return domain.Task{}, fmt.Errorf("%w: task reference is required", domain.ErrInvalidInput)
	}
	if id, err := strconv.ParseInt(trimmed, 10, 64); err == nil {
		if id <= 0 {
			return domain.Task{}, domain.ErrTaskNotFound
		}
		return tasks.GetTaskByID(ctx, id)
	}
	return tasks.GetTaskByCode(ctx, strings.ToUpper(trimmed))
}
