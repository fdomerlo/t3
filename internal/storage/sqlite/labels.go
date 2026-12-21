package sqlite

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/fdomerlo/t3/internal/domain"
)

var _ domain.LabelRepository = (*Store)(nil)

func (s *Store) GetOrCreateLabel(ctx context.Context, name string) (domain.Label, error) {
	label := domain.Label{Name: domain.NormalizeLabel(name)}
	if err := label.Validate(); err != nil {
		return domain.Label{}, err
	}

	if _, err := s.db.ExecContext(
		ctx,
		`INSERT INTO labels (name) VALUES (?) ON CONFLICT(name) DO NOTHING`,
		label.Name,
	); err != nil {
		return domain.Label{}, fmt.Errorf("insert label: %w", err)
	}

	row := s.db.QueryRowContext(ctx, `SELECT id, name FROM labels WHERE name = ?`, label.Name)
	if err := row.Scan(&label.ID, &label.Name); err != nil {
		return domain.Label{}, fmt.Errorf("read label: %w", err)
	}
	return label, nil
}

func (s *Store) ListLabels(ctx context.Context) ([]domain.Label, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name FROM labels ORDER BY name ASC`)
	if err != nil {
		return nil, fmt.Errorf("list labels: %w", err)
	}
	defer rows.Close()

	var out []domain.Label
	for rows.Next() {
		var label domain.Label
		if err := rows.Scan(&label.ID, &label.Name); err != nil {
			return nil, fmt.Errorf("scan label: %w", err)
		}
		out = append(out, label)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate labels: %w", err)
	}
	return out, nil
}

func (s *Store) DeleteLabel(ctx context.Context, name string) error {
	norm := domain.NormalizeLabel(name)
	if norm == "" {
		return fmt.Errorf("%w: label name is required", domain.ErrInvalidInput)
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete label tx: %w", err)
	}
	defer tx.Rollback()

	res, err := tx.ExecContext(ctx, `DELETE FROM labels WHERE name = ?`, norm)
	if err != nil {
		return fmt.Errorf("delete label: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("read deleted label rows: %w", err)
	}
	if affected == 0 {
		return fmt.Errorf("%w: label %q", domain.ErrNotFound, name)
	}
	if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
		EntityType: domain.SyncEntityLabel,
		SyncID:     norm,
		DeletedAt:  time.Now().UTC(),
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete label: %w", err)
	}
	return nil
}

func (s *Store) SetTaskLabels(ctx context.Context, taskID int64, names []string) error {
	return s.setTaskLabels(ctx, taskID, names, true)
}

// ReplaceTaskLabels replaces a task's labels without bumping tasks.updated_at,
// preserving deterministic LWW timestamps during Git sync imports.
func (s *Store) ReplaceTaskLabels(ctx context.Context, taskID int64, names []string) error {
	return s.setTaskLabels(ctx, taskID, names, false)
}

func (s *Store) setTaskLabels(ctx context.Context, taskID int64, names []string, bumpUpdatedAt bool) error {
	if taskID <= 0 {
		return domain.ErrTaskNotFound
	}
	normalized := domain.NormalizeLabels(names)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin set task labels tx: %w", err)
	}
	defer tx.Rollback()

	var exists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, taskID).Scan(&exists); err != nil {
		return fmt.Errorf("check task for labels: %w", err)
	}
	if exists == 0 {
		return domain.ErrTaskNotFound
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM task_labels WHERE task_id = ?`, taskID); err != nil {
		return fmt.Errorf("clear task labels: %w", err)
	}

	for _, raw := range normalized {
		label := domain.Label{Name: raw}
		if err := label.Validate(); err != nil {
			return err
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO labels (name) VALUES (?) ON CONFLICT(name) DO NOTHING`,
			label.Name,
		); err != nil {
			return fmt.Errorf("insert label %q: %w", label.Name, err)
		}
		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO task_labels (task_id, label_id)
			 SELECT ?, id FROM labels WHERE name = ?`,
			taskID,
			label.Name,
		); err != nil {
			return fmt.Errorf("attach label %q: %w", label.Name, err)
		}
	}

	if bumpUpdatedAt {
		if err := bumpTaskUpdatedAtTx(ctx, tx, taskID, time.Now().UTC()); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit set task labels: %w", err)
	}
	return nil
}

func (s *Store) ListTaskLabels(ctx context.Context, taskID int64) ([]domain.Label, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT l.id, l.name
		 FROM task_labels tl
		 JOIN labels l ON l.id = tl.label_id
		 WHERE tl.task_id = ?
		 ORDER BY l.name ASC`,
		taskID,
	)
	if err != nil {
		return nil, fmt.Errorf("list task labels: %w", err)
	}
	defer rows.Close()

	var out []domain.Label
	for rows.Next() {
		var label domain.Label
		if err := rows.Scan(&label.ID, &label.Name); err != nil {
			return nil, fmt.Errorf("scan task label: %w", err)
		}
		out = append(out, label)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task labels: %w", err)
	}
	return out, nil
}

func (s *Store) ListLabelsForTasks(ctx context.Context, taskIDs []int64) (map[int64][]string, error) {
	out := make(map[int64][]string, len(taskIDs))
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
		`SELECT tl.task_id, l.name
		 FROM task_labels tl
		 JOIN labels l ON l.id = tl.label_id
		 WHERE tl.task_id IN (%s)
		 ORDER BY l.name ASC`,
		strings.Join(placeholders, ","),
	)
	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list labels for tasks: %w", err)
	}
	defer rows.Close()

	for rows.Next() {
		var (
			taskID int64
			name   string
		)
		if err := rows.Scan(&taskID, &name); err != nil {
			return nil, fmt.Errorf("scan task label mapping: %w", err)
		}
		out[taskID] = append(out[taskID], name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task label mappings: %w", err)
	}
	return out, nil
}

func (s *Store) attachTaskLabels(ctx context.Context, task *domain.Task) error {
	if task == nil || task.ID == 0 {
		return nil
	}
	labels, err := s.ListTaskLabels(ctx, task.ID)
	if err != nil {
		return err
	}
	task.Labels = labelNames(labels)
	return nil
}

func (s *Store) attachTaskLabelsForList(ctx context.Context, tasks []domain.Task) error {
	if len(tasks) == 0 {
		return nil
	}
	ids := make([]int64, 0, len(tasks))
	for _, t := range tasks {
		ids = append(ids, t.ID)
	}
	index, err := s.ListLabelsForTasks(ctx, ids)
	if err != nil {
		return err
	}
	for i := range tasks {
		tasks[i].Labels = index[tasks[i].ID]
	}
	return nil
}

func labelNames(labels []domain.Label) []string {
	if len(labels) == 0 {
		return nil
	}
	out := make([]string, 0, len(labels))
	for _, label := range labels {
		out = append(out, label.Name)
	}
	return out
}
