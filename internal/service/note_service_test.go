package service_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
	"github.com/fdomerlo/tui-task-traker/internal/service"
	"github.com/fdomerlo/tui-task-traker/internal/storage/sqlite"
)

func TestNoteServiceAddListDeleteAndValidation(t *testing.T) {
	ctx := context.Background()
	store, err := sqlite.Open(ctx, ":memory:")
	if err != nil {
		t.Fatalf("open sqlite: %v", err)
	}
	defer store.Close()

	now := time.Date(2026, 12, 16, 15, 0, 0, 0, time.UTC)
	clock := func() time.Time { return now }

	taskSvc := service.NewTaskService(store, store, store, service.WithTaskClock(clock))
	noteSvc := service.NewNoteService(store, store, service.WithNoteClock(clock))

	createdTask, err := taskSvc.CreateTask(ctx, service.CreateTaskInput{
		Title: "Implement structured notes",
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	// Empty kind/author fall back to note/human.
	n1, err := noteSvc.Add(ctx, createdTask.Code, "", "", "First progress update")
	if err != nil {
		t.Fatalf("add default note: %v", err)
	}
	if n1.Kind != domain.NoteKindNote || n1.Author != domain.DefaultNoteAuthor || n1.Body != "First progress update" {
		t.Fatalf("unexpected note defaults: %+v", n1)
	}

	// Explicit kind/author and mixed-case normalization.
	now = now.Add(5 * time.Minute)
	n2, err := noteSvc.Add(ctx, createdTask.Code, domain.NoteKind("HANDOFF"), "antigravity", "Ready for AI-5 CLI")
	if err != nil {
		t.Fatalf("add handoff note: %v", err)
	}
	if n2.Kind != domain.NoteKindHandoff || n2.Author != "antigravity" {
		t.Fatalf("unexpected handoff note: %+v", n2)
	}

	task, notes, err := noteSvc.List(ctx, createdTask.Code)
	if err != nil {
		t.Fatalf("list notes: %v", err)
	}
	if task.ID != createdTask.ID || len(notes) != 2 || notes[0].ID != n1.ID || notes[1].ID != n2.ID {
		t.Fatalf("unexpected notes list: task=%+v notes=%+v", task, notes)
	}

	// Validation and missing-entity errors.
	if _, err := noteSvc.Add(ctx, createdTask.Code, domain.NoteKindNote, "human", "   "); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for blank body, got %v", err)
	}
	if _, err := noteSvc.Add(ctx, createdTask.Code, domain.NoteKind("unknown"), "human", "valid"); !errors.Is(err, domain.ErrInvalidInput) {
		t.Fatalf("expected ErrInvalidInput for invalid kind, got %v", err)
	}
	if _, err := noteSvc.Add(ctx, "INBOX-999", domain.NoteKindNote, "human", "valid"); !errors.Is(err, domain.ErrTaskNotFound) {
		t.Fatalf("expected ErrTaskNotFound for unknown code, got %v", err)
	}
	if err := noteSvc.Delete(ctx, 99999); !errors.Is(err, domain.ErrNoteNotFound) {
		t.Fatalf("expected ErrNoteNotFound for missing note ID, got %v", err)
	}

	if err := noteSvc.Delete(ctx, n1.ID); err != nil {
		t.Fatalf("delete note: %v", err)
	}
	_, remaining, err := noteSvc.List(ctx, createdTask.Code)
	if err != nil || len(remaining) != 1 || remaining[0].ID != n2.ID {
		t.Fatalf("unexpected remaining notes after delete: %+v err=%v", remaining, err)
	}
}
