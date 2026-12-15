package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

var _ domain.ChecklistRepository = (*Store)(nil)

func (s *Store) AddChecklistItem(ctx context.Context, item domain.ChecklistItem) (domain.ChecklistItem, error) {
	item.Title = strings.TrimSpace(item.Title)
	if err := item.Validate(); err != nil {
		return domain.ChecklistItem{}, err
	}
	createdAt := item.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	} else {
		createdAt = createdAt.UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("begin add checklist item tx: %w", err)
	}
	defer tx.Rollback()

	var taskExists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, item.TaskID).Scan(&taskExists); err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("check task for checklist: %w", err)
	}
	if taskExists == 0 {
		return domain.ChecklistItem{}, domain.ErrTaskNotFound
	}

	if item.Position <= 0 {
		var maxPos int
		if err := tx.QueryRowContext(
			ctx,
			`SELECT COALESCE(MAX(position), 0) FROM task_checklists WHERE task_id = ?`,
			item.TaskID,
		).Scan(&maxPos); err != nil {
			return domain.ChecklistItem{}, fmt.Errorf("read next checklist position: %w", err)
		}
		item.Position = maxPos + 1
	}

	doneVal := 0
	if item.Done {
		doneVal = 1
	}
	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO task_checklists (task_id, title, done, position, created_at) VALUES (?, ?, ?, ?, ?)`,
		item.TaskID,
		item.Title,
		doneVal,
		item.Position,
		formatTime(createdAt),
	)
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("insert checklist item: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("read checklist item id: %w", err)
	}
	if err := tx.Commit(); err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("commit add checklist item: %w", err)
	}

	item.ID = id
	item.CreatedAt = createdAt
	return item, nil
}

func (s *Store) ListChecklistItems(ctx context.Context, taskID int64) ([]domain.ChecklistItem, error) {
	if taskID <= 0 {
		return nil, domain.ErrTaskNotFound
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, task_id, title, done, position, created_at
		 FROM task_checklists
		 WHERE task_id = ?
		 ORDER BY position ASC, id ASC`,
		taskID,
	)
	if err != nil {
		return nil, fmt.Errorf("list checklist items: %w", err)
	}
	defer rows.Close()

	var out []domain.ChecklistItem
	for rows.Next() {
		item, err := scanChecklistItem(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, item)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checklist items: %w", err)
	}
	return out, nil
}

func (s *Store) GetChecklistItemByID(ctx context.Context, id int64) (domain.ChecklistItem, error) {
	if id <= 0 {
		return domain.ChecklistItem{}, domain.ErrChecklistItemNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, task_id, title, done, position, created_at
		 FROM task_checklists
		 WHERE id = ?`,
		id,
	)
	return scanChecklistItem(row)
}

func (s *Store) ToggleChecklistItem(ctx context.Context, id int64) (domain.ChecklistItem, error) {
	if id <= 0 {
		return domain.ChecklistItem{}, domain.ErrChecklistItemNotFound
	}
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE task_checklists SET done = CASE WHEN done = 0 THEN 1 ELSE 0 END WHERE id = ?`,
		id,
	)
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("toggle checklist item: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("read toggled checklist rows: %w", err)
	}
	if affected == 0 {
		return domain.ChecklistItem{}, domain.ErrChecklistItemNotFound
	}
	return s.GetChecklistItemByID(ctx, id)
}

func (s *Store) UpdateChecklistItem(ctx context.Context, id int64, title string, done bool) (domain.ChecklistItem, error) {
	if id <= 0 {
		return domain.ChecklistItem{}, domain.ErrChecklistItemNotFound
	}
	title = strings.TrimSpace(title)
	if title == "" {
		return domain.ChecklistItem{}, fmt.Errorf("%w: checklist item title is required", domain.ErrInvalidInput)
	}
	doneVal := 0
	if done {
		doneVal = 1
	}
	res, err := s.db.ExecContext(
		ctx,
		`UPDATE task_checklists SET title = ?, done = ? WHERE id = ?`,
		title,
		doneVal,
		id,
	)
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("update checklist item: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("read updated checklist rows: %w", err)
	}
	if affected == 0 {
		return domain.ChecklistItem{}, domain.ErrChecklistItemNotFound
	}
	return s.GetChecklistItemByID(ctx, id)
}

func (s *Store) DeleteChecklistItem(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrChecklistItemNotFound
	}
	res, err := s.db.ExecContext(ctx, `DELETE FROM task_checklists WHERE id = ?`, id)
	if err != nil {
		return fmt.Errorf("delete checklist item: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted checklist rows: %w", err)
	}
	if affected == 0 {
		return domain.ErrChecklistItemNotFound
	}
	return nil
}

func (s *Store) ChecklistProgressForTasks(ctx context.Context, taskIDs []int64) (map[int64]domain.ChecklistProgress, error) {
	out := make(map[int64]domain.ChecklistProgress, len(taskIDs))
	if len(taskIDs) == 0 {
		return out, nil
	}

	placeholders := make([]string, len(taskIDs))
	args := make([]any, len(taskIDs))
	for i, id := range taskIDs {
		placeholders[i] = "?"
		args[i] = id
	}

	query := fmt.Sprintf(
		`SELECT task_id, COUNT(*), COALESCE(SUM(done), 0)
		 FROM task_checklists
		 WHERE task_id IN (%s)
		 GROUP BY task_id`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query checklist progress: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			taskID int64
			prog   domain.ChecklistProgress
		)
		if err := rows.Scan(&taskID, &prog.Total, &prog.Done); err != nil {
			return nil, fmt.Errorf("scan checklist progress: %w", err)
		}
		out[taskID] = prog
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate checklist progress: %w", err)
	}
	return out, nil
}

func (s *Store) attachTaskChecklistProgress(ctx context.Context, task *domain.Task) error {
	if task == nil || task.ID == 0 {
		return nil
	}
	progMap, err := s.ChecklistProgressForTasks(ctx, []int64{task.ID})
	if err != nil {
		return err
	}
	task.Checklist = progMap[task.ID]
	return nil
}

func (s *Store) attachTaskChecklistsForList(ctx context.Context, tasks []domain.Task) error {
	if len(tasks) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	progMap, err := s.ChecklistProgressForTasks(ctx, ids)
	if err != nil {
		return err
	}
	for i := range tasks {
		tasks[i].Checklist = progMap[tasks[i].ID]
	}
	return nil
}

func scanChecklistItem(scanner interface{ Scan(...any) error }) (domain.ChecklistItem, error) {
	var (
		item       domain.ChecklistItem
		doneVal    int
		createdRaw string
	)
	if err := scanner.Scan(&item.ID, &item.TaskID, &item.Title, &doneVal, &item.Position, &createdRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.ChecklistItem{}, domain.ErrChecklistItemNotFound
		}
		return domain.ChecklistItem{}, fmt.Errorf("scan checklist item: %w", err)
	}
	createdAt, err := parseTime(createdRaw)
	if err != nil {
		return domain.ChecklistItem{}, fmt.Errorf("parse checklist created_at: %w", err)
	}
	item.Done = doneVal != 0
	item.CreatedAt = createdAt
	return item, nil
}
