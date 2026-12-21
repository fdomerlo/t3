package mcp

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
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
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &invalidToolArgsError{msg: fmt.Sprintf("invalid tool arguments: %v", err)}
	}
	var trailing any
	if err := dec.Decode(&trailing); err != io.EOF {
		return &invalidToolArgsError{msg: "invalid tool arguments: unexpected trailing data"}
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
			Name:        "t3_project",
			Description: "Manage projects: list, create, rename, or delete empty non-INBOX projects.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"list", "create", "rename", "delete"},
						"description": "Project action (list, create, rename, or delete; defaults to list)",
					},
					"key": map[string]any{
						"type":        "string",
						"description": "Project key (2-8 chars starting with a letter; required for create, rename, delete)",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Project display name (required for create and rename)",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_cycle",
			Description: "Manage sprint/cycles: list, inspect active, create, update, activate, close (with task migration), or delete.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"list", "active", "create", "update", "activate", "close", "delete"},
						"description": "Cycle action (defaults to list)",
					},
					"id": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Cycle ID (required for update, activate, close, delete)",
					},
					"name": map[string]any{
						"type":        "string",
						"description": "Cycle name (required for create, optional for update)",
					},
					"start_date": map[string]any{
						"type":        "string",
						"description": "Optional start date (YYYY-MM-DD)",
					},
					"end_date": map[string]any{
						"type":        "string",
						"description": "Optional end date (YYYY-MM-DD)",
					},
					"active": map[string]any{
						"type":        "boolean",
						"description": "Start cycle immediately as active (for create)",
					},
					"next_cycle_id": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Target cycle ID to migrate open tasks into (optional for close)",
					},
				},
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
						"description": "Optional project key (e.g. INBOX)",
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
					"search": map[string]any{
						"type":        "string",
						"description": "Optional case-insensitive text search across code, title, and description",
					},
					"limit": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Optional maximum number of tasks to return",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_get_task",
			Description: "Inspect full details for a task by code or numeric ID, including description, checklist items, work log notes, and time entries.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (e.g. INBOX-1) or numeric ID",
					},
				},
				"required":             []string{"code"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_create_task",
			Description: "Create a new task in a project (defaults to project INBOX / backlog unless due, explicit status, or another project is set).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"title": map[string]any{
						"type":        "string",
						"description": "Task title (required)",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Project key (optional, defaults to INBOX)",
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
						"description": "Optional initial status (backlog or todo; defaults to backlog in INBOX without due date, or todo otherwise)",
					},
					"due": map[string]any{
						"type":        "string",
						"description": "Optional due date (YYYY-MM-DD, today, tomorrow, +7d, or none)",
					},
					"recurrence": map[string]any{
						"type":        "string",
						"description": "Optional recurrence rule (daily, weekdays, weekly, monthly, Nd, Nw, Nm, or none)",
					},
					"labels": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optional labels (created on demand)",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Optional cycle assignment: active, none, or a numeric cycle ID",
					},
					"checklist": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Optional initial checklist step titles",
					},
				},
				"required":             []string{"title"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_update_task",
			Description: "Edit a task's fields (title, description or append_description, estimate_minutes, priority, status, due, recurrence, labels, project, cycle).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (e.g. INBOX-1) or numeric ID (required)",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "New task title",
					},
					"description": map[string]any{
						"type":        "string",
						"description": "New description (or text to append when append_description is true)",
					},
					"append_description": map[string]any{
						"type":        "boolean",
						"description": "Append description to existing description instead of replacing",
					},
					"estimate_minutes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "New estimate in minutes",
					},
					"priority": map[string]any{
						"type":        "string",
						"enum":        []string{"none", "low", "medium", "high", "urgent"},
						"description": "New priority",
					},
					"status": map[string]any{
						"type":        "string",
						"enum":        []string{"backlog", "todo", "in_progress", "done", "canceled"},
						"description": "New status",
					},
					"due": map[string]any{
						"type":        "string",
						"description": "New due date (YYYY-MM-DD, today, tomorrow, +7d, or none)",
					},
					"recurrence": map[string]any{
						"type":        "string",
						"description": "New recurrence rule (daily, weekdays, weekly, monthly, Nd, Nw, Nm, or none)",
					},
					"labels": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Replace task labels (pass empty array to clear)",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Move task to another project key (reassigns code)",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Target cycle: active, none, or numeric ID",
					},
				},
				"required":             []string{"code"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_delete_task",
			Description: "Delete one or multiple tasks by code or numeric ID.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Single task code or ID",
					},
					"codes": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Multiple task codes or IDs",
					},
				},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_update_task_status",
			Description: "Update the status of a task identified by its code (e.g. INBOX-1).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (e.g. INBOX-1)",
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
			Name:        "t3_move_task",
			Description: "Move one or multiple tasks to another project (reassigning code), status, priority, and/or cycle.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"code": map[string]any{
						"type":        "string",
						"description": "Single task code or ID",
					},
					"codes": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Multiple task codes or IDs for batch move",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Target project key (e.g. OPS)",
					},
					"status": map[string]any{
						"type":        "string",
						"enum":        []string{"backlog", "todo", "in_progress", "done", "canceled"},
						"description": "Target status",
					},
					"priority": map[string]any{
						"type":        "string",
						"enum":        []string{"none", "low", "medium", "high", "urgent"},
						"description": "Target priority",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Target cycle (active, none, or numeric ID)",
					},
				},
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
					"note": map[string]any{
						"type":        "string",
						"description": "Optional session note (used when action is start)",
					},
				},
				"required":             []string{"action"},
				"additionalProperties": false,
			},
		},
		{
			Name:        "t3_log",
			Description: "Manage manual work time entries: add, list, edit, or delete logged sessions.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"add", "list", "edit", "delete"},
						"description": "Time log action (add, list, edit, or delete)",
					},
					"code": map[string]any{
						"type":        "string",
						"description": "Task code or ID (required for add and list)",
					},
					"entry_id": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Time entry ID (required for edit and delete)",
					},
					"duration": map[string]any{
						"type":        "string",
						"description": "Duration string such as 30m or 1h15m (for add and edit)",
					},
					"minutes": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Alternative duration in minutes if duration string is omitted",
					},
					"note": map[string]any{
						"type":        "string",
						"description": "Session note describing work completed (for add and edit)",
					},
				},
				"required":             []string{"action"},
				"additionalProperties": false,
			},
		},
	}

	s.toolHandlers = map[string]toolHandler{
		"t3_list_projects":      s.handleListProjects,
		"t3_project":            s.handleProject,
		"t3_cycle":              s.handleCycle,
		"t3_list_tasks":         s.handleListTasks,
		"t3_get_task":           s.handleGetTask,
		"t3_create_task":        s.handleCreateTask,
		"t3_update_task":        s.handleUpdateTask,
		"t3_update_task_status": s.handleUpdateTaskStatus,
		"t3_move_task":          s.handleMoveTask,
		"t3_delete_task":        s.handleDeleteTask,
		"t3_list_labels":        s.handleListLabels,
		"t3_timer":              s.handleTimer,
		"t3_log":                s.handleLog,
	}
	if s.checklists != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_checklist",
			Description: "Manage task checklist items: add, list, toggle, mark done/undone, or delete.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"add", "list", "toggle", "done", "undone", "delete"},
						"description": "Checklist action",
					},
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (required for add and list)",
					},
					"title": map[string]any{
						"type":        "string",
						"description": "Checklist item title (required for add)",
					},
					"item_id": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Checklist item ID (required for toggle, done, undone, and delete)",
					},
				},
				"required":             []string{"action"},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_checklist"] = s.handleChecklist
	}
	if s.notes != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_note",
			Description: "Manage structured work log notes on tasks: add, list, or delete.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"add", "list", "delete"},
						"description": "Note action",
					},
					"code": map[string]any{
						"type":        "string",
						"description": "Task code or ID (required for add and list)",
					},
					"kind": map[string]any{
						"type":        "string",
						"enum":        []string{"note", "decision", "blocker", "handoff"},
						"description": "Note kind (defaults to note)",
					},
					"author": map[string]any{
						"type":        "string",
						"description": "Author name (e.g. human, antigravity, opencode, zed; defaults to human)",
					},
					"body": map[string]any{
						"type":        "string",
						"description": "Markdown/text note body (required for add)",
					},
					"note_id": map[string]any{
						"type":        "integer",
						"minimum":     1,
						"description": "Note ID (required for delete)",
					},
				},
				"required":             []string{"action"},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_note"] = s.handleNote
	}
	if s.agenda != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_agenda",
			Description: "Inspect the daily agenda timeline/planned tasks or schedule tasks for today/tomorrow/YYYY-MM-DD.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"view", "plan"},
						"description": "Agenda action (view or plan; defaults to view)",
					},
					"date": map[string]any{
						"type":        "string",
						"description": "Target date for view (today, tomorrow, yesterday, +Nd, or YYYY-MM-DD)",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project key filter for view",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Optional cycle filter for view: active or numeric ID",
					},
					"code": map[string]any{
						"type":        "string",
						"description": "Task code (for action='plan')",
					},
					"codes": map[string]any{
						"type":        "array",
						"items":       map[string]any{"type": "string"},
						"description": "Multiple task codes (for action='plan')",
					},
					"target": map[string]any{
						"type":        "string",
						"description": "Schedule target for action='plan' (today, tomorrow, +Nd, YYYY-MM-DD, or none)",
					},
				},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_agenda"] = s.handleAgenda
	}
	if s.goals != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_goal",
			Description: "Inspect daily/weekly focus time goals & progress, or configure daily_minutes, weekly_minutes, and break_every_minutes.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"status", "set"},
						"description": "Goal action (status or set; defaults to status)",
					},
					"daily_minutes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Daily focus target in minutes (0 disables)",
					},
					"weekly_minutes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Weekly focus target in minutes (0 disables)",
					},
					"break_every_minutes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Break reminder interval in minutes (0 disables)",
					},
				},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_goal"] = s.handleGoal
	}
	if s.budgets != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_budget",
			Description: "Manage and inspect time budgets and cycle burn-down by project and/or cycle (list, show, set, delete).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"list", "show", "set", "delete"},
						"description": "Budget action (defaults to show when project/cycle is set, else list)",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project key",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Optional cycle filter: active or numeric cycle ID",
					},
					"target_minutes": map[string]any{
						"type":        "integer",
						"minimum":     0,
						"description": "Target time budget in minutes (for action='set'; 0 clears the budget)",
					},
				},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_budget"] = s.handleBudget
	}
	if s.relations != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_relation",
			Description: "Manage typed relations between tasks (blocked_by / related): list, add, or delete.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"list", "add", "delete"},
						"description": "Relation action (defaults to list)",
					},
					"code": map[string]any{
						"type":        "string",
						"description": "Source task code or ID",
					},
					"kind": map[string]any{
						"type":        "string",
						"enum":        []string{"blocked_by", "related"},
						"description": "Relation kind (required for add and delete)",
					},
					"target_code": map[string]any{
						"type":        "string",
						"description": "Target task code or ID (required for add and delete)",
					},
				},
				"required":             []string{"code"},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_relation"] = s.handleRelation
	}
	if s.reports != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_report",
			Description: "Generate time tracking & task completion report for a period (today, yesterday, week, or custom from/to dates).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"period": map[string]any{
						"type":        "string",
						"enum":        []string{"today", "yesterday", "week", "custom"},
						"description": "Report period (defaults to today, or custom when from/to are provided)",
					},
					"from": map[string]any{
						"type":        "string",
						"description": "Inclusive start date (YYYY-MM-DD) for custom period",
					},
					"to": map[string]any{
						"type":        "string",
						"description": "Inclusive end date (YYYY-MM-DD) for custom period",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project key filter",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Optional cycle filter: active or numeric cycle ID",
					},
				},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_report"] = s.handleReport
	}
	if s.reviews != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_review",
			Description: "Inspect daily review summary & pending tasks, or execute day-close carry-over decisions.",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"status", "close"},
						"description": "Review action (status or close; defaults to status)",
					},
					"project": map[string]any{
						"type":        "string",
						"description": "Optional project key filter",
					},
					"cycle": map[string]any{
						"type":        "string",
						"description": "Optional cycle filter: active or numeric cycle ID",
					},
					"decisions": map[string]any{
						"type":        "array",
						"description": "Explicit per-task close decisions (for action='close')",
						"items": map[string]any{
							"type": "object",
							"properties": map[string]any{
								"code": map[string]any{
									"type":        "string",
									"description": "Task code or ID",
								},
								"action": map[string]any{
									"type":        "string",
									"enum":        []string{"carry_over", "backlog", "done", "keep"},
									"description": "Close decision for this task",
								},
							},
							"required":             []string{"code", "action"},
							"additionalProperties": false,
						},
					},
					"carry_all_pending": map[string]any{
						"type":        "boolean",
						"description": "Move all undecided pending tasks forward to tomorrow (for action='close')",
					},
					"stop_active_timer": map[string]any{
						"type":        "boolean",
						"description": "Stop the running timer before closing the day (for action='close')",
					},
				},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_review"] = s.handleReview
	}
	if s.syncSvc != nil {
		s.toolDefs = append(s.toolDefs, toolDefinition{
			Name:        "t3_sync",
			Description: "On-demand multi-device synchronization status or execution (status, pull, push, sync).",
			InputSchema: map[string]any{
				"type": "object",
				"properties": map[string]any{
					"action": map[string]any{
						"type":        "string",
						"enum":        []string{"status", "pull", "push", "sync"},
						"description": "Sync action (defaults to status)",
					},
					"fetch": map[string]any{
						"type":        "boolean",
						"description": "Fetch remote refs before reporting status (only used for action='status')",
					},
				},
				"additionalProperties": false,
			},
		})
		s.toolHandlers["t3_sync"] = s.handleSync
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

type checklistProgress struct {
	Total int `json:"total"`
	Done  int `json:"done"`
}

type taskItem struct {
	ID              int64              `json:"id"`
	Code            string             `json:"code"`
	ProjectKey      string             `json:"project_key"`
	CycleID         *int64             `json:"cycle_id"`
	Title           string             `json:"title"`
	Description     string             `json:"description,omitempty"`
	Status          string             `json:"status"`
	Priority        string             `json:"priority"`
	EstimateMinutes int                `json:"estimate_minutes"`
	DueDate         *string            `json:"due_date,omitempty"`
	Recurrence      string             `json:"recurrence,omitempty"`
	Labels          []string           `json:"labels,omitempty"`
	Checklist       *checklistProgress `json:"checklist,omitempty"`
	IsBlocked       bool               `json:"is_blocked"`
	BlockedByCount  int                `json:"blocked_by_count"`
	TrackedSeconds  int64              `json:"tracked_seconds"`
}

func (s *Server) handleListTasks(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Project string `json:"project"`
		Status  string `json:"status"`
		Cycle   string `json:"cycle"`
		Due     string `json:"due"`
		Label   string `json:"label"`
		Search  string `json:"search"`
		Limit   int    `json:"limit"`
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

	if query := strings.ToLower(strings.TrimSpace(args.Search)); query != "" {
		filtered := make([]domain.Task, 0, len(tasks))
		for _, t := range tasks {
			if strings.Contains(strings.ToLower(t.Code), query) ||
				strings.Contains(strings.ToLower(t.Title), query) ||
				strings.Contains(strings.ToLower(t.Description), query) {
				filtered = append(filtered, t)
			}
		}
		tasks = filtered
	}
	if args.Limit > 0 && len(tasks) > args.Limit {
		tasks = tasks[:args.Limit]
	}

	items, err := s.tasksToItems(ctx, tasks)
	if err != nil {
		return nil, err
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
		Recurrence      string   `json:"recurrence"`
		Labels          []string `json:"labels"`
		Cycle           string   `json:"cycle"`
		Checklist       []string `json:"checklist"`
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

	var status domain.TaskStatus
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

	due, err := domain.ParseDueDate(args.Due, s.clock().UTC(), s.location)
	if err != nil {
		return nil, err
	}

	var (
		cycleID *int64
		noCycle bool
	)
	if strings.TrimSpace(args.Cycle) != "" {
		cycleID, noCycle, err = s.cycles.ResolveFilter(ctx, args.Cycle)
		if err != nil {
			return nil, err
		}
	}

	created, err := s.tasks.CreateTask(ctx, service.CreateTaskInput{
		ProjectKey:      projectKey,
		CycleID:         cycleID,
		NoCycle:         noCycle,
		Title:           args.Title,
		Description:     args.Description,
		Status:          status,
		Priority:        priority,
		EstimateMinutes: args.EstimateMinutes,
		DueDate:         due,
		Recurrence:      args.Recurrence,
		Labels:          args.Labels,
	})
	if err != nil {
		return nil, err
	}

	if len(args.Checklist) > 0 && s.checklists != nil {
		for _, step := range args.Checklist {
			if strings.TrimSpace(step) == "" {
				continue
			}
			if _, err := s.checklists.Add(ctx, created.Code, step); err != nil {
				return nil, err
			}
		}
		refreshed, err := s.tasks.GetTask(ctx, created.Code)
		if err != nil {
			return nil, err
		}
		created = refreshed
	}

	return s.taskToItem(ctx, created)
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
	return s.taskToItem(ctx, updated)
}

func (s *Server) handleMoveTask(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Code     string   `json:"code"`
		Codes    []string `json:"codes"`
		Project  string   `json:"project"`
		Status   string   `json:"status"`
		Priority string   `json:"priority"`
		Cycle    string   `json:"cycle"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	refs := append([]string(nil), args.Codes...)
	if c := strings.TrimSpace(args.Code); c != "" {
		refs = append(refs, c)
	}

	var statusPtr *domain.TaskStatus
	if strings.TrimSpace(args.Status) != "" {
		parsed, err := domain.ParseTaskStatus(args.Status)
		if err != nil {
			return nil, err
		}
		statusPtr = &parsed
	}

	var priorityPtr *domain.Priority
	if strings.TrimSpace(args.Priority) != "" {
		parsed, err := domain.ParsePriority(args.Priority)
		if err != nil {
			return nil, err
		}
		priorityPtr = &parsed
	}

	cycleID, clearCycle, err := s.cycles.ResolveFilter(ctx, args.Cycle)
	if err != nil {
		return nil, err
	}

	moved, err := s.tasks.BatchUpdate(ctx, service.BatchUpdateInput{
		Refs:       refs,
		ProjectKey: args.Project,
		Status:     statusPtr,
		Priority:   priorityPtr,
		CycleID:    cycleID,
		ClearCycle: clearCycle,
	})
	if err != nil {
		return nil, err
	}

	items, err := s.tasksToItems(ctx, moved)
	if err != nil {
		return nil, err
	}
	return map[string]any{"moved": items}, nil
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
		Note   string `json:"note"`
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
		outcome, err := s.timers.StartTimer(ctx, code, args.Note)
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

type checklistItemPayload struct {
	ID       int64  `json:"id"`
	TaskID   int64  `json:"task_id"`
	Title    string `json:"title"`
	Done     bool   `json:"done"`
	Position int    `json:"position"`
}

func (s *Server) handleChecklist(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
		Code   string `json:"code"`
		Title  string `json:"title"`
		ItemID int64  `json:"item_id"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "add":
		if strings.TrimSpace(args.Code) == "" {
			return nil, fmt.Errorf("%w: code is required when action is 'add'", domain.ErrInvalidInput)
		}
		item, err := s.checklists.Add(ctx, args.Code, args.Title)
		if err != nil {
			return nil, err
		}
		return checklistItemPayload{
			ID:       item.ID,
			TaskID:   item.TaskID,
			Title:    item.Title,
			Done:     item.Done,
			Position: item.Position,
		}, nil

	case "list":
		if strings.TrimSpace(args.Code) == "" {
			return nil, fmt.Errorf("%w: code is required when action is 'list'", domain.ErrInvalidInput)
		}
		task, items, err := s.checklists.List(ctx, args.Code)
		if err != nil {
			return nil, err
		}
		out := make([]checklistItemPayload, 0, len(items))
		for _, it := range items {
			out = append(out, checklistItemPayload{
				ID:       it.ID,
				TaskID:   it.TaskID,
				Title:    it.Title,
				Done:     it.Done,
				Position: it.Position,
			})
		}
		return map[string]any{
			"task_code": task.Code,
			"checklist": checklistProgress{Total: task.Checklist.Total, Done: task.Checklist.Done},
			"items":     out,
		}, nil

	case "toggle":
		if args.ItemID <= 0 {
			return nil, fmt.Errorf("%w: item_id must be positive", domain.ErrInvalidInput)
		}
		item, err := s.checklists.Toggle(ctx, args.ItemID)
		if err != nil {
			return nil, err
		}
		return checklistItemPayload{
			ID:       item.ID,
			TaskID:   item.TaskID,
			Title:    item.Title,
			Done:     item.Done,
			Position: item.Position,
		}, nil

	case "done", "undone":
		if args.ItemID <= 0 {
			return nil, fmt.Errorf("%w: item_id must be positive", domain.ErrInvalidInput)
		}
		item, err := s.checklists.SetDone(ctx, args.ItemID, action == "done")
		if err != nil {
			return nil, err
		}
		return checklistItemPayload{
			ID:       item.ID,
			TaskID:   item.TaskID,
			Title:    item.Title,
			Done:     item.Done,
			Position: item.Position,
		}, nil

	case "delete":
		if args.ItemID <= 0 {
			return nil, fmt.Errorf("%w: item_id must be positive", domain.ErrInvalidInput)
		}
		if err := s.checklists.Delete(ctx, args.ItemID); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "item_id": args.ItemID}, nil

	default:
		return nil, fmt.Errorf("%w: invalid checklist action %q", domain.ErrInvalidInput, args.Action)
	}
}

type taskNotePayload struct {
	ID        int64  `json:"id"`
	SyncID    string `json:"sync_id"`
	TaskID    int64  `json:"task_id"`
	Kind      string `json:"kind"`
	Author    string `json:"author"`
	Body      string `json:"body"`
	CreatedAt string `json:"created_at"`
}

func toTaskNotePayload(n domain.TaskNote) taskNotePayload {
	return taskNotePayload{
		ID:        n.ID,
		SyncID:    n.SyncID,
		TaskID:    n.TaskID,
		Kind:      string(n.Kind),
		Author:    n.Author,
		Body:      n.Body,
		CreatedAt: n.CreatedAt.UTC().Format(time.RFC3339),
	}
}

func (s *Server) handleNote(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
		Code   string `json:"code"`
		Kind   string `json:"kind"`
		Author string `json:"author"`
		Body   string `json:"body"`
		NoteID int64  `json:"note_id"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	switch action {
	case "add":
		if strings.TrimSpace(args.Code) == "" {
			return nil, fmt.Errorf("%w: code is required when action is 'add'", domain.ErrInvalidInput)
		}
		note, err := s.notes.Add(ctx, args.Code, domain.NoteKind(args.Kind), args.Author, args.Body)
		if err != nil {
			return nil, err
		}
		return toTaskNotePayload(note), nil

	case "list":
		if strings.TrimSpace(args.Code) == "" {
			return nil, fmt.Errorf("%w: code is required when action is 'list'", domain.ErrInvalidInput)
		}
		task, notes, err := s.notes.List(ctx, args.Code)
		if err != nil {
			return nil, err
		}
		out := make([]taskNotePayload, 0, len(notes))
		for _, n := range notes {
			out = append(out, toTaskNotePayload(n))
		}
		return map[string]any{
			"task_code": task.Code,
			"notes":     out,
		}, nil

	case "delete":
		if args.NoteID <= 0 {
			return nil, fmt.Errorf("%w: note_id must be positive", domain.ErrInvalidInput)
		}
		if err := s.notes.Delete(ctx, args.NoteID); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "note_id": args.NoteID}, nil

	default:
		return nil, fmt.Errorf("%w: invalid note action %q (must be add, list, or delete)", domain.ErrInvalidInput, args.Action)
	}
}

func (s *Server) handleAgenda(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action  string   `json:"action"`
		Date    string   `json:"date"`
		Project string   `json:"project"`
		Cycle   string   `json:"cycle"`
		Code    string   `json:"code"`
		Codes   []string `json:"codes"`
		Target  string   `json:"target"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "view"
	}

	switch action {
	case "plan":
		refs := append([]string(nil), args.Codes...)
		if c := strings.TrimSpace(args.Code); c != "" {
			refs = append(refs, c)
		}
		target := strings.TrimSpace(args.Target)
		if target == "" {
			target = strings.TrimSpace(args.Date)
		}
		updated, err := s.agenda.PlanTasks(ctx, refs, target)
		if err != nil {
			return nil, err
		}
		out := make([]map[string]any, 0, len(updated))
		for _, t := range updated {
			out = append(out, map[string]any{
				"code":     t.Code,
				"title":    t.Title,
				"due_date": domain.FormatDueDate(t.DueDate),
			})
		}
		return map[string]any{"planned": out}, nil

	case "view":
		var cycleID *int64
		if strings.TrimSpace(args.Cycle) != "" {
			id, onlyNone, err := s.cycles.ResolveFilter(ctx, args.Cycle)
			if err != nil {
				return nil, err
			}
			if onlyNone {
				return nil, fmt.Errorf("%w: cycle 'none' is not supported for agenda view", domain.ErrInvalidInput)
			}
			cycleID = id
		}
		agenda, err := s.agenda.BuildAgenda(ctx, service.AgendaInput{
			Date:       args.Date,
			ProjectKey: args.Project,
			CycleID:    cycleID,
			Location:   s.location,
		})
		if err != nil {
			return nil, err
		}
		toItems := func(list []service.AgendaTaskItem) []map[string]any {
			out := make([]map[string]any, 0, len(list))
			for _, it := range list {
				out = append(out, map[string]any{
					"code":              it.Task.Code,
					"project_key":       it.ProjectKey,
					"title":             it.Task.Title,
					"status":            string(it.Task.Status),
					"priority":          it.Task.Priority.String(),
					"estimate_minutes":  it.Task.EstimateMinutes,
					"due_date":          domain.FormatDueDate(it.Task.DueDate),
					"recurrence":        it.Task.Recurrence,
					"tracked_day_sec":   int64(it.TrackedOnDay.Seconds()),
					"tracked_total_sec": int64(it.TrackedTotal.Seconds()),
				})
			}
			return out
		}
		timeline := make([]map[string]any, 0, len(agenda.Timeline))
		for _, b := range agenda.Timeline {
			timeline = append(timeline, map[string]any{
				"task_code":        b.TaskCode,
				"task_title":       b.TaskTitle,
				"start":            b.StartLocal.Format(time.RFC3339),
				"end":              b.EndLocal.Format(time.RFC3339),
				"duration_seconds": int64(b.Duration.Seconds()),
				"note":             b.Note,
				"active":           b.Active,
			})
		}
		calEvents := make([]map[string]any, 0, len(agenda.CalendarEvents))
		for _, ev := range agenda.CalendarEvents {
			calEvents = append(calEvents, map[string]any{
				"uid":      ev.UID,
				"summary":  ev.Summary,
				"location": ev.Location,
				"start":    ev.StartLocal.Format(time.RFC3339),
				"end":      ev.EndLocal.Format(time.RFC3339),
				"all_day":  ev.AllDay,
			})
		}
		payload := map[string]any{
			"date":                  agenda.Date.Format(time.DateOnly),
			"is_today":              agenda.IsToday,
			"planned_minutes":       agenda.PlannedMinutes,
			"overdue_minutes":       agenda.OverdueMinutes,
			"tracked_day_seconds":   int64(agenda.TrackedOnDay.Seconds()),
			"tracked_day_formatted": service.FormatDurationHMS(agenda.TrackedOnDay),
			"overdue_tasks":         toItems(agenda.OverdueTasks),
			"planned_tasks":         toItems(agenda.PlannedTasks),
			"timeline":              timeline,
			"calendar_events":       calEvents,
		}
		if agenda.CalendarError != "" {
			payload["calendar_error"] = agenda.CalendarError
		}
		return payload, nil

	default:
		return nil, fmt.Errorf("%w: invalid agenda action %q (must be view or plan)", domain.ErrInvalidInput, args.Action)
	}
}

func (s *Server) handleGoal(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action            string `json:"action"`
		DailyMinutes      *int   `json:"daily_minutes"`
		WeeklyMinutes     *int   `json:"weekly_minutes"`
		BreakEveryMinutes *int   `json:"break_every_minutes"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "status"
	}

	switch action {
	case "set":
		if args.DailyMinutes == nil && args.WeeklyMinutes == nil && args.BreakEveryMinutes == nil {
			return nil, fmt.Errorf("%w: specify daily_minutes, weekly_minutes, or break_every_minutes", domain.ErrInvalidInput)
		}
		if _, err := s.goals.SetGoals(ctx, service.SetGoalsInput{
			DailyGoalMinutes:  args.DailyMinutes,
			WeeklyGoalMinutes: args.WeeklyMinutes,
			BreakEveryMinutes: args.BreakEveryMinutes,
		}); err != nil {
			return nil, err
		}
		return s.goalProgressPayload(ctx)

	case "status":
		return s.goalProgressPayload(ctx)

	default:
		return nil, fmt.Errorf("%w: invalid goal action %q (must be status or set)", domain.ErrInvalidInput, args.Action)
	}
}

func (s *Server) goalProgressPayload(ctx context.Context) (map[string]any, error) {
	prog, err := s.goals.Progress(ctx, s.location)
	if err != nil {
		return nil, err
	}
	return map[string]any{
		"daily_goal_minutes":  prog.Settings.DailyGoalMinutes,
		"daily_tracked_sec":   int64(prog.TodayTracked / time.Second),
		"daily_percent":       prog.DailyPercent,
		"daily_met":           prog.DailyMet,
		"weekly_goal_minutes": prog.Settings.WeeklyGoalMinutes,
		"weekly_tracked_sec":  int64(prog.WeekTracked / time.Second),
		"weekly_percent":      prog.WeeklyPercent,
		"weekly_met":          prog.WeeklyMet,
		"break_every_minutes": prog.Settings.BreakEveryMinutes,
	}, nil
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
