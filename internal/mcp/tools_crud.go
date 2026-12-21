package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
	"github.com/fdomerlo/t3/internal/service"
)

type cycleItem struct {
	ID        int64  `json:"id"`
	Name      string `json:"name"`
	StartDate string `json:"start_date"`
	EndDate   string `json:"end_date"`
	Status    string `json:"status"`
}

type timeEntryPayload struct {
	ID              int64   `json:"id"`
	StartedAt       string  `json:"started_at"`
	EndedAt         *string `json:"ended_at,omitempty"`
	DurationSeconds int64   `json:"duration_seconds"`
	Note            string  `json:"note,omitempty"`
	Active          bool    `json:"active"`
}

func (s *Server) taskToItem(ctx context.Context, t domain.Task) (taskItem, error) {
	proj, err := s.projects.GetByID(ctx, t.ProjectID)
	if err != nil {
		return taskItem{}, err
	}
	tracked, err := s.timers.TotalDuration(ctx, t.Code)
	if err != nil {
		return taskItem{}, err
	}
	if tracked < 0 {
		tracked = 0
	}
	var checklist *checklistProgress
	if t.Checklist.Total > 0 {
		checklist = &checklistProgress{
			Total: t.Checklist.Total,
			Done:  t.Checklist.Done,
		}
	}
	return taskItem{
		ID:              t.ID,
		Code:            t.Code,
		ProjectKey:      proj.Key,
		CycleID:         t.CycleID,
		Title:           t.Title,
		Description:     t.Description,
		Status:          string(t.Status),
		Priority:        t.Priority.String(),
		EstimateMinutes: t.EstimateMinutes,
		DueDate:         duePtr(t.DueDate),
		Recurrence:      t.Recurrence,
		Labels:          t.Labels,
		Checklist:       checklist,
		TrackedSeconds:  int64(tracked / time.Second),
	}, nil
}

func (s *Server) tasksToItems(ctx context.Context, tasks []domain.Task) ([]taskItem, error) {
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
	var relSummary map[int64]service.TaskRelationSummary
	if s.relations != nil {
		relSummary, err = s.relations.SummaryByTask(ctx)
		if err != nil {
			return nil, err
		}
	}
	items := make([]taskItem, 0, len(tasks))
	for _, t := range tasks {
		d := durations[t.ID]
		if d < 0 {
			d = 0
		}
		var checklist *checklistProgress
		if t.Checklist.Total > 0 {
			checklist = &checklistProgress{
				Total: t.Checklist.Total,
				Done:  t.Checklist.Done,
			}
		}
		rel := relSummary[t.ID]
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
			Recurrence:      t.Recurrence,
			Labels:          t.Labels,
			Checklist:       checklist,
			IsBlocked:       rel.OpenBlockedBy > 0,
			BlockedByCount:  rel.OpenBlockedBy,
			TrackedSeconds:  int64(d / time.Second),
		})
	}
	return items, nil
}

func (s *Server) handleProject(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action string `json:"action"`
		Key    string `json:"key"`
		Name   string `json:"name"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	switch action {
	case "list":
		return s.handleListProjects(ctx, json.RawMessage(`{}`))

	case "create":
		proj, err := s.projects.Create(ctx, args.Key, args.Name)
		if err != nil {
			return nil, err
		}
		return projectItem{Key: proj.Key, Name: proj.Name}, nil

	case "rename":
		if strings.TrimSpace(args.Key) == "" {
			return nil, fmt.Errorf("%w: key is required when action is 'rename'", domain.ErrInvalidInput)
		}
		proj, err := s.projects.Update(ctx, args.Key, args.Name)
		if err != nil {
			return nil, err
		}
		return projectItem{Key: proj.Key, Name: proj.Name}, nil

	case "delete":
		key := domain.NormalizeProjectKey(args.Key)
		if key == "" {
			return nil, fmt.Errorf("%w: key is required when action is 'delete'", domain.ErrInvalidInput)
		}
		if err := s.projects.Delete(ctx, key); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "key": key}, nil

	default:
		return nil, fmt.Errorf("%w: invalid project action %q (must be list, create, rename, or delete)", domain.ErrInvalidInput, args.Action)
	}
}

func toCycleItem(c domain.Cycle) cycleItem {
	return cycleItem{
		ID:        c.ID,
		Name:      c.Name,
		StartDate: c.StartDate.UTC().Format(time.DateOnly),
		EndDate:   c.EndDate.UTC().Format(time.DateOnly),
		Status:    string(c.Status),
	}
}

func parseCycleDateArg(field, raw string) (time.Time, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse(time.DateOnly, trimmed)
	if err != nil {
		return time.Time{}, fmt.Errorf("%w: invalid %s %q (expected YYYY-MM-DD)", domain.ErrInvalidInput, field, raw)
	}
	return parsed, nil
}

func (s *Server) handleCycle(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action      string `json:"action"`
		ID          int64  `json:"id"`
		Name        string `json:"name"`
		StartDate   string `json:"start_date"`
		EndDate     string `json:"end_date"`
		Active      bool   `json:"active"`
		NextCycleID *int64 `json:"next_cycle_id"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	action := strings.ToLower(strings.TrimSpace(args.Action))
	if action == "" {
		action = "list"
	}

	switch action {
	case "list":
		cycles, err := s.cycles.List(ctx)
		if err != nil {
			return nil, err
		}
		items := make([]cycleItem, 0, len(cycles))
		for _, c := range cycles {
			items = append(items, toCycleItem(c))
		}
		return map[string]any{"cycles": items}, nil

	case "active":
		c, err := s.cycles.GetActive(ctx)
		if err != nil {
			return nil, err
		}
		return toCycleItem(c), nil

	case "create":
		start, err := parseCycleDateArg("start_date", args.StartDate)
		if err != nil {
			return nil, err
		}
		end, err := parseCycleDateArg("end_date", args.EndDate)
		if err != nil {
			return nil, err
		}
		c, err := s.cycles.Create(ctx, service.CreateCycleInput{
			Name:      args.Name,
			StartDate: start,
			EndDate:   end,
			Active:    args.Active,
		})
		if err != nil {
			return nil, err
		}
		return toCycleItem(c), nil

	case "update":
		if args.ID <= 0 {
			return nil, fmt.Errorf("%w: id must be positive when action is 'update'", domain.ErrInvalidInput)
		}
		start, err := parseCycleDateArg("start_date", args.StartDate)
		if err != nil {
			return nil, err
		}
		end, err := parseCycleDateArg("end_date", args.EndDate)
		if err != nil {
			return nil, err
		}
		c, err := s.cycles.Update(ctx, service.UpdateCycleInput{
			ID:        args.ID,
			Name:      args.Name,
			StartDate: start,
			EndDate:   end,
		})
		if err != nil {
			return nil, err
		}
		return toCycleItem(c), nil

	case "activate":
		if args.ID <= 0 {
			return nil, fmt.Errorf("%w: id must be positive when action is 'activate'", domain.ErrInvalidInput)
		}
		c, err := s.cycles.Activate(ctx, args.ID)
		if err != nil {
			return nil, err
		}
		return toCycleItem(c), nil

	case "close":
		if args.ID <= 0 {
			return nil, fmt.Errorf("%w: id must be positive when action is 'close'", domain.ErrInvalidInput)
		}
		outcome, err := s.cycles.Close(ctx, args.ID, args.NextCycleID)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"closed_cycle":   toCycleItem(outcome.Cycle),
			"migrated_tasks": outcome.MigratedTasks,
		}, nil

	case "delete":
		if args.ID <= 0 {
			return nil, fmt.Errorf("%w: id must be positive when action is 'delete'", domain.ErrInvalidInput)
		}
		if err := s.cycles.Delete(ctx, args.ID); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "id": args.ID}, nil

	default:
		return nil, fmt.Errorf("%w: invalid cycle action %q (must be list, active, create, update, activate, close, or delete)", domain.ErrInvalidInput, args.Action)
	}
}

func toTimeEntryPayloads(entries []domain.TimeEntry, now time.Time) []timeEntryPayload {
	out := make([]timeEntryPayload, 0, len(entries))
	for _, e := range entries {
		var endedPtr *string
		if e.EndedAt != nil {
			formatted := e.EndedAt.UTC().Format(time.RFC3339)
			endedPtr = &formatted
		}
		dur := e.Duration(now)
		if dur < 0 {
			dur = 0
		}
		out = append(out, timeEntryPayload{
			ID:              e.ID,
			StartedAt:       e.StartedAt.UTC().Format(time.RFC3339),
			EndedAt:         endedPtr,
			DurationSeconds: int64(dur / time.Second),
			Note:            e.Note,
			Active:          e.IsActive(),
		})
	}
	return out
}

func (s *Server) handleGetTask(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Code string `json:"code"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	code := strings.TrimSpace(args.Code)
	if code == "" {
		return nil, fmt.Errorf("%w: code is required", domain.ErrInvalidInput)
	}

	task, err := s.tasks.GetTask(ctx, code)
	if err != nil {
		return nil, err
	}
	item, err := s.taskToItem(ctx, task)
	if err != nil {
		return nil, err
	}

	entries, err := s.timers.ListTimeEntries(ctx, task.Code)
	if err != nil {
		return nil, err
	}
	checklistOut := make([]checklistItemPayload, 0)
	if s.checklists != nil {
		_, clItems, err := s.checklists.List(ctx, task.Code)
		if err != nil {
			return nil, err
		}
		for _, it := range clItems {
			checklistOut = append(checklistOut, checklistItemPayload{
				ID:       it.ID,
				TaskID:   it.TaskID,
				Title:    it.Title,
				Done:     it.Done,
				Position: it.Position,
			})
		}
	}
	notesOut := make([]taskNotePayload, 0)
	if s.notes != nil {
		_, taskNotes, err := s.notes.List(ctx, task.Code)
		if err != nil {
			return nil, err
		}
		for _, n := range taskNotes {
			notesOut = append(notesOut, toTaskNotePayload(n))
		}
	}
	relationsOut := make([]service.TaskRelationItem, 0)
	if s.relations != nil {
		rels, err := s.relations.ListByTaskID(ctx, task.ID)
		if err != nil {
			return nil, err
		}
		relationsOut = append(relationsOut, rels...)
	}

	labelsOut := item.Labels
	if labelsOut == nil {
		labelsOut = []string{}
	}
	resp := map[string]any{
		"id":               item.ID,
		"code":             item.Code,
		"project_key":      item.ProjectKey,
		"cycle_id":         item.CycleID,
		"title":            item.Title,
		"description":      item.Description,
		"status":           item.Status,
		"priority":         item.Priority,
		"estimate_minutes": item.EstimateMinutes,
		"due_date":         item.DueDate,
		"recurrence":       item.Recurrence,
		"labels":           labelsOut,
		"checklist":        item.Checklist,
		"tracked_seconds":  item.TrackedSeconds,
		"created_at":       task.CreatedAt.UTC().Format(time.RFC3339),
		"updated_at":       task.UpdatedAt.UTC().Format(time.RFC3339),
		"checklist_items":  checklistOut,
		"notes":            notesOut,
		"relations":        relationsOut,
		"time_entries":     toTimeEntryPayloads(entries, s.now()),
	}
	if task.CompletedAt != nil {
		resp["completed_at"] = task.CompletedAt.UTC().Format(time.RFC3339)
	}
	return resp, nil
}

func (s *Server) handleUpdateTask(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Code              string    `json:"code"`
		Title             *string   `json:"title"`
		Description       *string   `json:"description"`
		AppendDescription bool      `json:"append_description"`
		EstimateMinutes   *int      `json:"estimate_minutes"`
		Priority          *string   `json:"priority"`
		Status            *string   `json:"status"`
		Due               *string   `json:"due"`
		Recurrence        *string   `json:"recurrence"`
		Labels            *[]string `json:"labels"`
		Project           *string   `json:"project"`
		Cycle             *string   `json:"cycle"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}

	code := strings.TrimSpace(args.Code)
	if code == "" {
		return nil, fmt.Errorf("%w: code is required", domain.ErrInvalidInput)
	}
	if args.Title == nil && args.Description == nil && args.EstimateMinutes == nil &&
		args.Priority == nil && args.Status == nil && args.Due == nil &&
		args.Recurrence == nil && args.Labels == nil && args.Project == nil && args.Cycle == nil {
		return nil, fmt.Errorf("%w: specify at least one field to update", domain.ErrInvalidInput)
	}

	cur, err := s.tasks.GetTask(ctx, code)
	if err != nil {
		return nil, err
	}

	var (
		projectKey  string
		statusPtr   *domain.TaskStatus
		priorityPtr *domain.Priority
		cycleID     *int64
		clearCycle  bool
	)
	if args.Project != nil {
		projectKey = strings.TrimSpace(*args.Project)
	}
	if args.Status != nil {
		parsed, err := domain.ParseTaskStatus(*args.Status)
		if err != nil {
			return nil, err
		}
		statusPtr = &parsed
	}
	if args.Priority != nil {
		parsed, err := domain.ParsePriority(*args.Priority)
		if err != nil {
			return nil, err
		}
		priorityPtr = &parsed
	}
	if args.Cycle != nil {
		cycleID, clearCycle, err = s.cycles.ResolveFilter(ctx, *args.Cycle)
		if err != nil {
			return nil, err
		}
	}

	if projectKey != "" || statusPtr != nil || priorityPtr != nil || cycleID != nil || clearCycle {
		moved, err := s.tasks.BatchUpdate(ctx, service.BatchUpdateInput{
			Refs:       []string{cur.Code},
			ProjectKey: projectKey,
			Status:     statusPtr,
			Priority:   priorityPtr,
			CycleID:    cycleID,
			ClearCycle: clearCycle,
		})
		if err != nil {
			return nil, err
		}
		cur = moved[0]
	}

	if args.Title != nil || args.Description != nil || args.EstimateMinutes != nil ||
		args.Due != nil || args.Recurrence != nil || args.Labels != nil {
		title := cur.Title
		if args.Title != nil {
			title = *args.Title
		}
		desc := cur.Description
		if args.Description != nil {
			nextDesc := strings.TrimSpace(*args.Description)
			if args.AppendDescription && cur.Description != "" && nextDesc != "" {
				desc = cur.Description + "\n\n" + nextDesc
			} else if args.AppendDescription && cur.Description != "" && nextDesc == "" {
				desc = cur.Description
			} else {
				desc = nextDesc
			}
		}
		est := cur.EstimateMinutes
		if args.EstimateMinutes != nil {
			est = *args.EstimateMinutes
		}
		due := cur.DueDate
		if args.Due != nil {
			due, err = domain.ParseDueDate(*args.Due, s.clock().UTC(), s.location)
			if err != nil {
				return nil, err
			}
		}
		updateIn := service.UpdateTaskInput{
			Ref:             cur.Code,
			Title:           title,
			Description:     desc,
			EstimateMinutes: est,
			CycleID:         cur.CycleID,
			DueDate:         due,
		}
		if args.Recurrence != nil {
			updateIn.SetRecurrence = true
			updateIn.Recurrence = *args.Recurrence
		}
		if args.Labels != nil {
			updateIn.SetLabels = true
			updateIn.Labels = *args.Labels
		}
		cur, err = s.tasks.UpdateTask(ctx, updateIn)
		if err != nil {
			return nil, err
		}
	}

	return s.taskToItem(ctx, cur)
}

func (s *Server) handleDeleteTask(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Code  string   `json:"code"`
		Codes []string `json:"codes"`
	}
	if err := decodeToolArgs(rawArgs, &args); err != nil {
		return nil, err
	}
	refs := append([]string(nil), args.Codes...)
	if c := strings.TrimSpace(args.Code); c != "" {
		refs = append(refs, c)
	}
	deleted, err := s.tasks.BatchDelete(ctx, refs)
	if err != nil {
		return nil, err
	}
	codes := make([]string, 0, len(deleted))
	for _, t := range deleted {
		codes = append(codes, t.Code)
	}
	return map[string]any{"deleted": codes}, nil
}

func parseMCPDuration(durationRaw string, minutes *int) (time.Duration, error) {
	if trimmed := strings.TrimSpace(durationRaw); trimmed != "" {
		dur, err := time.ParseDuration(trimmed)
		if err != nil || dur <= 0 {
			return 0, fmt.Errorf("%w: invalid duration %q (use Go duration like 30m or 1h15m)", domain.ErrInvalidInput, durationRaw)
		}
		return dur, nil
	}
	if minutes != nil {
		if *minutes <= 0 {
			return 0, fmt.Errorf("%w: minutes must be positive", domain.ErrInvalidInput)
		}
		return time.Duration(*minutes) * time.Minute, nil
	}
	return 0, fmt.Errorf("%w: duration or minutes is required", domain.ErrInvalidInput)
}

func (s *Server) handleLog(ctx context.Context, rawArgs json.RawMessage) (any, error) {
	var args struct {
		Action   string `json:"action"`
		Code     string `json:"code"`
		EntryID  int64  `json:"entry_id"`
		Duration string `json:"duration"`
		Minutes  *int   `json:"minutes"`
		Note     string `json:"note"`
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
		dur, err := parseMCPDuration(args.Duration, args.Minutes)
		if err != nil {
			return nil, err
		}
		entry, err := s.timers.CreateManualTimeEntry(ctx, args.Code, dur, args.Note)
		if err != nil {
			return nil, err
		}
		return toTimeEntryPayloads([]domain.TimeEntry{entry}, s.now())[0], nil

	case "list":
		if strings.TrimSpace(args.Code) == "" {
			return nil, fmt.Errorf("%w: code is required when action is 'list'", domain.ErrInvalidInput)
		}
		task, err := s.tasks.GetTask(ctx, args.Code)
		if err != nil {
			return nil, err
		}
		entries, err := s.timers.ListTimeEntries(ctx, task.Code)
		if err != nil {
			return nil, err
		}
		return map[string]any{
			"task_code":    task.Code,
			"time_entries": toTimeEntryPayloads(entries, s.now()),
		}, nil

	case "edit":
		if args.EntryID <= 0 {
			return nil, fmt.Errorf("%w: entry_id must be positive when action is 'edit'", domain.ErrInvalidInput)
		}
		dur, err := parseMCPDuration(args.Duration, args.Minutes)
		if err != nil {
			return nil, err
		}
		updated, err := s.timers.UpdateTimeEntry(ctx, args.EntryID, dur, args.Note)
		if err != nil {
			return nil, err
		}
		return toTimeEntryPayloads([]domain.TimeEntry{updated}, s.now())[0], nil

	case "delete":
		if args.EntryID <= 0 {
			return nil, fmt.Errorf("%w: entry_id must be positive when action is 'delete'", domain.ErrInvalidInput)
		}
		if err := s.timers.DeleteTimeEntry(ctx, args.EntryID); err != nil {
			return nil, err
		}
		return map[string]any{"deleted": true, "entry_id": args.EntryID}, nil

	default:
		return nil, fmt.Errorf("%w: invalid log action %q (must be add, list, edit, or delete)", domain.ErrInvalidInput, args.Action)
	}
}
