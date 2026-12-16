package service

import (
	"context"
	"fmt"
	"strings"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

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
