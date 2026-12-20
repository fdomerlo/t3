package domain

import (
	"fmt"
	"time"
)

// TimeBudget stores a time target (in minutes) for a project, a cycle, or a
// specific project within a cycle. At least one of ProjectID or CycleID must
// be set.
type TimeBudget struct {
	ID            int64
	SyncID        string
	ProjectID     *int64
	CycleID       *int64
	TargetMinutes int
	UpdatedAt     time.Time
}

func (b TimeBudget) Validate() error {
	if b.ProjectID == nil && b.CycleID == nil {
		return fmt.Errorf("%w: budget requires project_id or cycle_id", ErrInvalidInput)
	}
	if b.ProjectID != nil && *b.ProjectID <= 0 {
		return fmt.Errorf("%w: project_id must be positive", ErrInvalidInput)
	}
	if b.CycleID != nil && *b.CycleID <= 0 {
		return fmt.Errorf("%w: cycle_id must be positive", ErrInvalidInput)
	}
	if b.TargetMinutes < 0 {
		return fmt.Errorf("%w: target_minutes cannot be negative", ErrInvalidInput)
	}
	return nil
}
