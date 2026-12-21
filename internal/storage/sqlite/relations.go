package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

var _ domain.TaskRelationRepository = (*Store)(nil)

func (s *Store) AddRelation(ctx context.Context, rel domain.TaskRelation) (domain.TaskRelation, error) {
	if rel.Kind == domain.RelationRelated && rel.SourceTaskID > rel.TargetTaskID {
		rel.SourceTaskID, rel.TargetTaskID = rel.TargetTaskID, rel.SourceTaskID
	}
	if err := rel.Validate(); err != nil {
		return domain.TaskRelation{}, err
	}
	rel.SyncID = strings.TrimSpace(rel.SyncID)
	if rel.SyncID == "" {
		rel.SyncID = domain.NewSyncID()
	}
	createdAt := rel.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	} else {
		createdAt = createdAt.UTC()
	}
	rel.CreatedAt = createdAt

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO task_relations (sync_id, source_task_id, target_task_id, kind, created_at)
		 VALUES (?, ?, ?, ?, ?)`,
		rel.SyncID,
		rel.SourceTaskID,
		rel.TargetTaskID,
		string(rel.Kind),
		formatTime(createdAt),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.TaskRelation{}, domain.ErrRelationExists
		}
		if strings.Contains(strings.ToLower(err.Error()), "foreign key") {
			return domain.TaskRelation{}, domain.ErrTaskNotFound
		}
		return domain.TaskRelation{}, fmt.Errorf("insert task relation: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.TaskRelation{}, fmt.Errorf("get task relation id: %w", err)
	}
	rel.ID = id
	return rel, nil
}

func (s *Store) DeleteRelation(ctx context.Context, sourceTaskID, targetTaskID int64, kind domain.RelationKind) error {
	if sourceTaskID <= 0 || targetTaskID <= 0 {
		return fmt.Errorf("%w: source_task_id and target_task_id must be positive", domain.ErrInvalidInput)
	}
	if !kind.Valid() {
		return fmt.Errorf("%w: invalid relation kind %q", domain.ErrInvalidInput, kind)
	}
	if kind == domain.RelationRelated && sourceTaskID > targetTaskID {
		sourceTaskID, targetTaskID = targetTaskID, sourceTaskID
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete relation tx: %w", err)
	}
	defer tx.Rollback()

	var syncID string
	err = tx.QueryRowContext(
		ctx,
		`SELECT sync_id FROM task_relations WHERE source_task_id = ? AND target_task_id = ? AND kind = ?`,
		sourceTaskID,
		targetTaskID,
		string(kind),
	).Scan(&syncID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrRelationNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup relation for delete: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM task_relations WHERE source_task_id = ? AND target_task_id = ? AND kind = ?`,
		sourceTaskID,
		targetTaskID,
		string(kind),
	); err != nil {
		return fmt.Errorf("delete task relation: %w", err)
	}
	if strings.TrimSpace(syncID) != "" {
		if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
			EntityType: domain.SyncEntityRelation,
			SyncID:     syncID,
			DeletedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete task relation: %w", err)
	}
	return nil
}

func (s *Store) ListRelationsForTask(ctx context.Context, taskID int64) ([]domain.TaskRelation, error) {
	if taskID <= 0 {
		return nil, fmt.Errorf("%w: task_id must be positive", domain.ErrInvalidInput)
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, sync_id, source_task_id, target_task_id, kind, created_at
		 FROM task_relations
		 WHERE source_task_id = ? OR target_task_id = ?
		 ORDER BY id ASC`,
		taskID,
		taskID,
	)
	if err != nil {
		return nil, fmt.Errorf("list task relations: %w", err)
	}
	defer rows.Close()
	return scanRelations(rows)
}

func (s *Store) ListAllRelations(ctx context.Context) ([]domain.TaskRelation, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, sync_id, source_task_id, target_task_id, kind, created_at
		 FROM task_relations
		 ORDER BY id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list all task relations: %w", err)
	}
	defer rows.Close()
	return scanRelations(rows)
}

func (s *Store) GetRelationBySyncID(ctx context.Context, syncID string) (domain.TaskRelation, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, sync_id, source_task_id, target_task_id, kind, created_at
		 FROM task_relations
		 WHERE sync_id = ?`,
		strings.TrimSpace(syncID),
	)
	return scanRelationRow(row)
}

func scanRelations(rows *sql.Rows) ([]domain.TaskRelation, error) {
	var out []domain.TaskRelation
	for rows.Next() {
		var (
			r         domain.TaskRelation
			kindRaw   string
			createdAt string
		)
		if err := rows.Scan(&r.ID, &r.SyncID, &r.SourceTaskID, &r.TargetTaskID, &kindRaw, &createdAt); err != nil {
			return nil, fmt.Errorf("scan task relation: %w", err)
		}
		r.Kind = domain.RelationKind(kindRaw)
		t, err := parseTime(createdAt)
		if err != nil {
			return nil, fmt.Errorf("parse relation created_at: %w", err)
		}
		r.CreatedAt = t
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task relations: %w", err)
	}
	return out, nil
}

func scanRelationRow(row *sql.Row) (domain.TaskRelation, error) {
	var (
		r         domain.TaskRelation
		kindRaw   string
		createdAt string
	)
	if err := row.Scan(&r.ID, &r.SyncID, &r.SourceTaskID, &r.TargetTaskID, &kindRaw, &createdAt); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.TaskRelation{}, domain.ErrRelationNotFound
		}
		return domain.TaskRelation{}, fmt.Errorf("scan task relation row: %w", err)
	}
	r.Kind = domain.RelationKind(kindRaw)
	t, err := parseTime(createdAt)
	if err != nil {
		return domain.TaskRelation{}, fmt.Errorf("parse relation created_at: %w", err)
	}
	r.CreatedAt = t
	return r, nil
}
