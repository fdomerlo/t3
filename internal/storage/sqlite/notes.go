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

var _ domain.NoteRepository = (*Store)(nil)

const noteSelectCols = `id, sync_id, task_id, kind, author, body, created_at`

func (s *Store) CreateNote(ctx context.Context, note domain.TaskNote) (domain.TaskNote, error) {
	note.SyncID = strings.TrimSpace(note.SyncID)
	if note.SyncID == "" {
		note.SyncID = domain.NewSyncID()
	}
	note.Author = strings.TrimSpace(note.Author)
	if note.Author == "" {
		note.Author = domain.DefaultNoteAuthor
	}
	note.Body = strings.TrimSpace(note.Body)
	if err := note.Validate(); err != nil {
		return domain.TaskNote{}, err
	}

	createdAt := note.CreatedAt
	if createdAt.IsZero() {
		createdAt = time.Now().UTC()
	} else {
		createdAt = createdAt.UTC()
	}

	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return domain.TaskNote{}, fmt.Errorf("begin create note tx: %w", err)
	}
	defer tx.Rollback()

	if err := ensureTaskExistsTx(ctx, tx, note.TaskID, "create note"); err != nil {
		return domain.TaskNote{}, err
	}

	res, err := tx.ExecContext(
		ctx,
		`INSERT INTO task_notes (sync_id, task_id, kind, author, body, created_at)
		 VALUES (?, ?, ?, ?, ?, ?)`,
		note.SyncID,
		note.TaskID,
		string(note.Kind),
		note.Author,
		note.Body,
		formatTime(createdAt),
	)
	if err != nil {
		return domain.TaskNote{}, fmt.Errorf("insert task note: %w", err)
	}
	id, err := res.LastInsertId()
	if err != nil {
		return domain.TaskNote{}, fmt.Errorf("read note id: %w", err)
	}

	if err := bumpTaskUpdatedAtTx(ctx, tx, note.TaskID, createdAt); err != nil {
		return domain.TaskNote{}, err
	}
	if err := tx.Commit(); err != nil {
		return domain.TaskNote{}, fmt.Errorf("commit create note: %w", err)
	}

	note.ID = id
	note.CreatedAt = createdAt
	return note, nil
}

func (s *Store) ListNotesByTask(ctx context.Context, taskID int64) ([]domain.TaskNote, error) {
	if taskID <= 0 {
		return nil, domain.ErrTaskNotFound
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT `+noteSelectCols+`
		 FROM task_notes
		 WHERE task_id = ?
		 ORDER BY julianday(created_at) ASC, created_at ASC, id ASC`,
		taskID,
	)
	if err != nil {
		return nil, fmt.Errorf("list task notes: %w", err)
	}
	defer rows.Close()

	var out []domain.TaskNote
	for rows.Next() {
		note, err := scanTaskNote(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, note)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("iterate task notes: %w", err)
	}
	return out, nil
}

func (s *Store) GetNoteByID(ctx context.Context, id int64) (domain.TaskNote, error) {
	if id <= 0 {
		return domain.TaskNote{}, domain.ErrNoteNotFound
	}
	row := s.db.QueryRowContext(
		ctx,
		`SELECT `+noteSelectCols+`
		 FROM task_notes
		 WHERE id = ?`,
		id,
	)
	return scanTaskNote(row)
}

func (s *Store) DeleteNote(ctx context.Context, id int64) error {
	if id <= 0 {
		return domain.ErrNoteNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin delete note tx: %w", err)
	}
	defer tx.Rollback()

	var taskID int64
	err = tx.QueryRowContext(ctx, `SELECT task_id FROM task_notes WHERE id = ?`, id).Scan(&taskID)
	if errors.Is(err, sql.ErrNoRows) {
		return domain.ErrNoteNotFound
	}
	if err != nil {
		return fmt.Errorf("lookup note for delete: %w", err)
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM task_notes WHERE id = ?`, id); err != nil {
		return fmt.Errorf("delete task note: %w", err)
	}
	if err := bumpTaskUpdatedAtTx(ctx, tx, taskID, time.Now().UTC()); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit delete note: %w", err)
	}
	return nil
}

func (s *Store) ReplaceTaskNotes(ctx context.Context, taskID int64, notes []domain.TaskNote) error {
	if taskID <= 0 {
		return domain.ErrTaskNotFound
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return fmt.Errorf("begin replace task notes tx: %w", err)
	}
	defer tx.Rollback()

	if err := ensureTaskExistsTx(ctx, tx, taskID, "replace notes"); err != nil {
		return err
	}

	if _, err := tx.ExecContext(ctx, `DELETE FROM task_notes WHERE task_id = ?`, taskID); err != nil {
		return fmt.Errorf("clear task notes: %w", err)
	}

	now := time.Now().UTC()
	for i, note := range notes {
		body := strings.TrimSpace(note.Body)
		if body == "" {
			continue
		}
		syncID := strings.TrimSpace(note.SyncID)
		if syncID == "" {
			syncID = domain.NewSyncID()
		}
		kind := note.Kind
		if kind == "" {
			kind = domain.NoteKindNote
		}
		if !kind.Valid() {
			return fmt.Errorf("%w: invalid note kind %q at index %d", domain.ErrInvalidInput, note.Kind, i)
		}
		author := strings.TrimSpace(note.Author)
		if author == "" {
			author = domain.DefaultNoteAuthor
		}
		createdAt := note.CreatedAt
		if createdAt.IsZero() {
			createdAt = now
		} else {
			createdAt = createdAt.UTC()
		}

		if _, err := tx.ExecContext(
			ctx,
			`INSERT INTO task_notes (sync_id, task_id, kind, author, body, created_at)
			 VALUES (?, ?, ?, ?, ?, ?)`,
			syncID,
			taskID,
			string(kind),
			author,
			body,
			formatTime(createdAt),
		); err != nil {
			return fmt.Errorf("insert replaced task note %d: %w", i, err)
		}
	}

	if err := tx.Commit(); err != nil {
		return fmt.Errorf("commit replace task notes: %w", err)
	}
	return nil
}

func ensureTaskExistsTx(ctx context.Context, tx *sql.Tx, taskID int64, op string) error {
	var count int
	if err := tx.QueryRowContext(ctx, `SELECT COUNT(*) FROM tasks WHERE id = ?`, taskID).Scan(&count); err != nil {
		return fmt.Errorf("check task for %s: %w", op, err)
	}
	if count == 0 {
		return domain.ErrTaskNotFound
	}
	return nil
}

func (s *Store) ListRecentNotesByKind(ctx context.Context, kind domain.NoteKind, limit int) ([]domain.TaskNote, map[int64]string, error) {
	if limit <= 0 {
		return nil, map[int64]string{}, nil
	}
	if !kind.Valid() {
		return nil, nil, fmt.Errorf("%w: invalid note kind %q", domain.ErrInvalidInput, kind)
	}
	rows, err := s.db.QueryContext(
		ctx,
		`SELECT n.id, n.sync_id, n.task_id, n.kind, n.author, n.body, n.created_at, t.code
		 FROM task_notes n
		 JOIN tasks t ON t.id = n.task_id
		 WHERE n.kind = ?
		 ORDER BY julianday(n.created_at) DESC, n.id DESC
		 LIMIT ?`,
		string(kind),
		limit,
	)
	if err != nil {
		return nil, nil, fmt.Errorf("list recent notes by kind: %w", err)
	}
	defer rows.Close()

	var out []domain.TaskNote
	codes := make(map[int64]string)
	for rows.Next() {
		var (
			note       domain.TaskNote
			kindRaw    string
			createdRaw string
			code       string
		)
		if err := rows.Scan(&note.ID, &note.SyncID, &note.TaskID, &kindRaw, &note.Author, &note.Body, &createdRaw, &code); err != nil {
			return nil, nil, fmt.Errorf("scan recent task note: %w", err)
		}
		createdAt, err := parseTime(createdRaw)
		if err != nil {
			return nil, nil, fmt.Errorf("parse recent note created_at: %w", err)
		}
		note.Kind = domain.NoteKind(kindRaw)
		note.CreatedAt = createdAt
		out = append(out, note)
		codes[note.TaskID] = code
	}
	if err := rows.Err(); err != nil {
		return nil, nil, fmt.Errorf("iterate recent task notes: %w", err)
	}
	return out, codes, nil
}

func scanTaskNote(scanner interface{ Scan(...any) error }) (domain.TaskNote, error) {
	var (
		note       domain.TaskNote
		kindRaw    string
		createdRaw string
	)
	if err := scanner.Scan(&note.ID, &note.SyncID, &note.TaskID, &kindRaw, &note.Author, &note.Body, &createdRaw); err != nil {
		if errors.Is(err, sql.ErrNoRows) {
			return domain.TaskNote{}, domain.ErrNoteNotFound
		}
		return domain.TaskNote{}, fmt.Errorf("scan task note: %w", err)
	}
	createdAt, err := parseTime(createdRaw)
	if err != nil {
		return domain.TaskNote{}, fmt.Errorf("parse note created_at: %w", err)
	}
	note.Kind = domain.NoteKind(kindRaw)
	note.CreatedAt = createdAt
	return note, nil
}
