package domain

import (
	"fmt"
	"strings"
	"time"
)

type RelationKind string

const (
	RelationBlockedBy RelationKind = "blocked_by"
	RelationRelated   RelationKind = "related"
)

func (k RelationKind) Valid() bool {
	return k == RelationBlockedBy || k == RelationRelated
}

func ParseRelationKind(raw string) (RelationKind, error) {
	norm := strings.ToLower(strings.TrimSpace(raw))
	norm = strings.ReplaceAll(norm, "-", "_")
	switch RelationKind(norm) {
	case RelationBlockedBy:
		return RelationBlockedBy, nil
	case RelationRelated:
		return RelationRelated, nil
	default:
		return "", fmt.Errorf("%w: invalid relation kind %q (use blocked_by or related)", ErrInvalidInput, raw)
	}
}

// TaskRelation represents a typed link between two tasks.
// For RelationBlockedBy, SourceTaskID is blocked by TargetTaskID.
// For RelationRelated, SourceTaskID and TargetTaskID are normalized with SourceTaskID < TargetTaskID.
type TaskRelation struct {
	ID           int64
	SyncID       string
	SourceTaskID int64
	TargetTaskID int64
	Kind         RelationKind
	CreatedAt    time.Time
}

func (r TaskRelation) Validate() error {
	if r.SourceTaskID <= 0 || r.TargetTaskID <= 0 {
		return fmt.Errorf("%w: source_task_id and target_task_id must be positive", ErrInvalidInput)
	}
	if r.SourceTaskID == r.TargetTaskID {
		return fmt.Errorf("%w: task cannot relate to itself", ErrInvalidInput)
	}
	if !r.Kind.Valid() {
		return fmt.Errorf("%w: invalid relation kind %q", ErrInvalidInput, r.Kind)
	}
	return nil
}
