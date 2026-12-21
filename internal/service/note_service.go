package service

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/fdomerlo/t3/internal/domain"
)

// RecentTaskNote pairs a TaskNote with its owning task code.
type RecentTaskNote struct {
	TaskCode string
	Note     domain.TaskNote
}

// NoteService manages append-only structured work log entries attached to tasks.
type NoteService struct {
	tasks domain.TaskRepository
	notes domain.NoteRepository
	now   Clock
}

type NoteOption func(*NoteService)

// WithNoteClock overrides the clock used for note timestamps in tests.
func WithNoteClock(clock Clock) NoteOption {
	return func(s *NoteService) {
		if clock != nil {
			s.now = clock
		}
	}
}

// NewNoteService builds a NoteService backed by task and note repositories.
func NewNoteService(
	tasks domain.TaskRepository,
	notes domain.NoteRepository,
	opts ...NoteOption,
) *NoteService {
	svc := &NoteService{
		tasks: tasks,
		notes: notes,
		now:   defaultClock,
	}
	for _, opt := range opts {
		if opt != nil {
			opt(svc)
		}
	}
	return svc
}

// Add appends a structured note to the task identified by code or numeric ID.
// Empty kind defaults to NoteKindNote; empty author defaults to domain.DefaultNoteAuthor.
func (s *NoteService) Add(
	ctx context.Context,
	taskRef string,
	kind domain.NoteKind,
	author string,
	body string,
) (domain.TaskNote, error) {
	trimmedBody := strings.TrimSpace(body)
	if trimmedBody == "" {
		return domain.TaskNote{}, fmt.Errorf("%w: note body is required", domain.ErrInvalidInput)
	}

	resolvedKind := domain.NoteKindNote
	if rawKind := strings.TrimSpace(string(kind)); rawKind != "" {
		parsed, err := domain.ParseNoteKind(rawKind)
		if err != nil {
			return domain.TaskNote{}, err
		}
		resolvedKind = parsed
	}

	trimmedAuthor := strings.TrimSpace(author)
	if trimmedAuthor == "" {
		trimmedAuthor = domain.DefaultNoteAuthor
	}

	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.TaskNote{}, err
	}

	return s.notes.CreateNote(ctx, domain.TaskNote{
		SyncID:    domain.NewSyncID(),
		TaskID:    task.ID,
		Kind:      resolvedKind,
		Author:    trimmedAuthor,
		Body:      trimmedBody,
		CreatedAt: s.now().UTC(),
	})
}

// List returns the resolved task and its notes ordered chronologically.
func (s *NoteService) List(ctx context.Context, taskRef string) (domain.Task, []domain.TaskNote, error) {
	task, err := resolveTaskRef(ctx, s.tasks, taskRef)
	if err != nil {
		return domain.Task{}, nil, err
	}
	notes, err := s.notes.ListNotesByTask(ctx, task.ID)
	if err != nil {
		return domain.Task{}, nil, err
	}
	return task, notes, nil
}

// Delete removes a single task note by ID.
func (s *NoteService) Delete(ctx context.Context, noteID int64) error {
	return s.notes.DeleteNote(ctx, noteID)
}

// ListRecentByKind returns the most recent notes of kind paired with their task codes.
// When backed by SQLite it runs a single JOIN query; otherwise it falls back to a bounded scan.
func (s *NoteService) ListRecentByKind(ctx context.Context, kind domain.NoteKind, limit int) ([]RecentTaskNote, error) {
	if limit <= 0 {
		return nil, nil
	}
	if !kind.Valid() {
		return nil, fmt.Errorf("%w: invalid note kind %q", domain.ErrInvalidInput, kind)
	}
	type recentNotesRepo interface {
		ListRecentNotesByKind(ctx context.Context, kind domain.NoteKind, limit int) ([]domain.TaskNote, map[int64]string, error)
	}
	if rr, ok := s.notes.(recentNotesRepo); ok {
		notes, codeByTaskID, err := rr.ListRecentNotesByKind(ctx, kind, limit)
		if err != nil {
			return nil, err
		}
		out := make([]RecentTaskNote, 0, len(notes))
		for _, n := range notes {
			out = append(out, RecentTaskNote{
				TaskCode: codeByTaskID[n.TaskID],
				Note:     n,
			})
		}
		return out, nil
	}

	allTasks, err := s.tasks.ListTasks(ctx, domain.TaskFilter{})
	if err != nil {
		return nil, err
	}
	sort.Slice(allTasks, func(i, j int) bool {
		return allTasks[i].UpdatedAt.After(allTasks[j].UpdatedAt)
	})
	scanLimit := len(allTasks)
	if scanLimit > 20 {
		scanLimit = 20
	}
	var out []RecentTaskNote
	for _, t := range allTasks[:scanLimit] {
		notes, err := s.notes.ListNotesByTask(ctx, t.ID)
		if err != nil {
			return nil, err
		}
		for _, n := range notes {
			if n.Kind == kind {
				out = append(out, RecentTaskNote{TaskCode: t.Code, Note: n})
			}
		}
	}
	sort.Slice(out, func(i, j int) bool {
		return out[i].Note.CreatedAt.After(out[j].Note.CreatedAt)
	})
	if len(out) > limit {
		out = out[:limit]
	}
	return out, nil
}
