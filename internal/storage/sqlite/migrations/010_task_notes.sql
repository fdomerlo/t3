CREATE TABLE IF NOT EXISTS task_notes (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sync_id TEXT NOT NULL,
    task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    kind TEXT NOT NULL DEFAULT 'note' CHECK (kind IN ('note', 'decision', 'blocker', 'handoff')),
    author TEXT NOT NULL DEFAULT 'human',
    body TEXT NOT NULL,
    created_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_notes_sync_id
    ON task_notes(sync_id);

CREATE INDEX IF NOT EXISTS idx_task_notes_task_id
    ON task_notes(task_id, created_at, id);
