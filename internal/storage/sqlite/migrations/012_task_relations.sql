CREATE TABLE IF NOT EXISTS task_relations (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sync_id TEXT NOT NULL,
    source_task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    target_task_id INTEGER NOT NULL REFERENCES tasks(id) ON DELETE CASCADE,
    kind TEXT NOT NULL CHECK (kind IN ('blocked_by', 'related')),
    created_at TEXT NOT NULL,
    CHECK (source_task_id <> target_task_id)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_relations_sync_id
    ON task_relations(sync_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_relations_unique
    ON task_relations(source_task_id, target_task_id, kind);

CREATE INDEX IF NOT EXISTS idx_task_relations_target
    ON task_relations(target_task_id);
