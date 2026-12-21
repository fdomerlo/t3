package domain

import (
	"errors"
	"fmt"
)

var (
	ErrNotFound              = errors.New("not found")
	ErrProjectNotFound       = fmt.Errorf("project %w", ErrNotFound)
	ErrTaskNotFound          = fmt.Errorf("task %w", ErrNotFound)
	ErrCycleNotFound         = fmt.Errorf("cycle %w", ErrNotFound)
	ErrTimeEntryNotFound     = fmt.Errorf("time entry %w", ErrNotFound)
	ErrChecklistItemNotFound = fmt.Errorf("checklist item %w", ErrNotFound)
	ErrNoteNotFound          = fmt.Errorf("task note %w", ErrNotFound)
	ErrBudgetNotFound        = fmt.Errorf("time budget %w", ErrNotFound)
	ErrRelationNotFound      = fmt.Errorf("task relation %w", ErrNotFound)
	ErrRelationExists        = errors.New("task relation already exists")
	ErrNoActiveTimer         = errors.New("no active timer")
	ErrNoPreviousTimer       = errors.New("no previous timer")
	ErrActiveCycleExists     = errors.New("an active cycle already exists")
	ErrInvalidInput          = errors.New("invalid input")
	ErrDuplicateKey          = errors.New("duplicate key")
)
