# Architecture — `tui-task-traker` (`t3`)

`t3` is a local-first CLI, TUI, and MCP task & time tracker written in Go. The codebase enforces strict unidirectional layering so domain rules and SQLite persistence remain completely decoupled from presentation transports.

## Layer Separation & Dependency Flow

All dependencies flow inward toward `internal/domain`. Charmbracelet packages (`bubbletea`, `bubbles`, `lipgloss`) are restricted exclusively to `internal/tui`, and `internal/mcp` uses only the Go standard library.

```text
cmd/t3/main.go (entrypoint)
└── internal/cli (Cobra commands, --json outputs, flags, runtime wiring)
    ├── internal/tui (Bubble Tea Model-Update-View, keymap, styles, Pomodoro)
    ├── internal/mcp (JSON-RPC 2.0 stdio server & tool adapters)
    ├── internal/sync/config (XDG sync.json resolution & device_id generation)
    ├── internal/sync/git (Git CLI wrapper: clone, pull --rebase, push, conflicts)
    ├── internal/sync/rclone (legacy remote DB snapshot push/pull via rclone CLI)
    ├── internal/version (ldflags + runtime/debug.BuildInfo metadata)
    └── internal/service (application use cases & transactional orchestration)
        ├── TaskService
        ├── TimerService
        ├── ProjectService
        ├── CycleService
        ├── ReportService
        ├── ReviewService
        ├── AgendaService
        ├── LabelService
        ├── ChecklistService
        ├── NoteService
        ├── GoalService
        ├── TransferService
        └── SyncService (+ SyncSnapshotStore & LWW conflict resolver)
            └── internal/storage/sqlite (SQLite repositories, migrations, snapshots)
                └── internal/domain (entities, invariants, sentinel errors, repository interfaces)
```

### Package Responsibilities

- **`internal/domain`**: Pure Go entities (`Project`, `Cycle`, `Task`, `Label`, `ChecklistItem`, `TaskNote`, `TimeEntry`, `FocusSettings`, `Tombstone`), globally unique `sync_id` generation (`NewSyncID`), due-date and recurrence rules, status/priority enums, validation rules, sentinel errors (`ErrNotFound`, `ErrNoActiveTimer`, `ErrActiveCycleExists`, `ErrInvalidInput`, `ErrDuplicateKey`), and repository interfaces (including `NoteRepository` and `SyncRepository`).
- **`internal/storage/sqlite`**: Concrete SQLite implementation of all repository interfaces, XDG database path resolution (`--db` > `T3_DB_PATH` > `$XDG_DATA_HOME` > `~/.local/share`), 10 embedded SQL migrations (`001_init.sql` through `010_task_notes.sql`) with automatic `sync_id` backfill on open, transactional checklist/note `updated_at` bumping, and snapshot/restore primitives.
- **`internal/service`**: Application services coordinating business logic, clock injection (`service.Clock` for deterministic UTC testing), local-timezone report slicing, daily review & agenda planning, recurring occurrence spawning, focus goals & progress calculation, structured task notes (`NoteService`), JSON v2 / Markdown export/import, and Git multi-device sync (`SyncService`, `SyncSnapshotStore`, LWW conflict resolution).
- **`internal/sync/config` & `internal/sync/git`**: XDG configuration (`sync.json`) with flag > env > config > default precedence and a stdlib-only `os/exec` wrapper around the system `git` binary (no `go-git` dependency).
- **`internal/cli`**: Thin Cobra adapters translating flags and arguments into service calls, formatting tables or clean JSON payloads (`--json`), including `t3 note` and `t3 sync` (`init`, `status`, `pull`, `push`).
- **`internal/tui`**: Interactive Elm-architecture terminal UI using `bubbletea`, `bubbles` (`viewport`, `textinput`, `help`), and `lipgloss`, with a custom semantic-colored task table renderer, split-view pane focus, detail sections (`Checklist` / `Bitácora` / `Time Entries`), mouse row selection/wheel scrolling, inline quick-capture token parsing, Pomodoro/break notifications, integrated Git sync (`S`, `Ctrl+K`, setup modal, status badge), adaptive tick scheduling with `PRAGMA data_version` live external reload, and DEC 2026 synchronized rendering. Leaving the TUI does not stop active timers in SQLite.
- **`internal/mcp`**: Stdlib-only Model Context Protocol server over `stdin`/`stdout` (`encoding/json` + `bufio.Scanner`), exposing 20 tool adapters (`t3_list_projects`, `t3_project`, `t3_cycle`, `t3_list_tasks`, `t3_get_task`, `t3_create_task`, `t3_update_task`, `t3_update_task_status`, `t3_move_task`, `t3_delete_task`, `t3_list_labels`, `t3_checklist`, `t3_note`, `t3_agenda`, `t3_goal`, `t3_report`, `t3_review`, `t3_sync`, `t3_timer`, `t3_log`) and MCP Resources (`resources/list`, `resources/read` for `t3://context/active`) backed directly by the application services.

## Key Design Decisions

### 1. Single Static Binary Without CGO (`modernc.org/sqlite`)

`t3` compiles with `CGO_ENABLED=0` using the pure-Go `modernc.org/sqlite` driver and embeds schema migrations directly into the binary via `//go:embed migrations/*.sql`. Opening any new or empty database automatically applies `schema_migrations`, enables `PRAGMA foreign_keys = ON`, `PRAGMA busy_timeout = 5000`, and `PRAGMA journal_mode = WAL` (for file-backed DBs), and seeds the default `INBOX` project.

`sqlite.Open` configures `SetMaxOpenConns(1)` and `SetMaxIdleConns(1)` to avoid `SQLITE_BUSY` contention in pure-Go SQLite and keep `:memory:` test databases consistent across queries.

#### Migration Immutability & SQLite Idempotency Lesson (`005_sync_identity.sql` → `008_sync_identity.sql`)

In `v0.10.0`, workstations that had previously opened their live `data.db` with an experimental `feat-git-sync` binary hit `duplicate column name: sync_id` when upgrading because `feat-git-sync` had recorded `005_sync_identity.sql` before `main` claimed `005`–`007` (`task_checklists`, `recurrence`, `focus_settings`) and renumbered sync identity to `008_sync_identity.sql`. Since SQLite has no `ALTER TABLE ... ADD COLUMN IF NOT EXISTS`, `runMigrations` failed when re-running `008_sync_identity.sql`.

Prevention rules enforced in [`internal/storage/sqlite/migrations.go`](../internal/storage/sqlite/migrations.go):
- **Idempotent column checks:** `008_sync_identity.sql` inspects `PRAGMA table_info` before adding `sync_id`/`device_id`, and all indexes/tables use `IF NOT EXISTS`.
- **Append-only migrations:** never rename or renumber a SQL migration that has been run on a branch or release; always add a new `010_*.sql` migration instead.
- **Isolated branch testing:** never run unmerged branch builds against the default production `data.db`; pass `--db /tmp/test.db` or `T3_DB_PATH`.

### 2. Database-Enforced Invariants via Partial Unique Indexes

Critical workflow invariants are enforced both transactionally in Go and structurally inside SQLite migrations (`internal/storage/sqlite/migrations/`):

- **Single active timer (`001_init.sql`)**:
  ```sql
  CREATE UNIQUE INDEX IF NOT EXISTS idx_time_entries_single_active
      ON time_entries (CASE WHEN ended_at IS NULL THEN 1 END)
      WHERE ended_at IS NULL;
  ```
  Starting a timer on a task atomically closes any currently running `TimeEntry` using the exact same UTC timestamp and transitions `backlog`/`todo` tasks to `in_progress` inside a single transaction.
- **Single active cycle (`002_cycles_and_indexes.sql`)**:
  ```sql
  CREATE UNIQUE INDEX IF NOT EXISTS idx_cycles_single_active
      ON cycles (CASE WHEN status = 'active' THEN 1 END)
      WHERE status = 'active';
  ```
  Guarantees at most one `active` sprint/cycle exists at any time. Closing a cycle supports migrating non-terminal tasks (`backlog`, `todo`, `in_progress`) to a target cycle while keeping `done` and `canceled` tasks archived in the closed cycle.

All timestamps are stored as UTC RFC3339 strings and converted to `time.Local` (or an injected `*time.Location`) only in the reporting/presentation layers.

### 3. Consistent Snapshots (`VACUUM INTO`) & Safe `rclone` Sync

Because WAL-mode SQLite databases span multiple files (`data.db`, `data.db-wal`, `data.db-shm`), copying `data.db` directly while open risks torn or stale state. `internal/storage/sqlite/snapshot.go` and `internal/sync/rclone/rclone.go` solve this in two phases:

- **Snapshot & `sync push`**: Runs `VACUUM INTO '<dest>'` to produce a standalone, compacted, transactionally consistent single-file SQLite snapshot without blocking readers, then uploads that temporary snapshot via `rclone copyto`.
- **Integrity verification & `sync pull`**: Downloads the remote file to a temporary path, opens it read-only (`mode=ro`) to run `PRAGMA integrity_check` and verify required base tables (`projects`, `tasks`, `time_entries`, `schema_migrations`), creates a timestamped `.bak.<YYYYMMDD-HHMMSS>` backup of the local database if present, deletes residual `-wal` and `-shm` sidecar files, and atomically replaces the target file via `os.Rename`.

### 4. Multi-Device Git Sync (`internal/sync/git` & `SyncService`)

To synchronize multiple workstations safely without overwriting binary SQLite files, `t3 sync` exports local state into a deterministic, partitioned Git working tree (`$XDG_DATA_HOME/tui-task-traker/sync-repo`) while keeping SQLite as the single source of truth:

- **Stable identity & tombstones (`008_sync_identity.sql`)**: `cycles`, `tasks`, and `time_entries` carry a unique immutable `sync_id` (UUIDv4, backfilled automatically on existing DBs). Deletes record rows in `sync_tombstones` so removals propagate deterministically across devices. Checklist mutations strictly bump the parent task's `tasks.updated_at` so task-level LWW preserves checklist changes.
- **Partitioned deterministic layout**: `projects.json`, `labels.json`, `cycles.json`, `focus_settings.json`, `views.json` (optional), `tombstones.json`, one JSON file per task (`tasks/<sync_id>.json`, embedding `labels`, `recurrence`, and `checklist`), and append-friendly monthly JSONL logs for closed time entries (`time_entries/YYYY-MM.jsonl`). Running timers (`ended_at == NULL`) remain strictly local until stopped.
- **Rebase & automatic LWW conflict resolution**: `SyncService` executes `export -> commit -> git pull --rebase -> apply -> push`. If two devices edit the same file concurrently, `sync_conflict.go` resolves conflicts automatically (LWW by `updated_at` for tasks and `focus_settings.json`, set-union/deduplication for `projects.json`, `labels.json`, `tombstones.json`, and `time_entries/*.jsonl`). Code collisions (e.g., two devices creating `INBOX-5` offline) are resolved deterministically by reassigning the newer task to the next free correlative code in its project.
- **Safe in-process TUI sync**: When invoked from the TUI (`S` or `Ctrl+K`), `SyncService` creates a safety backup snapshot via `VACUUM INTO` and applies imported changes in-process through `SyncSnapshotStore` so open SQLite connections remain valid and active views reload cleanly.

### 5. Zero-Dependency MCP Server (`internal/mcp`)

`t3 mcp` implements JSON-RPC 2.0 line-delimited messaging over `os.Stdin` and `os.Stdout` using only `encoding/json` and `bufio.Scanner` (10 MiB token buffer). No external MCP SDK is added to `go.mod`. Diagnostic messages are strictly routed to `os.Stderr` so `os.Stdout` remains a clean JSON-RPC channel.
