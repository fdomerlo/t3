package service

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

const (
	SyncSnapshotFormat        = "t3-git-sync"
	SyncSnapshotSchemaVersion = 3

	syncSnapshotFormat        = SyncSnapshotFormat
	syncSnapshotSchemaVersion = SyncSnapshotSchemaVersion
)

// ExportDirOptions configures ExportToDir.
type ExportDirOptions struct {
	Dir          string
	DeviceID     string
	ViewsPath    string
	IncludeViews bool
}

// ImportDirOptions configures ImportFromDir.
type ImportDirOptions struct {
	Dir          string
	ViewsPath    string
	IncludeViews bool
}

// SyncApplySummary summarizes changes applied to SQLite during ImportFromDir.
type SyncApplySummary struct {
	ProjectsCreated      int      `json:"projects_created"`
	ProjectsDeleted      int      `json:"projects_deleted,omitempty"`
	CyclesUpserted       int      `json:"cycles_upserted"`
	CyclesDeleted        int      `json:"cycles_deleted"`
	LabelsCreated        int      `json:"labels_created"`
	LabelsDeleted        int      `json:"labels_deleted"`
	TasksCreated         int      `json:"tasks_created"`
	TasksUpdated         int      `json:"tasks_updated"`
	TasksDeleted         int      `json:"tasks_deleted"`
	TasksRenumbered      int      `json:"tasks_renumbered"`
	TimeEntriesCreated   int      `json:"time_entries_created"`
	TimeEntriesUpdated   int      `json:"time_entries_updated"`
	TimeEntriesDeleted   int      `json:"time_entries_deleted"`
	BudgetsUpserted      int      `json:"budgets_upserted,omitempty"`
	BudgetsDeleted       int      `json:"budgets_deleted,omitempty"`
	RelationsAdded       int      `json:"relations_added,omitempty"`
	RelationsDeleted     int      `json:"relations_deleted,omitempty"`
	FocusSettingsUpdated bool     `json:"focus_settings_updated,omitempty"`
	ViewsMerged          int      `json:"views_merged"`
	Warnings             []string `json:"warnings,omitempty"`
}

// SyncSavedView mirrors tui.SavedView JSON schema without coupling service to tui.
type SyncSavedView struct {
	Name        string `json:"name"`
	FilterMode  int    `json:"filter_mode"`
	DueFilter   int    `json:"due_filter"`
	ProjectKey  string `json:"project_key,omitempty"`
	ActiveCycle bool   `json:"active_cycle,omitempty"`
	Label       string `json:"label,omitempty"`
	Search      string `json:"search,omitempty"`
}

type syncMetaFile struct {
	Format               string `json:"format"`
	SchemaVersion        int    `json:"schema_version"`
	MinCompatibleVersion int    `json:"min_compatible_version,omitempty"`
}

// ValidateSyncSnapshotMeta checks meta.json in dir for format and schema compatibility.
// It returns (false, nil) when meta.json does not exist (empty/uninitialized repo).
func ValidateSyncSnapshotMeta(dir string) (bool, error) {
	metaPath := filepath.Join(strings.TrimSpace(dir), "meta.json")
	rawMeta, err := os.ReadFile(metaPath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return false, nil
		}
		return false, fmt.Errorf("read sync meta.json: %w", err)
	}
	var meta syncMetaFile
	if err := json.Unmarshal(rawMeta, &meta); err != nil {
		return true, fmt.Errorf("%w: invalid sync meta.json: %v", domain.ErrInvalidInput, err)
	}
	if meta.Format != "" && meta.Format != syncSnapshotFormat {
		return true, fmt.Errorf(
			"%w: unsupported sync format %q (expected %q)",
			domain.ErrInvalidInput, meta.Format, syncSnapshotFormat,
		)
	}
	if meta.SchemaVersion < 0 {
		return true, fmt.Errorf(
			"%w: invalid sync schema version %d",
			domain.ErrInvalidInput, meta.SchemaVersion,
		)
	}
	if meta.SchemaVersion > syncSnapshotSchemaVersion {
		return true, fmt.Errorf(
			"%w: remote sync schema version %d is newer than supported version %d; upgrade t3 before syncing",
			domain.ErrInvalidInput, meta.SchemaVersion, syncSnapshotSchemaVersion,
		)
	}
	if meta.MinCompatibleVersion > syncSnapshotSchemaVersion {
		return true, fmt.Errorf(
			"%w: remote sync requires minimum version %d (this t3 supports up to %d); upgrade t3 before syncing",
			domain.ErrInvalidInput, meta.MinCompatibleVersion, syncSnapshotSchemaVersion,
		)
	}
	return true, nil
}

type syncBudgetFile struct {
	SyncID        string    `json:"sync_id"`
	ProjectKey    string    `json:"project_key,omitempty"`
	CycleSyncID   string    `json:"cycle_sync_id,omitempty"`
	TargetMinutes int       `json:"target_minutes"`
	UpdatedAt     time.Time `json:"updated_at"`
}

type syncRelationFile struct {
	SyncID       string              `json:"sync_id"`
	SourceSyncID string              `json:"source_sync_id"`
	TargetSyncID string              `json:"target_sync_id"`
	Kind         domain.RelationKind `json:"kind"`
	CreatedAt    time.Time           `json:"created_at"`
}

type syncProjectFile struct {
	Key       string    `json:"key"`
	Name      string    `json:"name"`
	CreatedAt time.Time `json:"created_at"`
}

type syncCycleFile struct {
	SyncID    string             `json:"sync_id"`
	Name      string             `json:"name"`
	StartDate string             `json:"start_date"`
	EndDate   string             `json:"end_date"`
	Status    domain.CycleStatus `json:"status"`
}

type syncChecklistItem struct {
	Title     string    `json:"title"`
	Done      bool      `json:"done"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"created_at"`
}

type syncTaskNote struct {
	SyncID    string          `json:"sync_id"`
	Kind      domain.NoteKind `json:"kind"`
	Author    string          `json:"author"`
	Body      string          `json:"body"`
	CreatedAt time.Time       `json:"created_at"`
}

type syncTaskFile struct {
	SyncID          string              `json:"sync_id"`
	Code            string              `json:"code"`
	ProjectKey      string              `json:"project_key"`
	CycleSyncID     string              `json:"cycle_sync_id,omitempty"`
	Title           string              `json:"title"`
	Description     string              `json:"description,omitempty"`
	Status          domain.TaskStatus   `json:"status"`
	Priority        domain.Priority     `json:"priority"`
	EstimateMinutes int                 `json:"estimate_minutes"`
	DueDate         *string             `json:"due_date,omitempty"`
	Recurrence      string              `json:"recurrence,omitempty"`
	Labels          []string            `json:"labels,omitempty"`
	Checklist       []syncChecklistItem `json:"checklist,omitempty"`
	Notes           []syncTaskNote      `json:"notes,omitempty"`
	CreatedAt       time.Time           `json:"created_at"`
	UpdatedAt       time.Time           `json:"updated_at"`
	CompletedAt     *time.Time          `json:"completed_at,omitempty"`
}

type syncFocusSettingsFile struct {
	DailyGoalMinutes  int       `json:"daily_goal_minutes"`
	WeeklyGoalMinutes int       `json:"weekly_goal_minutes"`
	BreakEveryMinutes int       `json:"break_every_minutes"`
	UpdatedAt         time.Time `json:"updated_at"`
}

type syncTimeEntryRecord struct {
	SyncID     string    `json:"sync_id"`
	DeviceID   string    `json:"device_id"`
	TaskSyncID string    `json:"task_sync_id"`
	TaskCode   string    `json:"task_code,omitempty"`
	StartedAt  time.Time `json:"started_at"`
	EndedAt    time.Time `json:"ended_at"`
	Note       string    `json:"note,omitempty"`
}

type syncTombstoneRecord struct {
	EntityType domain.SyncEntityType `json:"entity_type"`
	SyncID     string                `json:"sync_id"`
	DeletedAt  time.Time             `json:"deleted_at"`
	DeviceID   string                `json:"device_id,omitempty"`
}

// SyncSnapshotStore translates deterministically between SQLite repositories and a Git sync directory.
type SyncSnapshotStore struct {
	projects   domain.ProjectRepository
	cycles     domain.CycleRepository
	tasks      domain.TaskRepository
	timers     domain.TimeEntryRepository
	labels     domain.LabelRepository
	checklists domain.ChecklistRepository
	notes      domain.NoteRepository
	goals      domain.FocusGoalRepository
	budgets    domain.TimeBudgetRepository
	relations  domain.TaskRelationRepository
	sync       domain.SyncRepository
	now        Clock
}

type SyncSnapshotOption func(*SyncSnapshotStore)

func WithSyncSnapshotChecklists(repo domain.ChecklistRepository) SyncSnapshotOption {
	return func(s *SyncSnapshotStore) {
		if repo != nil {
			s.checklists = repo
		}
	}
}

func WithSyncSnapshotNotes(repo domain.NoteRepository) SyncSnapshotOption {
	return func(s *SyncSnapshotStore) {
		if repo != nil {
			s.notes = repo
		}
	}
}

func WithSyncSnapshotGoals(repo domain.FocusGoalRepository) SyncSnapshotOption {
	return func(s *SyncSnapshotStore) {
		if repo != nil {
			s.goals = repo
		}
	}
}

func WithSyncSnapshotBudgets(repo domain.TimeBudgetRepository) SyncSnapshotOption {
	return func(s *SyncSnapshotStore) {
		if repo != nil {
			s.budgets = repo
		}
	}
}

func WithSyncSnapshotRelations(repo domain.TaskRelationRepository) SyncSnapshotOption {
	return func(s *SyncSnapshotStore) {
		if repo != nil {
			s.relations = repo
		}
	}
}

func NewSyncSnapshotStore(
	projects domain.ProjectRepository,
	cycles domain.CycleRepository,
	tasks domain.TaskRepository,
	timers domain.TimeEntryRepository,
	labels domain.LabelRepository,
	syncRepo domain.SyncRepository,
	now Clock,
	opts ...SyncSnapshotOption,
) *SyncSnapshotStore {
	if now == nil {
		now = defaultClock
	}
	store := &SyncSnapshotStore{
		projects: projects,
		cycles:   cycles,
		tasks:    tasks,
		timers:   timers,
		labels:   labels,
		sync:     syncRepo,
		now:      now,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(store)
		}
	}
	if store.notes == nil {
		if nr, ok := tasks.(domain.NoteRepository); ok {
			store.notes = nr
		}
	}
	if store.budgets == nil {
		if br, ok := tasks.(domain.TimeBudgetRepository); ok {
			store.budgets = br
		}
	}
	if store.relations == nil {
		if rr, ok := tasks.(domain.TaskRelationRepository); ok {
			store.relations = rr
		}
	}
	return store
}

// ExportToDir writes a deterministic, partitioned snapshot of SQLite into opts.Dir.
func (s *SyncSnapshotStore) ExportToDir(ctx context.Context, opts ExportDirOptions) ([]string, error) {
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return nil, fmt.Errorf("%w: sync directory cannot be empty", domain.ErrInvalidInput)
	}
	deviceID := strings.TrimSpace(opts.DeviceID)
	if deviceID == "" {
		deviceID = "local"
	}

	for _, sub := range []string{"projects", "cycles", "tasks", "time_entries", "tombstones"} {
		if err := os.MkdirAll(filepath.Join(dir, sub), 0o755); err != nil {
			return nil, fmt.Errorf("create sync subdirectory %s: %w", sub, err)
		}
	}

	if err := writeFileIfChanged(filepath.Join(dir, ".gitattributes"), []byte("* text=auto eol=lf\n")); err != nil {
		return nil, err
	}
	if err := writeJSONIfChanged(filepath.Join(dir, "meta.json"), syncMetaFile{
		Format:               syncSnapshotFormat,
		SchemaVersion:        syncSnapshotSchemaVersion,
		MinCompatibleVersion: 1,
	}); err != nil {
		return nil, err
	}

	projects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return nil, err
	}
	cycles, err := s.cycles.ListCycles(ctx)
	if err != nil {
		return nil, err
	}
	tasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		return nil, err
	}
	tombstones, err := s.sync.ListTombstones(ctx)
	if err != nil {
		return nil, err
	}

	projectByID := make(map[int64]domain.Project, len(projects))
	keepProjects := make(map[string]bool, len(projects))
	for _, p := range projects {
		projectByID[p.ID] = p
		keepProjects[p.Key+".json"] = true
		projPath := filepath.Join(dir, "projects", p.Key+".json")
		createdAt := p.CreatedAt.UTC()
		var existingProj syncProjectFile
		if err := readJSONFile(projPath, &existingProj); err == nil {
			if existingProj.Key == p.Key && existingProj.Name == p.Name &&
				!existingProj.CreatedAt.IsZero() && existingProj.CreatedAt.UTC().Before(createdAt) {
				createdAt = existingProj.CreatedAt.UTC()
			}
		}
		if err := writeJSONIfChanged(projPath, syncProjectFile{
			Key:       p.Key,
			Name:      p.Name,
			CreatedAt: createdAt,
		}); err != nil {
			return nil, err
		}
	}
	if err := pruneOrphanJSONFiles(filepath.Join(dir, "projects"), keepProjects); err != nil {
		return nil, err
	}

	cycleByID := make(map[int64]domain.Cycle, len(cycles))
	keepCycles := make(map[string]bool, len(cycles))
	for _, c := range cycles {
		cycleByID[c.ID] = c
		if strings.TrimSpace(c.SyncID) == "" {
			continue
		}
		filename := c.SyncID + ".json"
		keepCycles[filename] = true
		if err := writeJSONIfChanged(filepath.Join(dir, "cycles", filename), syncCycleFile{
			SyncID:    c.SyncID,
			Name:      c.Name,
			StartDate: c.StartDate.UTC().Format(time.DateOnly),
			EndDate:   c.EndDate.UTC().Format(time.DateOnly),
			Status:    c.Status,
		}); err != nil {
			return nil, err
		}
	}
	if err := pruneOrphanJSONFiles(filepath.Join(dir, "cycles"), keepCycles); err != nil {
		return nil, err
	}

	labelNames := make([]string, 0)
	if s.labels != nil {
		labels, err := s.labels.ListLabels(ctx)
		if err != nil {
			return nil, err
		}
		for _, l := range labels {
			labelNames = append(labelNames, l.Name)
		}
		labelNames = domain.NormalizeLabels(labelNames)
		if labelNames == nil {
			labelNames = []string{}
		}
	}
	if err := writeJSONIfChanged(filepath.Join(dir, "labels.json"), labelNames); err != nil {
		return nil, err
	}

	var warnings []string
	keepTasks := make(map[string]bool, len(tasks))
	ownEntries := make([]syncTimeEntryRecord, 0)
	editedForeignEntries := make(map[string]map[string]syncTimeEntryRecord)

	for _, t := range tasks {
		if strings.TrimSpace(t.SyncID) == "" {
			continue
		}
		projKey := domain.DefaultProjectKey
		if p, ok := projectByID[t.ProjectID]; ok {
			projKey = p.Key
		}
		cycleSyncID := ""
		if t.CycleID != nil {
			if c, ok := cycleByID[*t.CycleID]; ok {
				cycleSyncID = c.SyncID
			}
		}
		var duePtr *string
		if t.DueDate != nil {
			d := domain.FormatDueDate(t.DueDate)
			duePtr = &d
		}
		var completedPtr *time.Time
		if t.CompletedAt != nil {
			ct := t.CompletedAt.UTC()
			completedPtr = &ct
		}
		taskLabels := domain.NormalizeLabels(t.Labels)
		if len(taskLabels) == 0 {
			taskLabels = nil
		}

		var checklist []syncChecklistItem
		if s.checklists != nil {
			items, err := s.checklists.ListChecklistItems(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			for _, ci := range items {
				checklist = append(checklist, syncChecklistItem{
					Title:     strings.TrimSpace(ci.Title),
					Done:      ci.Done,
					Position:  ci.Position,
					CreatedAt: ci.CreatedAt.UTC(),
				})
			}
			sort.Slice(checklist, func(i, j int) bool {
				if checklist[i].Position != checklist[j].Position {
					return checklist[i].Position < checklist[j].Position
				}
				if !checklist[i].CreatedAt.Equal(checklist[j].CreatedAt) {
					return checklist[i].CreatedAt.Before(checklist[j].CreatedAt)
				}
				return checklist[i].Title < checklist[j].Title
			})
		}

		var notes []syncTaskNote
		if s.notes != nil {
			taskNotes, err := s.notes.ListNotesByTask(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			for _, tn := range taskNotes {
				notes = append(notes, syncTaskNote{
					SyncID:    strings.TrimSpace(tn.SyncID),
					Kind:      tn.Kind,
					Author:    strings.TrimSpace(tn.Author),
					Body:      strings.TrimSpace(tn.Body),
					CreatedAt: tn.CreatedAt.UTC(),
				})
			}
			sort.Slice(notes, func(i, j int) bool {
				if !notes[i].CreatedAt.Equal(notes[j].CreatedAt) {
					return notes[i].CreatedAt.Before(notes[j].CreatedAt)
				}
				if notes[i].SyncID != notes[j].SyncID {
					return notes[i].SyncID < notes[j].SyncID
				}
				if notes[i].Kind != notes[j].Kind {
					return notes[i].Kind < notes[j].Kind
				}
				return notes[i].Body < notes[j].Body
			})
		}

		filename := t.SyncID + ".json"
		keepTasks[filename] = true
		if err := writeJSONIfChanged(filepath.Join(dir, "tasks", filename), syncTaskFile{
			SyncID:          t.SyncID,
			Code:            t.Code,
			ProjectKey:      projKey,
			CycleSyncID:     cycleSyncID,
			Title:           t.Title,
			Description:     t.Description,
			Status:          t.Status,
			Priority:        t.Priority,
			EstimateMinutes: t.EstimateMinutes,
			DueDate:         duePtr,
			Recurrence:      strings.TrimSpace(t.Recurrence),
			Labels:          taskLabels,
			Checklist:       checklist,
			Notes:           notes,
			CreatedAt:       t.CreatedAt.UTC(),
			UpdatedAt:       t.UpdatedAt.UTC(),
			CompletedAt:     completedPtr,
		}); err != nil {
			return nil, err
		}

		if s.timers != nil {
			entries, err := s.timers.ListTimeEntriesByTask(ctx, t.ID)
			if err != nil {
				return nil, err
			}
			for _, e := range entries {
				if e.EndedAt == nil {
					warnings = append(warnings, fmt.Sprintf("active timer on %s excluded until stopped", t.Code))
					continue
				}
				if strings.TrimSpace(e.SyncID) == "" {
					continue
				}
				owner := strings.TrimSpace(e.DeviceID)
				if owner == "" {
					owner = deviceID
				}
				rec := syncTimeEntryRecord{
					SyncID:     e.SyncID,
					DeviceID:   owner,
					TaskSyncID: t.SyncID,
					TaskCode:   t.Code,
					StartedAt:  e.StartedAt.UTC(),
					EndedAt:    e.EndedAt.UTC(),
					Note:       e.Note,
				}
				if owner == deviceID {
					ownEntries = append(ownEntries, rec)
				} else {
					byID, ok := editedForeignEntries[owner]
					if !ok {
						byID = make(map[string]syncTimeEntryRecord)
						editedForeignEntries[owner] = byID
					}
					byID[rec.SyncID] = rec
				}
			}
		}
	}
	if err := pruneOrphanJSONFiles(filepath.Join(dir, "tasks"), keepTasks); err != nil {
		return nil, err
	}

	sortTimeEntryRecords(ownEntries)
	ownEntriesPath := filepath.Join(dir, "time_entries", deviceID+".jsonl")
	if err := writeJSONLOrRemove(ownEntriesPath, ownEntries); err != nil {
		return nil, err
	}

	// Update any foreign device time_entries file only for records present or tombstoned locally.
	tombstonedEntries := make(map[string]bool)
	ownTombstones := make([]syncTombstoneRecord, 0)
	for _, ts := range tombstones {
		if ts.EntityType == domain.SyncEntityTimeEntry {
			tombstonedEntries[ts.SyncID] = true
		}
		tsOwner := strings.TrimSpace(ts.DeviceID)
		if tsOwner == "" || tsOwner == deviceID {
			ownTombstones = append(ownTombstones, syncTombstoneRecord{
				EntityType: ts.EntityType,
				SyncID:     ts.SyncID,
				DeletedAt:  ts.DeletedAt.UTC(),
				DeviceID:   deviceID,
			})
		}
	}
	if err := reconcileForeignTimeEntryFiles(filepath.Join(dir, "time_entries"), deviceID, editedForeignEntries, tombstonedEntries); err != nil {
		return nil, err
	}

	sort.Slice(ownTombstones, func(i, j int) bool {
		if ownTombstones[i].EntityType != ownTombstones[j].EntityType {
			return ownTombstones[i].EntityType < ownTombstones[j].EntityType
		}
		return ownTombstones[i].SyncID < ownTombstones[j].SyncID
	})
	if err := writeJSONLOrRemove(filepath.Join(dir, "tombstones", deviceID+".jsonl"), ownTombstones); err != nil {
		return nil, err
	}

	if s.goals != nil {
		settings, err := s.goals.GetFocusSettings(ctx)
		if err != nil {
			return nil, err
		}
		if !settings.UpdatedAt.IsZero() {
			if err := writeJSONIfChanged(filepath.Join(dir, "focus_settings.json"), syncFocusSettingsFile{
				DailyGoalMinutes:  settings.DailyGoalMinutes,
				WeeklyGoalMinutes: settings.WeeklyGoalMinutes,
				BreakEveryMinutes: settings.BreakEveryMinutes,
				UpdatedAt:         settings.UpdatedAt.UTC(),
			}); err != nil {
				return nil, err
			}
		}
	}

	if s.budgets != nil {
		budgets, err := s.budgets.ListBudgets(ctx)
		if err != nil {
			return nil, err
		}
		cycleSyncByID := make(map[int64]string, len(cycles))
		for _, c := range cycles {
			cycleSyncByID[c.ID] = c.SyncID
		}
		var outBudgets []syncBudgetFile
		for _, b := range budgets {
			var pKey, cSync string
			if b.ProjectID != nil {
				p, ok := projectByID[*b.ProjectID]
				if !ok || p.Key == "" {
					continue
				}
				pKey = p.Key
			}
			if b.CycleID != nil {
				sid, ok := cycleSyncByID[*b.CycleID]
				if !ok || sid == "" {
					continue
				}
				cSync = sid
			}
			if pKey == "" && cSync == "" {
				continue
			}
			outBudgets = append(outBudgets, syncBudgetFile{
				SyncID:        b.SyncID,
				ProjectKey:    pKey,
				CycleSyncID:   cSync,
				TargetMinutes: b.TargetMinutes,
				UpdatedAt:     b.UpdatedAt.UTC(),
			})
		}
		sort.Slice(outBudgets, func(i, j int) bool {
			if outBudgets[i].ProjectKey != outBudgets[j].ProjectKey {
				return outBudgets[i].ProjectKey < outBudgets[j].ProjectKey
			}
			if outBudgets[i].CycleSyncID != outBudgets[j].CycleSyncID {
				return outBudgets[i].CycleSyncID < outBudgets[j].CycleSyncID
			}
			return outBudgets[i].SyncID < outBudgets[j].SyncID
		})
		budPath := filepath.Join(dir, "budgets.json")
		if len(outBudgets) > 0 {
			if err := writeJSONIfChanged(budPath, outBudgets); err != nil {
				return nil, err
			}
		} else if err := os.Remove(budPath); err != nil && !errors.Is(err, os.ErrNotExist) {
			return nil, err
		}
	}

	if s.relations != nil {
		rels, err := s.relations.ListAllRelations(ctx)
		if err != nil {
			return nil, err
		}
		syncIDByTaskID := make(map[int64]string, len(tasks))
		for _, t := range tasks {
			syncIDByTaskID[t.ID] = t.SyncID
		}
		var outRels []syncRelationFile
		for _, r := range rels {
			srcSID, okSrc := syncIDByTaskID[r.SourceTaskID]
			tgtSID, okTgt := syncIDByTaskID[r.TargetTaskID]
			if !okSrc || !okTgt || srcSID == "" || tgtSID == "" {
				continue
			}
			if r.Kind == domain.RelationRelated && srcSID > tgtSID {
				srcSID, tgtSID = tgtSID, srcSID
			}
			outRels = append(outRels, syncRelationFile{
				SyncID:       r.SyncID,
				SourceSyncID: srcSID,
				TargetSyncID: tgtSID,
				Kind:         r.Kind,
				CreatedAt:    r.CreatedAt.UTC(),
			})
		}
		sort.Slice(outRels, func(i, j int) bool {
			if outRels[i].SourceSyncID != outRels[j].SourceSyncID {
				return outRels[i].SourceSyncID < outRels[j].SourceSyncID
			}
			if outRels[i].TargetSyncID != outRels[j].TargetSyncID {
				return outRels[i].TargetSyncID < outRels[j].TargetSyncID
			}
			if outRels[i].Kind != outRels[j].Kind {
				return outRels[i].Kind < outRels[j].Kind
			}
			return outRels[i].SyncID < outRels[j].SyncID
		})
		if len(outRels) > 0 {
			if err := writeJSONIfChanged(filepath.Join(dir, "relations.json"), outRels); err != nil {
				return nil, err
			}
		} else {
			relPath := filepath.Join(dir, "relations.json")
			if err := os.Remove(relPath); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
		}
	}

	if opts.IncludeViews && strings.TrimSpace(opts.ViewsPath) != "" {
		views, exists, err := readSavedViewsFile(opts.ViewsPath)
		if err != nil {
			return nil, err
		}
		if exists {
			sortSavedViews(views)
			if err := writeJSONIfChanged(filepath.Join(dir, "views.json"), views); err != nil {
				return nil, err
			}
		}
	}

	return warnings, nil
}

// ImportFromDir applies a partitioned sync directory into SQLite deterministically.
func (s *SyncSnapshotStore) ImportFromDir(ctx context.Context, opts ImportDirOptions) (SyncApplySummary, error) {
	var summary SyncApplySummary
	dir := strings.TrimSpace(opts.Dir)
	if dir == "" {
		return summary, fmt.Errorf("%w: sync directory cannot be empty", domain.ErrInvalidInput)
	}

	metaExists, err := ValidateSyncSnapshotMeta(dir)
	if err != nil {
		return summary, err
	}
	if !metaExists {
		// Uninitialized/empty repo directory: nothing to import yet.
		return summary, nil
	}

	// 1. Consolidate tombstones (local + remote *.jsonl).
	type tombKey struct {
		entityType domain.SyncEntityType
		syncID     string
	}
	tombMap := make(map[tombKey]domain.Tombstone)
	localTombs, err := s.sync.ListTombstones(ctx)
	if err != nil {
		return summary, err
	}
	for _, ts := range localTombs {
		tombMap[tombKey{ts.EntityType, ts.SyncID}] = ts
	}

	remoteTombs, err := readAllTombstoneFiles(filepath.Join(dir, "tombstones"))
	if err != nil {
		return summary, err
	}
	for _, rec := range remoteTombs {
		ts := domain.Tombstone{
			EntityType: rec.EntityType,
			SyncID:     strings.TrimSpace(rec.SyncID),
			DeletedAt:  rec.DeletedAt.UTC(),
			DeviceID:   strings.TrimSpace(rec.DeviceID),
		}
		if err := ts.Validate(); err != nil {
			return summary, err
		}
		k := tombKey{ts.EntityType, ts.SyncID}
		if existing, ok := tombMap[k]; !ok || !ts.DeletedAt.Before(existing.DeletedAt) {
			tombMap[k] = ts
		}
	}

	// 2. Import projects (upsert by key).
	projFiles, err := listJSONFiles(filepath.Join(dir, "projects"))
	if err != nil {
		return summary, err
	}
	existingProjects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return summary, err
	}
	projByKey := make(map[string]domain.Project, len(existingProjects))
	for _, p := range existingProjects {
		projByKey[p.Key] = p
	}
	ensureProject := func(key, name string, createdAt time.Time) (domain.Project, error) {
		normKey := domain.NormalizeProjectKey(key)
		if normKey == "" {
			normKey = domain.DefaultProjectKey
		}
		if existing, ok := projByKey[normKey]; ok {
			return existing, nil
		}
		if strings.TrimSpace(name) == "" {
			name = normKey
		}
		if createdAt.IsZero() {
			createdAt = s.now().UTC()
		}
		created, err := s.projects.CreateProject(ctx, domain.Project{
			Key:       normKey,
			Name:      strings.TrimSpace(name),
			CreatedAt: createdAt.UTC(),
		})
		if err != nil {
			return domain.Project{}, err
		}
		projByKey[created.Key] = created
		summary.ProjectsCreated++
		return created, nil
	}
	for _, path := range projFiles {
		var pf syncProjectFile
		if err := readJSONFile(path, &pf); err != nil {
			return summary, err
		}
		normKey := domain.NormalizeProjectKey(pf.Key)
		if ts, tombstoned := tombMap[tombKey{domain.SyncEntityProject, normKey}]; tombstoned && normKey != domain.DefaultProjectKey && !pf.CreatedAt.After(ts.DeletedAt) {
			continue
		}
		if _, err := ensureProject(pf.Key, pf.Name, pf.CreatedAt); err != nil {
			return summary, err
		}
	}

	// 3. Import global labels (respecting tombstones).
	if s.labels != nil {
		labelsPath := filepath.Join(dir, "labels.json")
		if rawLabels, err := os.ReadFile(labelsPath); err == nil {
			var names []string
			if err := json.Unmarshal(rawLabels, &names); err != nil {
				return summary, fmt.Errorf("%w: invalid labels.json: %v", domain.ErrInvalidInput, err)
			}
			existingLabels, err := s.labels.ListLabels(ctx)
			if err != nil {
				return summary, err
			}
			existingLabelSet := make(map[string]bool, len(existingLabels))
			for _, l := range existingLabels {
				existingLabelSet[l.Name] = true
			}
			for _, name := range domain.NormalizeLabels(names) {
				if _, tombstoned := tombMap[tombKey{domain.SyncEntityLabel, name}]; tombstoned {
					continue
				}
				if !existingLabelSet[name] {
					if _, err := s.labels.GetOrCreateLabel(ctx, name); err != nil {
						return summary, err
					}
					existingLabelSet[name] = true
					summary.LabelsCreated++
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return summary, fmt.Errorf("read labels.json: %w", err)
		}

		// Apply label tombstones.
		existingLabels, err := s.labels.ListLabels(ctx)
		if err != nil {
			return summary, err
		}
		existingLabelSet := make(map[string]bool, len(existingLabels))
		for _, l := range existingLabels {
			existingLabelSet[l.Name] = true
		}
		for k, ts := range tombMap {
			if k.entityType != domain.SyncEntityLabel {
				continue
			}
			norm := domain.NormalizeLabel(k.syncID)
			if existingLabelSet[norm] {
				summary.LabelsDeleted++
			}
			if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
				return summary, err
			}
		}
	}

	// 4. Import cycles (respecting tombstones & single active cycle invariant ADR-6).
	cycleFiles, err := listJSONFiles(filepath.Join(dir, "cycles"))
	if err != nil {
		return summary, err
	}
	existingCycles, err := s.cycles.ListCycles(ctx)
	if err != nil {
		return summary, err
	}
	cycleBySyncID := make(map[string]domain.Cycle, len(existingCycles))
	for _, c := range existingCycles {
		if c.SyncID != "" {
			cycleBySyncID[c.SyncID] = c
		}
	}

	var incomingCycles []domain.Cycle
	for _, path := range cycleFiles {
		var cf syncCycleFile
		if err := readJSONFile(path, &cf); err != nil {
			return summary, err
		}
		syncID := strings.TrimSpace(cf.SyncID)
		if syncID == "" {
			continue
		}
		if ts, tombstoned := tombMap[tombKey{domain.SyncEntityCycle, syncID}]; tombstoned {
			if _, exists := cycleBySyncID[syncID]; exists {
				summary.CyclesDeleted++
				delete(cycleBySyncID, syncID)
			}
			if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
				return summary, err
			}
			continue
		}
		startDate, err := time.Parse(time.DateOnly, strings.TrimSpace(cf.StartDate))
		if err != nil {
			return summary, fmt.Errorf("%w: invalid cycle start_date %q", domain.ErrInvalidInput, cf.StartDate)
		}
		endDate, err := time.Parse(time.DateOnly, strings.TrimSpace(cf.EndDate))
		if err != nil {
			return summary, fmt.Errorf("%w: invalid cycle end_date %q", domain.ErrInvalidInput, cf.EndDate)
		}
		incomingCycles = append(incomingCycles, domain.Cycle{
			SyncID:    syncID,
			Name:      strings.TrimSpace(cf.Name),
			StartDate: startDate.UTC(),
			EndDate:   endDate.UTC(),
			Status:    cf.Status,
		})
	}
	// Apply cycle tombstones for local cycles absent from dir.
	for k, ts := range tombMap {
		if k.entityType != domain.SyncEntityCycle {
			continue
		}
		if _, exists := cycleBySyncID[k.syncID]; exists {
			summary.CyclesDeleted++
			delete(cycleBySyncID, k.syncID)
		}
		if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
			return summary, err
		}
	}

	// Resolve active cycle candidates across surviving local + incoming cycles.
	mergedCycles := make(map[string]domain.Cycle, len(cycleBySyncID)+len(incomingCycles))
	for id, c := range cycleBySyncID {
		mergedCycles[id] = c
	}
	for _, c := range incomingCycles {
		mergedCycles[c.SyncID] = c
	}
	var activeCandidates []domain.Cycle
	for _, c := range mergedCycles {
		if c.Status == domain.CycleStatusActive {
			activeCandidates = append(activeCandidates, c)
		}
	}
	if len(activeCandidates) > 1 {
		sort.Slice(activeCandidates, func(i, j int) bool {
			if !activeCandidates[i].StartDate.Equal(activeCandidates[j].StartDate) {
				return activeCandidates[i].StartDate.After(activeCandidates[j].StartDate)
			}
			return activeCandidates[i].SyncID > activeCandidates[j].SyncID
		})
		winner := activeCandidates[0]
		todayUTC := domain.DateOnly(s.now().UTC())
		for _, loser := range activeCandidates[1:] {
			newStatus := domain.CycleStatusUpcoming
			if loser.EndDate.Before(todayUTC) {
				newStatus = domain.CycleStatusClosed
			}
			loser.Status = newStatus
			// Demote existing local active cycles first so SQLite unique index allows the winner.
			if local, exists := cycleBySyncID[loser.SyncID]; exists {
				updated, err := s.cycles.UpdateCycleStatus(ctx, local.ID, newStatus)
				if err != nil {
					return summary, err
				}
				cycleBySyncID[loser.SyncID] = updated
			}
			for idx := range incomingCycles {
				if incomingCycles[idx].SyncID == loser.SyncID {
					incomingCycles[idx].Status = newStatus
				}
			}
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("demoted competing active cycle %q to %s (winner: %q)", loser.Name, newStatus, winner.Name))
		}
	}

	for _, c := range incomingCycles {
		upserted, err := s.sync.UpsertCycleBySyncID(ctx, c)
		if err != nil {
			return summary, err
		}
		cycleBySyncID[upserted.SyncID] = upserted
		summary.CyclesUpserted++
	}

	// 4.5. Import budgets.json (LWW by updated_at) and apply budget tombstones.
	if s.budgets != nil {
		localBudgets, err := s.budgets.ListBudgets(ctx)
		if err != nil {
			return summary, err
		}
		allProjsNow, err := s.projects.ListProjects(ctx)
		if err != nil {
			return summary, err
		}
		projKeyByID := make(map[int64]string, len(allProjsNow))
		projByKeyNow := make(map[string]domain.Project, len(allProjsNow))
		for _, p := range allProjsNow {
			projKeyByID[p.ID] = p.Key
			projByKeyNow[p.Key] = p
		}
		cycleSyncByID := make(map[int64]string, len(cycleBySyncID))
		for sid, c := range cycleBySyncID {
			cycleSyncByID[c.ID] = sid
		}
		budgetScopeKey := func(pKey, cSync string) string { return pKey + "|" + cSync }
		budgetByScope := make(map[string]domain.TimeBudget, len(localBudgets))
		budgetBySyncID := make(map[string]domain.TimeBudget, len(localBudgets))
		for _, b := range localBudgets {
			var pKey, cSync string
			if b.ProjectID != nil {
				pKey = projKeyByID[*b.ProjectID]
			}
			if b.CycleID != nil {
				cSync = cycleSyncByID[*b.CycleID]
			}
			budgetByScope[budgetScopeKey(pKey, cSync)] = b
			if b.SyncID != "" {
				budgetBySyncID[b.SyncID] = b
			}
		}

		var remoteBudgets []syncBudgetFile
		if err := readJSONFile(filepath.Join(dir, "budgets.json"), &remoteBudgets); err == nil {
			for _, rb := range remoteBudgets {
				syncID := strings.TrimSpace(rb.SyncID)
				if syncID == "" || rb.TargetMinutes <= 0 {
					continue
				}
				if ts, tombstoned := tombMap[tombKey{domain.SyncEntityBudget, syncID}]; tombstoned && !rb.UpdatedAt.UTC().After(ts.DeletedAt) {
					continue
				}
				pKey := domain.NormalizeProjectKey(rb.ProjectKey)
				cSync := strings.TrimSpace(rb.CycleSyncID)
				var projID *int64
				if pKey != "" {
					p, ok := projByKeyNow[pKey]
					if !ok {
						continue
					}
					id := p.ID
					projID = &id
				}
				var cycleID *int64
				if cSync != "" {
					c, ok := cycleBySyncID[cSync]
					if !ok {
						continue
					}
					id := c.ID
					cycleID = &id
				}
				if projID == nil && cycleID == nil {
					continue
				}
				sk := budgetScopeKey(pKey, cSync)
				if local, exists := budgetByScope[sk]; exists && !rb.UpdatedAt.UTC().After(local.UpdatedAt.UTC()) {
					continue
				}
				upserted, err := s.budgets.UpsertBudget(ctx, domain.TimeBudget{
					SyncID:        syncID,
					ProjectID:     projID,
					CycleID:       cycleID,
					TargetMinutes: rb.TargetMinutes,
					UpdatedAt:     rb.UpdatedAt.UTC(),
				})
				if err != nil {
					return summary, err
				}
				budgetByScope[sk] = upserted
				budgetBySyncID[upserted.SyncID] = upserted
				summary.BudgetsUpserted++
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return summary, err
		}

		for k, ts := range tombMap {
			if k.entityType != domain.SyncEntityBudget {
				continue
			}
			if local, exists := budgetBySyncID[k.syncID]; exists {
				if local.UpdatedAt.UTC().After(ts.DeletedAt) {
					continue
				}
				summary.BudgetsDeleted++
			}
			if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
				return summary, err
			}
		}
	}

	// 5. Import tasks (LWW by updated_at, tombstones, deterministic code collision resolution).
	var activeTaskID int64
	if s.timers != nil {
		if active, err := s.timers.GetActiveTimer(ctx); err == nil {
			activeTaskID = active.Task.ID
		} else if !errors.Is(err, domain.ErrNoActiveTimer) {
			return summary, err
		}
	}

	taskFiles, err := listJSONFiles(filepath.Join(dir, "tasks"))
	if err != nil {
		return summary, err
	}
	localTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		return summary, err
	}
	taskBySyncID := make(map[string]domain.Task, len(localTasks))
	taskByCode := make(map[string]domain.Task, len(localTasks))
	for _, t := range localTasks {
		if t.SyncID != "" {
			taskBySyncID[t.SyncID] = t
		}
		taskByCode[t.Code] = t
	}

	// Apply task tombstones before incomingTasks so a remote delete+code reuse does not trigger a false collision.
	for k, ts := range tombMap {
		if k.entityType != domain.SyncEntityTask {
			continue
		}
		local, exists := taskBySyncID[k.syncID]
		if !exists || local.UpdatedAt.After(ts.DeletedAt) {
			continue
		}
		if activeTaskID != 0 && local.ID == activeTaskID {
			summary.Warnings = append(summary.Warnings, fmt.Sprintf("skipped deleting task %s with active timer", local.Code))
			continue
		}
		delete(taskBySyncID, k.syncID)
		delete(taskByCode, local.Code)
		summary.TasksDeleted++
		if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
			return summary, err
		}
	}

	nowUTC := s.now().UTC()
	incomingTasks := make([]syncTaskFile, 0, len(taskFiles))
	reservedCodes := make(map[string]bool, len(taskFiles))
	for _, path := range taskFiles {
		var tf syncTaskFile
		if err := readJSONFile(path, &tf); err != nil {
			return summary, err
		}
		syncID := strings.TrimSpace(tf.SyncID)
		if syncID == "" {
			continue
		}
		incomingTasks = append(incomingTasks, tf)
		if code := strings.ToUpper(strings.TrimSpace(tf.Code)); code != "" {
			reservedCodes[code] = true
		}
	}
	sort.Slice(incomingTasks, func(i, j int) bool {
		ci, cj := incomingTasks[i].CreatedAt.UTC(), incomingTasks[j].CreatedAt.UTC()
		if !ci.Equal(cj) {
			return ci.Before(cj)
		}
		return incomingTasks[i].SyncID < incomingTasks[j].SyncID
	})

	for _, tf := range incomingTasks {
		syncID := strings.TrimSpace(tf.SyncID)

		updatedAt := tf.UpdatedAt.UTC()
		createdAt := tf.CreatedAt.UTC()
		if createdAt.IsZero() {
			createdAt = nowUTC
		}
		if updatedAt.IsZero() {
			updatedAt = createdAt
		}

		if ts, tombstoned := tombMap[tombKey{domain.SyncEntityTask, syncID}]; tombstoned {
			if !updatedAt.After(ts.DeletedAt) {
				if local, exists := taskBySyncID[syncID]; exists && !local.UpdatedAt.After(ts.DeletedAt) {
					if activeTaskID != 0 && local.ID == activeTaskID {
						summary.Warnings = append(summary.Warnings, fmt.Sprintf("skipped deleting task %s with active timer", local.Code))
					} else {
						delete(taskBySyncID, syncID)
						delete(taskByCode, local.Code)
						summary.TasksDeleted++
						if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
							return summary, err
						}
					}
				} else if !exists {
					if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
						return summary, err
					}
				}
				continue
			}
		}

		proj, err := ensureProject(tf.ProjectKey, "", nowUTC)
		if err != nil {
			return summary, err
		}

		var cycleID *int64
		if cSync := strings.TrimSpace(tf.CycleSyncID); cSync != "" {
			if c, ok := cycleBySyncID[cSync]; ok {
				id := c.ID
				cycleID = &id
			}
		}

		var dueDate *time.Time
		if tf.DueDate != nil && strings.TrimSpace(*tf.DueDate) != "" {
			parsedDue, err := domain.ParseDueDate(*tf.DueDate, nowUTC, time.UTC)
			if err != nil {
				return summary, err
			}
			dueDate = parsedDue
		}

		var completedAt *time.Time
		if tf.CompletedAt != nil {
			ct := tf.CompletedAt.UTC()
			completedAt = &ct
		}

		recurrence := strings.TrimSpace(tf.Recurrence)
		if recurrence != "" {
			parsedRecur, err := domain.ParseRecurrence(recurrence)
			if err != nil {
				return summary, err
			}
			recurrence = parsedRecur
		}

		incoming := domain.Task{
			SyncID:          syncID,
			ProjectID:       proj.ID,
			CycleID:         cycleID,
			Code:            strings.ToUpper(strings.TrimSpace(tf.Code)),
			Title:           strings.TrimSpace(tf.Title),
			Description:     strings.TrimSpace(tf.Description),
			Status:          tf.Status,
			Priority:        tf.Priority,
			EstimateMinutes: tf.EstimateMinutes,
			DueDate:         dueDate,
			Recurrence:      recurrence,
			Labels:          domain.NormalizeLabels(tf.Labels),
			CreatedAt:       createdAt,
			UpdatedAt:       updatedAt,
			CompletedAt:     completedAt,
		}

		localExisting, exists := taskBySyncID[syncID]
		if exists && !incoming.UpdatedAt.After(localExisting.UpdatedAt) {
			continue
		}

		if incoming.Code != "" {
			if occupant, taken := taskByCode[incoming.Code]; taken && occupant.SyncID != incoming.SyncID {
				incomingWinsCode := incoming.CreatedAt.Before(occupant.CreatedAt) ||
					(incoming.CreatedAt.Equal(occupant.CreatedAt) && incoming.SyncID < occupant.SyncID)

				if incomingWinsCode {
					oldCode := occupant.Code
					newCode := allocateFreeTaskCode(proj.Key, taskByCode, reservedCodes)
					delete(taskByCode, oldCode)
					occupant.Code = newCode
					occupant.UpdatedAt = nowUTC
					renumbered, err := s.sync.UpsertTaskBySyncID(ctx, occupant)
					if err != nil {
						return summary, err
					}
					taskBySyncID[renumbered.SyncID] = renumbered
					taskByCode[renumbered.Code] = renumbered
					summary.TasksRenumbered++
					summary.Warnings = append(summary.Warnings, fmt.Sprintf("renumbered duplicate code %s -> %s", oldCode, newCode))
				} else {
					oldCode := incoming.Code
					newCode := allocateFreeTaskCode(proj.Key, taskByCode, reservedCodes)
					incoming.Code = newCode
					incoming.UpdatedAt = nowUTC
					summary.TasksRenumbered++
					summary.Warnings = append(summary.Warnings, fmt.Sprintf("renumbered duplicate code %s -> %s", oldCode, newCode))
				}
			}
		}

		if exists && localExisting.Code != incoming.Code {
			delete(taskByCode, localExisting.Code)
		}

		upserted, err := s.sync.UpsertTaskBySyncID(ctx, incoming)
		if err != nil {
			return summary, err
		}
		needReload := false
		if s.labels != nil {
			type taskLabelReplacer interface {
				ReplaceTaskLabels(ctx context.Context, taskID int64, names []string) error
			}
			if rep, ok := s.labels.(taskLabelReplacer); ok {
				if err := rep.ReplaceTaskLabels(ctx, upserted.ID, incoming.Labels); err != nil {
					return summary, err
				}
			} else if err := s.labels.SetTaskLabels(ctx, upserted.ID, incoming.Labels); err != nil {
				return summary, err
			}
			needReload = true
		}
		if s.checklists != nil {
			clItems := make([]domain.ChecklistItem, 0, len(tf.Checklist))
			for i, ci := range tf.Checklist {
				pos := ci.Position
				if pos <= 0 {
					pos = i + 1
				}
				clItems = append(clItems, domain.ChecklistItem{
					TaskID:    upserted.ID,
					Title:     strings.TrimSpace(ci.Title),
					Done:      ci.Done,
					Position:  pos,
					CreatedAt: ci.CreatedAt.UTC(),
				})
			}
			if err := s.checklists.ReplaceTaskChecklist(ctx, upserted.ID, clItems); err != nil {
				return summary, err
			}
			needReload = true
		}
		if s.notes != nil {
			noteItems := make([]domain.TaskNote, 0, len(tf.Notes))
			for _, tn := range tf.Notes {
				kind := tn.Kind
				if kind == "" {
					kind = domain.NoteKindNote
				}
				noteItems = append(noteItems, domain.TaskNote{
					SyncID:    strings.TrimSpace(tn.SyncID),
					TaskID:    upserted.ID,
					Kind:      kind,
					Author:    strings.TrimSpace(tn.Author),
					Body:      strings.TrimSpace(tn.Body),
					CreatedAt: tn.CreatedAt.UTC(),
				})
			}
			if err := s.notes.ReplaceTaskNotes(ctx, upserted.ID, noteItems); err != nil {
				return summary, err
			}
			needReload = true
		}
		if needReload {
			if reloaded, err := s.sync.GetTaskBySyncID(ctx, upserted.SyncID); err == nil {
				upserted = reloaded
			}
		}

		taskBySyncID[upserted.SyncID] = upserted
		taskByCode[upserted.Code] = upserted
		if exists {
			summary.TasksUpdated++
		} else {
			summary.TasksCreated++
		}
	}

	// Apply task tombstones for any surviving local task that wasn't updated past deletion.
	for k, ts := range tombMap {
		if k.entityType != domain.SyncEntityTask {
			continue
		}
		if local, exists := taskBySyncID[k.syncID]; exists {
			if !local.UpdatedAt.After(ts.DeletedAt) {
				if activeTaskID != 0 && local.ID == activeTaskID {
					continue
				}
				delete(taskBySyncID, k.syncID)
				delete(taskByCode, local.Code)
				summary.TasksDeleted++
				if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
					return summary, err
				}
			}
		} else {
			if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
				return summary, err
			}
		}
	}

	// 6. Import TimeEntries from all time_entries/*.jsonl files.
	if s.timers != nil {
		var activeEntrySyncID string
		if active, err := s.timers.GetActiveTimer(ctx); err == nil {
			activeEntrySyncID = active.Entry.SyncID
		} else if !errors.Is(err, domain.ErrNoActiveTimer) {
			return summary, err
		}

		entryFiles, err := listJSONLFiles(filepath.Join(dir, "time_entries"))
		if err != nil {
			return summary, err
		}
		for _, path := range entryFiles {
			fileDevice := strings.TrimSuffix(filepath.Base(path), ".jsonl")
			records, err := readTimeEntryJSONL(path)
			if err != nil {
				return summary, err
			}
			for _, rec := range records {
				syncID := strings.TrimSpace(rec.SyncID)
				if syncID == "" || rec.EndedAt.IsZero() {
					continue
				}
				if activeEntrySyncID != "" && syncID == activeEntrySyncID {
					continue
				}
				if ts, tombstoned := tombMap[tombKey{domain.SyncEntityTimeEntry, syncID}]; tombstoned {
					if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
						return summary, err
					}
					continue
				}

				targetTask, ok := taskBySyncID[strings.TrimSpace(rec.TaskSyncID)]
				if !ok && strings.TrimSpace(rec.TaskCode) != "" {
					targetTask, ok = taskByCode[strings.ToUpper(strings.TrimSpace(rec.TaskCode))]
				}
				if !ok {
					continue
				}

				deviceID := strings.TrimSpace(rec.DeviceID)
				if deviceID == "" {
					deviceID = fileDevice
				}
				ended := rec.EndedAt.UTC()
				desired := domain.TimeEntry{
					SyncID:    syncID,
					DeviceID:  deviceID,
					TaskID:    targetTask.ID,
					StartedAt: rec.StartedAt.UTC(),
					EndedAt:   &ended,
					Note:      strings.TrimSpace(rec.Note),
				}

				existing, err := s.sync.GetTimeEntryBySyncID(ctx, syncID)
				if errors.Is(err, domain.ErrTimeEntryNotFound) {
					if _, err := s.sync.UpsertTimeEntryBySyncID(ctx, desired); err != nil {
						return summary, err
					}
					summary.TimeEntriesCreated++
					continue
				}
				if err != nil {
					return summary, err
				}
				if existing.EndedAt == nil {
					// Never touch an active local timer.
					continue
				}
				if existing.TaskID != desired.TaskID ||
					!existing.StartedAt.UTC().Equal(desired.StartedAt) ||
					!existing.EndedAt.UTC().Equal(ended) ||
					strings.TrimSpace(existing.Note) != desired.Note ||
					strings.TrimSpace(existing.DeviceID) != desired.DeviceID {
					if _, err := s.sync.UpsertTimeEntryBySyncID(ctx, desired); err != nil {
						return summary, err
					}
					summary.TimeEntriesUpdated++
				}
			}
		}

		// Apply time_entry tombstones against any remaining local entries.
		for k, ts := range tombMap {
			if k.entityType != domain.SyncEntityTimeEntry {
				continue
			}
			if existing, err := s.sync.GetTimeEntryBySyncID(ctx, k.syncID); err == nil && existing.EndedAt != nil {
				summary.TimeEntriesDeleted++
			}
			if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
				return summary, err
			}
		}
	}

	// 6.5. Import focus_settings.json (LWW by updated_at).
	if s.goals != nil {
		focusPath := filepath.Join(dir, "focus_settings.json")
		var remoteFocus syncFocusSettingsFile
		if err := readJSONFile(focusPath, &remoteFocus); err == nil {
			if !remoteFocus.UpdatedAt.IsZero() {
				localFocus, err := s.goals.GetFocusSettings(ctx)
				if err != nil {
					return summary, err
				}
				if localFocus.UpdatedAt.IsZero() || remoteFocus.UpdatedAt.UTC().After(localFocus.UpdatedAt.UTC()) {
					if _, err := s.goals.SaveFocusSettings(ctx, domain.FocusSettings{
						DailyGoalMinutes:  remoteFocus.DailyGoalMinutes,
						WeeklyGoalMinutes: remoteFocus.WeeklyGoalMinutes,
						BreakEveryMinutes: remoteFocus.BreakEveryMinutes,
						UpdatedAt:         remoteFocus.UpdatedAt.UTC(),
					}); err != nil {
						return summary, err
					}
					summary.FocusSettingsUpdated = true
				}
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return summary, err
		}
	}

	// 6.55. Import relations.json (idempotent union; skip tombstoned & cycles) and apply relation tombstones.
	if s.relations != nil {
		existingRels, err := s.relations.ListAllRelations(ctx)
		if err != nil {
			return summary, err
		}
		relBySyncID := make(map[string]domain.TaskRelation, len(existingRels))
		for _, r := range existingRels {
			if r.SyncID != "" {
				relBySyncID[r.SyncID] = r
			}
		}
		for k, ts := range tombMap {
			if k.entityType != domain.SyncEntityRelation {
				continue
			}
			if local, exists := relBySyncID[k.syncID]; exists {
				if local.CreatedAt.UTC().After(ts.DeletedAt) {
					continue
				}
				delete(relBySyncID, k.syncID)
				summary.RelationsDeleted++
			}
			if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
				return summary, err
			}
		}

		relPath := filepath.Join(dir, "relations.json")
		var remoteRels []syncRelationFile
		if err := readJSONFile(relPath, &remoteRels); err == nil {
			allTasksNow, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
			if err != nil {
				return summary, err
			}
			taskIDBySyncID := make(map[string]int64, len(allTasksNow))
			for _, t := range allTasksNow {
				if t.SyncID != "" {
					taskIDBySyncID[t.SyncID] = t.ID
				}
			}
			existingRels, err = s.relations.ListAllRelations(ctx)
			if err != nil {
				return summary, err
			}
			for _, rr := range remoteRels {
				if ts, tombstoned := tombMap[tombKey{domain.SyncEntityRelation, strings.TrimSpace(rr.SyncID)}]; tombstoned && !rr.CreatedAt.UTC().After(ts.DeletedAt) {
					continue
				}
				srcID, okSrc := taskIDBySyncID[rr.SourceSyncID]
				tgtID, okTgt := taskIDBySyncID[rr.TargetSyncID]
				if !okSrc || !okTgt || srcID == tgtID || !rr.Kind.Valid() {
					continue
				}
				if rr.Kind == domain.RelationBlockedBy && createsBlockedByCycle(existingRels, srcID, tgtID) {
					summary.Warnings = append(summary.Warnings, fmt.Sprintf("skipped cyclic synced relation %s", rr.SyncID))
					continue
				}
				added, err := s.relations.AddRelation(ctx, domain.TaskRelation{
					SyncID:       rr.SyncID,
					SourceTaskID: srcID,
					TargetTaskID: tgtID,
					Kind:         rr.Kind,
					CreatedAt:    rr.CreatedAt.UTC(),
				})
				if errors.Is(err, domain.ErrRelationExists) {
					continue
				}
				if err != nil {
					return summary, err
				}
				existingRels = append(existingRels, added)
				summary.RelationsAdded++
			}
		} else if !errors.Is(err, os.ErrNotExist) {
			return summary, err
		}
	}

	// 6.6. Apply project tombstones after tasks & time entries so surviving tasks keep their project.
	remainingProjects, err := s.projects.ListProjects(ctx)
	if err != nil {
		return summary, err
	}
	remainingTasksForProj, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		return summary, err
	}
	taskCountByProjID := make(map[int64]int, len(remainingProjects))
	for _, t := range remainingTasksForProj {
		taskCountByProjID[t.ProjectID]++
	}
	projByKeyAfter := make(map[string]domain.Project, len(remainingProjects))
	for _, p := range remainingProjects {
		projByKeyAfter[p.Key] = p
	}
	for k, ts := range tombMap {
		if k.entityType != domain.SyncEntityProject {
			continue
		}
		normKey := domain.NormalizeProjectKey(k.syncID)
		if normKey == "" || normKey == domain.DefaultProjectKey {
			continue
		}
		localProj, existedLocally := projByKeyAfter[normKey]
		if existedLocally {
			if localProj.CreatedAt.After(ts.DeletedAt) || taskCountByProjID[localProj.ID] > 0 {
				continue
			}
		}
		if err := s.sync.ApplyTombstone(ctx, ts); err != nil {
			return summary, err
		}
		if existedLocally {
			summary.ProjectsDeleted++
		}
	}

	// 7. Merge views.json if enabled.
	if opts.IncludeViews && strings.TrimSpace(opts.ViewsPath) != "" {
		remoteViews, remoteExists, err := readSavedViewsFile(filepath.Join(dir, "views.json"))
		if err != nil {
			return summary, err
		}
		if remoteExists {
			localViews, _, err := readSavedViewsFile(opts.ViewsPath)
			if err != nil {
				return summary, err
			}
			merged := mergeSavedViews(localViews, remoteViews)
			if err := writeJSONAtomic(opts.ViewsPath, merged); err != nil {
				return summary, err
			}
			summary.ViewsMerged = len(merged)
		}
	}

	return summary, nil
}

func allocateFreeTaskCode(projectKey string, used map[string]domain.Task, reserved map[string]bool) string {
	prefix := projectKey + "-"
	maxNum := 0
	for code := range used {
		if !strings.HasPrefix(code, prefix) {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(code, prefix)); err == nil && n > maxNum {
			maxNum = n
		}
	}
	for code := range reserved {
		if !strings.HasPrefix(code, prefix) {
			continue
		}
		if n, err := strconv.Atoi(strings.TrimPrefix(code, prefix)); err == nil && n > maxNum {
			maxNum = n
		}
	}
	return fmt.Sprintf("%s%d", prefix, maxNum+1)
}

func reconcileForeignTimeEntryFiles(
	dir string,
	ownDeviceID string,
	localForeign map[string]map[string]syncTimeEntryRecord,
	tombstoned map[string]bool,
) error {
	files, err := listJSONLFiles(dir)
	if err != nil {
		return err
	}
	for _, path := range files {
		fileDevice := strings.TrimSuffix(filepath.Base(path), ".jsonl")
		if fileDevice == ownDeviceID {
			continue
		}
		records, err := readTimeEntryJSONL(path)
		if err != nil {
			return err
		}
		changed := false
		kept := make([]syncTimeEntryRecord, 0, len(records))
		seen := make(map[string]bool, len(records))
		localMap := localForeign[fileDevice]
		for _, rec := range records {
			if tombstoned[rec.SyncID] {
				changed = true
				continue
			}
			if updated, ok := localMap[rec.SyncID]; ok {
				if updated != rec {
					rec = updated
					changed = true
				}
			}
			kept = append(kept, rec)
			seen[rec.SyncID] = true
		}
		for syncID, rec := range localMap {
			if !seen[syncID] && !tombstoned[syncID] {
				kept = append(kept, rec)
				changed = true
			}
		}
		if !changed {
			continue
		}
		sortTimeEntryRecords(kept)
		if err := writeJSONLOrRemove(path, kept); err != nil {
			return err
		}
	}
	return nil
}

func sortTimeEntryRecords(records []syncTimeEntryRecord) {
	sort.Slice(records, func(i, j int) bool {
		if !records[i].StartedAt.Equal(records[j].StartedAt) {
			return records[i].StartedAt.Before(records[j].StartedAt)
		}
		return records[i].SyncID < records[j].SyncID
	})
}

func sortSavedViews(views []SyncSavedView) {
	sort.Slice(views, func(i, j int) bool {
		li := strings.ToLower(strings.TrimSpace(views[i].Name))
		lj := strings.ToLower(strings.TrimSpace(views[j].Name))
		if li != lj {
			return li < lj
		}
		return views[i].Name < views[j].Name
	})
}

func mergeSavedViews(localViews, remoteViews []SyncSavedView) []SyncSavedView {
	byName := make(map[string]SyncSavedView, len(localViews)+len(remoteViews))
	for _, v := range localViews {
		byName[strings.ToLower(strings.TrimSpace(v.Name))] = v
	}
	for _, v := range remoteViews {
		byName[strings.ToLower(strings.TrimSpace(v.Name))] = v
	}
	out := make([]SyncSavedView, 0, len(byName))
	for _, v := range byName {
		out = append(out, v)
	}
	sortSavedViews(out)
	return out
}

func readSavedViewsFile(path string) ([]SyncSavedView, bool, error) {
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("read saved views %q: %w", path, err)
	}
	var views []SyncSavedView
	if err := json.Unmarshal(raw, &views); err != nil {
		return nil, false, fmt.Errorf("parse saved views %q: %w", path, err)
	}
	return views, true, nil
}

func writeJSONIfChanged(path string, v any) error {
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	encoded = append(encoded, '\n')
	return writeFileIfChanged(path, encoded)
}

func writeJSONAtomic(path string, v any) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create directory for %s: %w", path, err)
	}
	encoded, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return fmt.Errorf("encode %s: %w", path, err)
	}
	encoded = append(encoded, '\n')
	tmpFile, err := os.CreateTemp(filepath.Dir(path), ".t3-*.tmp")
	if err != nil {
		return fmt.Errorf("create temp file for %s: %w", path, err)
	}
	tmpPath := tmpFile.Name()
	cleanup := true
	defer func() {
		if cleanup {
			_ = os.Remove(tmpPath)
		}
	}()
	if _, err := tmpFile.Write(encoded); err != nil {
		_ = tmpFile.Close()
		return fmt.Errorf("write %s: %w", tmpPath, err)
	}
	if err := tmpFile.Close(); err != nil {
		return fmt.Errorf("close %s: %w", tmpPath, err)
	}
	if err := os.Chmod(tmpPath, 0o644); err != nil {
		return fmt.Errorf("chmod %s: %w", tmpPath, err)
	}
	if err := os.Rename(tmpPath, path); err != nil {
		return fmt.Errorf("replace %s: %w", path, err)
	}
	cleanup = false
	return nil
}

func writeFileIfChanged(path string, content []byte) error {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return fmt.Errorf("create dir for %s: %w", path, err)
	}
	if err := os.WriteFile(path, content, 0o644); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return nil
}

func writeJSONLOrRemove[T any](path string, items []T) error {
	if len(items) == 0 {
		if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("remove empty %s: %w", path, err)
		}
		return nil
	}
	var buf bytes.Buffer
	for _, item := range items {
		line, err := json.Marshal(item)
		if err != nil {
			return fmt.Errorf("encode jsonl record for %s: %w", path, err)
		}
		buf.Write(line)
		buf.WriteByte('\n')
	}
	return writeFileIfChanged(path, buf.Bytes())
}

func pruneOrphanJSONFiles(dir string, keep map[string]bool) error {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("read dir %s: %w", dir, err)
	}
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".json") {
			continue
		}
		if !keep[entry.Name()] {
			if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
				return fmt.Errorf("remove orphan %s: %w", entry.Name(), err)
			}
		}
	}
	return nil
}

func listJSONFiles(dir string) ([]string, error) {
	return listFilesWithExt(dir, ".json")
}

func listJSONLFiles(dir string) ([]string, error) {
	return listFilesWithExt(dir, ".jsonl")
}

func listFilesWithExt(dir, ext string) ([]string, error) {
	entries, err := os.ReadDir(dir)
	if errors.Is(err, os.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read dir %s: %w", dir, err)
	}
	var out []string
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ext) {
			continue
		}
		out = append(out, filepath.Join(dir, entry.Name()))
	}
	sort.Strings(out)
	return out, nil
}

func readJSONFile(path string, dst any) error {
	raw, err := os.ReadFile(path)
	if err != nil {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if err := json.Unmarshal(raw, dst); err != nil {
		return fmt.Errorf("%w: parse %s: %v", domain.ErrInvalidInput, filepath.Base(path), err)
	}
	return nil
}

func readTimeEntryJSONL(path string) ([]syncTimeEntryRecord, error) {
	return readJSONL[syncTimeEntryRecord](path)
}

func readAllTombstoneFiles(dir string) ([]syncTombstoneRecord, error) {
	files, err := listJSONLFiles(dir)
	if err != nil {
		return nil, err
	}
	var out []syncTombstoneRecord
	for _, path := range files {
		recs, err := readJSONL[syncTombstoneRecord](path)
		if err != nil {
			return nil, err
		}
		out = append(out, recs...)
	}
	return out, nil
}

func readJSONL[T any](path string) ([]T, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("open %s: %w", path, err)
	}
	defer f.Close()

	var out []T
	scanner := bufio.NewScanner(f)
	scanner.Buffer(make([]byte, 0, 64*1024), 4*1024*1024)
	for scanner.Scan() {
		line := strings.TrimSpace(scanner.Text())
		if line == "" {
			continue
		}
		var item T
		if err := json.Unmarshal([]byte(line), &item); err != nil {
			return nil, fmt.Errorf("%w: parse %s: %v", domain.ErrInvalidInput, filepath.Base(path), err)
		}
		out = append(out, item)
	}
	if err := scanner.Err(); err != nil {
		return nil, fmt.Errorf("scan %s: %w", path, err)
	}
	return out, nil
}
