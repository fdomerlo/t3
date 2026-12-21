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

	"github.com/fdomerlo/t3/internal/domain"
)

var (
	_ domain.ProjectRepository   = (*Store)(nil)
	_ domain.CycleRepository     = (*Store)(nil)
	_ domain.TaskRepository      = (*Store)(nil)
	_ domain.TimeEntryRepository = (*Store)(nil)
	_ domain.ReportRepository    = (*Store)(nil)
)

type Store struct {
	db                  *sql.DB
	migrationBackupPath string
}

// OpenOptions configures optional hooks when opening a SQLite store.
type OpenOptions struct {
	Now                  func() time.Time
	OnPreMigrationBackup func(backupPath string, pending []string)
}

func Open(ctx context.Context, dbPath string) (*Store, error) {
	return OpenWithOptions(ctx, dbPath, OpenOptions{})
}

func OpenWithOptions(ctx context.Context, dbPath string, opts OpenOptions) (*Store, error) {
	dbPath = strings.TrimSpace(dbPath)
	if dbPath == "" {
		return nil, fmt.Errorf("%w: database path cannot be empty", domain.ErrInvalidInput)
	}

	isMemory := isInMemoryDSN(dbPath)
	var (
		absPath     string
		hadExisting bool
	)
	if !isMemory {
		var err error
		absPath, err = filepath.Abs(dbPath)
		if err != nil {
			return nil, fmt.Errorf("resolve database path %q: %w", dbPath, err)
		}
		dir := filepath.Dir(absPath)
		if dir != "" && dir != "." {
			if err := os.MkdirAll(dir, 0o755); err != nil {
				return nil, fmt.Errorf("create database directory %q: %w", dir, err)
			}
		}
		if info, err := os.Stat(absPath); err == nil && !info.IsDir() && info.Size() > 0 {
			hadExisting = true
		}
	}

	dsn := appendDSNParam(dbPath, "_txlock", "immediate")
	dsn = appendDSNParam(dsn, "_pragma", "busy_timeout(5000)")
	db, err := sql.Open("sqlite", dsn)
	if err != nil {
		return nil, fmt.Errorf("open sqlite database: %w", err)
	}

	// Single connection prevents SQLITE_BUSY under pure-Go SQLite and keeps :memory: consistent.
	db.SetMaxOpenConns(1)
	db.SetMaxIdleConns(1)

	if err := retrySQLiteBusy(ctx, func() error {
		return db.PingContext(ctx)
	}); err != nil {
		_ = db.Close()
		return nil, fmt.Errorf("ping sqlite database: %w", err)
	}

	pragmas := []string{
		"PRAGMA foreign_keys = ON;",
		"PRAGMA busy_timeout = 5000;",
	}
	for _, pragma := range pragmas {
		if _, err := db.ExecContext(ctx, pragma); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("execute %q: %w", pragma, err)
		}
	}
	if !isMemory {
		const walPragma = "PRAGMA journal_mode = WAL;"
		if err := retrySQLiteBusy(ctx, func() error {
			_, err := db.ExecContext(ctx, walPragma)
			return err
		}); err != nil {
			_ = db.Close()
			return nil, fmt.Errorf("execute %q: %w", walPragma, err)
		}
	}

	var backupPath string
	if !isMemory && hadExisting {
		files, err := listMigrationFiles()
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		existsSchema, err := hasExistingSchema(ctx, db)
		if err != nil {
			_ = db.Close()
			return nil, err
		}
		if existsSchema {
			status, err := inspectMigrationsDB(ctx, db, files)
			if err != nil {
				_ = db.Close()
				return nil, err
			}
			if len(status.Pending) > 0 {
				now := time.Now().UTC()
				if opts.Now != nil {
					now = opts.Now().UTC()
				}
				backupPath, err = createPreMigrationBackup(ctx, db, absPath, now)
				if err != nil {
					_ = db.Close()
					return nil, err
				}
				if opts.OnPreMigrationBackup != nil {
					opts.OnPreMigrationBackup(backupPath, status.Pending)
				}
			}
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

	if err := backfillSyncIDs(ctx, db); err != nil {
		_ = db.Close()
		return nil, err
	}

	return &Store{db: db, migrationBackupPath: backupPath}, nil
}

// LastMigrationBackupPath returns the path of the automatic pre-migration backup
// created during Open, or empty if no backup was needed.
func (s *Store) LastMigrationBackupPath() string {
	if s == nil {
		return ""
	}
	return s.migrationBackupPath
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

// DataVersion returns SQLite's PRAGMA data_version counter for this connection,
// which increments whenever another connection commits changes to the database.
func (s *Store) DataVersion(ctx context.Context) (int64, error) {
	if s == nil || s.db == nil {
		return 0, nil
	}
	var ver int64
	if err := s.db.QueryRowContext(ctx, `PRAGMA data_version`).Scan(&ver); err != nil {
		return 0, fmt.Errorf("read sqlite data_version: %w", err)
	}
	return ver, nil
}

func retrySQLiteBusy(ctx context.Context, fn func() error) error {
	const (
		maxRetries = 40
		backoff    = 25 * time.Millisecond
	)
	var lastErr error
	for attempt := 0; attempt < maxRetries; attempt++ {
		err := fn()
		if err == nil {
			return nil
		}
		lastErr = err
		low := strings.ToLower(err.Error())
		if !strings.Contains(low, "database is locked") && !strings.Contains(err.Error(), "SQLITE_BUSY") {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(backoff):
		}
	}
	return lastErr
}

func appendDSNParam(dsn, key, val string) string {
	if dsn == ":memory:" {
		return "file::memory:?" + key + "=" + val
	}
	if _, q, ok := strings.Cut(dsn, "?"); ok {
		for _, part := range strings.Split(q, "&") {
			if strings.HasPrefix(part, key+"=") {
				return dsn
			}
		}
		if q == "" {
			return dsn + key + "=" + val
		}
		return dsn + "&" + key + "=" + val
	}
	return dsn + "?" + key + "=" + val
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
		`INSERT INTO projects (key, name, created_at) VALUES (?, ?, ?) ON CONFLICT(key) DO NOTHING`,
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

func (s *Store) UpdateProject(ctx context.Context, project domain.Project) (domain.Project, error) {
	if project.ID <= 0 {
		return domain.Project{}, domain.ErrProjectNotFound
	}
	project.Name = strings.TrimSpace(project.Name)
	if project.Name == "" {
		return domain.Project{}, fmt.Errorf("%w: project name is required", domain.ErrInvalidInput)
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE projects SET name = ? WHERE id = ?`,
		project.Name,
		project.ID,
	)
	if err != nil {
		return domain.Project{}, fmt.Errorf("update project: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.Project{}, fmt.Errorf("read updated project rows: %w", err)
	}
	if affected == 0 {
		return domain.Project{}, domain.ErrProjectNotFound
	}
	return s.GetProjectByID(ctx, project.ID)
}

func (s *Store) DeleteProject(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrProjectNotFound
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete project tx: %w", err)
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(ctx, `SELECT id, key, name, created_at FROM projects WHERE id = ?`, id)
	proj, err := scanProject(row)
	if err != nil {
		return err
	}
	if proj.Key == domain.DefaultProjectKey {
		return fmt.Errorf("%w: cannot delete default project %s", domain.ErrInvalidInput, domain.DefaultProjectKey)
	}

	var taskCount int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE project_id = ?`, id).Scan(&taskCount); err != nil {
		return fmt.Errorf("check project tasks: %w", err)
	}
	if taskCount > 0 {
		return fmt.Errorf("%w: cannot delete project %s because it still has %d task(s)", domain.ErrInvalidInput, proj.Key, taskCount)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM projects WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete project: %w", err)
	}
	if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
		EntityType: domain.SyncEntityProject,
		SyncID:     proj.Key,
		DeletedAt:  time.Now().UTC(),
	}); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete project: %w", err)
	}
	return nil
}

// CycleRepository

func (s *Store) CreateCycle(ctx context.Context, cycle domain.Cycle) (domain.Cycle, error) {
	cycle.SyncID = strings.TrimSpace(cycle.SyncID)
	if cycle.SyncID == "" {
		cycle.SyncID = domain.NewSyncID()
	}
	cycle.Name = strings.TrimSpace(cycle.Name)
	if cycle.Status == "" {
		cycle.Status = domain.CycleStatusUpcoming
	}
	if err := cycle.Validate(); err != nil {
		return domain.Cycle{}, err
	}

	res, err := s.db.ExecContext(
		ctx,
		`INSERT INTO cycles (sync_id, name, start_date, end_date, status) VALUES (?, ?, ?, ?, ?)`,
		cycle.SyncID,
		cycle.Name,
		formatDate(domain.DateOnly(cycle.StartDate)),
		formatDate(domain.DateOnly(cycle.EndDate)),
		string(cycle.Status),
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Cycle{}, domain.ErrActiveCycleExists
		}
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
	row := s.db.QueryRowContext(ctx, `SELECT `+cycleSelectCols+` FROM cycles WHERE id = ?`, id)
	return scanCycle(row)
}

func (s *Store) GetActiveCycle(ctx context.Context) (domain.Cycle, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+cycleSelectCols+` FROM cycles WHERE status = ? LIMIT 1`,
		string(domain.CycleStatusActive),
	)
	return scanCycle(row)
}

func (s *Store) ListCycles(ctx context.Context) ([]domain.Cycle, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT `+cycleSelectCols+` FROM cycles ORDER BY start_date ASC, id ASC`)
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

func (s *Store) UpdateCycleStatus(ctx context.Context, id int64, status domain.CycleStatus) (domain.Cycle, error) {
	if !status.Valid() {
		return domain.Cycle{}, fmt.Errorf("%w: invalid cycle status %q", domain.ErrInvalidInput, status)
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE cycles SET status = ? WHERE id = ?`,
		string(status),
		id,
	)
	if err != nil {
		if isUniqueViolation(err) {
			return domain.Cycle{}, domain.ErrActiveCycleExists
		}
		return domain.Cycle{}, fmt.Errorf("update cycle status: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("read updated cycle rows: %w", err)
	}
	if affected == 0 {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	return s.GetCycleByID(ctx, id)
}

func (s *Store) CloseCycle(
	ctx context.Context,
	id int64,
	nextCycleID *int64,
	updatedAt time.Time,
) (domain.CloseCycleOutcome, error) {
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.CloseCycleOutcome{}, fmt.Errorf("begin close cycle tx: %w", err)
	}
	defer tx.Rollback()

	cycleRow := tx.QueryRowContext(
		ctx,
		`SELECT `+cycleSelectCols+` FROM cycles WHERE id = ?`,
		id,
	)
	cycle, err := scanCycle(cycleRow)
	if err != nil {
		return domain.CloseCycleOutcome{}, err
	}

	if nextCycleID != nil {
		if *nextCycleID == id {
			return domain.CloseCycleOutcome{}, fmt.Errorf("%w: next cycle cannot be the same as the cycle being closed", domain.ErrInvalidInput)
		}
		nextRow := tx.QueryRowContext(
			ctx,
			`SELECT `+cycleSelectCols+` FROM cycles WHERE id = ?`,
			*nextCycleID,
		)
		nextCycle, err := scanCycle(nextRow)
		if err != nil {
			return domain.CloseCycleOutcome{}, err
		}
		if nextCycle.Status == domain.CycleStatusClosed {
			return domain.CloseCycleOutcome{}, fmt.Errorf("%w: cannot migrate tasks into a closed cycle", domain.ErrInvalidInput)
		}
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE cycles SET status = ? WHERE id = ?`,
		string(domain.CycleStatusClosed),
		id,
	); err != nil {
		return domain.CloseCycleOutcome{}, fmt.Errorf("close cycle: %w", err)
	}
	cycle.Status = domain.CycleStatusClosed

	var migrated int64
	if nextCycleID != nil {
		res, err := tx.ExecContext(
			ctx,
			`UPDATE tasks
			 SET cycle_id = ?, updated_at = ?
			 WHERE cycle_id = ? AND status IN (?, ?, ?)`,
			*nextCycleID,
			formatTime(updatedAt),
			id,
			string(domain.StatusBacklog),
			string(domain.StatusTodo),
			string(domain.StatusInProgress),
		)
		if err != nil {
			return domain.CloseCycleOutcome{}, fmt.Errorf("migrate pending tasks on cycle close: %w", err)
		}
		migrated, err = res.RowsAffected()
		if err != nil {
			return domain.CloseCycleOutcome{}, fmt.Errorf("read migrated tasks count: %w", err)
		}
	}

	if err := tx.Commit(); err != nil {
		return domain.CloseCycleOutcome{}, fmt.Errorf("commit close cycle: %w", err)
	}

	return domain.CloseCycleOutcome{
		Cycle:         cycle,
		MigratedTasks: migrated,
	}, nil
}

func (s *Store) UpdateCycle(ctx context.Context, cycle domain.Cycle) (domain.Cycle, error) {
	if cycle.ID <= 0 {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	cycle.Name = strings.TrimSpace(cycle.Name)
	if cycle.Status == "" {
		existing, err := s.GetCycleByID(ctx, cycle.ID)
		if err != nil {
			return domain.Cycle{}, err
		}
		cycle.Status = existing.Status
	}
	if err := cycle.Validate(); err != nil {
		return domain.Cycle{}, err
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE cycles SET name = ?, start_date = ?, end_date = ? WHERE id = ?`,
		cycle.Name,
		formatDate(domain.DateOnly(cycle.StartDate)),
		formatDate(domain.DateOnly(cycle.EndDate)),
		cycle.ID,
	)
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("update cycle: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.Cycle{}, fmt.Errorf("read updated cycle rows: %w", err)
	}
	if affected == 0 {
		return domain.Cycle{}, domain.ErrCycleNotFound
	}
	return s.GetCycleByID(ctx, cycle.ID)
}

func (s *Store) DeleteCycle(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrCycleNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete cycle tx: %w", err)
	}
	defer tx.Rollback()

	var syncID string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(sync_id, '') FROM cycles WHERE id = ?`, id).Scan(&syncID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrCycleNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup cycle for delete: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM cycles WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete cycle: %w", err)
	}
	if strings.TrimSpace(syncID) != "" {
		if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
			EntityType: domain.SyncEntityCycle,
			SyncID:     syncID,
			DeletedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete cycle: %w", err)
	}
	return nil
}

// TaskRepository

func (s *Store) CreateTask(ctx context.Context, task domain.Task) (domain.Task, error) {
	task.SyncID = strings.TrimSpace(task.SyncID)
	if task.SyncID == "" {
		task.SyncID = domain.NewSyncID()
	}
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
		nextCode, err := nextTaskCodeTx(ctx, tx, task.ProjectID, projectKey)
		if err != nil {
			return domain.Task{}, err
		}
		task.Code = nextCode
	}

	var cycleVal any
	if task.CycleID != nil {
		cycleVal = *task.CycleID
	}
	var completedVal any
	if task.CompletedAt != nil {
		completedVal = formatTime(*task.CompletedAt)
	}
	var dueVal any
	if task.DueDate != nil {
		dueVal = formatDate(domain.DateOnly(*task.DueDate))
	}

	res, err := tx.ExecContext(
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
		`SELECT `+taskSelectCols+`
		 FROM tasks
		 WHERE id = ?`,
		id,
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

func (s *Store) GetTaskByCode(ctx context.Context, code string) (domain.Task, error) {
	norm := strings.ToUpper(strings.TrimSpace(code))
	if norm == "" {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+taskSelectCols+`
		 FROM tasks
		 WHERE code = ?`,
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

func (s *Store) ListTasks(ctx context.Context, filter domain.TaskFilter) ([]domain.Task, error) {
	query := `
		SELECT t.id, COALESCE(t.sync_id, ''), t.project_id, t.cycle_id, t.code, t.title, t.description,
		       t.status, t.priority, t.estimate_minutes, t.due_date, t.recurrence, t.created_at, t.updated_at, t.completed_at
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
	} else if filter.OnlyNoCycle {
		query += ` AND t.cycle_id IS NULL`
	}
	if filter.DueFrom != nil {
		query += ` AND t.due_date IS NOT NULL AND t.due_date >= ?`
		args = append(args, formatDate(domain.DateOnly(*filter.DueFrom)))
	}
	if filter.DueTo != nil {
		query += ` AND t.due_date IS NOT NULL AND t.due_date <= ?`
		args = append(args, formatDate(domain.DateOnly(*filter.DueTo)))
	}
	if filter.OnlyOpen {
		query += ` AND t.status NOT IN (?, ?)`
		args = append(args, string(domain.StatusDone), string(domain.StatusCanceled))
	}
	if label := domain.NormalizeLabel(filter.Label); label != "" {
		query += ` AND EXISTS (
			SELECT 1 FROM task_labels tl
			JOIN labels l ON l.id = tl.label_id
			WHERE tl.task_id = t.id AND l.name = ?
		)`
		args = append(args, label)
	}
	query += ` ORDER BY
		CASE t.status
			WHEN 'in_progress' THEN 0
			WHEN 'todo' THEN 1
			WHEN 'backlog' THEN 2
			WHEN 'done' THEN 3
			WHEN 'canceled' THEN 4
			ELSE 5
		END ASC,
		t.priority DESC,
		CASE WHEN t.due_date IS NULL THEN 1 ELSE 0 END ASC,
		t.due_date ASC,
		t.id ASC`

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
	if err := s.attachTaskLabelsForList(ctx, out); err != nil {
		return nil, err
	}
	if err := s.attachTaskChecklistsForList(ctx, out); err != nil {
		return nil, err
	}
	return out, nil
}

func (s *Store) UpdateTask(ctx context.Context, task domain.Task) (domain.Task, error) {
	task.Title = strings.TrimSpace(task.Title)
	task.Description = strings.TrimSpace(task.Description)
	if task.ID <= 0 {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	if task.Title == "" {
		return domain.Task{}, fmt.Errorf("%w: task title is required", domain.ErrInvalidInput)
	}
	if task.EstimateMinutes < 0 {
		return domain.Task{}, fmt.Errorf("%w: estimate_minutes cannot be negative", domain.ErrInvalidInput)
	}

	updatedAt := task.UpdatedAt
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin update task tx: %w", err)
	}
	defer tx.Rollback()

	var taskExists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, task.ID).Scan(&taskExists); err != nil {
		return domain.Task{}, fmt.Errorf("check task exists: %w", err)
	}
	if taskExists == 0 {
		return domain.Task{}, domain.ErrTaskNotFound
	}

	var cycleVal any
	if task.CycleID != nil {
		var cycleExists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cycles WHERE id = ?`, *task.CycleID).Scan(&cycleExists); err != nil {
			return domain.Task{}, fmt.Errorf("check cycle exists: %w", err)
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

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks
		 SET title = ?, description = ?, estimate_minutes = ?, cycle_id = ?, due_date = ?, recurrence = ?, updated_at = ?
		 WHERE id = ?`,
		task.Title,
		task.Description,
		task.EstimateMinutes,
		cycleVal,
		dueVal,
		task.Recurrence,
		formatTime(updatedAt),
		task.ID,
	); err != nil {
		return domain.Task{}, fmt.Errorf("update task: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit update task: %w", err)
	}
	return s.GetTaskByID(ctx, task.ID)
}

func (s *Store) AssignTaskToCycle(
	ctx context.Context,
	taskID int64,
	cycleID *int64,
	updatedAt time.Time,
) (domain.Task, error) {
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin assign task to cycle tx: %w", err)
	}
	defer tx.Rollback()

	var taskExists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, taskID).Scan(&taskExists); err != nil {
		return domain.Task{}, fmt.Errorf("check task exists: %w", err)
	}
	if taskExists == 0 {
		return domain.Task{}, domain.ErrTaskNotFound
	}

	var cycleVal any
	if cycleID != nil {
		var cycleExists int
		if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM cycles WHERE id = ?`, *cycleID).Scan(&cycleExists); err != nil {
			return domain.Task{}, fmt.Errorf("check cycle exists: %w", err)
		}
		if cycleExists == 0 {
			return domain.Task{}, domain.ErrCycleNotFound
		}
		cycleVal = *cycleID
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET cycle_id = ?, updated_at = ? WHERE id = ?`,
		cycleVal,
		formatTime(updatedAt),
		taskID,
	); err != nil {
		return domain.Task{}, fmt.Errorf("assign task to cycle: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit assign task to cycle: %w", err)
	}
	return s.GetTaskByID(ctx, taskID)
}

func (s *Store) AssignTaskToProject(
	ctx context.Context,
	taskID int64,
	projectID int64,
	updatedAt time.Time,
) (domain.Task, error) {
	if updatedAt.IsZero() {
		updatedAt = time.Now().UTC()
	} else {
		updatedAt = updatedAt.UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.Task{}, fmt.Errorf("begin assign task to project tx: %w", err)
	}
	defer tx.Rollback()

	var currentProjectID int64
	err = tx.QueryRowContext(ctx, `SELECT project_id FROM tasks WHERE id = ?`, taskID).Scan(&currentProjectID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("lookup task project: %w", err)
	}

	var targetKey string
	err = tx.QueryRowContext(ctx, `SELECT key FROM projects WHERE id = ?`, projectID).Scan(&targetKey)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, domain.ErrProjectNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("lookup target project: %w", err)
	}

	if currentProjectID == projectID {
		_ = tx.Rollback()
		return s.GetTaskByID(ctx, taskID)
	}

	newCode, err := nextTaskCodeTx(ctx, tx, projectID, targetKey)
	if err != nil {
		return domain.Task{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE tasks SET project_id = ?, code = ?, updated_at = ? WHERE id = ?`,
		projectID,
		newCode,
		formatTime(updatedAt),
		taskID,
	); err != nil {
		return domain.Task{}, fmt.Errorf("assign task to project: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return domain.Task{}, fmt.Errorf("commit assign task to project: %w", err)
	}
	return s.GetTaskByID(ctx, taskID)
}

func nextTaskCodeTx(ctx context.Context, tx *sql.Tx, projectID int64, projectKey string) (string, error) {
	prefix := projectKey + "-"
	var maxNum int64
	err := tx.QueryRowContext(
		ctx,
		`SELECT COALESCE(MAX(CAST(SUBSTR(code, ?) AS INTEGER)), 0)
		 FROM tasks
		 WHERE SUBSTR(code, 1, ?) = ?`,
		len(prefix)+1,
		len(prefix),
		prefix,
	).Scan(&maxNum)
	if err != nil {
		return "", fmt.Errorf("compute next task code: %w", err)
	}
	return fmt.Sprintf("%s%d", prefix, maxNum+1), nil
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

func (s *Store) DeleteTask(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrTaskNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete task tx: %w", err)
	}
	defer tx.Rollback()

	var syncID string
	err = tx.QueryRowContext(ctx, `SELECT COALESCE(sync_id, '') FROM tasks WHERE id = ?`, id).Scan(&syncID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrTaskNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup task for delete: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM tasks WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete task: %w", err)
	}
	if strings.TrimSpace(syncID) != "" {
		if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
			EntityType: domain.SyncEntityTask,
			SyncID:     syncID,
			DeletedAt:  time.Now().UTC(),
		}); err != nil {
			return err
		}
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete task: %w", err)
	}
	return nil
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
		`SELECT `+taskSelectCols+`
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
		`SELECT `+timeEntrySelectCols+`
		 FROM time_entries
		 WHERE ended_at IS NULL
		 LIMIT 1`,
	)
	prevEntry, err := scanTimeEntry(prevRow)
	if err != nil && !errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.StartTimerOutcome{}, err
	}
	if err == nil {
		prevEnd := now
		if prevEnd.Before(prevEntry.StartedAt) {
			prevEnd = prevEntry.StartedAt
		}
		endedCopy := prevEnd
		prevEntry.EndedAt = &endedCopy
		prevPtr = &prevEntry
		if _, err := tx.ExecContext(
			ctx,
			`UPDATE time_entries SET ended_at = ? WHERE id = ?`,
			formatTime(prevEnd),
			prevEntry.ID,
		); err != nil {
			return domain.StartTimerOutcome{}, fmt.Errorf("close active timer: %w", err)
		}
	}

	entrySyncID := domain.NewSyncID()
	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO time_entries (sync_id, device_id, task_id, started_at, ended_at, note) VALUES (?, '', ?, ?, NULL, ?)`,
		entrySyncID,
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
			SyncID:    entrySyncID,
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("begin stop timer tx: %w", err)
	}
	defer tx.Rollback()

	entryRow := tx.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
		 FROM time_entries
		 WHERE ended_at IS NULL
		 LIMIT 1`,
	)
	entry, err := scanTimeEntry(entryRow)
	if err != nil {
		return domain.ActiveTimer{}, err
	}

	endAt := now
	if endAt.Before(entry.StartedAt) {
		endAt = entry.StartedAt
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE time_entries SET ended_at = ? WHERE id = ?`,
		formatTime(endAt),
		entry.ID,
	); err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("stop active timer: %w", err)
	}
	endedCopy := endAt
	entry.EndedAt = &endedCopy

	taskRow := tx.QueryRowContext(
		ctx,
		`SELECT `+taskSelectCols+`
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

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, fmt.Errorf("begin stop task timer tx: %w", err)
	}
	defer tx.Rollback()

	entryRow := tx.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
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

	endAt := now
	if endAt.Before(entry.StartedAt) {
		endAt = entry.StartedAt
	}
	if _, err := tx.ExecContext(
		ctx,
		`UPDATE time_entries SET ended_at = ? WHERE id = ?`,
		formatTime(endAt),
		entry.ID,
	); err != nil {
		return nil, fmt.Errorf("stop task timer: %w", err)
	}
	endedCopy := endAt
	entry.EndedAt = &endedCopy

	if err := tx.Commit(); err != nil {
		return nil, fmt.Errorf("commit stop task timer: %w", err)
	}
	return &entry, nil
}

func (s *Store) GetActiveTimer(ctx context.Context) (domain.ActiveTimer, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT e.id, COALESCE(e.sync_id, ''), e.device_id, e.task_id, e.started_at, e.ended_at, e.note,
		        t.id, COALESCE(t.sync_id, ''), t.project_id, t.cycle_id, t.code, t.title, t.description,
		        t.status, t.priority, t.estimate_minutes, t.due_date, t.recurrence, t.created_at, t.updated_at, t.completed_at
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
		dueStr       sql.NullString
		createdStr   string
		updatedStr   string
		completedStr sql.NullString
	)

	err := row.Scan(
		&e.ID, &e.SyncID, &e.DeviceID, &e.TaskID, &startedStr, &endedStr, &e.Note,
		&t.ID, &t.SyncID, &t.ProjectID, &cycleID, &t.Code, &t.Title, &t.Description,
		&statusStr, &priorityInt, &t.EstimateMinutes, &dueStr, &t.Recurrence, &createdStr, &updatedStr, &completedStr,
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

	if err := populateTaskFields(&t, cycleID, statusStr, priorityInt, dueStr, createdStr, updatedStr, completedStr); err != nil {
		return domain.ActiveTimer{}, err
	}

	return domain.ActiveTimer{
		Entry: e,
		Task:  t,
	}, nil
}

func (s *Store) GetTimeEntryByID(ctx context.Context, id int64) (domain.TimeEntry, error) {
	if id <= 0 {
		return domain.TimeEntry{}, domain.ErrTimeEntryNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
		 FROM time_entries
		 WHERE id = ?`,
		id,
	)
	entry, err := scanTimeEntry(row)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.TimeEntry{}, domain.ErrTimeEntryNotFound
	}
	return entry, err
}

func (s *Store) CreateManualTimeEntry(ctx context.Context, entry domain.TimeEntry) (domain.TimeEntry, error) {
	if entry.EndedAt == nil || entry.EndedAt.IsZero() {
		return domain.TimeEntry{}, fmt.Errorf("%w: manual time entry requires ended_at", domain.ErrInvalidInput)
	}
	entry.SyncID = strings.TrimSpace(entry.SyncID)
	if entry.SyncID == "" {
		entry.SyncID = domain.NewSyncID()
	}
	entry.DeviceID = strings.TrimSpace(entry.DeviceID)
	entry.StartedAt = entry.StartedAt.UTC()
	endedUTC := entry.EndedAt.UTC()
	entry.EndedAt = &endedUTC
	entry.Note = strings.TrimSpace(entry.Note)

	if err := entry.Validate(); err != nil {
		return domain.TimeEntry{}, err
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("begin create manual time entry tx: %w", err)
	}
	defer tx.Rollback()

	var taskExists int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, entry.TaskID).Scan(&taskExists); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("check task exists: %w", err)
	}
	if taskExists == 0 {
		return domain.TimeEntry{}, domain.ErrTaskNotFound
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO time_entries (sync_id, device_id, task_id, started_at, ended_at, note) VALUES (?, ?, ?, ?, ?, ?)`,
		entry.SyncID,
		entry.DeviceID,
		entry.TaskID,
		formatTime(entry.StartedAt),
		formatTime(*entry.EndedAt),
		entry.Note,
	)
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("insert manual time entry: %w", err)
	}

	id, err := res.LastInsertId()
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("read manual time entry id: %w", err)
	}
	entry.ID = id

	if err := tx.Commit(); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("commit manual time entry: %w", err)
	}
	return entry, nil
}

func (s *Store) UpdateTimeEntry(ctx context.Context, entry domain.TimeEntry) (domain.TimeEntry, error) {
	if entry.ID <= 0 {
		return domain.TimeEntry{}, domain.ErrTimeEntryNotFound
	}
	if entry.EndedAt == nil || entry.EndedAt.IsZero() {
		return domain.TimeEntry{}, fmt.Errorf("%w: ended_at is required when updating a time entry", domain.ErrInvalidInput)
	}
	entry.StartedAt = entry.StartedAt.UTC()
	endedUTC := entry.EndedAt.UTC()
	entry.EndedAt = &endedUTC
	entry.Note = strings.TrimSpace(entry.Note)

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.TimeEntry{}, fmt.Errorf("begin update time entry tx: %w", err)
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
		 FROM time_entries
		 WHERE id = ?`,
		entry.ID,
	)
	existing, err := scanTimeEntry(row)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.TimeEntry{}, domain.ErrTimeEntryNotFound
	}
	if err != nil {
		return domain.TimeEntry{}, err
	}
	if existing.EndedAt == nil {
		return domain.TimeEntry{}, fmt.Errorf("%w: cannot modify active time entry; stop the timer first", domain.ErrInvalidInput)
	}
	if err := existing.Validate(); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("%w: existing time entry has invalid timestamps", err)
	}

	entry.TaskID = existing.TaskID
	entry.SyncID = existing.SyncID
	entry.DeviceID = existing.DeviceID
	if err := entry.Validate(); err != nil {
		return domain.TimeEntry{}, err
	}

	if _, err := tx.ExecContext(
		ctx,
		`UPDATE time_entries SET started_at = ?, ended_at = ?, note = ? WHERE id = ?`,
		formatTime(entry.StartedAt),
		formatTime(*entry.EndedAt),
		entry.Note,
		entry.ID,
	); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("update time entry: %w", err)
	}

	if err := tx.Commit(); err != nil {
		return domain.TimeEntry{}, fmt.Errorf("commit update time entry: %w", err)
	}
	return entry, nil
}

func (s *Store) DeleteTimeEntry(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrTimeEntryNotFound
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete time entry tx: %w", err)
	}
	defer tx.Rollback()

	row := tx.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
		 FROM time_entries
		 WHERE id = ?`,
		id,
	)
	existing, err := scanTimeEntry(row)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.ErrTimeEntryNotFound
	}
	if err != nil {
		return err
	}
	if existing.EndedAt == nil {
		return fmt.Errorf("%w: cannot delete active time entry; stop the timer first", domain.ErrInvalidInput)
	}
	if err := existing.Validate(); err != nil {
		return fmt.Errorf("%w: existing time entry has invalid timestamps", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM time_entries WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete time entry: %w", err)
	}
	if strings.TrimSpace(existing.SyncID) != "" {
		if err := recordTombstoneTx(ctx, tx, domain.Tombstone{
			EntityType: domain.SyncEntityTimeEntry,
			SyncID:     existing.SyncID,
			DeletedAt:  time.Now().UTC(),
			DeviceID:   existing.DeviceID,
		}); err != nil {
			return err
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete time entry: %w", err)
	}
	return nil
}

func (s *Store) ListTimeEntriesByTask(ctx context.Context, taskID int64) ([]domain.TimeEntry, error) {
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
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
		`SELECT `+timeEntrySelectCols+`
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

// ReportRepository

func (s *Store) ListTimeEntriesInRange(ctx context.Context, filter domain.ReportFilter) ([]domain.ReportTimeRow, error) {
	query := `
		SELECT e.id, COALESCE(e.sync_id, ''), e.device_id, e.task_id, e.started_at, e.ended_at, e.note,
		       t.id, COALESCE(t.sync_id, ''), t.project_id, t.cycle_id, t.code, t.title, t.description,
		       t.status, t.priority, t.estimate_minutes, t.due_date, t.recurrence, t.created_at, t.updated_at, t.completed_at,
		       p.key, p.name
		FROM time_entries e
		JOIN tasks t ON t.id = e.task_id
		JOIN projects p ON p.id = t.project_id
		WHERE 1 = 1`
	var args []any

	if key := domain.NormalizeProjectKey(filter.ProjectKey); key != "" {
		query += ` AND p.key = ?`
		args = append(args, key)
	}
	if filter.CycleID != nil {
		query += ` AND t.cycle_id = ?`
		args = append(args, *filter.CycleID)
	}
	query += ` ORDER BY e.started_at ASC, e.id ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query report time entries: %w", err)
	}
	defer rows.Close()

	hasFrom := !filter.From.IsZero()
	hasTo := !filter.To.IsZero()
	fromUTC := filter.From.UTC()
	toUTC := filter.To.UTC()

	var out []domain.ReportTimeRow
	for rows.Next() {
		var (
			e            domain.TimeEntry
			startedStr   string
			endedStr     sql.NullString
			t            domain.Task
			cycleID      sql.NullInt64
			statusStr    string
			priorityInt  int
			dueStr       sql.NullString
			createdStr   string
			updatedStr   string
			completedStr sql.NullString
			projKey      string
			projName     string
		)
		if err := rows.Scan(
			&e.ID, &e.SyncID, &e.DeviceID, &e.TaskID, &startedStr, &endedStr, &e.Note,
			&t.ID, &t.SyncID, &t.ProjectID, &cycleID, &t.Code, &t.Title, &t.Description,
			&statusStr, &priorityInt, &t.EstimateMinutes, &dueStr, &t.Recurrence, &createdStr, &updatedStr, &completedStr,
			&projKey, &projName,
		); err != nil {
			return nil, fmt.Errorf("scan report time entry: %w", err)
		}
		e.StartedAt, err = parseTime(startedStr)
		if err != nil {
			return nil, fmt.Errorf("parse report entry started_at: %w", err)
		}
		if endedStr.Valid {
			ended, err := parseTime(endedStr.String)
			if err != nil {
				return nil, fmt.Errorf("parse report entry ended_at: %w", err)
			}
			e.EndedAt = &ended
		}
		if err := populateTaskFields(&t, cycleID, statusStr, priorityInt, dueStr, createdStr, updatedStr, completedStr); err != nil {
			return nil, err
		}

		// Exact UTC time.Time overlap check avoids RFC3339Nano string ordering pitfalls.
		if hasTo && !e.StartedAt.Before(toUTC) {
			continue
		}
		if hasFrom && e.EndedAt != nil && !e.EndedAt.After(fromUTC) {
			continue
		}

		out = append(out, domain.ReportTimeRow{
			Entry:       e,
			Task:        t,
			ProjectKey:  projKey,
			ProjectName: projName,
		})
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate report time entries: %w", err)
	}
	return out, nil
}

func (s *Store) ListCompletedTasksInRange(ctx context.Context, filter domain.ReportFilter) ([]domain.Task, error) {
	query := `
		SELECT t.id, COALESCE(t.sync_id, ''), t.project_id, t.cycle_id, t.code, t.title, t.description,
		       t.status, t.priority, t.estimate_minutes, t.due_date, t.recurrence, t.created_at, t.updated_at, t.completed_at
		FROM tasks t
		JOIN projects p ON p.id = t.project_id
		WHERE t.status = ? AND t.completed_at IS NOT NULL`
	args := []any{string(domain.StatusDone)}

	if key := domain.NormalizeProjectKey(filter.ProjectKey); key != "" {
		query += ` AND p.key = ?`
		args = append(args, key)
	}
	if filter.CycleID != nil {
		query += ` AND t.cycle_id = ?`
		args = append(args, *filter.CycleID)
	}
	query += ` ORDER BY t.completed_at ASC, t.id ASC`

	rows, err := s.db.QueryContext(ctx, query, args...)
	if err != nil {
		return nil, fmt.Errorf("query completed tasks in range: %w", err)
	}
	defer rows.Close()

	hasFrom := !filter.From.IsZero()
	hasTo := !filter.To.IsZero()
	fromUTC := filter.From.UTC()
	toUTC := filter.To.UTC()

	var out []domain.Task
	for rows.Next() {
		task, err := scanTask(rows)
		if err != nil {
			return nil, err
		}
		if task.CompletedAt == nil {
			continue
		}
		comp := task.CompletedAt.UTC()
		if hasFrom && comp.Before(fromUTC) {
			continue
		}
		if hasTo && !comp.Before(toUTC) {
			continue
		}
		out = append(out, task)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate completed tasks in range: %w", err)
	}
	return out, nil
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
	err := row.Scan(&c.ID, &c.SyncID, &c.Name, &startStr, &endStr, &statusStr)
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
		dueStr       sql.NullString
		createdStr   string
		updatedStr   string
		completedStr sql.NullString
	)
	err := row.Scan(
		&t.ID, &t.SyncID, &t.ProjectID, &cycleID, &t.Code, &t.Title, &t.Description,
		&statusStr, &priorityInt, &t.EstimateMinutes, &dueStr, &t.Recurrence, &createdStr, &updatedStr, &completedStr,
	)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.Task{}, domain.ErrTaskNotFound
	}
	if err != nil {
		return domain.Task{}, fmt.Errorf("scan task: %w", err)
	}
	if err := populateTaskFields(&t, cycleID, statusStr, priorityInt, dueStr, createdStr, updatedStr, completedStr); err != nil {
		return domain.Task{}, err
	}
	return t, nil
}

func populateTaskFields(
	t *domain.Task,
	cycleID sql.NullInt64,
	statusStr string,
	priorityInt int,
	dueStr sql.NullString,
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
	if dueStr.Valid {
		due, err := parseDate(dueStr.String)
		if err != nil {
			return fmt.Errorf("parse task due_date: %w", err)
		}
		t.DueDate = &due
	}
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
	err := row.Scan(&e.ID, &e.SyncID, &e.DeviceID, &e.TaskID, &startedStr, &endedStr, &e.Note)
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

const sqliteTimeLayout = "2006-01-02T15:04:05.000000000Z"

func formatTime(t time.Time) string {
	return t.UTC().Format(sqliteTimeLayout)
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

// GetLatestTimeEntry returns the most recent time entry (active or finished).
func (s *Store) GetLatestTimeEntry(ctx context.Context) (domain.TimeEntry, error) {
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+timeEntrySelectCols+`
		 FROM time_entries
		 ORDER BY julianday(COALESCE(ended_at, started_at)) DESC, COALESCE(ended_at, started_at) DESC, id DESC
		 LIMIT 1`,
	)
	entry, err := scanTimeEntry(row)
	if errors.Is(err, domain.ErrNoActiveTimer) {
		return domain.TimeEntry{}, domain.ErrNoPreviousTimer
	}
	return entry, err
}

// TrimActiveTimer closes the active entry at endAt instead of "now".
func (s *Store) TrimActiveTimer(ctx context.Context, endAt time.Time) (domain.ActiveTimer, error) {
	active, err := s.GetActiveTimer(ctx)
	if err != nil {
		return domain.ActiveTimer{}, err
	}
	if endAt.IsZero() {
		endAt = time.Now().UTC()
	} else {
		endAt = endAt.UTC()
	}
	started := active.Entry.StartedAt.UTC()
	if endAt.Before(started) {
		endAt = started
	}

	res, err := s.db.ExecContext(
		ctx,
		`UPDATE time_entries SET ended_at = ? WHERE id = ? AND ended_at IS NULL`,
		formatTime(endAt),
		active.Entry.ID,
	)
	if err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("trim active timer: %w", err)
	}
	affected, err := res.RowsAffected()
	if err != nil {
		return domain.ActiveTimer{}, fmt.Errorf("read trimmed timer rows: %w", err)
	}
	if affected == 0 {
		return domain.ActiveTimer{}, domain.ErrNoActiveTimer
	}
	endedCopy := endAt
	active.Entry.EndedAt = &endedCopy
	return active, nil
}
