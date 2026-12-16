package sqlite_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

func TestStoreTaskNotesCRUDCascadeAndSyncReplacement(t *testing.T) {
	ctx := context.Background()
	store := openTestStore(t)

	var migCount int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM schema_migrations WHERE version = '010_task_notes.sql'`).Scan(&migCount); err != nil || migCount != 1 {
		t.Fatalf("expected 010_task_notes.sql applied, count=%d err=%v", migCount, err)
	}

	inbox, err := store.GetProjectByKey(ctx, "INBOX")
	if err != nil {
		t.Fatalf("get INBOX: %v", err)
	}

	baseTime := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	task, err := store.CreateTask(ctx, domain.Task{
		ProjectID: inbox.ID,
		Title:     "Task with notes",
		Status:    domain.StatusTodo,
		Priority:  domain.PriorityMedium,
		CreatedAt: baseTime,
		UpdatedAt: baseTime,
	})
	if err != nil {
		t.Fatalf("create task: %v", err)
	}

	// Empty author defaults to "human", empty sync_id is auto-generated, and task updated_at bumps.
	first, err := store.CreateNote(ctx, domain.TaskNote{
		TaskID:    task.ID,
		Kind:      domain.NoteKindDecision,
		Body:      "Decided to store notes in dedicated task_notes table",
		CreatedAt: baseTime.Add(5 * time.Minute),
	})
	if err != nil {
		t.Fatalf("create first note: %v", err)
	}
	if first.ID <= 0 || first.SyncID == "" {
		t.Fatalf("expected populated ID and SyncID, got %+v", first)
	}
	if first.Author != domain.DefaultNoteAuthor {
		t.Fatalf("expected default author %q, got %q", domain.DefaultNoteAuthor, first.Author)
	}

	afterFirstCreate, err := store.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("get task after create note: %v", err)
	}
	if !afterFirstCreate.UpdatedAt.After(baseTime) {
		t.Fatalf("expected updated_at to advance past %v, got %v", baseTime, afterFirstCreate.UpdatedAt)
	}

	second, err := store.CreateNote(ctx, domain.TaskNote{
		TaskID:    task.ID,
		Kind:      domain.NoteKindHandoff,
		Author:    "antigravity",
		Body:      "Pending AI-3 sync snapshot",
		CreatedAt: baseTime.Add(10 * time.Minute),
	})
	if err != nil {
		t.Fatalf("create second note: %v", err)
	}

	gotByID, err := store.GetNoteByID(ctx, second.ID)
	if err != nil {
		t.Fatalf("get note by id: %v", err)
	}
	if gotByID.Author != "antigravity" || gotByID.Kind != domain.NoteKindHandoff {
		t.Fatalf("unexpected note fetched: %+v", gotByID)
	}

	notes, err := store.ListNotesByTask(ctx, task.ID)
	if err != nil {
		t.Fatalf("list notes: %v", err)
	}
	if len(notes) != 2 || notes[0].ID != first.ID || notes[1].ID != second.ID {
		t.Fatalf("unexpected chronological order: %+v", notes)
	}

	// Delete bumps updated_at and removes the note.
	prevUpdated := afterFirstCreate.UpdatedAt
	if err := store.DeleteNote(ctx, first.ID); err != nil {
		t.Fatalf("delete note: %v", err)
	}
	if _, err := store.GetNoteByID(ctx, first.ID); !errors.Is(err, domain.ErrNoteNotFound) {
		t.Fatalf("expected ErrNoteNotFound after delete, got %v", err)
	}
	afterDelete, err := store.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("get task after delete note: %v", err)
	}
	if !afterDelete.UpdatedAt.After(prevUpdated) {
		t.Fatalf("expected updated_at bump after delete (%v -> %v)", prevUpdated, afterDelete.UpdatedAt)
	}

	// ReplaceTaskNotes must preserve tasks.updated_at for deterministic LWW sync import.
	beforeReplaceUpdated := afterDelete.UpdatedAt
	err = store.ReplaceTaskNotes(ctx, task.ID, []domain.TaskNote{
		{
			SyncID:    domain.NewSyncID(),
			TaskID:    task.ID,
			Kind:      domain.NoteKindBlocker,
			Author:    "opencode",
			Body:      "Waiting for remote schema check",
			CreatedAt: baseTime.Add(20 * time.Minute),
		},
	})
	if err != nil {
		t.Fatalf("replace task notes: %v", err)
	}
	afterReplace, err := store.GetTaskByID(ctx, task.ID)
	if err != nil {
		t.Fatalf("get task after replace notes: %v", err)
	}
	if !afterReplace.UpdatedAt.Equal(beforeReplaceUpdated) {
		t.Fatalf("expected ReplaceTaskNotes not to change updated_at (%v vs %v)", beforeReplaceUpdated, afterReplace.UpdatedAt)
	}
	replacedList, err := store.ListNotesByTask(ctx, task.ID)
	if err != nil || len(replacedList) != 1 || replacedList[0].Kind != domain.NoteKindBlocker {
		t.Fatalf("unexpected replaced notes: %+v err=%v", replacedList, err)
	}

	// Deleting the parent task cascades to task_notes.
	if err := store.DeleteTask(ctx, task.ID); err != nil {
		t.Fatalf("delete parent task: %v", err)
	}
	var remaining int
	if err := store.DB().QueryRowContext(ctx, `SELECT COUNT(*) FROM task_notes WHERE task_id = ?`, task.ID).Scan(&remaining); err != nil {
		t.Fatalf("count cascaded task_notes: %v", err)
	}
	if remaining != 0 {
		t.Fatalf("expected CASCADE delete to remove task_notes, remaining=%d", remaining)
	}
}
