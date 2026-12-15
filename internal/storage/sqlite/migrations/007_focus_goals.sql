CREATE TABLE IF NOT EXISTS focus_settings (
    id INTEGER PRIMARY KEY CHECK (id = 1),
    daily_goal_minutes INTEGER NOT NULL DEFAULT 0 CHECK (daily_goal_minutes >= 0),
    weekly_goal_minutes INTEGER NOT NULL DEFAULT 0 CHECK (weekly_goal_minutes >= 0),
    break_every_minutes INTEGER NOT NULL DEFAULT 0 CHECK (break_every_minutes >= 0),
    updated_at TEXT NOT NULL
);
