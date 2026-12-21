package service

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

type TransferFormat string

const (
	FormatJSON     TransferFormat = "json"
	FormatMarkdown TransferFormat = "md"
)

func ParseTransferFormat(raw string) (TransferFormat, error) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "json":
		return FormatJSON, nil
	case "md", "markdown":
		return FormatMarkdown, nil
	default:
		return "", fmt.Errorf("%w: invalid format %q (use json or md)", domain.ErrInvalidInput, raw)
	}
}

type ConflictStrategy string

const (
	ConflictSkip   ConflictStrategy = "skip"
	ConflictUpdate ConflictStrategy = "update"
	ConflictNew    ConflictStrategy = "new"
)

func ParseConflictStrategy(raw string) (ConflictStrategy, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	if norm == "" {
		return ConflictSkip, nil
	}
	switch ConflictStrategy(norm) {
	case ConflictSkip, ConflictUpdate, ConflictNew:
		return ConflictStrategy(norm), nil
	default:
		return "", fmt.Errorf("%w: invalid conflict strategy %q (use skip, update, or new)", domain.ErrInvalidInput, raw)
	}
}

type ExportProject struct {
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type ExportCycle struct {
	Name      string             `json:"name"`
	StartDate string             `json:"start_date"`
	EndDate   string             `json:"end_date"`
	Status    domain.CycleStatus `json:"status"`
}

type ExportChecklistItem struct {
	Title string `json:"title"`
	Done  bool   `json:"done"`
}

type ExportTaskNote struct {
	SyncID    string          `json:"sync_id,omitempty"`
	Kind      domain.NoteKind `json:"kind"`
	Author    string          `json:"author,omitempty"`
	Body      string          `json:"body"`
	CreatedAt time.Time       `json:"created_at"`
}

type ExportTask struct {
	Code            string                `json:"code"`
	ProjectKey      string                `json:"project_key"`
	CycleName       string                `json:"cycle_name,omitempty"`
	Title           string                `json:"title"`
	Description     string                `json:"description,omitempty"`
	Status          domain.TaskStatus     `json:"status"`
	Priority        domain.Priority       `json:"priority"`
	EstimateMinutes int                   `json:"estimate_minutes"`
	DueDate         *string               `json:"due_date,omitempty"`
	Recurrence      string                `json:"recurrence,omitempty"`
	Labels          []string              `json:"labels,omitempty"`
	Checklist       []ExportChecklistItem `json:"checklist,omitempty"`
	Notes           []ExportTaskNote      `json:"notes,omitempty"`
	CreatedAt       time.Time             `json:"created_at"`
	UpdatedAt       time.Time             `json:"updated_at"`
	CompletedAt     *time.Time            `json:"completed_at,omitempty"`
}

type ExportTimeEntry struct {
	TaskCode  string     `json:"task_code"`
	StartedAt time.Time  `json:"started_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	Note      string     `json:"note,omitempty"`
}

type ExportBudget struct {
	ProjectKey    string    `json:"project_key,omitempty"`
	CycleName     string    `json:"cycle_name,omitempty"`
	TargetMinutes int       `json:"target_minutes"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type ExportRelation struct {
	SyncID     string              `json:"sync_id,omitempty"`
	SourceCode string              `json:"source_code"`
	TargetCode string              `json:"target_code"`
	Kind       domain.RelationKind `json:"kind"`
	CreatedAt  time.Time           `json:"created_at,omitempty"`
}

type ExportBundle struct {
	Version     int               `json:"version"`
	ExportedAt  time.Time         `json:"exported_at"`
	Projects    []ExportProject   `json:"projects"`
	Cycles      []ExportCycle     `json:"cycles"`
	Labels      []string          `json:"labels,omitempty"`
	Budgets     []ExportBudget    `json:"budgets,omitempty"`
	Relations   []ExportRelation  `json:"relations,omitempty"`
	Tasks       []ExportTask      `json:"tasks"`
	TimeEntries []ExportTimeEntry `json:"time_entries"`
}

type ExportInput struct {
	Format      TransferFormat
	ProjectKey  string
	Status      *domain.TaskStatus
	CycleID     *int64
	OnlyNoCycle bool
}

type ImportInput struct {
	Format            TransferFormat
	Data              []byte
	DefaultProjectKey string
	OnConflict        ConflictStrategy
}

type ImportOutcome struct {
	Format             TransferFormat `json:"format"`
	ProjectsCreated    int            `json:"projects_created"`
	CyclesCreated      int            `json:"cycles_created"`
	TasksCreated       int            `json:"tasks_created"`
	TasksUpdated       int            `json:"tasks_updated"`
	TasksSkipped       int            `json:"tasks_skipped"`
	TimeEntriesCreated int            `json:"time_entries_created"`
	TimeEntriesSkipped int            `json:"time_entries_skipped"`
	Warnings           []string       `json:"warnings,omitempty"`
}

type TransferService struct {
	projects   domain.ProjectRepository
	cycles     domain.CycleRepository
	tasks      domain.TaskRepository
	timers     domain.TimeEntryRepository
	labels     domain.LabelRepository
	checklists domain.ChecklistRepository
	notes      domain.NoteRepository
	budgets    domain.TimeBudgetRepository
	relations  domain.TaskRelationRepository
	now        Clock
}

type TransferOption func(*TransferService)

func WithTransferClock(clock Clock) TransferOption {
	return func(s *TransferService) {
		if clock != nil {
			s.now = clock
		}
	}
}

func WithTransferLabelRepository(labels domain.LabelRepository) TransferOption {
	return func(s *TransferService) {
		if labels != nil {
			s.labels = labels
		}
	}
}

func WithTransferChecklistRepository(checklists domain.ChecklistRepository) TransferOption {
	return func(s *TransferService) {
		if checklists != nil {
			s.checklists = checklists
		}
	}
}

func WithTransferNoteRepository(notes domain.NoteRepository) TransferOption {
	return func(s *TransferService) {
		if notes != nil {
			s.notes = notes
		}
	}
}

func WithTransferBudgetRepository(budgets domain.TimeBudgetRepository) TransferOption {
	return func(s *TransferService) {
		if budgets != nil {
			s.budgets = budgets
		}
	}
}

func WithTransferRelationRepository(relations domain.TaskRelationRepository) TransferOption {
	return func(s *TransferService) {
		if relations != nil {
			s.relations = relations
		}
	}
}

func NewTransferService(
	projects domain.ProjectRepository,
	cycles domain.CycleRepository,
	tasks domain.TaskRepository,
	timers domain.TimeEntryRepository,
	opts ...TransferOption,
) *TransferService {
	svc := &TransferService{
		projects: projects,
		cycles:   cycles,
		tasks:    tasks,
		timers:   timers,
		now:      defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	if svc.labels == nil {
		if lr, ok := tasks.(domain.LabelRepository); ok {
			svc.labels = lr
		}
	}
	if svc.checklists == nil {
		if cr, ok := tasks.(domain.ChecklistRepository); ok {
			svc.checklists = cr
		}
	}
	if svc.notes == nil {
		if nr, ok := tasks.(domain.NoteRepository); ok {
			svc.notes = nr
		}
	}
	if svc.budgets == nil {
		if br, ok := tasks.(domain.TimeBudgetRepository); ok {
			svc.budgets = br
		}
	}
	if svc.relations == nil {
		if rr, ok := tasks.(domain.TaskRelationRepository); ok {
			svc.relations = rr
		}
	}
	return svc
}

func (s *TransferService) Export(ctx context.Context, input ExportInput) (ExportBundle, []byte, error) {
	format := input.Format
	if format == "" {
		format = FormatJSON
	}
	if _, err := ParseTransferFormat(string(format)); err != nil {
		return ExportBundle{}, nil, err
	}

	if input.Status != nil && !input.Status.Valid() {
		return ExportBundle{}, nil, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, *input.Status)
	}

	projects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return ExportBundle{}, nil, err
	}
	cycles, err := s.cycles.ListCycles(ctx)
	if err != nil {
		return ExportBundle{}, nil, err
	}

	filter := domain.TaskFilter{
		ProjectKey:  domain.NormalizeProjectKey(input.ProjectKey),
		Status:      input.Status,
		CycleID:     input.CycleID,
		OnlyNoCycle: input.OnlyNoCycle,
	}
	tasks, err := s.tasks.ListTasks(ctx, filter)
	if err != nil {
		return ExportBundle{}, nil, err
	}

	projectByID := make(map[int64]domain.Project, len(projects))
	for _, p := range projects {
		projectByID[p.ID] = p
	}
	cycleByID := make(map[int64]domain.Cycle, len(cycles))
	for _, c := range cycles {
		cycleByID[c.ID] = c
	}

	hasFilter := filter.ProjectKey != "" || filter.Status != nil || filter.CycleID != nil || filter.OnlyNoCycle

	usedProjIDs := make(map[int64]bool)
	usedCycleIDs := make(map[int64]bool)
	for _, t := range tasks {
		usedProjIDs[t.ProjectID] = true
		if t.CycleID != nil {
			usedCycleIDs[*t.CycleID] = true
		}
	}
	if filter.ProjectKey != "" {
		p, err := s.projects.GetProjectByKey(ctx, filter.ProjectKey)
		if err != nil {
			return ExportBundle{}, nil, err
		}
		usedProjIDs[p.ID] = true
	}
	if filter.CycleID != nil {
		usedCycleIDs[*filter.CycleID] = true
	}

	bundle := ExportBundle{
		Version:    2,
		ExportedAt: s.now().UTC(),
	}

	usedLabels := make([]string, 0)
	if !hasFilter && s.labels != nil {
		globalLabels, err := s.labels.ListLabels(ctx)
		if err != nil {
			return ExportBundle{}, nil, err
		}
		for _, l := range globalLabels {
			usedLabels = append(usedLabels, l.Name)
		}
	}

	for _, p := range projects {
		if hasFilter && !usedProjIDs[p.ID] {
			continue
		}
		bundle.Projects = append(bundle.Projects, ExportProject{
			Key:       p.Key,
			Name:      p.Name,
			CreatedAt: p.CreatedAt.UTC(),
		})
	}
	for _, c := range cycles {
		if hasFilter && !usedCycleIDs[c.ID] {
			continue
		}
		bundle.Cycles = append(bundle.Cycles, ExportCycle{
			Name:      c.Name,
			StartDate: c.StartDate.UTC().Format(time.DateOnly),
			EndDate:   c.EndDate.UTC().Format(time.DateOnly),
			Status:    c.Status,
		})
	}

	for _, t := range tasks {
		projKey := domain.DefaultProjectKey
		if p, ok := projectByID[t.ProjectID]; ok {
			projKey = p.Key
		}
		cycleName := ""
		if t.CycleID != nil {
			if c, ok := cycleByID[*t.CycleID]; ok {
				cycleName = c.Name
			}
		}
		var completedPtr *time.Time
		if t.CompletedAt != nil {
			ct := t.CompletedAt.UTC()
			completedPtr = &ct
		}
		var duePtr *string
		if t.DueDate != nil {
			ds := domain.FormatDueDate(t.DueDate)
			duePtr = &ds
		}
		taskLabels := domain.NormalizeLabels(t.Labels)
		if len(taskLabels) == 0 {
			taskLabels = nil
		} else if hasFilter {
			usedLabels = append(usedLabels, taskLabels...)
		}
		var checklistItems []ExportChecklistItem
		if s.checklists != nil {
			items, err := s.checklists.ListChecklistItems(ctx, t.ID)
			if err != nil {
				return ExportBundle{}, nil, err
			}
			for _, ci := range items {
				checklistItems = append(checklistItems, ExportChecklistItem{
					Title: ci.Title,
					Done:  ci.Done,
				})
			}
		}
		var taskNotes []ExportTaskNote
		if s.notes != nil {
			notes, err := s.notes.ListNotesByTask(ctx, t.ID)
			if err != nil {
				return ExportBundle{}, nil, err
			}
			for _, tn := range notes {
				taskNotes = append(taskNotes, ExportTaskNote{
					SyncID:    tn.SyncID,
					Kind:      tn.Kind,
					Author:    tn.Author,
					Body:      tn.Body,
					CreatedAt: tn.CreatedAt.UTC(),
				})
			}
		}
		bundle.Tasks = append(bundle.Tasks, ExportTask{
			Code:            t.Code,
			ProjectKey:      projKey,
			CycleName:       cycleName,
			Title:           t.Title,
			Description:     t.Description,
			Status:          t.Status,
			Priority:        t.Priority,
			EstimateMinutes: t.EstimateMinutes,
			DueDate:         duePtr,
			Recurrence:      t.Recurrence,
			Labels:          taskLabels,
			Checklist:       checklistItems,
			Notes:           taskNotes,
			CreatedAt:       t.CreatedAt.UTC(),
			UpdatedAt:       t.UpdatedAt.UTC(),
			CompletedAt:     completedPtr,
		})

		if s.timers != nil {
			entries, err := s.timers.ListTimeEntriesByTask(ctx, t.ID)
			if err != nil {
				return ExportBundle{}, nil, err
			}
			for _, e := range entries {
				var endedPtr *time.Time
				if e.EndedAt != nil {
					et := e.EndedAt.UTC()
					endedPtr = &et
				}
				bundle.TimeEntries = append(bundle.TimeEntries, ExportTimeEntry{
					TaskCode:  t.Code,
					StartedAt: e.StartedAt.UTC(),
					EndedAt:   endedPtr,
					Note:      e.Note,
				})
			}
		}
	}

	if normalizedGlobal := domain.NormalizeLabels(usedLabels); len(normalizedGlobal) > 0 {
		bundle.Labels = normalizedGlobal
	}

	if s.budgets != nil {
		budgets, err := s.budgets.ListBudgets(ctx)
		if err != nil {
			return ExportBundle{}, nil, err
		}
		for _, b := range budgets {
			if hasFilter {
				if b.ProjectID != nil && !usedProjIDs[*b.ProjectID] {
					continue
				}
				if b.CycleID != nil && !usedCycleIDs[*b.CycleID] {
					continue
				}
			}
			eb := ExportBudget{
				TargetMinutes: b.TargetMinutes,
				UpdatedAt:     b.UpdatedAt.UTC(),
			}
			if b.ProjectID != nil {
				if p, ok := projectByID[*b.ProjectID]; ok {
					eb.ProjectKey = p.Key
				} else {
					continue
				}
			}
			if b.CycleID != nil {
				if c, ok := cycleByID[*b.CycleID]; ok {
					eb.CycleName = c.Name
				} else {
					continue
				}
			}
			if eb.ProjectKey == "" && eb.CycleName == "" {
				continue
			}
			bundle.Budgets = append(bundle.Budgets, eb)
		}
	}

	if s.relations != nil {
		rels, err := s.relations.ListAllRelations(ctx)
		if err != nil {
			return ExportBundle{}, nil, err
		}
		taskCodeByID := make(map[int64]string, len(tasks))
		for _, t := range tasks {
			taskCodeByID[t.ID] = t.Code
		}
		for _, r := range rels {
			srcCode, okSrc := taskCodeByID[r.SourceTaskID]
			tgtCode, okTgt := taskCodeByID[r.TargetTaskID]
			if !okSrc || !okTgt {
				continue
			}
			bundle.Relations = append(bundle.Relations, ExportRelation{
				SyncID:     r.SyncID,
				SourceCode: srcCode,
				TargetCode: tgtCode,
				Kind:       r.Kind,
				CreatedAt:  r.CreatedAt.UTC(),
			})
		}
	}

	var encoded []byte
	switch format {
	case FormatJSON:
		encoded, err = json.MarshalIndent(bundle, "", "  ")
		if err != nil {
			return ExportBundle{}, nil, fmt.Errorf("encode export json: %w", err)
		}
		encoded = append(encoded, '\n')
	case FormatMarkdown:
		encoded = []byte(FormatExportMarkdown(bundle))
	}
	return bundle, encoded, nil
}

func (s *TransferService) Import(ctx context.Context, input ImportInput) (ImportOutcome, error) {
	format := input.Format
	if format == "" {
		format = FormatJSON
	}
	if _, err := ParseTransferFormat(string(format)); err != nil {
		return ImportOutcome{}, err
	}

	strategy := input.OnConflict
	if strategy == "" {
		strategy = ConflictSkip
	}
	if _, err := ParseConflictStrategy(string(strategy)); err != nil {
		return ImportOutcome{}, err
	}

	var bundle ExportBundle
	var err error
	switch format {
	case FormatJSON:
		if err := json.Unmarshal(input.Data, &bundle); err != nil {
			return ImportOutcome{}, fmt.Errorf("%w: invalid JSON import payload: %v", domain.ErrInvalidInput, err)
		}
	case FormatMarkdown:
		bundle, err = ParseExportMarkdown(string(input.Data), input.DefaultProjectKey)
		if err != nil {
			return ImportOutcome{}, err
		}
	}

	outcome := ImportOutcome{Format: format}
	now := s.now().UTC()

	// 1. Ensure projects exist.
	projMap := make(map[string]domain.Project)
	existingProjects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return outcome, err
	}
	for _, p := range existingProjects {
		projMap[p.Key] = p
	}

	ensureProject := func(key, name string, createdAt time.Time) (domain.Project, error) {
		normKey := domain.NormalizeProjectKey(key)
		if normKey == "" {
			normKey = domain.NormalizeProjectKey(input.DefaultProjectKey)
		}
		if normKey == "" {
			normKey = domain.DefaultProjectKey
		}
		if existing, ok := projMap[normKey]; ok {
			return existing, nil
		}
		if strings.TrimSpace(name) == "" {
			name = normKey
		}
		if createdAt.IsZero() {
			createdAt = now
		}
		created, err := s.projects.CreateProject(ctx, domain.Project{
			Key:       normKey,
			Name:      strings.TrimSpace(name),
			CreatedAt: createdAt.UTC(),
		})
		if err != nil {
			return domain.Project{}, err
		}
		projMap[created.Key] = created
		outcome.ProjectsCreated++
		return created, nil
	}

	for _, ep := range bundle.Projects {
		if _, err := ensureProject(ep.Key, ep.Name, ep.CreatedAt); err != nil {
			return outcome, err
		}
	}

	// 2. Ensure cycles exist (respecting single active cycle invariant).
	cycleByName := make(map[string]domain.Cycle)
	var activeCycleID int64
	existingCycles, err := s.cycles.ListCycles(ctx)
	if err != nil {
		return outcome, err
	}
	for _, c := range existingCycles {
		cycleByName[strings.ToLower(strings.TrimSpace(c.Name))] = c
		if c.Status == domain.CycleStatusActive {
			activeCycleID = c.ID
		}
	}

	for _, ec := range bundle.Cycles {
		name := strings.TrimSpace(ec.Name)
		if name == "" {
			continue
		}
		lowerName := strings.ToLower(name)
		if _, ok := cycleByName[lowerName]; ok {
			continue
		}

		var startDate time.Time
		if strings.TrimSpace(ec.StartDate) != "" {
			parsed, err := time.Parse(time.DateOnly, strings.TrimSpace(ec.StartDate))
			if err != nil {
				return outcome, fmt.Errorf("%w: invalid cycle start_date %q", domain.ErrInvalidInput, ec.StartDate)
			}
			startDate = parsed
		} else {
			startDate = time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
		}
		endDate := startDate.AddDate(0, 0, 14)
		if strings.TrimSpace(ec.EndDate) != "" {
			parsed, err := time.Parse(time.DateOnly, strings.TrimSpace(ec.EndDate))
			if err != nil {
				return outcome, fmt.Errorf("%w: invalid cycle end_date %q", domain.ErrInvalidInput, ec.EndDate)
			}
			endDate = parsed
		}

		status := ec.Status
		if status == "" {
			status = domain.CycleStatusUpcoming
		}
		if !status.Valid() {
			return outcome, fmt.Errorf("%w: invalid cycle status %q", domain.ErrInvalidInput, status)
		}
		if status == domain.CycleStatusActive && activeCycleID != 0 {
			status = domain.CycleStatusUpcoming
			outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("cycle %q imported as upcoming because an active cycle already exists", name))
		}

		created, err := s.cycles.CreateCycle(ctx, domain.Cycle{
			Name:      name,
			StartDate: startDate,
			EndDate:   endDate,
			Status:    status,
		})
		if err != nil {
			return outcome, err
		}
		cycleByName[lowerName] = created
		if created.Status == domain.CycleStatusActive {
			activeCycleID = created.ID
		}
		outcome.CyclesCreated++
	}

	// 2.5. Ensure global labels exist (when present in bundle).
	if s.labels != nil && len(bundle.Labels) > 0 {
		for _, name := range domain.NormalizeLabels(bundle.Labels) {
			if _, err := s.labels.GetOrCreateLabel(ctx, name); err != nil {
				return outcome, err
			}
		}
	}

	// 3. Import tasks and map original task_code -> imported Task.
	importedTasksByCode := make(map[string]domain.Task)

	for _, et := range bundle.Tasks {
		proj, err := ensureProject(et.ProjectKey, "", now)
		if err != nil {
			return outcome, err
		}

		var cycleID *int64
		if cname := strings.TrimSpace(et.CycleName); cname != "" {
			if c, ok := cycleByName[strings.ToLower(cname)]; ok {
				id := c.ID
				cycleID = &id
			} else {
				// Auto-create missing cycle referenced only by task header.
				today := time.Date(now.Year(), now.Month(), now.Day(), 0, 0, 0, 0, time.UTC)
				createdCycle, err := s.cycles.CreateCycle(ctx, domain.Cycle{
					Name:      cname,
					StartDate: today,
					EndDate:   today.AddDate(0, 0, 14),
					Status:    domain.CycleStatusUpcoming,
				})
				if err != nil {
					return outcome, err
				}
				cycleByName[strings.ToLower(cname)] = createdCycle
				outcome.CyclesCreated++
				id := createdCycle.ID
				cycleID = &id
			}
		}

		status := et.Status
		if status == "" {
			status = domain.StatusTodo
		}
		if !status.Valid() {
			return outcome, fmt.Errorf("%w: invalid task status %q for %q", domain.ErrInvalidInput, status, et.Title)
		}
		if !et.Priority.Valid() {
			return outcome, fmt.Errorf("%w: invalid priority %d for %q", domain.ErrInvalidInput, et.Priority, et.Title)
		}
		if et.EstimateMinutes < 0 {
			return outcome, fmt.Errorf("%w: negative estimate %d for %q", domain.ErrInvalidInput, et.EstimateMinutes, et.Title)
		}

		var dueDate *time.Time
		if et.DueDate != nil && strings.TrimSpace(*et.DueDate) != "" {
			parsedDue, err := domain.ParseDueDate(*et.DueDate, now, time.UTC)
			if err != nil {
				return outcome, fmt.Errorf("%w: invalid due_date %q for %q", domain.ErrInvalidInput, *et.DueDate, et.Title)
			}
			dueDate = parsedDue
		}
		normLabels := domain.NormalizeLabels(et.Labels)
		recurrence, err := domain.ParseRecurrence(et.Recurrence)
		if err != nil {
			return outcome, fmt.Errorf("%w: invalid recurrence %q for %q", domain.ErrInvalidInput, et.Recurrence, et.Title)
		}

		origCode := strings.ToUpper(strings.TrimSpace(et.Code))
		var existing domain.Task
		var exists bool
		if origCode != "" {
			t, err := s.tasks.GetTaskByCode(ctx, origCode)
			if err == nil {
				existing = t
				exists = true
			} else if !errors.Is(err, domain.ErrTaskNotFound) {
				return outcome, err
			}
		}

		if exists {
			switch strategy {
			case ConflictSkip:
				outcome.TasksSkipped++
				importedTasksByCode[origCode] = existing
				continue

			case ConflictUpdate:
				existing.Title = strings.TrimSpace(et.Title)
				existing.Description = strings.TrimSpace(et.Description)
				existing.EstimateMinutes = et.EstimateMinutes
				existing.CycleID = cycleID
				existing.DueDate = dueDate
				existing.Recurrence = recurrence
				existing.UpdatedAt = now
				updated, err := s.tasks.UpdateTask(ctx, existing)
				if err != nil {
					return outcome, err
				}
				var completedPtr *time.Time
				if status == domain.StatusDone {
					if et.CompletedAt != nil {
						ct := et.CompletedAt.UTC()
						completedPtr = &ct
					} else {
						t := now
						completedPtr = &t
					}
				}
				updated, err = s.tasks.UpdateTaskStatus(ctx, updated.ID, status, now, completedPtr)
				if err != nil {
					return outcome, err
				}
				updated, err = s.tasks.UpdateTaskPriority(ctx, updated.ID, et.Priority, now)
				if err != nil {
					return outcome, err
				}
				if s.labels != nil && (et.Labels != nil || len(normLabels) > 0) {
					if err := s.labels.SetTaskLabels(ctx, updated.ID, normLabels); err != nil {
						return outcome, err
					}
					updated, err = s.tasks.GetTaskByID(ctx, updated.ID)
					if err != nil {
						return outcome, err
					}
				}
				if s.checklists != nil && len(et.Checklist) > 0 {
					clItems := make([]domain.ChecklistItem, 0, len(et.Checklist))
					for idx, ci := range et.Checklist {
						title := strings.TrimSpace(ci.Title)
						if title == "" {
							continue
						}
						clItems = append(clItems, domain.ChecklistItem{
							TaskID:    updated.ID,
							Title:     title,
							Done:      ci.Done,
							Position:  idx + 1,
							CreatedAt: now,
						})
					}
					if err := s.checklists.ReplaceTaskChecklist(ctx, updated.ID, clItems); err != nil {
						return outcome, err
					}
					updated, err = s.tasks.GetTaskByID(ctx, updated.ID)
					if err != nil {
						return outcome, err
					}
				}
				if s.notes != nil && len(et.Notes) > 0 {
					if err := replaceImportedTaskNotes(ctx, s.notes, updated.ID, et.Notes, now); err != nil {
						return outcome, err
					}
				}
				outcome.TasksUpdated++
				importedTasksByCode[origCode] = updated
				continue

			case ConflictNew:
				// Force correlative code allocation.
				origCode = ""
			}
		}

		createdAt := et.CreatedAt
		if createdAt.IsZero() {
			createdAt = now
		}
		updatedAt := et.UpdatedAt
		if updatedAt.IsZero() {
			updatedAt = createdAt
		}
		var completedAt *time.Time
		if status == domain.StatusDone {
			if et.CompletedAt != nil {
				ct := et.CompletedAt.UTC()
				completedAt = &ct
			} else {
				ct := now
				completedAt = &ct
			}
		}

		newCode := origCode
		// Only preserve explicit code when its project prefix matches target project.
		if newCode != "" && !strings.HasPrefix(newCode, proj.Key+"-") {
			newCode = ""
		}

		created, err := s.tasks.CreateTask(ctx, domain.Task{
			ProjectID:       proj.ID,
			CycleID:         cycleID,
			Code:            newCode,
			Title:           strings.TrimSpace(et.Title),
			Description:     strings.TrimSpace(et.Description),
			Status:          status,
			Priority:        et.Priority,
			EstimateMinutes: et.EstimateMinutes,
			DueDate:         dueDate,
			Recurrence:      recurrence,
			CreatedAt:       createdAt.UTC(),
			UpdatedAt:       updatedAt.UTC(),
			CompletedAt:     completedAt,
		})
		if err != nil {
			return outcome, err
		}
		if s.labels != nil && len(normLabels) > 0 {
			if err := s.labels.SetTaskLabels(ctx, created.ID, normLabels); err != nil {
				return outcome, err
			}
			created, err = s.tasks.GetTaskByID(ctx, created.ID)
			if err != nil {
				return outcome, err
			}
		}
		if s.checklists != nil && len(et.Checklist) > 0 {
			for idx, ci := range et.Checklist {
				title := strings.TrimSpace(ci.Title)
				if title == "" {
					continue
				}
				if _, err := s.checklists.AddChecklistItem(ctx, domain.ChecklistItem{
					TaskID:    created.ID,
					Title:     title,
					Done:      ci.Done,
					Position:  idx + 1,
					CreatedAt: now,
				}); err != nil {
					return outcome, err
				}
			}
			created, err = s.tasks.GetTaskByID(ctx, created.ID)
			if err != nil {
				return outcome, err
			}
		}
		if s.notes != nil && len(et.Notes) > 0 {
			if err := replaceImportedTaskNotes(ctx, s.notes, created.ID, et.Notes, now); err != nil {
				return outcome, err
			}
		}
		outcome.TasksCreated++
		if et.Code != "" {
			importedTasksByCode[strings.ToUpper(strings.TrimSpace(et.Code))] = created
		}
		importedTasksByCode[created.Code] = created
	}

	// 4. Import TimeEntries idempotently.
	if s.timers != nil {
		existingByTask := make(map[int64][]domain.TimeEntry)
		for _, ee := range bundle.TimeEntries {
			code := strings.ToUpper(strings.TrimSpace(ee.TaskCode))
			targetTask, ok := importedTasksByCode[code]
			if !ok && code != "" {
				t, err := s.tasks.GetTaskByCode(ctx, code)
				if err == nil {
					targetTask = t
					ok = true
				}
			}
			if !ok {
				outcome.TimeEntriesSkipped++
				outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("skipped time entry for unknown task %q", ee.TaskCode))
				continue
			}
			if ee.EndedAt == nil {
				outcome.TimeEntriesSkipped++
				outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("skipped open/active time entry on %s", targetTask.Code))
				continue
			}

			entries, cached := existingByTask[targetTask.ID]
			if !cached {
				entries, err = s.timers.ListTimeEntriesByTask(ctx, targetTask.ID)
				if err != nil {
					return outcome, err
				}
				existingByTask[targetTask.ID] = entries
			}

			dup := false
			sUTC := ee.StartedAt.UTC()
			eUTC := ee.EndedAt.UTC()
			note := strings.TrimSpace(ee.Note)
			for _, cur := range entries {
				if cur.EndedAt != nil &&
					cur.StartedAt.UTC().Equal(sUTC) &&
					cur.EndedAt.UTC().Equal(eUTC) &&
					strings.TrimSpace(cur.Note) == note {
					dup = true
					break
				}
			}
			if dup {
				outcome.TimeEntriesSkipped++
				continue
			}

			createdEntry, err := s.timers.CreateManualTimeEntry(ctx, domain.TimeEntry{
				TaskID:    targetTask.ID,
				StartedAt: sUTC,
				EndedAt:   &eUTC,
				Note:      note,
			})
			if err != nil {
				return outcome, err
			}
			existingByTask[targetTask.ID] = append(existingByTask[targetTask.ID], createdEntry)
			outcome.TimeEntriesCreated++
		}
	}

	// 5. Import TimeBudgets idempotently.
	if s.budgets != nil && len(bundle.Budgets) > 0 {
		for _, eb := range bundle.Budgets {
			if eb.TargetMinutes <= 0 {
				outcome.Warnings = append(outcome.Warnings, "skipped budget with non-positive target_minutes")
				continue
			}
			var projID *int64
			if pk := domain.NormalizeProjectKey(eb.ProjectKey); pk != "" {
				if p, ok := projMap[pk]; ok {
					id := p.ID
					projID = &id
				} else {
					outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("skipped budget for unknown project %q", eb.ProjectKey))
					continue
				}
			}
			var cycleID *int64
			if cn := strings.TrimSpace(eb.CycleName); cn != "" {
				if c, ok := cycleByName[strings.ToLower(cn)]; ok {
					id := c.ID
					cycleID = &id
				} else {
					outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("skipped budget for unknown cycle %q", eb.CycleName))
					continue
				}
			}
			if projID == nil && cycleID == nil {
				continue
			}
			updatedAt := eb.UpdatedAt
			if updatedAt.IsZero() {
				updatedAt = now
			}
			if _, err := s.budgets.UpsertBudget(ctx, domain.TimeBudget{
				ProjectID:     projID,
				CycleID:       cycleID,
				TargetMinutes: eb.TargetMinutes,
				UpdatedAt:     updatedAt.UTC(),
			}); err != nil {
				return outcome, err
			}
		}
	}

	// 6. Import TaskRelations idempotently (skip duplicates/cycles with warnings).
	if s.relations != nil && len(bundle.Relations) > 0 {
		allTasksAfter, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
		if err != nil {
			return outcome, err
		}
		taskIDByCode := make(map[string]int64, len(allTasksAfter))
		for _, t := range allTasksAfter {
			taskIDByCode[strings.ToUpper(strings.TrimSpace(t.Code))] = t.ID
		}
		existingRels, err := s.relations.ListAllRelations(ctx)
		if err != nil {
			return outcome, err
		}
		resolveRelTaskID := func(code string) (int64, bool) {
			norm := strings.ToUpper(strings.TrimSpace(code))
			if t, ok := importedTasksByCode[norm]; ok {
				return t.ID, true
			}
			id, ok := taskIDByCode[norm]
			return id, ok
		}
		for _, er := range bundle.Relations {
			kind, err := domain.ParseRelationKind(string(er.Kind))
			if err != nil {
				outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("skipped invalid relation kind %q", er.Kind))
				continue
			}
			srcID, okSrc := resolveRelTaskID(er.SourceCode)
			tgtID, okTgt := resolveRelTaskID(er.TargetCode)
			if !okSrc || !okTgt || srcID == tgtID {
				continue
			}
			if kind == domain.RelationBlockedBy && createsBlockedByCycle(existingRels, srcID, tgtID) {
				outcome.Warnings = append(outcome.Warnings, fmt.Sprintf("skipped cyclic relation %s blocked_by %s", er.SourceCode, er.TargetCode))
				continue
			}
			createdAt := er.CreatedAt
			if createdAt.IsZero() {
				createdAt = now
			}
			added, err := s.relations.AddRelation(ctx, domain.TaskRelation{
				SyncID:       er.SyncID,
				SourceTaskID: srcID,
				TargetTaskID: tgtID,
				Kind:         kind,
				CreatedAt:    createdAt.UTC(),
			})
			if errors.Is(err, domain.ErrRelationExists) {
				continue
			}
			if err != nil {
				return outcome, err
			}
			existingRels = append(existingRels, added)
		}
	}

	return outcome, nil
}

// FormatExportMarkdown renders an ExportBundle as readable and round-trip parseable GFM Markdown.
func FormatExportMarkdown(bundle ExportBundle) string {
	var b strings.Builder
	b.WriteString("# t3 Export\n\n")
	b.WriteString(fmt.Sprintf("> Exported at: %s\n\n", bundle.ExportedAt.UTC().Format(time.RFC3339)))

	projNameByKey := make(map[string]string, len(bundle.Projects))
	var projectOrder []string
	seenProj := make(map[string]bool)
	for _, p := range bundle.Projects {
		projNameByKey[p.Key] = p.Name
		if !seenProj[p.Key] {
			seenProj[p.Key] = true
			projectOrder = append(projectOrder, p.Key)
		}
	}
	for _, t := range bundle.Tasks {
		if !seenProj[t.ProjectKey] {
			seenProj[t.ProjectKey] = true
			projectOrder = append(projectOrder, t.ProjectKey)
		}
	}

	cycleByName := make(map[string]ExportCycle, len(bundle.Cycles))
	for _, c := range bundle.Cycles {
		cycleByName[c.Name] = c
	}

	entriesByCode := make(map[string][]ExportTimeEntry)
	for _, e := range bundle.TimeEntries {
		entriesByCode[e.TaskCode] = append(entriesByCode[e.TaskCode], e)
	}

	tasksByProj := make(map[string][]ExportTask)
	for _, t := range bundle.Tasks {
		tasksByProj[t.ProjectKey] = append(tasksByProj[t.ProjectKey], t)
	}

	for _, pKey := range projectOrder {
		pName := projNameByKey[pKey]
		if pName == "" {
			pName = pKey
		}
		b.WriteString(fmt.Sprintf("## Project: %s — %s\n\n", pKey, pName))

		projTasks := tasksByProj[pKey]
		if len(projTasks) == 0 {
			b.WriteString("_Sin tareas._\n\n")
			continue
		}

		// Preserve order of cycles encountered, grouping tasks cleanly.
		var cycleOrder []string
		seenCycle := make(map[string]bool)
		tasksByCycle := make(map[string][]ExportTask)
		for _, t := range projTasks {
			cname := t.CycleName
			if !seenCycle[cname] {
				seenCycle[cname] = true
				cycleOrder = append(cycleOrder, cname)
			}
			tasksByCycle[cname] = append(tasksByCycle[cname], t)
		}
		sort.SliceStable(cycleOrder, func(i, j int) bool {
			if cycleOrder[i] == "" {
				return false
			}
			if cycleOrder[j] == "" {
				return true
			}
			return i < j
		})

		for _, cname := range cycleOrder {
			if cname == "" {
				b.WriteString("### Cycle: None\n\n")
			} else if c, ok := cycleByName[cname]; ok {
				b.WriteString(fmt.Sprintf("### Cycle: %s (%s..%s, %s)\n\n", c.Name, c.StartDate, c.EndDate, c.Status))
			} else {
				b.WriteString(fmt.Sprintf("### Cycle: %s\n\n", cname))
			}

			for _, t := range tasksByCycle[cname] {
				check := " "
				if t.Status == domain.StatusDone {
					check = "x"
				}
				est := fmt.Sprintf("%dm", t.EstimateMinutes)
				if t.EstimateMinutes >= 60 && t.EstimateMinutes%60 == 0 {
					est = fmt.Sprintf("%dh", t.EstimateMinutes/60)
				} else if t.EstimateMinutes > 60 {
					est = fmt.Sprintf("%dh%dm", t.EstimateMinutes/60, t.EstimateMinutes%60)
				}
				extraTags := ""
				if t.DueDate != nil && strings.TrimSpace(*t.DueDate) != "" {
					extraTags += fmt.Sprintf(" `[due:%s]`", strings.TrimSpace(*t.DueDate))
				}
				if strings.TrimSpace(t.Recurrence) != "" {
					extraTags += fmt.Sprintf(" `[recur:%s]`", strings.TrimSpace(t.Recurrence))
				}
				if len(t.Labels) > 0 {
					extraTags += fmt.Sprintf(" `[labels:%s]`", strings.Join(t.Labels, ","))
				}
				b.WriteString(fmt.Sprintf(
					"- [%s] **%s** %s `[status:%s]` `[priority:%s]` `[estimate:%s]`%s\n",
					check,
					t.Code,
					t.Title,
					t.Status,
					t.Priority.String(),
					est,
					extraTags,
				))
				if strings.TrimSpace(t.Description) != "" {
					for _, dl := range strings.Split(strings.TrimSpace(t.Description), "\n") {
						b.WriteString("  " + dl + "\n")
					}
				}
				for _, ci := range t.Checklist {
					ciMark := " "
					if ci.Done {
						ciMark = "x"
					}
					b.WriteString(fmt.Sprintf("  - [%s] %s\n", ciMark, ci.Title))
				}
				for _, tn := range t.Notes {
					kind := tn.Kind
					if kind == "" {
						kind = domain.NoteKindNote
					}
					author := strings.TrimSpace(tn.Author)
					if author == "" {
						author = domain.DefaultNoteAuthor
					}
					body := strings.ReplaceAll(strings.TrimSpace(tn.Body), "\r\n", "\n")
					body = strings.ReplaceAll(body, "\n", `\n`)
					b.WriteString(fmt.Sprintf("  - note: %s [%s] (%s) — %s\n", tn.CreatedAt.UTC().Format(time.RFC3339), kind, author, body))
				}
				for _, e := range entriesByCode[t.Code] {
					endStr := "active"
					durStr := "running"
					if e.EndedAt != nil {
						endStr = e.EndedAt.UTC().Format(time.RFC3339)
						dur := e.EndedAt.UTC().Sub(e.StartedAt.UTC()).Round(time.Second)
						durStr = dur.String()
					}
					line := fmt.Sprintf("  - log: %s .. %s (%s)", e.StartedAt.UTC().Format(time.RFC3339), endStr, durStr)
					if strings.TrimSpace(e.Note) != "" {
						line += " — " + strings.TrimSpace(e.Note)
					}
					b.WriteString(line + "\n")
				}
			}
			b.WriteString("\n")
		}
	}

	return b.String()
}

var (
	mdProjectHeaderRe = regexp.MustCompile(`^#{1,2}\s+Project:\s+([A-Za-z0-9]{2,8})(?:\s+[—-]\s+(.+))?$`)
	mdCycleHeaderRe   = regexp.MustCompile(`^###\s+Cycle:\s+(.+?)(?:\s+\((\d{4}-\d{2}-\d{2})\.\.(\d{4}-\d{2}-\d{2})(?:,\s*(upcoming|active|closed))?\))?$`)
	mdTaskLineRe      = regexp.MustCompile(`^\s*[-*]\s+\[([ xX])\]\s+(.+)$`)
	mdCodePrefixRe    = regexp.MustCompile(`^\*\*([A-Za-z0-9]{2,8}-\d+)\*\*\s+(.+)$`)
	mdTagRe           = regexp.MustCompile("`?\\[(status|priority|estimate|due|labels|recur|recurrence):([^\\]]+)\\]`?")
	mdChecklistLineRe = regexp.MustCompile(`^\s+[-*]\s+\[([ xX])\]\s+(.+)$`)
	mdNoteLineRe      = regexp.MustCompile(`^\s+-\s+note:\s+(\S+)\s+\[([a-zA-Z]+)\]\s+\(([^)]+)\)\s+[—-]\s+(.+)$`)
	mdLogLineRe       = regexp.MustCompile(`^\s+-\s+log:\s+(\S+)\s+\.\.\s+(\S+)(?:\s+\([^)]*\))?(?:\s+[—-]\s+(.+))?$`)
)

// ParseExportMarkdown parses both round-trip exported Markdown and plain GFM checklists.
func ParseExportMarkdown(raw string, defaultProjectKey string) (ExportBundle, error) {
	normDefault := domain.NormalizeProjectKey(defaultProjectKey)
	if normDefault == "" {
		normDefault = domain.DefaultProjectKey
	}

	bundle := ExportBundle{Version: 1}
	seenProj := make(map[string]bool)
	seenCycle := make(map[string]bool)

	curProjectKey := normDefault
	curCycleName := ""
	curTaskIdx := -1
	var descBuf []string

	flushDesc := func() {
		if curTaskIdx >= 0 && curTaskIdx < len(bundle.Tasks) && len(descBuf) > 0 {
			bundle.Tasks[curTaskIdx].Description = strings.TrimSpace(strings.Join(descBuf, "\n"))
		}
		descBuf = nil
	}

	lines := strings.Split(strings.ReplaceAll(raw, "\r\n", "\n"), "\n")
	for _, line := range lines {
		trimmed := strings.TrimSpace(line)

		if m := mdProjectHeaderRe.FindStringSubmatch(trimmed); m != nil {
			flushDesc()
			curTaskIdx = -1
			curCycleName = ""

			key := domain.NormalizeProjectKey(m[1])
			name := strings.TrimSpace(m[2])
			if name == "" {
				name = key
			}
			curProjectKey = key
			if !seenProj[key] {
				seenProj[key] = true
				bundle.Projects = append(bundle.Projects, ExportProject{Key: key, Name: name})
			}
			continue
		}

		if m := mdCycleHeaderRe.FindStringSubmatch(trimmed); m != nil {
			flushDesc()
			curTaskIdx = -1

			cname := strings.TrimSpace(m[1])
			if strings.EqualFold(cname, "None") || cname == "-" {
				curCycleName = ""
				continue
			}
			curCycleName = cname
			if !seenCycle[strings.ToLower(cname)] && m[2] != "" && m[3] != "" {
				seenCycle[strings.ToLower(cname)] = true
				status := domain.CycleStatus(m[4])
				if status == "" {
					status = domain.CycleStatusUpcoming
				}
				bundle.Cycles = append(bundle.Cycles, ExportCycle{
					Name:      cname,
					StartDate: m[2],
					EndDate:   m[3],
					Status:    status,
				})
			}
			continue
		}

		if curTaskIdx >= 0 {
			if cm := mdChecklistLineRe.FindStringSubmatch(line); cm != nil {
				ciTitle := strings.TrimSpace(cm[2])
				if ciTitle != "" {
					bundle.Tasks[curTaskIdx].Checklist = append(bundle.Tasks[curTaskIdx].Checklist, ExportChecklistItem{
						Title: ciTitle,
						Done:  strings.EqualFold(cm[1], "x"),
					})
				}
				continue
			}
			if nm := mdNoteLineRe.FindStringSubmatch(line); nm != nil {
				createdAt, err := time.Parse(time.RFC3339, nm[1])
				if err != nil {
					return ExportBundle{}, fmt.Errorf("%w: invalid note timestamp %q", domain.ErrInvalidInput, nm[1])
				}
				kind, err := domain.ParseNoteKind(nm[2])
				if err != nil {
					return ExportBundle{}, err
				}
				body := strings.ReplaceAll(strings.TrimSpace(nm[4]), `\n`, "\n")
				if body != "" {
					bundle.Tasks[curTaskIdx].Notes = append(bundle.Tasks[curTaskIdx].Notes, ExportTaskNote{
						Kind:      kind,
						Author:    strings.TrimSpace(nm[3]),
						Body:      body,
						CreatedAt: createdAt.UTC(),
					})
				}
				continue
			}
			if lm := mdLogLineRe.FindStringSubmatch(line); lm != nil {
				startT, err := time.Parse(time.RFC3339, lm[1])
				if err != nil {
					return ExportBundle{}, fmt.Errorf("%w: invalid log start timestamp %q", domain.ErrInvalidInput, lm[1])
				}
				var endPtr *time.Time
				if lm[2] != "active" {
					endT, err := time.Parse(time.RFC3339, lm[2])
					if err != nil {
						return ExportBundle{}, fmt.Errorf("%w: invalid log end timestamp %q", domain.ErrInvalidInput, lm[2])
					}
					et := endT.UTC()
					endPtr = &et
				}
				taskCode := bundle.Tasks[curTaskIdx].Code
				if taskCode == "" {
					return ExportBundle{}, fmt.Errorf("%w: log entry requires task code on task %q", domain.ErrInvalidInput, bundle.Tasks[curTaskIdx].Title)
				}
				bundle.TimeEntries = append(bundle.TimeEntries, ExportTimeEntry{
					TaskCode:  taskCode,
					StartedAt: startT.UTC(),
					EndedAt:   endPtr,
					Note:      strings.TrimSpace(lm[3]),
				})
				continue
			}
		}

		if tm := mdTaskLineRe.FindStringSubmatch(line); tm != nil {
			flushDesc()
			checked := strings.EqualFold(tm[1], "x")
			rest := strings.TrimSpace(tm[2])

			code := ""
			if cm := mdCodePrefixRe.FindStringSubmatch(rest); cm != nil {
				code = strings.ToUpper(cm[1])
				rest = strings.TrimSpace(cm[2])
			}

			status := domain.StatusTodo
			if checked {
				status = domain.StatusDone
			}
			priority := domain.PriorityNone
			estimateMins := 0
			var duePtr *string
			var recurrence string
			var labels []string

			tags := mdTagRe.FindAllStringSubmatch(rest, -1)
			for _, tag := range tags {
				switch strings.ToLower(tag[1]) {
				case "status":
					parsed, err := domain.ParseTaskStatus(tag[2])
					if err != nil {
						return ExportBundle{}, err
					}
					status = parsed
				case "priority":
					parsed, err := domain.ParsePriority(tag[2])
					if err != nil {
						return ExportBundle{}, err
					}
					priority = parsed
				case "estimate":
					mins, err := parseMarkdownEstimate(tag[2])
					if err != nil {
						return ExportBundle{}, err
					}
					estimateMins = mins
				case "due":
					parsed, err := domain.ParseDueDate(tag[2], time.Now().UTC(), time.UTC)
					if err != nil {
						return ExportBundle{}, err
					}
					if parsed != nil {
						ds := domain.FormatDueDate(parsed)
						duePtr = &ds
					}
				case "recur", "recurrence":
					parsed, err := domain.ParseRecurrence(tag[2])
					if err != nil {
						return ExportBundle{}, err
					}
					recurrence = parsed
				case "labels":
					var rawLabels []string
					for _, part := range strings.Split(tag[2], ",") {
						if trimmed := strings.TrimSpace(part); trimmed != "" {
							rawLabels = append(rawLabels, trimmed)
						}
					}
					labels = domain.NormalizeLabels(rawLabels)
				}
			}
			title := strings.TrimSpace(mdTagRe.ReplaceAllString(rest, ""))
			if title == "" {
				return ExportBundle{}, fmt.Errorf("%w: markdown task line missing title: %q", domain.ErrInvalidInput, line)
			}

			if !seenProj[curProjectKey] {
				seenProj[curProjectKey] = true
				bundle.Projects = append(bundle.Projects, ExportProject{Key: curProjectKey, Name: curProjectKey})
			}

			bundle.Tasks = append(bundle.Tasks, ExportTask{
				Code:            code,
				ProjectKey:      curProjectKey,
				CycleName:       curCycleName,
				Title:           title,
				Status:          status,
				Priority:        priority,
				EstimateMinutes: estimateMins,
				DueDate:         duePtr,
				Recurrence:      recurrence,
				Labels:          labels,
			})
			curTaskIdx = len(bundle.Tasks) - 1
			continue
		}

		if curTaskIdx >= 0 && (strings.HasPrefix(line, "  ") || strings.HasPrefix(line, "\t")) && trimmed != "" {
			descBuf = append(descBuf, trimmed)
			continue
		}
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ">") || strings.HasPrefix(trimmed, "_Sin tareas") {
			flushDesc()
			if strings.HasPrefix(trimmed, "#") {
				curTaskIdx = -1
			}
		}
	}
	flushDesc()

	return bundle, nil
}

func parseMarkdownEstimate(raw string) (int, error) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || trimmed == "-" {
		return 0, nil
	}
	if mins, err := strconv.Atoi(trimmed); err == nil {
		if mins < 0 {
			return 0, fmt.Errorf("%w: negative estimate %q", domain.ErrInvalidInput, raw)
		}
		return mins, nil
	}
	d, err := time.ParseDuration(trimmed)
	if err != nil || d < 0 {
		return 0, fmt.Errorf("%w: invalid markdown estimate %q", domain.ErrInvalidInput, raw)
	}
	return int(d / time.Minute), nil
}

func replaceImportedTaskNotes(
	ctx context.Context,
	repo domain.NoteRepository,
	taskID int64,
	notes []ExportTaskNote,
	fallbackTime time.Time,
) error {
	items := make([]domain.TaskNote, 0, len(notes))
	for _, en := range notes {
		body := strings.TrimSpace(en.Body)
		if body == "" {
			continue
		}
		kind := en.Kind
		if kind == "" {
			kind = domain.NoteKindNote
		}
		createdAt := en.CreatedAt
		if createdAt.IsZero() {
			createdAt = fallbackTime
		}
		items = append(items, domain.TaskNote{
			SyncID:    strings.TrimSpace(en.SyncID),
			TaskID:    taskID,
			Kind:      kind,
			Author:    strings.TrimSpace(en.Author),
			Body:      body,
			CreatedAt: createdAt.UTC(),
		})
	}
	return repo.ReplaceTaskNotes(ctx, taskID, items)
}
