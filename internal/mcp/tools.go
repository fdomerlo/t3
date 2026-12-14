package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
)

type toolDefinition struct {
	Name        string         `json:"name"`
	Description string         `json:"description"`
	InputSchema map[string]any `json:"inputSchema"`
}

type toolHandler func(ctx context.Context, rawArgs json.RawMessage) (any, error)

type invalidToolArgsError struct {
	msg string
}

func (e *invalidToolArgsError) Error() string {
	return e.msg
}

func decodeToolArgs(raw json.RawMessage, dst any) error {
	if err := json.Unmarshal(raw, dst); err != nil {
		return &invalidToolArgsError{msg: fmt.Sprintf("invalid tool arguments: %v", err)}
	}
	return nil
}

func (s *Server) registerTools() {
	s.toolDefs = []toolDefinition{
		{
			Name:        "t3_list_projects",
			Description: "List available projects (key and name).",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_list_tasks",
			Description: "List tasks optionally filtered by project key, status, and cycle (active, none, or cycle ID).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project key (e.g. CORE)",
					},
					"status": map[string]any{
						"type":        "string",
						"enum":        []string{"backlog", "todo", "in_progress", "done", "canceled"},
						"description": "Optional task status filter",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Optional cycle filter: active, none, or a numeric cycle ID",
					},
					"due": map[string]any{
						"type":        "string",
						"description": "Optional due filter: today, upcoming, overdue, or YYYY-MM-DD",
					},
					"label": map[string]any{
						"type":        "string",
						"description": "Optional label filter",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_create_task",
			Description: "Create a new task in a project (defaults to project CORE and status todo).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title": map[string]any{
						"type":        "string",
						"description": "Task title (required)",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Project key (optional, defaults to CORE)",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "Optional task description",
					},
					"priority": map[string]any{
						"type":        "string",
						"enum":        []string{"none", "low", "medium", "high", "urgent"},
						"description": "Optional priority (defaults to none)",
					},
					"estimate_minutes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Optional time estimate in minutes",
					},
					"status": map[string]any{
						"type":        "string",
						"enum":        []string{"backlog", "todo"},
						"description": "Optional initial status (backlog or todo; defaults to todo)",
					},
					"due": map[string]any{
						"type":        "string",
						"description": "Optional due date (YYYY-MM-DD, today, tomorrow, +7d, or none)",
					},
					"labels": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optional labels (created on demand)",
					},
				},
				"required":             []string{"title"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_update_task_status",
			Description: "Update the status of a task identified by its code (e.g. CORE-1).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (e.g. CORE-1)",
					},
					"status": map[string]any{
						"type":        "string",
						"enum":        []string{"backlog", "todo", "in_progress", "done", "canceled"},
						"description": "New task status",
					},
				},
				"required":             []string{"code", "status"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_list_labels",
			Description: "List all reusable task labels.",
			InputSchema: map[string]any{
				"type":                 "object",
				"properties":           map[string]any{},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_timer",
			Description: "Control the active task timer: start on a task code, stop the running timer, or query timer status.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"start", "resume", "stop", "status"},
						"description": "Timer action (start, resume, stop, or status)",
					},
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (required when action is start)",
					},
				},
				"required":             []string{"action"},
				"additionalProperties": false,
			},
		},
	}

	s.toolHandlers = map[string]toolHandler{
		"t3_list_projects":      s.handleListProjects,
		"t3_list_tasks":         s.handleListTasks,
		"t3_create_task":        s.handleCreateTask,
		"t3_update_task_status": s.handleUpdateTaskStatus,
		"t3_list_labels":        s.handleListLabels,
		"t3_timer":              s.handleTimer,
	}
}

type projectItem struct {
	Key  string `json:"key"`
	Name string `json:"name"`
}

func (s *Server) handleListProjects(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	projects, err := s.projects.List(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]projectItem, 0, len(projects))
	for _, p := range projects {
		items = append(items, projectItem{
			Key:  p.Key,
			Name: p.Name,
		})
	}
	return map[string]any{"projects": items}, nil
}

type taskItem struct {
	ID              int64    `json:"id"`
	Code            string   `json:"code"`
	ProjectKey      string   `json:"project_key"`
	CycleID         *int64   `json:"cycle_id"`
	Title           string   `json:"title"`
	Description     string   `json:"description,omitempty"`
	Status          string   `json:"status"`
	Priority        string   `json:"priority"`
	EstimateMinutes int      `json:"estimate_minutes"`
	DueDate         *string  `json:"due_date,omitempty"`
	Labels          []string `json:"labels,omitempty"`
	TrackedSeconds  int64    `json:"tracked_seconds"`
}

func (s *Server) handleListTasks(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Project string `json:"project"`
		Status  string `json:"status"`
		Cycle   string `json:"cycle"`
		Due     string `json:"due"`
		Label   string `json:"label"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	var statusPtr *domain.TaskStatus
	if strings.TrimSpace(args.Status) != "" {
		parsed, err := domain.ParseTaskStatus(args.Status)
		if err != nil {
			return nil, err
		}
		statusPtr = &parsed
	}

	cycleID, onlyNoCycle, err := s.cycles.ResolveFilter(ctx, args.Cycle)
	if err != nil {
		return nil, err
	}

	dueFrom, dueTo, onlyOpen, err := s.dueRange(args.Due)
	if err != nil {
		return nil, err
	}

	tasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{
		ProjectKey:  args.Project,
		Status:      statusPtr,
		CycleID:     cycleID,
		OnlyNoCycle: onlyNoCycle,
		DueFrom:     dueFrom,
		DueTo:       dueTo,
		OnlyOpen:    onlyOpen,
		Label:       args.Label,
	})
	if err != nil {
		return nil, err
	}

	projects, err := s.projects.List(ctx)
	if err != nil {
		return nil, err
	}
	projectKeys := make(map[int64]string, len(projects))
	for _, p := range projects {
		projectKeys[p.ID] = p.Key
	}

	durations, err := s.timers.TotalDurations(ctx)
	if err != nil {
		return nil, err
	}

	items := make([]taskItem, 0, len(tasks))
	for _, t := range tasks {
		d := durations[t.ID]
		if d < 0 {
			d = 0
		}
		items = append(items, taskItem{
			ID:              t.ID,
			Code:            t.Code,
			ProjectKey:      projectKeys[t.ProjectID],
			CycleID:         t.CycleID,
			Title:           t.Title,
			Description:     t.Description,
			Status:          string(t.Status),
			Priority:        t.Priority.String(),
			EstimateMinutes: t.EstimateMinutes,
			DueDate:         duePtr(t.DueDate),
			Labels:          t.Labels,
			TrackedSeconds:  int64(d / time.Second),
		})
	}
	return map[string]any{"tasks": items}, nil
}

func (s *Server) handleCreateTask(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Title           string   `json:"title"`
		Project         string   `json:"project"`
		Description     string   `json:"description"`
		Priority        string   `json:"priority"`
		EstimateMinutes int      `json:"estimate_minutes"`
		Status          string   `json:"status"`
		Due             string   `json:"due"`
		Labels          []string `json:"labels"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	priority := domain.PriorityNone
	if strings.TrimSpace(args.Priority) != "" {
		parsed, err := domain.ParsePriority(args.Priority)
		if err != nil {
			return nil, err
		}
		priority = parsed
	}

	status := domain.StatusTodo
	if strings.TrimSpace(args.Status) != "" {
		parsed, err := domain.ParseTaskStatus(args.Status)
		if err != nil {
			return nil, err
		}
		if parsed != domain.StatusBacklog && parsed != domain.StatusTodo {
			return nil, fmt.Errorf("%w: initial status must be backlog or todo, got %q", domain.ErrInvalidInput, args.Status)
		}
		status = parsed
	}

	projectKey := strings.TrimSpace(args.Project)
	if projectKey == "" {
		projectKey = domain.DefaultProjectKey
	}

	due, err := domain.ParseDueDate(args.Due, time.Now().UTC(), time.Local)
	if err != nil {
		return nil, err
	}

	created, err := s.tasks.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      projectKey,
		Title:           args.Title,
		Description:     args.Description,
		Status:          status,
		Priority:        priority,
		EstimateMinutes: args.EstimateMinutes,
		DueDate:         due,
		Labels:          args.Labels,
	})
	if err != nil {
		return nil, err
	}

	proj, err := s.projects.GetByID(ctx, created.ProjectID)
	if err != nil {
		return nil, err
	}

	return taskItem{
		ID:              created.ID,
		Code:            created.Code,
		ProjectKey:      proj.Key,
		CycleID:         created.CycleID,
		Title:           created.Title,
		Description:     created.Description,
		Status:          string(created.Status),
		Priority:        created.Priority.String(),
		EstimateMinutes: created.EstimateMinutes,
		DueDate:         duePtr(created.DueDate),
		Labels:          created.Labels,
		TrackedSeconds:  0,
	}, nil
}

func (s *Server) handleUpdateTaskStatus(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Code   string `json:"code"`
		Status string `json:"status"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	code := strings.TrimSpace(args.Code)
	if code == "" {
		return nil, fmt.Errorf("%w: code is required", domain.ErrInvalidInput)
	}
	status, err := domain.ParseTaskStatus(args.Status)
	if err != nil {
		return nil, err
	}

	updated, err := s.tasks.UpdateTaskStatus(ctx, code, status)
	if err != nil {
		return nil, err
	}

	proj, err := s.projects.GetByID(ctx, updated.ProjectID)
	if err != nil {
		return nil, err
	}

	tracked, err := s.timers.TotalDuration(ctx, updated.Code)
	if err != nil {
		return nil, err
	}

	return taskItem{
		ID:              updated.ID,
		Code:            updated.Code,
		ProjectKey:      proj.Key,
		CycleID:         updated.CycleID,
		Title:           updated.Title,
		Description:     updated.Description,
		Status:          string(updated.Status),
		Priority:        updated.Priority.String(),
		EstimateMinutes: updated.EstimateMinutes,
		DueDate:         duePtr(updated.DueDate),
		Labels:          updated.Labels,
		TrackedSeconds:  int64(tracked / time.Second),
	}, nil
}

type timerResult struct {
	Action              string `json:"action"`
	Active              bool   `json:"active"`
	TaskCode            string `json:"task_code,omitempty"`
	TaskTitle           string `json:"task_title,omitempty"`
	ProjectKey          string `json:"project_key,omitempty"`
	TaskStatus          string `json:"task_status,omitempty"`
	EntryID             int64  `json:"entry_id,omitempty"`
	StartedAt           string `json:"started_at,omitempty"`
	ElapsedSeconds      int64  `json:"elapsed_seconds"`
	ElapsedFormatted    string `json:"elapsed_formatted"`
	PreviousTimerClosed bool   `json:"previous_timer_closed,omitempty"`
}

func (s *Server) handleListLabels(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct{}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	if s.labels == nil {
		return nil, fmt.Errorf("label service not configured")
	}
	labels, err := s.labels.List(ctx)
	if err != nil {
		return nil, err
	}
	items := make([]string, 0, len(labels))
	for _, label := range labels {
		items = append(items, label.Name)
	}
	return map[string]any{"labels": items}, nil
}

func (s *Server) handleTimer(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
		Code   string `json:"code"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "start":
		code := strings.TrimSpace(args.Code)
		if code == "" {
			return nil, fmt.Errorf("%w: code is required when action is 'start'", domain.ErrInvalidInput)
		}
		outcome, err := s.timers.StartTimer(ctx, code, "")
		if err != nil {
			return nil, err
		}
		proj, err := s.projects.GetByID(ctx, outcome.Task.ProjectID)
		if err != nil {
			return nil, err
		}
		return timerResult{
			Action:              "start",
			Active:              true,
			TaskCode:            outcome.Task.Code,
			TaskTitle:           outcome.Task.Title,
			ProjectKey:          proj.Key,
			TaskStatus:          string(outcome.Task.Status),
			EntryID:             outcome.Entry.ID,
			StartedAt:           outcome.Entry.StartedAt.UTC().Format(time.RFC3339),
			ElapsedSeconds:      0,
			ElapsedFormatted:    service.FormatDurationHMS(0),
			PreviousTimerClosed: outcome.PreviousEntry != nil,
		}, nil

	case "resume":
		outcome, err := s.timers.ResumeLast(ctx)
		if err != nil {
			return nil, err
		}
		proj, err := s.projects.GetByID(ctx, outcome.Task.ProjectID)
		if err != nil {
			return nil, err
		}
		return timerResult{
			Action:              "resume",
			Active:              true,
			TaskCode:            outcome.Task.Code,
			TaskTitle:           outcome.Task.Title,
			ProjectKey:          proj.Key,
			TaskStatus:          string(outcome.Task.Status),
			EntryID:             outcome.Entry.ID,
			StartedAt:           outcome.Entry.StartedAt.UTC().Format(time.RFC3339),
			ElapsedSeconds:      0,
			ElapsedFormatted:    service.FormatDurationHMS(0),
			PreviousTimerClosed: outcome.PreviousEntry != nil,
		}, nil

	case "stop":
		stopped, err := s.timers.StopTimer(ctx)
		if err != nil {
			return nil, err
		}
		proj, err := s.projects.GetByID(ctx, stopped.Task.ProjectID)
		if err != nil {
			return nil, err
		}
		elapsed := stopped.Entry.Duration(time.Time{})
		return timerResult{
			Action:           "stop",
			Active:           false,
			TaskCode:         stopped.Task.Code,
			TaskTitle:        stopped.Task.Title,
			ProjectKey:       proj.Key,
			TaskStatus:       string(stopped.Task.Status),
			EntryID:          stopped.Entry.ID,
			StartedAt:        stopped.Entry.StartedAt.UTC().Format(time.RFC3339),
			ElapsedSeconds:   int64(elapsed / time.Second),
			ElapsedFormatted: service.FormatDurationHMS(elapsed),
		}, nil

	case "status":
		status, err := s.timers.Status(ctx)
		if err != nil {
			return nil, err
		}
		if !status.Active || status.Task == nil || status.Entry == nil {
			return timerResult{
				Action:           "status",
				Active:           false,
				ElapsedSeconds:   0,
				ElapsedFormatted: service.FormatDurationHMS(0),
			}, nil
		}
		proj, err := s.projects.GetByID(ctx, status.Task.ProjectID)
		if err != nil {
			return nil, err
		}
		elapsed := status.Elapsed
		if elapsed < 0 {
			elapsed = 0
		}
		return timerResult{
			Action:           "status",
			Active:           true,
			TaskCode:         status.Task.Code,
			TaskTitle:        status.Task.Title,
			ProjectKey:       proj.Key,
			TaskStatus:       string(status.Task.Status),
			EntryID:          status.Entry.ID,
			StartedAt:        status.Entry.StartedAt.UTC().Format(time.RFC3339),
			ElapsedSeconds:   int64(elapsed / time.Second),
			ElapsedFormatted: service.FormatDurationHMS(elapsed),
		}, nil

	default:
		return nil, fmt.Errorf("%w: invalid action %q (must be start, resume, stop, or status)", domain.ErrInvalidInput, args.Action)
	}
}

func duePtr(due *time.Time) *string {
	if due == nil {
		return nil
	}
	formatted := domain.FormatDueDate(due)
	return &formatted
}

func (s *Server) dueRange(raw string) (from, to *time.Time, onlyOpen bool, err error) {
	trimmed := strings.ToLower(strings.TrimSpace(raw))
	if trimmed == "" || trimmed == "all" {
		return nil, nil, false, nil
	}
	now := s.now().UTC()
	today := domain.TodayIn(now, s.location)
	switch trimmed {
	case "today", "hoy":
		d := today
		return &d, &d, false, nil
	case "upcoming", "next", "proximas", "próximas":
		f := today.AddDate(0, 0, 1)
		t := today.AddDate(0, 0, 7)
		return &f, &t, false, nil
	case "overdue", "vencidas":
		t := today.AddDate(0, 0, -1)
		return nil, &t, true, nil
	}
	due, err := domain.ParseDueDate(trimmed, now, s.location)
	if err != nil {
		return nil, nil, false, err
	}
	return due, due, false, nil
}

func (s *Server) now() time.Time {
	if s.clock == nil {
		return time.Now().UTC()
	}
	return s.clock().UTC()
}
