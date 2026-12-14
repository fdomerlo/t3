package domain

import (
	"context"
	"time"
)

type ProjectRepository interface {
	CreateProject(ctx context.Context, project Project) (Project, error)
	GetProjectByID(ctx context.Context, id int64) (Project, error)
	GetProjectByKey(ctx context.Context, key string) (Project, error)
	ListProjects(ctx context.Context) ([]Project, error)
}

type CycleRepository interface {
	CreateCycle(ctx context.Context, cycle Cycle) (Cycle, error)
	GetCycleByID(ctx context.Context, id int64) (Cycle, error)
	ListCycles(ctx context.Context) ([]Cycle, error)
}

type TaskRepository interface {
	CreateTask(ctx context.Context, task Task) (Task, error)
	GetTaskByID(ctx context.Context, id int64) (Task, error)
	GetTaskByCode(ctx context.Context, code string) (Task, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]Task, error)
	UpdateTaskStatus(ctx context.Context, id int64, status TaskStatus, updatedAt time.Time, completedAt *time.Time) (Task, error)
	UpdateTaskPriority(ctx context.Context, id int64, priority Priority, updatedAt time.Time) (Task, error)
}

type TimeEntryRepository interface {
	StartTimer(ctx context.Context, taskID int64, note string, now time.Time) (StartTimerOutcome, error)
	StopActiveTimer(ctx context.Context, now time.Time) (ActiveTimer, error)
	StopActiveTimerForTask(ctx context.Context, taskID int64, now time.Time) (*TimeEntry, error)
	GetActiveTimer(ctx context.Context) (ActiveTimer, error)
	ListTimeEntriesByTask(ctx context.Context, taskID int64) ([]TimeEntry, error)
	TotalDurationByTask(ctx context.Context, taskID int64, now time.Time) (time.Duration, error)
	TotalDurationsByTask(ctx context.Context, now time.Time) (map[int64]time.Duration, error)
}
