package domain

import (
	"crypto/rand"
	"fmt"
	"strings"
	"time"
)

// SyncEntityType identifies the entity kind tracked in sync_tombstones.
type SyncEntityType string

const (
	SyncEntityTask      SyncEntityType = "task"
	SyncEntityCycle     SyncEntityType = "cycle"
	SyncEntityTimeEntry SyncEntityType = "time_entry"
	SyncEntityLabel     SyncEntityType = "label"
	SyncEntityProject   SyncEntityType = "project"
	SyncEntityBudget    SyncEntityType = "budget"
	SyncEntityRelation  SyncEntityType = "relation"
)

func (t SyncEntityType) Valid() bool {
	switch t {
	case SyncEntityTask, SyncEntityCycle, SyncEntityTimeEntry, SyncEntityLabel, SyncEntityProject, SyncEntityBudget, SyncEntityRelation:
		return true
	default:
		return false
	}
}

func ParseSyncEntityType(raw string) (SyncEntityType, error) {
	norm := SyncEntityType(strings.ToLower(strings.TrimSpace(raw)))
	if !norm.Valid() {
		return "", fmt.Errorf("%w: invalid sync entity type %q", ErrInvalidInput, raw)
	}
	return norm, nil
}

// Tombstone records the deletion of a synced entity so remote devices do not resurrect it.
type Tombstone struct {
	EntityType SyncEntityType
	SyncID     string
	DeletedAt  time.Time
	DeviceID   string
}

func (t Tombstone) Validate() error {
	if !t.EntityType.Valid() {
		return fmt.Errorf("%w: invalid sync entity type %q", ErrInvalidInput, t.EntityType)
	}
	if strings.TrimSpace(t.SyncID) == "" {
		return fmt.Errorf("%w: tombstone sync_id is required", ErrInvalidInput)
	}
	return nil
}

// NewSyncID generates a random lowercase UUIDv4 string using crypto/rand.
func NewSyncID() string {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// crypto/rand only fails on broken OS entropy; fall back to timestamp-derived bytes.
		ns := time.Now().UTC().UnixNano()
		for i := range b {
			b[i] = byte(ns >> ((i % 8) * 8))
		}
	}
	b[6] = (b[6] & 0x0f) | 0x40
	b[8] = (b[8] & 0x3f) | 0x80
	return fmt.Sprintf("%08x-%04x-%04x-%04x-%012x", b[0:4], b[4:6], b[6:8], b[8:10], b[10:16])
}
