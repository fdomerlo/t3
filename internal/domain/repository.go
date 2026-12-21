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
	UpdateProject(ctx context.Context, project Project) (Project, error)
	DeleteProject(ctx context.Context, id int64) error
}

type CycleRepository interface {
	CreateCycle(ctx context.Context, cycle Cycle) (Cycle, error)
	GetCycleByID(ctx context.Context, id int64) (Cycle, error)
	GetActiveCycle(ctx context.Context) (Cycle, error)
	ListCycles(ctx context.Context) ([]Cycle, error)
	UpdateCycle(ctx context.Context, cycle Cycle) (Cycle, error)
	UpdateCycleStatus(ctx context.Context, id int64, status CycleStatus) (Cycle, error)
	CloseCycle(ctx context.Context, id int64, nextCycleID *int64, updatedAt time.Time) (CloseCycleOutcome, error)
	DeleteCycle(ctx context.Context, id int64) error
}

type TaskRepository interface {
	CreateTask(ctx context.Context, task Task) (Task, error)
	GetTaskByID(ctx context.Context, id int64) (Task, error)
	GetTaskByCode(ctx context.Context, code string) (Task, error)
	ListTasks(ctx context.Context, filter TaskFilter) ([]Task, error)
	UpdateTask(ctx context.Context, task Task) (Task, error)
	UpdateTaskStatus(ctx context.Context, id int64, status TaskStatus, updatedAt time.Time, completedAt *time.Time) (Task, error)
	UpdateTaskPriority(ctx context.Context, id int64, priority Priority, updatedAt time.Time) (Task, error)
	AssignTaskToCycle(ctx context.Context, taskID int64, cycleID *int64, updatedAt time.Time) (Task, error)
	AssignTaskToProject(ctx context.Context, taskID int64, projectID int64, updatedAt time.Time) (Task, error)
	DeleteTask(ctx context.Context, id int64) error
}

type TimeEntryRepository interface {
	StartTimer(ctx context.Context, taskID int64, note string, now time.Time) (StartTimerOutcome, error)
	StopActiveTimer(ctx context.Context, now time.Time) (ActiveTimer, error)
	StopActiveTimerForTask(ctx context.Context, taskID int64, now time.Time) (*TimeEntry, error)
	GetActiveTimer(ctx context.Context) (ActiveTimer, error)
	GetTimeEntryByID(ctx context.Context, id int64) (TimeEntry, error)
	GetLatestTimeEntry(ctx context.Context) (TimeEntry, error)
	TrimActiveTimer(ctx context.Context, endAt time.Time) (ActiveTimer, error)
	CreateManualTimeEntry(ctx context.Context, entry TimeEntry) (TimeEntry, error)
	UpdateTimeEntry(ctx context.Context, entry TimeEntry) (TimeEntry, error)
	DeleteTimeEntry(ctx context.Context, id int64) error
	ListTimeEntriesByTask(ctx context.Context, taskID int64) ([]TimeEntry, error)
	TotalDurationByTask(ctx context.Context, taskID int64, now time.Time) (time.Duration, error)
	TotalDurationsByTask(ctx context.Context, now time.Time) (map[int64]time.Duration, error)
}

type ReportRepository interface {
	ListTimeEntriesInRange(ctx context.Context, filter ReportFilter) ([]ReportTimeRow, error)
	ListCompletedTasksInRange(ctx context.Context, filter ReportFilter) ([]Task, error)
}

type LabelRepository interface {
	GetOrCreateLabel(ctx context.Context, name string) (Label, error)
	ListLabels(ctx context.Context) ([]Label, error)
	DeleteLabel(ctx context.Context, name string) error
	SetTaskLabels(ctx context.Context, taskID int64, names []string) error
	ListTaskLabels(ctx context.Context, taskID int64) ([]Label, error)
	ListLabelsForTasks(ctx context.Context, taskIDs []int64) (map[int64][]string, error)
}

type ChecklistRepository interface {
	AddChecklistItem(ctx context.Context, item ChecklistItem) (ChecklistItem, error)
	ListChecklistItems(ctx context.Context, taskID int64) ([]ChecklistItem, error)
	GetChecklistItemByID(ctx context.Context, id int64) (ChecklistItem, error)
	ToggleChecklistItem(ctx context.Context, id int64) (ChecklistItem, error)
	UpdateChecklistItem(ctx context.Context, id int64, title string, done bool) (ChecklistItem, error)
	DeleteChecklistItem(ctx context.Context, id int64) error
	ReplaceTaskChecklist(ctx context.Context, taskID int64, items []ChecklistItem) error
	ChecklistProgressForTasks(ctx context.Context, taskIDs []int64) (map[int64]ChecklistProgress, error)
}

type NoteRepository interface {
	CreateNote(ctx context.Context, note TaskNote) (TaskNote, error)
	ListNotesByTask(ctx context.Context, taskID int64) ([]TaskNote, error)
	GetNoteByID(ctx context.Context, id int64) (TaskNote, error)
	DeleteNote(ctx context.Context, id int64) error
	ReplaceTaskNotes(ctx context.Context, taskID int64, notes []TaskNote) error
}

type FocusGoalRepository interface {
	GetFocusSettings(ctx context.Context) (FocusSettings, error)
	SaveFocusSettings(ctx context.Context, settings FocusSettings) (FocusSettings, error)
}

type TimeBudgetRepository interface {
	UpsertBudget(ctx context.Context, budget TimeBudget) (TimeBudget, error)
	GetBudgetByScope(ctx context.Context, projectID, cycleID *int64) (TimeBudget, error)
	ListBudgets(ctx context.Context) ([]TimeBudget, error)
	DeleteBudgetByScope(ctx context.Context, projectID, cycleID *int64) error
}

type TaskRelationRepository interface {
	AddRelation(ctx context.Context, rel TaskRelation) (TaskRelation, error)
	DeleteRelation(ctx context.Context, sourceTaskID, targetTaskID int64, kind RelationKind) error
	ListRelationsForTask(ctx context.Context, taskID int64) ([]TaskRelation, error)
	ListAllRelations(ctx context.Context) ([]TaskRelation, error)
	GetRelationBySyncID(ctx context.Context, syncID string) (TaskRelation, error)
}

type SyncRepository interface {
	GetTaskBySyncID(ctx context.Context, syncID string) (Task, error)
	GetCycleBySyncID(ctx context.Context, syncID string) (Cycle, error)
	GetTimeEntryBySyncID(ctx context.Context, syncID string) (TimeEntry, error)
	UpsertTaskBySyncID(ctx context.Context, task Task) (Task, error)
	UpsertCycleBySyncID(ctx context.Context, cycle Cycle) (Cycle, error)
	UpsertTimeEntryBySyncID(ctx context.Context, entry TimeEntry) (TimeEntry, error)
	ListTombstones(ctx context.Context) ([]Tombstone, error)
	RecordTombstone(ctx context.Context, tombstone Tombstone) error
	ApplyTombstone(ctx context.Context, tombstone Tombstone) error
}
