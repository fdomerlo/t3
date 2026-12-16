ALTER TABLE cycles ADD COLUMN sync_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_cycles_sync_id ON cycles(sync_id) WHERE sync_id IS NOT NULL;

ALTER TABLE tasks ADD COLUMN sync_id TEXT;
CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_sync_id ON tasks(sync_id) WHERE sync_id IS NOT NULL;

ALTER TABLE time_entries ADD COLUMN sync_id TEXT;
ALTER TABLE time_entries ADD COLUMN device_id TEXT NOT NULL DEFAULT '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_time_entries_sync_id ON time_entries(sync_id) WHERE sync_id IS NOT NULL;

CREATE TABLE IF NOT EXISTS sync_tombstones (
    entity_type TEXT NOT NULL,
    sync_id TEXT NOT NULL,
    deleted_at TEXT NOT NULL,
    device_id TEXT NOT NULL DEFAULT '',
    PRIMARY KEY (entity_type, sync_id)
);
