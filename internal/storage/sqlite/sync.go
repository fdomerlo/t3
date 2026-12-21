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

var _ domain.SyncRepository = (*Store)(nil)

const (
	cycleSelectCols = `id, COALESCE(sync_id, ''), name, start_date, end_date, status`
	taskSelectCols  = `id, COALESCE(sync_id, ''), project_id, cycle_id, code, title, description,
		status, priority, estimate_minutes, due_date, recurrence, created_at, updated_at, completed_at`
	timeEntrySelectCols = `id, COALESCE(sync_id, ''), device_id, task_id, started_at, ended_at, note`
)

func backfillSyncIDs(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin backfill sync_id tx: %w", err)
	}
	defer tx.Rollback()

	for _, table := range []string{"cycles", "tasks", "time_entries"} {
		rows, err := tx.QueryContext(
			ctx,
			fmt.Sprintf(`SELECT id FROM %s WHERE sync_id IS NULL OR TRIM(sync_id) = ''`, table),
		)
		if err != nil {
			return fmt.Errorf("query missing sync_id in %s: %w", table, err)
		}
		var ids []int64
		for rows.Next() {
			var id int64
			if err := rows.Scan(&id); err != nil {
				_ = rows.Close()
				return fmt.Errorf("scan missing sync_id in %s: %w", table, err)
			}
			ids = append(ids, id)
		}
		if err := rows.Err(); err != nil {
			_ = rows.Close()
			return fmt.Errorf("iterate missing sync_id in %s: %w", table, err)
		}
		_ = rows.Close()

		for _, id := range ids {
			if _, err := tx.ExecContext(
				ctx,
				fmt.Sprintf(`UPDATE %s SET sync_id = ? WHERE id = ?`, table),
				domain.NewSyncID(),
				id,
			); err != nil {
				return fmt.Errorf("backfill sync_id in %s row %d: %w", table, id, err)
			}
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit backfill sync_id tx: %w", err)
	}
	return nil
}

func recordTombstoneTx(ctx context.Context, tx *sql.Tx, tombstone domain.Tombstone) error {
	tombstone.SyncID = strings.TrimSpace(tombstone.SyncID)
	tombstone.DeviceID = strings.TrimSpace(tombstone.DeviceID)
	if err := tombstone.Validate(); err != nil {
		return err
	}
	deletedAt := tombstone.DeletedAt
	if deletedAt.IsZero() {
		deletedAt = time.Now().UTC()
	} else {
		deletedAt = deletedAt.UTC()
	}

	_, err := tx.ExecContext(
		ctx,
		`INSERT INTO sync_tombstones (entity_type, sync_id, deleted_at, device_id)
		 VALUES (?, ?, ?, ?)
		 ON CONFLICT(entity_type, sync_id) DO UPDATE SET
		     deleted_at = excluded.deleted_at,
		     device_id = excluded.device_id
		 WHERE julianday(excluded.deleted_at) > julianday(sync_tombstones.deleted_at)
		    OR (julianday(excluded.deleted_at) = julianday(sync_tombstones.deleted_at)
		        AND excluded.deleted_at >= sync_tombstones.deleted_at)`,
		string(tombstone.EntityType),
		tombstone.SyncID,
		formatTime(deletedAt),
		tombstone.DeviceID,
	)
	if err != nil {
		return fmt.Errorf("record tombstone (%s/%s): %w", tombstone.EntityType, tombstone.SyncID, err)
	}
	return nil
}

func (s *Store) GetCycleBySyncID(ctx context.Context, syncID string) (domain.Cycle, error) {
	norm := strings.TrimSpace(syncID)
	if norm == "" {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+cycleSelectCols+` FROM cycles WHERE sync_id = ?`,
		norm,
	)
	return scanCycle(row)
}

func (s *Store) GetTaskBySyncID(ctx context.Context, syncID string) (domain.Task, error) {
	norm := strings.TrimSpace(syncID)
	if norm == "" {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+taskSelectCols+` FROM tasks WHERE sync_id = ?`,
		norm,
	)
	task, err := scanTask(row)
	if err != nil {
		return domain.Task{}, err
	}
	if err := s.attachTaskLabels(ctx, &task); err != nil {
		return domain.Task{}, err
	}
	if err := s.attachTaskChecklistProgress(ctx, &task); err != nil {
		return domain.Task{}, err
	}
	return task, nil
}

func (s *Store) GetTimeEntryBySyncID(ctx context.Context, syncID string) (domain.TimeEntry, error) {
	norm := strings.TrimSpace(syncID)
	if norm == "" {
		return domain.TimeEntry{}, domain.ErrTimeEntryNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+` FROM time_entries WHERE sync_id = ?`,
		norm,
	)
	entry, err := scanTimeEntry(row)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.TimeEntry{}, domain.ErrTimeEntryNotFound
	}
	return entry, err
}

func (s *Store) UpsertCycleBySyncID(ctx context.Context, cycle domain.Cycle) (domain.Cycle, error) {
	cycle.SyncID = strings.TrimSpace(cycle.SyncID)
	cycle.Name = strings.TrimSpace(cycle.Name)
	if cycle.SyncID == "" {
		return domain.Cycle{}, fmt.Errorf("%w: cycle sync_id is required", domain.ErrInvalidInput)
	}
	if cycle.Status == "" {
		cycle.Status = domain.CycleStatusUpcoming
	}
	if err := cycle.Validate(); err != nil {
		return domain.Cycle{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("begin upsert cycle tx: %w", err)
	}
	defer tx.Rollback()

	var existingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM cycles WHERE sync_id = ?`, cycle.SyncID).Scan(&existingID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO cycles (sync_id, name, start_date, end_date, status) VALUES (?, ?, ?, ?, ?)`,
			cycle.SyncID,
			cycle.Name,
			formatDate(domain.DateOnly(cycle.StartDate)),
			formatDate(domain.DateOnly(cycle.EndDate)),
			string(cycle.Status),
		); err != nil {
			if isUniqueViolation(err) {
				return domain.Cycle{}, domain.ErrActiveCycleExists
			}
			return domain.Cycle{}, fmt.Errorf("insert cycle by sync_id: %w", err)
		}
	case err != nil:
		return domain.Cycle{}, fmt.Errorf("lookup cycle by sync_id: %w", err)
	default:
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE cycles SET name = ?, start_date = ?, end_date = ?, status = ? WHERE id = ?`,
			cycle.Name,
			formatDate(domain.DateOnly(cycle.StartDate)),
			formatDate(domain.DateOnly(cycle.EndDate)),
			string(cycle.Status),
			existingID,
		); err != nil {
			if isUniqueViolation(err) {
				return domain.Cycle{}, domain.ErrActiveCycleExists
			}
			return domain.Cycle{}, fmt.Errorf("update cycle by sync_id: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.Cycle{}, fmt.Errorf("commit upsert cycle by sync_id: %w", err)
	}
	return s.GetCycleBySyncID(ctx, cycle.SyncID)
}

func (s *Store) UpsertTaskBySyncID(ctx context.Context, task domain.Task) (domain.Task, error) {
	task.SyncID = strings.TrimSpace(task.SyncID)
	task.Title = strings.TrimSpace(task.Title)
	task.Description = strings.TrimSpace(task.Description)
	task.Code = strings.ToUpper(strings.TrimSpace(task.Code))
	task.Recurrence = strings.TrimSpace(task.Recurrence)
	if task.SyncID == "" {
		return domain.Task{}, fmt.Errorf("%w: task sync_id is required", domain.ErrInvalidInput)
	}
	if err := task.Validate(); err != nil {
		return domain.Task{}, err
	}

	now := time.Now().UTC()
	if task.CreatedAt.IsZero() {
		task.CreatedAt = now
	} else {
		task.CreatedAt = task.CreatedAt.UTC()
	}
	if task.UpdatedAt.IsZero() {
		task.UpdatedAt = task.CreatedAt
	} else {
		task.UpdatedAt = task.UpdatedAt.UTC()
	}
	if task.CompletedAt != nil {
		ct := task.CompletedAt.UTC()
		task.CompletedAt = &ct
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin upsert task tx: %w", err)
	}
	defer tx.Rollback()

	var projectKey string
	err = tx.QueryRowContext(ctx, `SELECT key FROM projects WHERE id = ?`, task.ProjectID).Scan(&projectKey)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, domain.ErrProjectNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("lookup project for task upsert: %w", err)
	}

	var cycleVal any
	if task.CycleID != nil {
		var cycleExists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cycles WHERE id = ?`, *task.CycleID).Scan(&cycleExists); err != nil {
			return domain.Task{}, fmt.Errorf("lookup cycle for task upsert: %w", err)
		}
		if cycleExists == 0 {
			return domain.Task{}, domain.ErrCycleNotFound
		}
		cycleVal = *task.CycleID
	}

	var dueVal any
	if task.DueDate != nil {
		dueVal = formatDate(domain.DateOnly(*task.DueDate))
	}
	var completedVal any
	if task.CompletedAt != nil {
		completedVal = formatTime(*task.CompletedAt)
	}

	var existingID int64
	var existingCode string
	err = tx.QueryRowContext(ctx, `SELECT id, code FROM tasks WHERE sync_id = ?`, task.SyncID).Scan(&existingID, &existingCode)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if task.Code == "" {
			code, err := nextTaskCodeTx(ctx, tx, task.ProjectID, projectKey)
			if err != nil {
				return domain.Task{}, err
			}
			task.Code = code
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO tasks (
				sync_id, project_id, cycle_id, code, title, description,
				status, priority, estimate_minutes, due_date, recurrence,
				created_at, updated_at, completed_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			task.SyncID,
			task.ProjectID,
			cycleVal,
			task.Code,
			task.Title,
			task.Description,
			string(task.Status),
			int(task.Priority),
			task.EstimateMinutes,
			dueVal,
			task.Recurrence,
			formatTime(task.CreatedAt),
			formatTime(task.UpdatedAt),
			completedVal,
		); err != nil {
			if isUniqueViolation(err) {
				return domain.Task{}, fmt.Errorf("%w: task code %q", domain.ErrDuplicateKey, task.Code)
			}
			return domain.Task{}, fmt.Errorf("insert task by sync_id: %w", err)
		}
	case err != nil:
		return domain.Task{}, fmt.Errorf("lookup task by sync_id: %w", err)
	default:
		if task.Code == "" {
			task.Code = existingCode
		}
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE tasks
			 SET project_id = ?, cycle_id = ?, code = ?, title = ?, description = ?,
			     status = ?, priority = ?, estimate_minutes = ?, due_date = ?, recurrence = ?,
			     created_at = ?, updated_at = ?, completed_at = ?
			 WHERE id = ?`,
			task.ProjectID,
			cycleVal,
			task.Code,
			task.Title,
			task.Description,
			string(task.Status),
			int(task.Priority),
			task.EstimateMinutes,
			dueVal,
			task.Recurrence,
			formatTime(task.CreatedAt),
			formatTime(task.UpdatedAt),
			completedVal,
			existingID,
		); err != nil {
			if isUniqueViolation(err) {
				return domain.Task{}, fmt.Errorf("%w: task code %q", domain.ErrDuplicateKey, task.Code)
			}
			return domain.Task{}, fmt.Errorf("update task by sync_id: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit upsert task by sync_id: %w", err)
	}
	return s.GetTaskBySyncID(ctx, task.SyncID)
}

func (s *Store) UpsertTimeEntryBySyncID(ctx context.Context, entry domain.TimeEntry) (domain.TimeEntry, error) {
	entry.SyncID = strings.TrimSpace(entry.SyncID)
	entry.DeviceID = strings.TrimSpace(entry.DeviceID)
	entry.Note = strings.TrimSpace(entry.Note)
	if entry.SyncID == "" {
		return domain.TimeEntry{}, fmt.Errorf("%w: time entry sync_id is required", domain.ErrInvalidInput)
	}
	entry.StartedAt = entry.StartedAt.UTC()
	var endedVal any
	if entry.EndedAt != nil {
		ended := entry.EndedAt.UTC()
		entry.EndedAt = &ended
		endedVal = formatTime(ended)
	}
	if err := entry.Validate(); err != nil {
		return domain.TimeEntry{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("begin upsert time entry tx: %w", err)
	}
	defer tx.Rollback()

	var taskExists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, entry.TaskID).Scan(&taskExists); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("check task exists for time entry upsert: %w", err)
	}
	if taskExists == 0 {
		return domain.TimeEntry{}, domain.ErrTaskNotFound
	}

	var existingID int64
	err = tx.QueryRowContext(ctx, `SELECT id FROM time_entries WHERE sync_id = ?`, entry.SyncID).Scan(&existingID)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO time_entries (sync_id, device_id, task_id, started_at, ended_at, note)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			entry.SyncID,
			entry.DeviceID,
			entry.TaskID,
			formatTime(entry.StartedAt),
			endedVal,
			entry.Note,
		); err != nil {
			return domain.TimeEntry{}, fmt.Errorf("insert time entry by sync_id: %w", err)
		}
	case err != nil:
		return domain.TimeEntry{}, fmt.Errorf("lookup time entry by sync_id: %w", err)
	default:
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE time_entries
			 SET device_id = ?, task_id = ?, started_at = ?, ended_at = ?, note = ?
			 WHERE id = ?`,
			entry.DeviceID,
			entry.TaskID,
			formatTime(entry.StartedAt),
			endedVal,
			entry.Note,
			existingID,
		); err != nil {
			return domain.TimeEntry{}, fmt.Errorf("update time entry by sync_id: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("commit upsert time entry by sync_id: %w", err)
	}
	return s.GetTimeEntryBySyncID(ctx, entry.SyncID)
}

func (s *Store) ListTombstones(ctx context.Context) ([]domain.Tombstone, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT entity_type, sync_id, deleted_at, device_id
		 FROM sync_tombstones
		 ORDER BY entity_type ASC, sync_id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("list tombstones: %w", err)
	}
	defer rows.Close()

	var out []domain.Tombstone
	for rows.Next() {
		var (
			entityType string
			syncID     string
			deletedStr string
			deviceID   string
		)
		if err := rows.Scan(&entityType, &syncID, &deletedStr, &deviceID); err != nil {
			return nil, fmt.Errorf("scan tombstone: %w", err)
		}
		deletedAt, err := parseTime(deletedStr)
		if err != nil {
			return nil, fmt.Errorf("parse tombstone deleted_at: %w", err)
		}
		out = append(out, domain.Tombstone{
			EntityType: domain.SyncEntityType(entityType),
			SyncID:     syncID,
			DeletedAt:  deletedAt,
			DeviceID:   deviceID,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tombstones: %w", err)
	}
	return out, nil
}

func (s *Store) RecordTombstone(ctx context.Context, tombstone domain.Tombstone) error {
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin record tombstone tx: %w", err)
	}
	defer tx.Rollback()

	if err := recordTombstoneTx(ctx, tx, tombstone); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit record tombstone tx: %w", err)
	}
	return nil
}

// ApplyTombstone removes any local entity matching tombstone (except active timers)
// and records the tombstone preserving its original deleted_at and device_id.
func (s *Store) ApplyTombstone(ctx context.Context, tombstone domain.Tombstone) error {
	tombstone.SyncID = strings.TrimSpace(tombstone.SyncID)
	tombstone.DeviceID = strings.TrimSpace(tombstone.DeviceID)
	if err := tombstone.Validate(); err != nil {
		return err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin apply tombstone tx: %w", err)
	}
	defer tx.Rollback()

	switch tombstone.EntityType {
	case domain.SyncEntityTask:
		var activeCount int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COUNT(*) FROM time_entries te
			 JOIN tasks t ON t.id = te.task_id
			 WHERE t.sync_id = ? AND te.ended_at IS NULL`,
			tombstone.SyncID,
		).Scan(&activeCount); err != nil {
			return fmt.Errorf("check active timer for tombstoned task %s: %w", tombstone.SyncID, err)
		}
		if activeCount == 0 {
			if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE sync_id = ?`, tombstone.SyncID); err != nil {
				return fmt.Errorf("delete tombstoned task %s: %w", tombstone.SyncID, err)
			}
		}
	case domain.SyncEntityCycle:
		if _, err := tx.ExecContext(ctx, `DELETE FROM cycles WHERE sync_id = ?`, tombstone.SyncID); err != nil {
			return fmt.Errorf("delete tombstoned cycle %s: %w", tombstone.SyncID, err)
		}
	case domain.SyncEntityTimeEntry:
		if _, err := tx.ExecContext(
			ctx,
			`DELETE FROM time_entries WHERE sync_id = ? AND ended_at IS NOT NULL`,
			tombstone.SyncID,
		); err != nil {
			return fmt.Errorf("delete tombstoned time entry %s: %w", tombstone.SyncID, err)
		}
	case domain.SyncEntityLabel:
		norm := domain.NormalizeLabel(tombstone.SyncID)
		if norm != "" {
			if _, err := tx.ExecContext(ctx, `DELETE FROM labels WHERE name = ?`, norm); err != nil {
				return fmt.Errorf("delete tombstoned label %s: %w", norm, err)
			}
			tombstone.SyncID = norm
		}
	case domain.SyncEntityProject:
		norm := domain.NormalizeProjectKey(tombstone.SyncID)
		if norm == domain.DefaultProjectKey {
			return nil
		}
		if norm != "" {
			var taskCount int
			if err := tx.QueryRowContext(
				ctx,
				`SELECT COUNT(*) FROM tasks t JOIN projects p ON p.id = t.project_id WHERE p.key = ?`,
				norm,
			).Scan(&taskCount); err != nil {
				return fmt.Errorf("check tasks for tombstoned project %s: %w", norm, err)
			}
			if taskCount == 0 {
				if _, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE key = ?`, norm); err != nil {
					return fmt.Errorf("delete tombstoned project %s: %w", norm, err)
				}
			}
			tombstone.SyncID = norm
		}
	case domain.SyncEntityBudget:
		if _, err := tx.ExecContext(ctx, `DELETE FROM time_budgets WHERE sync_id = ?`, tombstone.SyncID); err != nil {
			return fmt.Errorf("delete tombstoned budget %s: %w", tombstone.SyncID, err)
		}
	case domain.SyncEntityRelation:
		if _, err := tx.ExecContext(ctx, `DELETE FROM task_relations WHERE sync_id = ?`, tombstone.SyncID); err != nil {
			return fmt.Errorf("delete tombstoned relation %s: %w", tombstone.SyncID, err)
		}
	}

	if err := recordTombstoneTx(ctx, tx, tombstone); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit apply tombstone tx: %w", err)
	}
	return nil
}
