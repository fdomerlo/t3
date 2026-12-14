CREATE UNIQUE INDEX IF NOT EXISTS idx_cycles_single_active
    ON cycles (CASE WHEN status = 'active' THEN 1 END)
    WHERE status = 'active';

CREATE INDEX IF NOT EXISTS idx_cycles_status ON cycles(status);
CREATE INDEX IF NOT EXISTS idx_time_entries_started_at ON time_entries(started_at);
