package domain

import (
	"fmt"
	"regexp"
	"strings"
	"time"
)

const (
	DefaultProjectKey  = "CORE"
	DefaultProjectName = "Default"
)

var projectKeyRegex = regexp.MustCompile(`^[A-Z][A-Z0-9]{1,7}$`)

// CycleStatus represents the lifecycle state of a Cycle.
type CycleStatus string

const (
	CycleStatusUpcoming CycleStatus = "upcoming"
	CycleStatusActive   CycleStatus = "active"
	CycleStatusClosed   CycleStatus = "closed"
)

func (s CycleStatus) Valid() bool {
	switch s {
	case CycleStatusUpcoming, CycleStatusActive, CycleStatusClosed:
		return true
	default:
		return false
	}
}

func ParseCycleStatus(s string) (CycleStatus, error) {
	norm := CycleStatus(strings.ToLower(strings.TrimSpace(s)))
	if !norm.Valid() {
		return "", fmt.Errorf("%w: invalid cycle status %q", ErrInvalidInput, s)
	}
	return norm, nil
}

// TaskStatus represents the workflow state of a Task.
type TaskStatus string

const (
	StatusBacklog    TaskStatus = "backlog"
	StatusTodo       TaskStatus = "todo"
	StatusInProgress TaskStatus = "in_progress"
	StatusDone       TaskStatus = "done"
	StatusCanceled   TaskStatus = "canceled"
)

func (s TaskStatus) Valid() bool {
	switch s {
	case StatusBacklog, StatusTodo, StatusInProgress, StatusDone, StatusCanceled:
		return true
	default:
		return false
	}
}

// ShouldAutoTransitionOnStart reports whether starting a timer on a task in this
// status should automatically move it to in_progress.
func (s TaskStatus) ShouldAutoTransitionOnStart() bool {
	return s == StatusBacklog || s == StatusTodo
}

// NextWorkflowStatus cycles through backlog -> todo -> in_progress -> done -> backlog.
func (s TaskStatus) NextWorkflowStatus() TaskStatus {
	switch s {
	case StatusBacklog:
		return StatusTodo
	case StatusTodo:
		return StatusInProgress
	case StatusInProgress:
		return StatusDone
	case StatusDone:
		return StatusBacklog
	default:
		return StatusBacklog
	}
}

func ParseTaskStatus(s string) (TaskStatus, error) {
	norm := strings.ToLower(strings.TrimSpace(s))
	if norm == "in-progress" {
		norm = string(StatusInProgress)
	}
	status := TaskStatus(norm)
	if !status.Valid() {
		return "", fmt.Errorf("%w: invalid task status %q", ErrInvalidInput, s)
	}
	return status, nil
}

// Priority represents task urgency from 0 (none) to 4 (urgent).
type Priority int

const (
	PriorityNone   Priority = 0
	PriorityLow    Priority = 1
	PriorityMedium Priority = 2
	PriorityHigh   Priority = 3
	PriorityUrgent Priority = 4
)

func (p Priority) Valid() bool {
	return p >= PriorityNone && p <= PriorityUrgent
}

// NextPriority cycles through none -> low -> medium -> high -> urgent -> none.
func (p Priority) NextPriority() Priority {
	switch p {
	case PriorityNone:
		return PriorityLow
	case PriorityLow:
		return PriorityMedium
	case PriorityMedium:
		return PriorityHigh
	case PriorityHigh:
		return PriorityUrgent
	default:
		return PriorityNone
	}
}

func (p Priority) String() string {
	switch p {
	case PriorityNone:
		return "none"
	case PriorityLow:
		return "low"
	case PriorityMedium:
		return "medium"
	case PriorityHigh:
		return "high"
	case PriorityUrgent:
		return "urgent"
	default:
		return fmt.Sprintf("unknown(%d)", int(p))
	}
}

func ParsePriority(s string) (Priority, error) {
	norm := strings.ToLower(strings.TrimSpace(s))
	switch norm {
	case "0", "none":
		return PriorityNone, nil
	case "1", "low":
		return PriorityLow, nil
	case "2", "medium":
		return PriorityMedium, nil
	case "3", "high":
		return PriorityHigh, nil
	case "4", "urgent":
		return PriorityUrgent, nil
	default:
		return PriorityNone, fmt.Errorf("%w: invalid priority %q", ErrInvalidInput, s)
	}
}

func NormalizeProjectKey(key string) string {
	return strings.ToUpper(strings.TrimSpace(key))
}

type Project struct {
	ID        int64
	Key       string
	Name      string
	CreatedAt time.Time
}

func (p Project) Validate() error {
	key := NormalizeProjectKey(p.Key)
	if !projectKeyRegex.MatchString(key) {
		return fmt.Errorf("%w: invalid project key %q", ErrInvalidInput, p.Key)
	}
	if strings.TrimSpace(p.Name) == "" {
		return fmt.Errorf("%w: project name is required", ErrInvalidInput)
	}
	return nil
}

type Cycle struct {
	ID        int64
	SyncID    string
	Name      string
	StartDate time.Time
	EndDate   time.Time
	Status    CycleStatus
}

func (c Cycle) Validate() error {
	if strings.TrimSpace(c.Name) == "" {
		return fmt.Errorf("%w: cycle name is required", ErrInvalidInput)
	}
	if !c.Status.Valid() {
		return fmt.Errorf("%w: invalid cycle status %q", ErrInvalidInput, c.Status)
	}
	if c.StartDate.IsZero() || c.EndDate.IsZero() {
		return fmt.Errorf("%w: cycle start_date and end_date are required", ErrInvalidInput)
	}
	if c.EndDate.Before(c.StartDate) {
		return fmt.Errorf("%w: cycle end_date cannot be before start_date", ErrInvalidInput)
	}
	return nil
}

type Task struct {
	ID              int64
	SyncID          string
	ProjectID       int64
	CycleID         *int64
	Code            string
	Title           string
	Description     string
	Status          TaskStatus
	Priority        Priority
	EstimateMinutes int
	DueDate         *time.Time
	Recurrence      string
	Labels          []string
	Checklist       ChecklistProgress
	CreatedAt       time.Time
	UpdatedAt       time.Time
	CompletedAt     *time.Time
}

func (t Task) Validate() error {
	if t.ProjectID <= 0 {
		return fmt.Errorf("%w: project_id must be positive", ErrInvalidInput)
	}
	if strings.TrimSpace(t.Title) == "" {
		return fmt.Errorf("%w: task title is required", ErrInvalidInput)
	}
	if !t.Status.Valid() {
		return fmt.Errorf("%w: invalid task status %q", ErrInvalidInput, t.Status)
	}
	if !t.Priority.Valid() {
		return fmt.Errorf("%w: invalid priority %d", ErrInvalidInput, t.Priority)
	}
	if t.EstimateMinutes < 0 {
		return fmt.Errorf("%w: estimate_minutes cannot be negative", ErrInvalidInput)
	}
	return nil
}

type TimeEntry struct {
	ID        int64
	SyncID    string
	DeviceID  string
	TaskID    int64
	StartedAt time.Time
	EndedAt   *time.Time
	Note      string
}

func (e TimeEntry) IsActive() bool {
	return e.EndedAt == nil
}

func (e TimeEntry) Duration(now time.Time) time.Duration {
	end := now.UTC()
	if e.EndedAt != nil {
		end = e.EndedAt.UTC()
	}
	d := end.Sub(e.StartedAt.UTC())
	if d < 0 {
		return 0
	}
	return d
}

func (e TimeEntry) Validate() error {
	if e.TaskID <= 0 {
		return fmt.Errorf("%w: task_id must be positive", ErrInvalidInput)
	}
	if e.StartedAt.IsZero() {
		return fmt.Errorf("%w: started_at is required", ErrInvalidInput)
	}
	if e.EndedAt != nil && e.EndedAt.Before(e.StartedAt) {
		return fmt.Errorf("%w: ended_at cannot be before started_at", ErrInvalidInput)
	}
	return nil
}

type TaskFilter struct {
	ProjectKey  string
	Status      *TaskStatus
	CycleID     *int64
	OnlyNoCycle bool
	// DueFrom and DueTo are inclusive date-only bounds. They are compared
	// against the task due_date column as YYYY-MM-DD strings.
	DueFrom *time.Time
	DueTo   *time.Time
	// Label filters tasks that carry the given label (case-insensitive).
	Label string
	// OnlyOpen excludes tasks in a terminal status (done, canceled). It is used
	// by the "overdue" due filter, which only makes sense for open tasks.
	OnlyOpen bool
}

type ActiveTimer struct {
	Entry TimeEntry
	Task  Task
}

type StartTimerOutcome struct {
	Entry         TimeEntry
	Task          Task
	PreviousEntry *TimeEntry
}

type CloseCycleOutcome struct {
	Cycle         Cycle
	MigratedTasks int64
}

type ReportFilter struct {
	From       time.Time
	To         time.Time
	ProjectKey string
	CycleID    *int64
}

type ReportTimeRow struct {
	Entry       TimeEntry
	Task        Task
	ProjectKey  string
	ProjectName string
}
