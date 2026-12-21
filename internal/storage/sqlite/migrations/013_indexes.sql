CREATE INDEX IF NOT EXISTS idx_tasks_completed_at
    ON tasks(completed_at)
    WHERE completed_at IS NOT NULL;

CREATE INDEX IF NOT EXISTS idx_time_budgets_cycle_id
    ON time_budgets(cycle_id);
