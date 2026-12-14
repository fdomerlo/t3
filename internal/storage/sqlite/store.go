package sqlite

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	_ "modernc.org/sqlite"

	"github.com/fdomerlo/tui-task-traker/internal/domain"
)

var (
	_ domain.ProjectRepository   = (*Store)(nil)
	_ domain.CycleRepository     = (*Store)(nil)
	_ domain.TaskRepository      = (*Store)(nil)
	_ domain.TimeEntryRepository = (*Store)(nil)
)

type Store struct {
	db *sql.DB
}

func Open(ctx context.Context, dbPath string) (*Store, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return nil, fmt.Errorf("%w: database path cannot be empty", domain.ErrInvalidInput)
	}

	isMemory := isInMemoryDSN(dbPath)
	if !isMemory {
		dir := filepath.Dir(dbPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %q: %w", dir, err)
			}
		}
	}

	db, err := sql.Open("sqlite", dbPath)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// Single connection prevents SQLITE_BUSY under pure-Go SQLite and keeps :memory: consistent.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := db.PingContext(ctx); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	if !isMemory {
		pragmas = append(pragmas, "PRAGMA journal_mode = WAL;")
	}
	for _, pragma := range pragmas {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("execute %q: %w", pragma, err)
		}
	}

	if err := runMigrations(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}

	if err := seedDefaultProject(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db}, nil
}

func (s *Store) Close() error {
	if s == nil || s.db == nil {
		return nil
	}
	return s.db.Close()
}

func (s *Store) DB() *sql.DB {
	return s.db
}

func isInMemoryDSN(dbPath string) bool {
	return dbPath == ":memory:" ||
		strings.HasPrefix(dbPath, "file::memory:") ||
		strings.Contains(dbPath, "mode=memory")
}

func seedDefaultProject(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin default project seed tx: %w", err)
	}
	defer tx.Rollback()

	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM projects`).Scan(&count); err != nil {
		return fmt.Errorf("count projects: %w", err)
	}
	if count > 0 {
		return nil
	}

	if _, err := tx.ExecContext(
		ctx,
		`INSERT INTO projects (key, name, created_at) VALUES (?, ?, ?)`,
		domain.DefaultProjectKey,
		domain.DefaultProjectName,
		formatTime(time.Now().UTC()),
	); err != nil {
		return fmt.Errorf("seed default project: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit default project seed: %w", err)
	}
	return nil
}

// ProjectRepository

func (s *Store) CreateProject(ctx context.Context, project domain.Project) (domain.Project, error) {
	project.Key = domain.NormalizeProjectKey(project.Key)
	project.Name = strings.TrimSpace(project.Name)
	if err := project.Validate(); err != nil {
		return domain.Project{}, err
	}
	if project.CreatedAt.IsZero() {
		project.CreatedAt = time.Now().UTC()
	} else {
		project.CreatedAt = project.CreatedAt.UTC()
	}

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO projects (key, name, created_at) VALUES (?, ?, ?)`,
		project.Key,
		project.Name,
		formatTime(project.CreatedAt),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Project{}, fmt.Errorf("%w: project key %q", domain.ErrDuplicateKey, project.Key)
		}
		return domain.Project{}, fmt.Errorf("insert project: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return domain.Project{}, fmt.Errorf("read project id: %w", err)
	}
	project.ID = id
	return project, nil
}

func (s *Store) GetProjectByID(ctx context.Context, id int64) (domain.Project, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, key, name, created_at FROM projects WHERE id = ?`, id)
	return scanProject(row)
}

func (s *Store) GetProjectByKey(ctx context.Context, key string) (domain.Project, error) {
	norm := domain.NormalizeProjectKey(key)
	if norm == "" {
		return domain.Project{}, domain.ErrProjectNotFound
	}
	row := s.db.QueryRowContext(ctx, `SELECT id, key, name, created_at FROM projects WHERE key = ?`, norm)
	return scanProject(row)
}

func (s *Store) ListProjects(ctx context.Context) ([]domain.Project, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, key, name, created_at FROM projects ORDER BY id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list projects: %w", err)
	}
	defer rows.Close()

	var out []domain.Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate projects: %w", err)
	}
	return out, nil
}

// CycleRepository

func (s *Store) CreateCycle(ctx context.Context, cycle domain.Cycle) (domain.Cycle, error) {
	cycle.Name = strings.TrimSpace(cycle.Name)
	if cycle.Status == "" {
		cycle.Status = domain.CycleStatusUpcoming
	}
	if err := cycle.Validate(); err != nil {
		return domain.Cycle{}, err
	}

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO cycles (name, start_date, end_date, status) VALUES (?, ?, ?, ?)`,
		cycle.Name,
		formatDate(cycle.StartDate),
		formatDate(cycle.EndDate),
		string(cycle.Status),
	)
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("insert cycle: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("read cycle id: %w", err)
	}
	cycle.ID = id
	return cycle, nil
}

func (s *Store) GetCycleByID(ctx context.Context, id int64) (domain.Cycle, error) {
	row := s.db.QueryRowContext(ctx, `SELECT id, name, start_date, end_date, status FROM cycles WHERE id = ?`, id)
	return scanCycle(row)
}

func (s *Store) ListCycles(ctx context.Context) ([]domain.Cycle, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT id, name, start_date, end_date, status FROM cycles ORDER BY start_date ASC, id ASC`)
	if err != nil {
		return nil, fmt.Errorf("list cycles: %w", err)
	}
	defer rows.Close()

	var out []domain.Cycle
	for rows.Next() {
		c, err := scanCycle(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate cycles: %w", err)
	}
	return out, nil
}

// TaskRepository

func (s *Store) CreateTask(ctx context.Context, task domain.Task) (domain.Task, error) {
	task.Title = strings.TrimSpace(task.Title)
	task.Code = strings.ToUpper(strings.TrimSpace(task.Code))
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
		t := task.CompletedAt.UTC()
		task.CompletedAt = &t
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin create task tx: %w", err)
	}
	defer tx.Rollback()

	var projectKey string
	err = tx.QueryRowContext(ctx, `SELECT key FROM projects WHERE id = ?`, task.ProjectID).Scan(&projectKey)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, domain.ErrProjectNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("lookup project for task: %w", err)
	}

	if task.CycleID != nil {
		var exists int
		err = tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cycles WHERE id = ?`, *task.CycleID).Scan(&exists)
		if err != nil {
			return domain.Task{}, fmt.Errorf("lookup cycle for task: %w", err)
		}
		if exists == 0 {
			return domain.Task{}, domain.ErrCycleNotFound
		}
	}

	if task.Code == "" {
		prefix := projectKey + "-"
		var maxNum int64
		err = tx.QueryRowContext(
			ctx,
			`SELECT COALESCE(MAX(CAST(SUBSTR(code, ?) AS INTEGER)), 0)
			 FROM tasks
			 WHERE project_id = ? AND SUBSTR(code, 1, ?) = ?`,
			len(prefix)+1,
			task.ProjectID,
			len(prefix),
			prefix,
		).Scan(&maxNum)
		if err != nil {
			return domain.Task{}, fmt.Errorf("compute next task code: %w", err)
		}
		task.Code = fmt.Sprintf("%s%d", prefix, maxNum+1)
	}

	var cycleVal any
	if task.CycleID != nil {
		cycleVal = *task.CycleID
	}
	var completedVal any
	if task.CompletedAt != nil {
		completedVal = formatTime(*task.CompletedAt)
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO tasks (
			project_id, cycle_id, code, title, description,
			status, priority, estimate_minutes,
			created_at, updated_at, completed_at
		) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		task.ProjectID,
		cycleVal,
		task.Code,
		task.Title,
		task.Description,
		string(task.Status),
		int(task.Priority),
		task.EstimateMinutes,
		formatTime(task.CreatedAt),
		formatTime(task.UpdatedAt),
		completedVal,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Task{}, fmt.Errorf("%w: task code %q", domain.ErrDuplicateKey, task.Code)
		}
		return domain.Task{}, fmt.Errorf("insert task: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read task id: %w", err)
	}
	task.ID = id

	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit create task: %w", err)
	}
	return task, nil
}

func (s *Store) GetTaskByID(ctx context.Context, id int64) (domain.Task, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, project_id, cycle_id, code, title, description,
		        status, priority, estimate_minutes, created_at, updated_at, completed_at
		 FROM tasks
		 WHERE id = ?`,
		id,
	)
	return scanTask(row)
}

func (s *Store) GetTaskByCode(ctx context.Context, code string) (domain.Task, error) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT id, project_id, cycle_id, code, title, description,
		        status, priority, estimate_minutes, created_at, updated_at, completed_at
		 FROM tasks
		 WHERE code = ?`,
		norm,
	)
	return scanTask(row)
}

func (s *Store) ListTasks(ctx context.Context, filter domain.TaskFilter) ([]domain.Task, error) {
	query := `
		SELECT t.id, t.project_id, t.cycle_id, t.code, t.title, t.description,
		       t.status, t.priority, t.estimate_minutes, t.created_at, t.updated_at, t.completed_at
		FROM tasks t
		JOIN projects p ON p.id = t.project_id
		WHERE 1 = 1`
	var args []any

	if key := domain.NormalizeProjectKey(filter.ProjectKey); key != "" {
		query += ` AND p.key = ?`
		args = append(args, key)
	}
	if filter.Status != nil {
		if !filter.Status.Valid() {
			return nil, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, *filter.Status)
		}
		query += ` AND t.status = ?`
		args = append(args, string(*filter.Status))
	}
	if filter.CycleID != nil {
		query += ` AND t.cycle_id = ?`
		args = append(args, *filter.CycleID)
	}
	query += ` ORDER BY t.id ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("list tasks: %w", err)
	}
	defer rows.Close()

	var out []domain.Task
	for rows.Next() {
		t, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, t)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate tasks: %w", err)
	}
	return out, nil
}

func (s *Store) UpdateTaskStatus(
	ctx context.Context,
	id int64,
	status domain.TaskStatus,
	updatedAt time.Time,
	completedAt *time.Time,
) (domain.Task, error) {
	if !status.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid task status %q", domain.ErrInvalidInput, status)
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	var completedVal any
	if completedAt != nil {
		t := completedAt.UTC()
		completedVal = formatTime(t)
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE tasks SET status = ?, updated_at = ?, completed_at = ? WHERE id = ?`,
		string(status),
		formatTime(updatedAt),
		completedVal,
		id,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("update task status: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read updated rows: %w", err)
	}
	if affected == 0 {
		return domain.Task{}, domain.ErrTaskNotFound
	}

	return s.GetTaskByID(ctx, id)
}

func (s *Store) UpdateTaskPriority(
	ctx context.Context,
	id int64,
	priority domain.Priority,
	updatedAt time.Time,
) (domain.Task, error) {
	if !priority.Valid() {
		return domain.Task{}, fmt.Errorf("%w: invalid priority %d", domain.ErrInvalidInput, priority)
	}
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE tasks SET priority = ?, updated_at = ? WHERE id = ?`,
		int(priority),
		formatTime(updatedAt),
		id,
	)
	if err != nil {
		return domain.Task{}, fmt.Errorf("update task priority: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.Task{}, fmt.Errorf("read updated rows: %w", err)
	}
	if affected == 0 {
		return domain.Task{}, domain.ErrTaskNotFound
	}

	return s.GetTaskByID(ctx, id)
}

// TimeEntryRepository

func (s *Store) StartTimer(ctx context.Context, taskID int64, note string, now time.Time) (domain.StartTimerOutcome, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	nowStr := formatTime(now)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.StartTimerOutcome{}, fmt.Errorf("begin start timer tx: %w", err)
	}
	defer tx.Rollback()

	taskRow := tx.QueryRowContext(
		ctx,
		`SELECT id, project_id, cycle_id, code, title, description,
		        status, priority, estimate_minutes, created_at, updated_at, completed_at
		 FROM tasks
		 WHERE id = ?`,
		taskID,
	)
	task, err := scanTask(taskRow)
	if err != nil {
		return domain.StartTimerOutcome{}, err
	}

	var prevPtr *domain.TimeEntry
	prevRow := tx.QueryRowContext(
		ctx,
		`SELECT id, task_id, started_at, ended_at, note
		 FROM time_entries
		 WHERE ended_at IS NULL
		 LIMIT 1`,
	)
	prevEntry, err := scanTimeEntry(prevRow)
	if err != nil && !errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.StartTimerOutcome{}, err
	}
	if err == nil {
		endedCopy := now
		prevEntry.EndedAt = &endedCopy
		prevPtr = &prevEntry
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE time_entries SET ended_at = ? WHERE ended_at IS NULL`,
		nowStr,
	); err != nil {
		return domain.StartTimerOutcome{}, fmt.Errorf("close active timer: %w", err)
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO time_entries (task_id, started_at, ended_at, note) VALUES (?, ?, NULL, ?)`,
		task.ID,
		nowStr,
		strings.TrimSpace(note),
	)
	if err != nil {
		return domain.StartTimerOutcome{}, fmt.Errorf("insert time entry: %w", err)
	}

	entryID, err := res.LastInsertId()
	if err != nil {
		return domain.StartTimerOutcome{}, fmt.Errorf("read time entry id: %w", err)
	}

	if task.Status.ShouldAutoTransitionOnStart() {
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE tasks SET status = ?, updated_at = ? WHERE id = ?`,
			string(domain.StatusInProgress),
			nowStr,
			task.ID,
		); err != nil {
			return domain.StartTimerOutcome{}, fmt.Errorf("auto-transition task status: %w", err)
		}
		task.Status = domain.StatusInProgress
		task.UpdatedAt = now
	}

	if err := tx.Commit(); err != nil {
		return domain.StartTimerOutcome{}, fmt.Errorf("commit start timer: %w", err)
	}

	return domain.StartTimerOutcome{
		Entry: domain.TimeEntry{
			ID:        entryID,
			TaskID:    task.ID,
			StartedAt: now,
			EndedAt:   nil,
			Note:      strings.TrimSpace(note),
		},
		Task:          task,
		PreviousEntry: prevPtr,
	}, nil
}

func (s *Store) StopActiveTimer(ctx context.Context, now time.Time) (domain.ActiveTimer, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	nowStr := formatTime(now)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("begin stop timer tx: %w", err)
	}
	defer tx.Rollback()

	entryRow := tx.QueryRowContext(
		ctx,
		`SELECT id, task_id, started_at, ended_at, note
		 FROM time_entries
		 WHERE ended_at IS NULL
		 LIMIT 1`,
	)
	entry, err := scanTimeEntry(entryRow)
	if err != nil {
		return domain.ActiveTimer{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE time_entries SET ended_at = ? WHERE id = ?`,
		nowStr,
		entry.ID,
	); err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("stop active timer: %w", err)
	}
	endedCopy := now
	entry.EndedAt = &endedCopy

	taskRow := tx.QueryRowContext(
		ctx,
		`SELECT id, project_id, cycle_id, code, title, description,
		        status, priority, estimate_minutes, created_at, updated_at, completed_at
		 FROM tasks
		 WHERE id = ?`,
		entry.TaskID,
	)
	task, err := scanTask(taskRow)
	if err != nil {
		return domain.ActiveTimer{}, err
	}

	if err := tx.Commit(); err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("commit stop timer: %w", err)
	}

	return domain.ActiveTimer{
		Entry: entry,
		Task:  task,
	}, nil
}

func (s *Store) StopActiveTimerForTask(ctx context.Context, taskID int64, now time.Time) (*domain.TimeEntry, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	nowStr := formatTime(now)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin stop task timer tx: %w", err)
	}
	defer tx.Rollback()

	entryRow := tx.QueryRowContext(
		ctx,
		`SELECT id, task_id, started_at, ended_at, note
		 FROM time_entries
		 WHERE task_id = ? AND ended_at IS NULL
		 LIMIT 1`,
		taskID,
	)
	entry, err := scanTimeEntry(entryRow)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE time_entries SET ended_at = ? WHERE id = ?`,
		nowStr,
		entry.ID,
	); err != nil {
		return nil, fmt.Errorf("stop task timer: %w", err)
	}
	endedCopy := now
	entry.EndedAt = &endedCopy

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit stop task timer: %w", err)
	}
	return &entry, nil
}

func (s *Store) GetActiveTimer(ctx context.Context) (domain.ActiveTimer, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT e.id, e.task_id, e.started_at, e.ended_at, e.note,
		        t.id, t.project_id, t.cycle_id, t.code, t.title, t.description,
		        t.status, t.priority, t.estimate_minutes, t.created_at, t.updated_at, t.completed_at
		 FROM time_entries e
		 JOIN tasks t ON t.id = e.task_id
		 WHERE e.ended_at IS NULL
		 LIMIT 1`,
	)

	var (
		e            domain.TimeEntry
		startedStr   string
		endedStr     sql.NullString
		t            domain.Task
		cycleID      sql.NullInt64
		statusStr    string
		priorityInt  int
		createdStr   string
		updatedStr   string
		completedStr sql.NullString
	)

	err := row.Scan(
		&e.ID, &e.TaskID, &startedStr, &endedStr, &e.Note,
		&t.ID, &t.ProjectID, &cycleID, &t.Code, &t.Title, &t.Description,
		&statusStr, &priorityInt, &t.EstimateMinutes, &createdStr, &updatedStr, &completedStr,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ActiveTimer{}, domain.ErrNoActiveTimer
	}
	if err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("get active timer: %w", err)
	}

	e.StartedAt, err = parseTime(startedStr)
	if err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("parse active entry started_at: %w", err)
	}
	if endedStr.Valid {
		ended, err := parseTime(endedStr.String)
		if err != nil {
			return domain.ActiveTimer{}, fmt.Errorf("parse active entry ended_at: %w", err)
		}
		e.EndedAt = &ended
	}

	if err := populateTaskFields(&t, cycleID, statusStr, priorityInt, createdStr, updatedStr, completedStr); err != nil {
		return domain.ActiveTimer{}, err
	}

	return domain.ActiveTimer{
		Entry: e,
		Task:  t,
	}, nil
}

func (s *Store) ListTimeEntriesByTask(ctx context.Context, taskID int64) ([]domain.TimeEntry, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, task_id, started_at, ended_at, note
		 FROM time_entries
		 WHERE task_id = ?
		 ORDER BY started_at ASC, id ASC`,
		taskID,
	)
	if err != nil {
		return nil, fmt.Errorf("list time entries: %w", err)
	}
	defer rows.Close()

	var out []domain.TimeEntry
	for rows.Next() {
		entry, err := scanTimeEntry(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, entry)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate time entries: %w", err)
	}
	return out, nil
}

func (s *Store) TotalDurationByTask(ctx context.Context, taskID int64, now time.Time) (time.Duration, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}
	entries, err := s.ListTimeEntriesByTask(ctx, taskID)
	if err != nil {
		return 0, err
	}
	var total time.Duration
	for _, entry := range entries {
		total += entry.Duration(now)
	}
	return total, nil
}

func (s *Store) TotalDurationsByTask(ctx context.Context, now time.Time) (map[int64]time.Duration, error) {
	if now.IsZero() {
		now = time.Now().UTC()
	} else {
		now = now.UTC()
	}

	rows, err := s.db.QueryContext(
		ctx,
		`SELECT id, task_id, started_at, ended_at, note
		 FROM time_entries
		 ORDER BY id ASC`,
	)
	if err != nil {
		return nil, fmt.Errorf("query all time entries: %w", err)
	}
	defer rows.Close()

	totals := make(map[int64]time.Duration)
	for rows.Next() {
		entry, err := scanTimeEntry(rows)
		if err != nil {
			return nil, err
		}
		totals[entry.TaskID] += entry.Duration(now)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate all time entries: %w", err)
	}
	return totals, nil
}

// Helpers & scanners

type rowScanner interface {
	Scan(dest ...any) error
}

func scanProject(row rowScanner) (domain.Project, error) {
	var p domain.Project
	var createdStr string
	err := row.Scan(&p.ID, &p.Key, &p.Name, &createdStr)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Project{}, domain.ErrProjectNotFound
	}
	if err != nil {
		return domain.Project{}, fmt.Errorf("scan project: %w", err)
	}
	p.CreatedAt, err = parseTime(createdStr)
	if err != nil {
		return domain.Project{}, fmt.Errorf("parse project created_at: %w", err)
	}
	return p, nil
}

func scanCycle(row rowScanner) (domain.Cycle, error) {
	var c domain.Cycle
	var startStr, endStr, statusStr string
	err := row.Scan(&c.ID, &c.Name, &startStr, &endStr, &statusStr)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("scan cycle: %w", err)
	}
	c.StartDate, err = parseDate(startStr)
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("parse cycle start_date: %w", err)
	}
	c.EndDate, err = parseDate(endStr)
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("parse cycle end_date: %w", err)
	}
	c.Status = domain.CycleStatus(statusStr)
	return c, nil
}

func scanTask(row rowScanner) (domain.Task, error) {
	var (
		t            domain.Task
		cycleID      sql.NullInt64
		statusStr    string
		priorityInt  int
		createdStr   string
		updatedStr   string
		completedStr sql.NullString
	)
	err := row.Scan(
		&t.ID, &t.ProjectID, &cycleID, &t.Code, &t.Title, &t.Description,
		&statusStr, &priorityInt, &t.EstimateMinutes, &createdStr, &updatedStr, &completedStr,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("scan task: %w", err)
	}
	if err := populateTaskFields(&t, cycleID, statusStr, priorityInt, createdStr, updatedStr, completedStr); err != nil {
		return domain.Task{}, err
	}
	return t, nil
}

func populateTaskFields(
	t *domain.Task,
	cycleID sql.NullInt64,
	statusStr string,
	priorityInt int,
	createdStr string,
	updatedStr string,
	completedStr sql.NullString,
) error {
	if cycleID.Valid {
		id := cycleID.Int64
		t.CycleID = &id
	}
	t.Status = domain.TaskStatus(statusStr)
	t.Priority = domain.Priority(priorityInt)

	var err error
	t.CreatedAt, err = parseTime(createdStr)
	if err != nil {
		return fmt.Errorf("parse task created_at: %w", err)
	}
	t.UpdatedAt, err = parseTime(updatedStr)
	if err != nil {
		return fmt.Errorf("parse task updated_at: %w", err)
	}
	if completedStr.Valid {
		comp, err := parseTime(completedStr.String)
		if err != nil {
			return fmt.Errorf("parse task completed_at: %w", err)
		}
		t.CompletedAt = &comp
	}
	return nil
}

func scanTimeEntry(row rowScanner) (domain.TimeEntry, error) {
	var e domain.TimeEntry
	var startedStr string
	var endedStr sql.NullString
	err := row.Scan(&e.ID, &e.TaskID, &startedStr, &endedStr, &e.Note)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.TimeEntry{}, domain.ErrNoActiveTimer
	}
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("scan time entry: %w", err)
	}
	e.StartedAt, err = parseTime(startedStr)
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("parse time entry started_at: %w", err)
	}
	if endedStr.Valid {
		ended, err := parseTime(endedStr.String)
		if err != nil {
			return domain.TimeEntry{}, fmt.Errorf("parse time entry ended_at: %w", err)
		}
		e.EndedAt = &ended
	}
	return e, nil
}

func formatTime(t time.Time) string {
	return t.UTC().Format(time.RFC3339Nano)
}

func parseTime(s string) (time.Time, error) {
	t, err := time.Parse(time.RFC3339Nano, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func formatDate(t time.Time) string {
	return t.UTC().Format(time.DateOnly)
}

func parseDate(s string) (time.Time, error) {
	t, err := time.Parse(time.DateOnly, s)
	if err != nil {
		return time.Time{}, err
	}
	return t.UTC(), nil
}

func isUniqueViolation(err error) bool {
	return err != nil && strings.Contains(err.Error(), "UNIQUE constraint failed")
}
