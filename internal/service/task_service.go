package service

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

type TaskService struct {
	projects   domain.ProjectRepository
	tasks      domain.TaskRepository
	timers     domain.TimeEntryRepository
	cycles     domain.CycleRepository
	labels     domain.LabelRepository
	checklists domain.ChecklistRepository
	now        Clock
	loc        *time.Location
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

func WithTaskChecklistRepository(checklists domain.ChecklistRepository) TaskOption {
	return func(s *TaskService) {
		if checklists != nil {
			s.checklists = checklists
		}
	}
}

func WithTaskLocation(loc *time.Location) TaskOption {
	return func(s *TaskService) {
		if loc != nil {
			s.loc = loc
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
		loc:      time.Local,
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
	Recurrence      string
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

	project, err := s.resolveProject(ctx, input.ProjectKey)
	if err != nil {
		return domain.Task{}, err
	}

	status := input.Status
	if status == "" {
		if project.Key == domain.DefaultProjectKey && input.DueDate == nil && input.CycleID == nil {
			status = domain.StatusBacklog
		} else {
			status = domain.StatusTodo
		}
	}
	if !status.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, status)
	}
	if !input.Priority.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid priority %d", domain.ErrInvalidInput, input.Priority)
	}
	recurrence, err := domain.ParseRecurrence(input.Recurrence)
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
		Recurrence:      recurrence,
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

	if status == domain.StatusDone && task.Status != domain.StatusDone && strings.TrimSpace(updated.Recurrence) != "" {
		if _, err := s.spawnNextRecurrence(ctx, updated, now); err != nil {
			return domain.Task{}, err
		}
	}

	return updated, nil
}

func (s *TaskService) spawnNextRecurrence(ctx context.Context, completed domain.Task, now time.Time) (domain.Task, error) {
	nextDue, err := domain.NextOccurrenceDate(completed.Recurrence, now, completed.DueDate, s.loc)
	if err != nil || nextDue == nil {
		return domain.Task{}, err
	}
	var nextCycleID *int64
	if completed.CycleID != nil {
		if s.cycles != nil {
			if c, err := s.cycles.GetCycleByID(ctx, *completed.CycleID); err == nil && c.Status != domain.CycleStatusClosed {
				id := c.ID
				nextCycleID = &id
			}
		} else {
			id := *completed.CycleID
			nextCycleID = &id
		}
	}
	nextTask := domain.Task{
		ProjectID:       completed.ProjectID,
		CycleID:         nextCycleID,
		Title:           completed.Title,
		Description:     completed.Description,
		Status:          domain.StatusTodo,
		Priority:        completed.Priority,
		EstimateMinutes: completed.EstimateMinutes,
		DueDate:         nextDue,
		Recurrence:      completed.Recurrence,
		CreatedAt:       now,
		UpdatedAt:       now,
	}
	created, err := s.tasks.CreateTask(ctx, nextTask)
	if err != nil {
		return domain.Task{}, err
	}
	if s.labels != nil && len(completed.Labels) > 0 {
		if err := s.labels.SetTaskLabels(ctx, created.ID, completed.Labels); err != nil {
			return domain.Task{}, err
		}
	}
	if s.checklists != nil {
		items, err := s.checklists.ListChecklistItems(ctx, completed.ID)
		if err != nil {
			return domain.Task{}, err
		}
		for idx, item := range items {
			if _, err := s.checklists.AddChecklistItem(ctx, domain.ChecklistItem{
				TaskID:    created.ID,
				Title:     item.Title,
				Done:      false,
				Position:  idx + 1,
				CreatedAt: now,
			}); err != nil {
				return domain.Task{}, err
			}
		}
	}
	return s.tasks.GetTaskByID(ctx, created.ID)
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
	Recurrence      string
	SetRecurrence   bool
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
	if input.SetRecurrence {
		recur, err := domain.ParseRecurrence(input.Recurrence)
		if err != nil {
			return domain.Task{}, err
		}
		task.Recurrence = recur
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
	ProjectKey string
	Status     *domain.TaskStatus
	CycleID    *int64
	ClearCycle bool
}

func (s *TaskService) MoveTask(ctx context.Context, input MoveTaskInput) (domain.Task, error) {
	if strings.TrimSpace(input.Ref) == "" {
		return domain.Task{}, fmt.Errorf("%w: task reference is required", domain.ErrInvalidInput)
	}
	if strings.TrimSpace(input.ProjectKey) == "" && input.Status == nil && input.CycleID == nil && !input.ClearCycle {
		return domain.Task{}, fmt.Errorf("%w: must specify project, status, or cycle to move task", domain.ErrInvalidInput)
	}
	moved, err := s.BatchUpdate(ctx, BatchUpdateInput{
		Refs:       []string{input.Ref},
		ProjectKey: input.ProjectKey,
		Status:     input.Status,
		CycleID:    input.CycleID,
		ClearCycle: input.ClearCycle,
	})
	if err != nil {
		return domain.Task{}, err
	}
	return moved[0], nil
}

func (s *TaskService) DeleteTask(ctx context.Context, ref string) error {
	task, err := resolveTaskRef(ctx, s.tasks, ref)
	if err != nil {
		return err
	}
	return s.tasks.DeleteTask(ctx, task.ID)
}

type BatchUpdateInput struct {
	Refs       []string
	ProjectKey string
	Status     *domain.TaskStatus
	Priority   *domain.Priority
	CycleID    *int64
	ClearCycle bool
	AddLabels  []string
}

// BatchUpdate validates and applies project, status, priority, cycle, and/or label additions
// across multiple task references, resolving all targets before mutating any task.
func (s *TaskService) BatchUpdate(ctx context.Context, input BatchUpdateInput) ([]domain.Task, error) {
	if len(input.Refs) == 0 {
		return nil, fmt.Errorf("%w: at least one task reference is required", domain.ErrInvalidInput)
	}
	if input.Status != nil && !input.Status.Valid() {
		return nil, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, *input.Status)
	}
	if input.Priority != nil && !input.Priority.Valid() {
		return nil, fmt.Errorf("%w: invalid priority %d", domain.ErrInvalidInput, *input.Priority)
	}
	if input.CycleID != nil && input.ClearCycle {
		return nil, fmt.Errorf("%w: cannot both assign and clear cycle", domain.ErrInvalidInput)
	}
	projectKey := domain.NormalizeProjectKey(input.ProjectKey)
	addLabels := domain.NormalizeLabels(input.AddLabels)
	if projectKey == "" && input.Status == nil && input.Priority == nil && input.CycleID == nil && !input.ClearCycle && len(addLabels) == 0 {
		return nil, fmt.Errorf("%w: specify at least one update (project, status, priority, cycle, or labels)", domain.ErrInvalidInput)
	}

	var targetProject *domain.Project
	if projectKey != "" {
		proj, err := s.projects.GetProjectByKey(ctx, projectKey)
		if err != nil {
			return nil, err
		}
		targetProject = &proj
	}

	resolved, err := s.resolveUniqueTaskRefs(ctx, input.Refs)
	if err != nil {
		return nil, err
	}

	updated := make([]domain.Task, 0, len(resolved))
	for _, t := range resolved {
		cur := t
		if targetProject != nil {
			cur, err = s.tasks.AssignTaskToProject(ctx, cur.ID, targetProject.ID, s.now().UTC())
			if err != nil {
				return nil, err
			}
		}
		if input.ClearCycle {
			cur, err = s.tasks.AssignTaskToCycle(ctx, cur.ID, nil, s.now().UTC())
			if err != nil {
				return nil, err
			}
		} else if input.CycleID != nil {
			cur, err = s.tasks.AssignTaskToCycle(ctx, cur.ID, input.CycleID, s.now().UTC())
			if err != nil {
				return nil, err
			}
			if cur.Status == domain.StatusBacklog && input.Status == nil {
				cur, err = s.UpdateTaskStatus(ctx, cur.Code, domain.StatusTodo)
				if err != nil {
					return nil, err
				}
			}
		}
		if input.Status != nil {
			cur, err = s.UpdateTaskStatus(ctx, cur.Code, *input.Status)
			if err != nil {
				return nil, err
			}
		}
		if input.Priority != nil {
			cur, err = s.UpdateTaskPriority(ctx, cur.Code, *input.Priority)
			if err != nil {
				return nil, err
			}
		}
		if len(addLabels) > 0 && s.labels != nil {
			merged := domain.NormalizeLabels(append(append([]string(nil), cur.Labels...), addLabels...))
			if err := s.labels.SetTaskLabels(ctx, cur.ID, merged); err != nil {
				return nil, err
			}
			cur, err = s.tasks.GetTaskByID(ctx, cur.ID)
			if err != nil {
				return nil, err
			}
		}
		updated = append(updated, cur)
	}
	return updated, nil
}

// BatchDelete resolves all task references upfront and deletes each matching task.
func (s *TaskService) BatchDelete(ctx context.Context, refs []string) ([]domain.Task, error) {
	if len(refs) == 0 {
		return nil, fmt.Errorf("%w: at least one task reference is required", domain.ErrInvalidInput)
	}
	resolved, err := s.resolveUniqueTaskRefs(ctx, refs)
	if err != nil {
		return nil, err
	}
	for _, t := range resolved {
		if err := s.tasks.DeleteTask(ctx, t.ID); err != nil {
			return nil, err
		}
	}
	return resolved, nil
}

func (s *TaskService) resolveUniqueTaskRefs(ctx context.Context, refs []string) ([]domain.Task, error) {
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
	return resolved, nil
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
