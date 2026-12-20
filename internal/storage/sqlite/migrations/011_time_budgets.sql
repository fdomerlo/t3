CREATE TABLE IF NOT EXISTS time_budgets (
    id INTEGER PRIMARY KEY AUTOINCREMENT,
    sync_id TEXT NOT NULL,
    project_id INTEGER REFERENCES projects(id) ON DELETE CASCADE,
    cycle_id INTEGER REFERENCES cycles(id) ON DELETE CASCADE,
    target_minutes INTEGER NOT NULL CHECK (target_minutes >= 0),
    updated_at TEXT NOT NULL,
    CHECK (project_id IS NOT NULL OR cycle_id IS NOT NULL)
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_time_budgets_sync_id
    ON time_budgets(sync_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_time_budgets_scope
    ON time_budgets(COALESCE(project_id, 0), COALESCE(cycle_id, 0));
