package domain

import (
	"fmt"
	"strings"
	"time"
)

// ChecklistItem is an ordered sub-item attached to a parent Task.
type ChecklistItem struct {
	ID        int64     `json:"id"`
	TaskID    int64     `json:"task_id"`
	Title     string    `json:"title"`
	Done      bool      `json:"done"`
	Position  int       `json:"position"`
	CreatedAt time.Time `json:"created_at"`
}

func (c ChecklistItem) Validate() error {
	if c.TaskID <= 0 {
		return fmt.Errorf("%w: checklist task_id must be positive", ErrInvalidInput)
	}
	if strings.TrimSpace(c.Title) == "" {
		return fmt.Errorf("%w: checklist item title is required", ErrInvalidInput)
	}
	return nil
}

// ChecklistProgress tracks roll-up completion counts for a Task's checklist.
type ChecklistProgress struct {
	Total int `json:"total"`
	Done  int `json:"done"`
}
