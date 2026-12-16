package domain

import (
	"fmt"
	"strings"
	"time"
)

const DefaultNoteAuthor = "human"

// NoteKind classifies an append-only work log entry attached to a Task.
type NoteKind string

const (
	NoteKindNote     NoteKind = "note"
	NoteKindDecision NoteKind = "decision"
	NoteKindBlocker  NoteKind = "blocker"
	NoteKindHandoff  NoteKind = "handoff"
)

// Valid reports whether k is a supported task note kind.
func (k NoteKind) Valid() bool {
	switch k {
	case NoteKindNote, NoteKindDecision, NoteKindBlocker, NoteKindHandoff:
		return true
	default:
		return false
	}
}

// ParseNoteKind normalizes and validates a raw NoteKind string.
func ParseNoteKind(raw string) (NoteKind, error) {
	norm := NoteKind(strings.ToLower(strings.TrimSpace(raw)))
	if !norm.Valid() {
		return "", fmt.Errorf("%w: invalid note kind %q", ErrInvalidInput, raw)
	}
	return norm, nil
}

// TaskNote represents a structured work log entry attached to a parent Task.
type TaskNote struct {
	ID        int64     `json:"id"`
	SyncID    string    `json:"sync_id"`
	TaskID    int64     `json:"task_id"`
	Kind      NoteKind  `json:"kind"`
	Author    string    `json:"author"`
	Body      string    `json:"body"`
	CreatedAt time.Time `json:"created_at"`
}

// Validate verifies required TaskNote invariants before persistence.
func (n TaskNote) Validate() error {
	if n.TaskID <= 0 {
		return fmt.Errorf("%w: note task_id must be positive", ErrInvalidInput)
	}
	if !n.Kind.Valid() {
		return fmt.Errorf("%w: invalid note kind %q", ErrInvalidInput, n.Kind)
	}
	if strings.TrimSpace(n.Body) == "" {
		return fmt.Errorf("%w: note body is required", ErrInvalidInput)
	}
	return nil
}
