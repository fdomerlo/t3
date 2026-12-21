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

var _ domain.TimeBudgetRepository = (*Store)(nil)

func validateBudgetScope(projectID, cycleID *int64) error {
	if projectID == nil && cycleID == nil {
		return fmt.Errorf("%w: budget requires project_id or cycle_id", domain.ErrInvalidInput)
	}
	if projectID != nil && *projectID <= 0 {
		return fmt.Errorf("%w: project_id must be positive", domain.ErrInvalidInput)
	}
	if cycleID != nil && *cycleID <= 0 {
		return fmt.Errorf("%w: cycle_id must be positive", domain.ErrInvalidInput)
	}
	return nil
}

func nullableIDValue(id *int64) any {
	if id == nil {
		return nil
	}
	return *id
}

func idOrZero(id *int64) int64 {
	if id == nil {
		return 0
	}
	return *id
}

func (s *Store) UpsertBudget(ctx context.Context, budget domain.TimeBudget) (domain.TimeBudget, error) {
	if err := budget.Validate(); err != nil {
		return domain.TimeBudget{}, err
	}
	explicitSyncID := strings.TrimSpace(budget.SyncID)
	budget.SyncID = explicitSyncID
	if budget.SyncID == "" {
		budget.SyncID = domain.NewSyncID()
	}
	updatedAt := budget.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}
	budget.UpdatedAt = updatedAt

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.TimeBudget{}, fmt.Errorf("begin upsert budget tx: %w", err)
	}
	defer tx.Rollback()

	if budget.ProjectID != nil {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects WHERE id = ?`, *budget.ProjectID).Scan(&exists); err != nil {
			return domain.TimeBudget{}, fmt.Errorf("lookup project for budget: %w", err)
		}
		if exists == 0 {
			return domain.TimeBudget{}, domain.ErrProjectNotFound
		}
	}
	if budget.CycleID != nil {
		var exists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cycles WHERE id = ?`, *budget.CycleID).Scan(&exists); err != nil {
			return domain.TimeBudget{}, fmt.Errorf("lookup cycle for budget: %w", err)
		}
		if exists == 0 {
			return domain.TimeBudget{}, domain.ErrCycleNotFound
		}
	}

	var existingID int64
	err = tx.QueryRowContext(
		ctx,
		`SELECT id FROM time_budgets WHERE COALESCE(project_id, 0) = ? AND COALESCE(cycle_id, 0) = ?`,
		idOrZero(budget.ProjectID),
		idOrZero(budget.CycleID),
	).Scan(&existingID)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return domain.TimeBudget{}, fmt.Errorf("lookup existing budget: %w", err)
	}

	if existingID > 0 {
		if explicitSyncID != "" {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE time_budgets SET sync_id = ?, target_minutes = ?, updated_at = ? WHERE id = ?`,
				explicitSyncID,
				budget.TargetMinutes,
				formatTime(updatedAt),
				existingID,
			); err != nil {
				return domain.TimeBudget{}, fmt.Errorf("update budget: %w", err)
			}
		} else {
			if _, err := tx.ExecContext(
				ctx,
				`UPDATE time_budgets SET target_minutes = ?, updated_at = ? WHERE id = ?`,
				budget.TargetMinutes,
				formatTime(updatedAt),
				existingID,
			); err != nil {
				return domain.TimeBudget{}, fmt.Errorf("update budget: %w", err)
			}
		}
		budget.ID = existingID
	} else {
		res, err := tx.ExecContext(
			ctx,
			`INSERT INTO time_budgets (sync_id, project_id, cycle_id, target_minutes, updated_at)
			 VALUES (?, ?, ?, ?, ?)`,
			budget.SyncID,
			nullableIDValue(budget.ProjectID),
			nullableIDValue(budget.CycleID),
			budget.TargetMinutes,
			formatTime(updatedAt),
		)
		if err != nil {
			return domain.TimeBudget{}, fmt.Errorf("insert budget: %w", err)
		}
		id, err := res.LastInsertId()
		if err != nil {
			return domain.TimeBudget{}, fmt.Errorf("read budget id: %w", err)
		}
		budget.ID = id
	}

	row := tx.QueryRowContext(
		ctx,
		`SELECT id, sync_id, project_id, cycle_id, target_minutes, updated_at FROM time_budgets WHERE id = ?`,
		budget.ID,
	)
	saved, err := scanTimeBudget(row)
	if err != nil {
		return domain.TimeBudget{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.TimeBudget{}, fmt.Errorf("commit upsert budget: %w", err)
	}
	return saved, nil
}

func (s *Store) GetBudgetByScope(ctx context.Context, projectID, cycleID *int64) (domain.TimeBudget, error) {
	if err := validateBudgetScope(projectID, cycleID); err != nil {
		return domain.TimeBudget{}, err
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, sync_id, project_id, cycle_id, target_minutes, updated_at
		 FROM time_budgets
		 WHERE COALESCE(project_id, 0) = ? AND COALESCE(cycle_id, 0) = ?`,
		idOrZero(projectID),
		idOrZero(cycleID),
	)
	return scanTimeBudget(row)
}

func (s *Store) ListBudgets(ctx context.Context) ([]domain.TimeBudget, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, sync_id, project_id, cycle_id, target_minutes, updated_at
		 FROM time_budgets
		 ORDER BY COALESCE(project_id, 0) ASC, COALESCE(cycle_id, 0) ASC, id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list budgets: %w", err)
	}
	defer rows.Close()

	var out []domain.TimeBudget
	for rows.Next() {
		b, err := scanTimeBudget(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, b)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate budgets: %w", err)
	}
	return out, nil
}

func (s *Store) DeleteBudgetByScope(ctx context.Context, projectID, cycleID *int64) error {
	if err := validateBudgetScope(projectID, cycleID); err != nil {
		return err
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete budget tx: %w", err)
	}
	defer tx.Rollback()

	var syncID string
	err = tx.QueryRowContext(
		ctx,
		`SELECT sync_id FROM time_budgets WHERE COALESCE(project_id, 0) = ? AND COALESCE(cycle_id, 0) = ?`,
		idOrZero(projectID),
		idOrZero(cycleID),
	).Scan(&syncID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrBudgetNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup budget for delete: %w", err)
	}

	if _, err := tx.ExecContext(
		ctx,
		`DELETE FROM time_budgets WHERE COALESCE(project_id, 0) = ? AND COALESCE(cycle_id, 0) = ?`,
		idOrZero(projectID),
		idOrZero(cycleID),
	); err != nil {
		return fmt.Errorf("delete budget: %w", err)
	}
	if strings.TrimSpace(syncID) != "" {
		if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
			EntityType: domain.SyncEntityBudget,
			SyncID:     syncID,
			DeletedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete budget: %w", err)
	}
	return nil
}

func scanTimeBudget(scanner rowScanner) (domain.TimeBudget, error) {
	var (
		b          domain.TimeBudget
		projectID  sql.NullInt64
		cycleID    sql.NullInt64
		updatedStr string
	)
	err := scanner.Scan(&b.ID, &b.SyncID, &projectID, &cycleID, &b.TargetMinutes, &updatedStr)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TimeBudget{}, domain.ErrBudgetNotFound
	}
	if err != nil {
		return domain.TimeBudget{}, fmt.Errorf("scan budget: %w", err)
	}
	if projectID.Valid {
		id := projectID.Int64
		b.ProjectID = &id
	}
	if cycleID.Valid {
		id := cycleID.Int64
		b.CycleID = &id
	}
	b.UpdatedAt, err = parseTime(updatedStr)
	if err != nil {
		return domain.TimeBudget{}, fmt.Errorf("parse budget updated_at: %w", err)
	}
	return b, nil
}
