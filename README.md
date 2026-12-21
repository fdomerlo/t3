# t3 — Time & Task Tracker

[![CI](https://github.com/fdomerlo/t3/actions/workflows/ci.yml/badge.svg)](https://github.com/fdomerlo/t3/actions/workflows/ci.yml)

**Language:** **English** | [Español](README.es.md) · [User Manual (ES)](docs/USER_MANUAL.md)

Local-first CLI, TUI, and MCP task & time tracker written in pure Go without CGO. Combines Linear-style project/cycle workflows with persistent time tracking, Pomodoro alerts, and native AI agent integration.

![t3 demo](assets/demo.gif)

---

## Key Features

- **Agile Project & Cycle Management**: Multi-project support with correlative task codes (`INBOX-1`, `OPS-4`), sprint/cycle lifecycle (`upcoming`, `active`, `closed`), and transactional cycle closing with automatic migration of open tasks (`--next`).
- **Persistent Time Tracking**: SQLite-enforced single-active-timer invariant (starting a new timer atomically stops the previous one), manual retroactive time logs (`t3 log add`), and inline session editing in the TUI.
- **Due Dates & Temporal Views**: Date-only `due_date` per task with `Hoy` / `Próximas` / `Vencidas` filters, overdue highlighting, and `t3 add/edit/list --due` parity across CLI and MCP.
- **Reusable Labels**: Shared `label` catalog and per-task tags with `label:` / `+tag` quick-capture tokens, label filters in the TUI, and `t3 label add|list|delete` in the CLI.
- **Responsive Bubble Tea TUI**: Semantic-colored task table with over-estimate and blocked badges (`⛔`), pagination, and pill filter tabs (`Activas`, `Todas`, `Backlog` — Backlog omits active cycle filter); Split View with active pane focus and live preview; Eisenhower Matrix (`E`); interactive multi-select label picker (`i` / `A`); quick-capture tokens (`@PROJ`, `!prio`, `~30m`, `#backlog`, `due:tomorrow`, `label:bug`), statusline footer, contextual help (`?`), `Ctrl+K` command palette (actions, `doctor`, `budget`, `snapshot create/restore`, `relation`, export/import, and persisted saved views), timer idle detection, Pomodoro timer (`--pomodoro`, `--break`), interactive Daily Review (`r`), optional read-only CalDAV events in Agenda (`a`), and in-TUI creation forms for cycles (`C`) and projects (`N`).
- **Script-Friendly `--json` Outputs**: Single-line `t3 status --json` with `--warn-after` overdue session alerts for Waybar/tmux, plus structured `--json` output on `list`, `report`, `review`, `import`, and `version`.
- **Safe Backups & Multi-Device Sync**: Hot, consistent single-file SQLite snapshots via `VACUUM INTO` (`t3 snapshot`) with integrity verification, multi-device Git sync (`t3 sync init|status|pull|push` and `S` / `Ctrl+K` in the TUI) with deterministic partitioned JSON/JSONL snapshots, tombstones, and automatic LWW conflict resolution, plus legacy `rclone` DB sync (`--backend rclone`).
- **Native MCP Stdio Server**: Zero-dependency JSON-RPC 2.0 server (`t3 mcp`) exposing projects, tasks, status transitions, and timer controls to AI coding assistants.

---

## Installation

### Via `go install` (Go 1.26+)

```bash
go install github.com/fdomerlo/t3/cmd/t3@latest
```

### From Source

```bash
git clone https://github.com/fdomerlo/t3.git
cd t3

# Build static CGO-free binary into ./bin/t3
make build

# Install into $GOPATH/bin (or ~/.local/bin if GOPATH is unset)
make install
```

> **Optional runtime tools:**
> - `git` in `$PATH` for multi-device Git sync (`t3 sync` and `S` / `Ctrl+K` in the TUI).
> - `rclone` in `$PATH` for legacy single-file DB sync (`t3 sync push|pull --backend rclone`).
> - `notify-send` in `$PATH` for desktop notifications when Pomodoro blocks finish in the TUI.

---

## Quick Start (CLI)

Launch the interactive TUI with no subcommands (`t3`, optionally with `--pomodoro 25m --break 5m`), or script every workflow via CLI subcommands:

### Tasks & Projects

From the TUI, press `N` to open the "Nuevo proyecto" form (key and name). The key is normalized to uppercase and must be 2-8 alphanumeric characters starting with a letter. To remove an empty project (without tasks, other than `INBOX`), open the `Ctrl+K` palette and select **"Eliminar proyecto vacío"**. You can also manage them from the CLI:

```bash
# Create projects (2-8 uppercase alphanumeric characters; INBOX is seeded automatically)
t3 project add OPS "Operations"
t3 project list

# Create tasks (-p project, -e estimate, -s status, -d description, --priority)
t3 add "Implement MCP stdio server" -p INBOX -e 1h --priority high
t3 add "Audit backup restore flow" -p OPS -e 30m -s backlog -d "Verify WAL cleanup"

# List and filter tasks (plain table or JSON array)
t3 list --status todo --project INBOX
t3 list --cycle active --json
t3 list --due today
t3 list --due upcoming --label backend

# Due dates and labels (created on demand, replaced when editing)
t3 add "Review RFC" --due 2026-12-20 --label architecture,rfc
t3 add "Inbox zero" --due tomorrow
t3 label list
t3 label delete rfc

# Update, move, complete, or delete one or multiple tasks (accepts code like INBOX-1 or numeric id)
t3 edit INBOX-1 --title "Implement MCP server" --estimate 90m --priority urgent
t3 edit INBOX-1 --due none --label backend
t3 move INBOX-1 INBOX-2 --project OPS --status in_progress --priority high --cycle active
t3 done INBOX-1 INBOX-2
t3 delete OPS-1

# Manage task checklists (embedded steps with roll-up progress)
t3 checklist add INBOX-1 "Verify migrations"
t3 checklist list INBOX-1
t3 checklist toggle 1
t3 checklist done 1
t3 checklist delete 1

# Append structured work log notes (note | decision | blocker | handoff)
t3 note add INBOX-1 "Decided to keep sync explicit on demand" --kind decision --author antigravity
t3 note list INBOX-1 --json
t3 note delete 1

# Link task relations (blocked_by | related)
t3 relation add INBOX-1 blocked_by INBOX-2
t3 relation list INBOX-1 --json
t3 relation delete INBOX-1 blocked_by INBOX-2

# Recurring tasks and Daily Agenda ("Today" / "Tomorrow" planning)
t3 add "Daily standup" --due today --recur daily -e 15m
t3 agenda --date today
t3 agenda plan INBOX-2 --to tomorrow
```

### Cycles / Sprints

To **start a new cycle from the TUI**, press `C`: it opens the "Nuevo ciclo" form with name, start date (`YYYY-MM-DD`), end date, and the `Activar` and `Cerrar ciclo activo y migrar tareas` toggles (both enabled by default; when there is an active cycle, Enter creates the new cycle, closes the previous one while migrating its open tasks, and activates the new one). You can also do it from the CLI:

```bash
# 1. Create the cycle. Without --start/--end it defaults to today .. today+14 days.
t3 cycle add "Sprint 2" --start 2026-12-15 --end 2026-12-28

# 2. Close the previous cycle, migrating its open tasks to the new one.
t3 cycle close 1 --next 2

# 3. Activate the new cycle (or create it directly with --active).
t3 cycle activate 2
t3 cycle list   # verify status: upcoming | active | closed
```

`t3 cycle close 1 --next 2` moves `backlog`, `todo`, and `in_progress` tasks to cycle 2 while leaving `done`/`canceled` tasks untouched. Only one cycle can be `active` at a time. New tasks created in `INBOX` without a due date or explicit status start in `backlog` (outside the active cycle) so quick captures don't clutter your sprint; tasks with a due date (`due:today`), explicit `#todo`/`-s todo`, or a specific project (`@OPS`/`-p OPS`) enter `todo` and join the active cycle automatically. Assigning a `backlog` task to a cycle promotes it to `todo`.

At startup, the TUI defaults to project `ALL` with the active cycle filter **ON** whenever an active cycle exists (otherwise the filter stays **OFF** and the context bar shows `Sin ciclo activo`). This keeps the current sprint as the initial focus while preserving `Activas` (`todo` + `in_progress`); press `c` to toggle all cycles back in.

### Time Tracking, Reports & Daily Review

```bash
# Start, inspect, resume, and stop the active timer
t3 start INBOX-1 -n "Building JSON-RPC handler"
t3 status
t3 status --json --warn-after 50m
t3 stop
t3 resume   # restart the timer on the most recently used task

# Log, inspect, edit, or delete manual time entries
t3 log add INBOX-1 --duration 45m -n "Design review"
t3 log list INBOX-1 --json
t3 log edit 1 --duration 1h -n "Extended design review"
t3 log delete 1

# Time reports, focus goals & daily review
t3 report --period week --project INBOX
t3 report --from 2026-12-01 --to 2026-12-14 --json
t3 goal set --daily 4h --weekly 20h --break-every 50m
t3 goal --json
t3 budget set 10h --project INBOX
t3 budget set 20h --cycle active
t3 budget show --cycle active --json
t3 budget list
t3 review
t3 review close --carry-all --json
```

### Snapshots, Export/Import & Sync

```bash
# Local consistent SQLite snapshots
t3 snapshot create ./backups/t3.db --overwrite
t3 snapshot restore ./backups/t3.db

# Health diagnostics (read-only, non-zero exit on failures)
t3 doctor
t3 doctor --json

# Export / import JSON (v2 preserves global labels, due dates, recurrence & checklists) or Markdown
t3 export -f json -o tasks.json
t3 export -f md -o tasks.md
t3 import tasks.md --on-conflict skip

# Multi-device sync via Git (private repo, partitioned JSON/JSONL, LWW merge)
t3 sync init git@github.com:you/t3-data.git
t3 sync status --fetch
t3 sync                  # export -> pull --rebase -> apply -> push
t3 sync pull             # pull remote changes into local SQLite
t3 sync push             # export and push local changes

# Legacy single-file SQLite sync via rclone
t3 sync push --backend rclone --remote gdrive:apps/t3/data.db
t3 sync pull --backend rclone --remote gdrive:apps/t3/data.db
```

### Backup, Restore & Recovery

- **Automatic pre-migration backup:** Whenever `t3` opens an existing database with pending schema migrations, it writes a consistent backup next to the DB file named `<data.db>.pre-migration.<YYYYMMDD-HHMMSS>.bak` (mode `0600`) **before** applying any migration. If a migration fails, the transaction rolls back and the backup remains intact.
- **Health diagnostics (`t3 doctor`):** Checks DB path, permissions, `PRAGMA integrity_check`, applied/pending migrations, sync config (URL credentials redacted), and optional tools (`git`, `rclone`, notifier). Exits non-zero on failures and still emits valid JSON with `--json`.
- **Step-by-step recovery:**
  1. Close any running `t3` TUI or MCP instances.
  2. Run `t3 doctor` to identify the DB path and failing check.
  3. Locate your latest snapshot or `<data.db>.pre-migration.<timestamp>.bak` file.
  4. Restore atomically (verifies integrity, backs up the current DB to `.bak.<timestamp>`, and cleans residual `-wal`/`-shm` files):
     ```bash
     t3 snapshot restore /path/to/data.db.pre-migration.20261220-120000.bak
     ```
  5. Re-run `t3 doctor` to confirm zero failures.
- **Multi-device sync guarantees & recovery runbook:** See [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (`Sync Format Versioning, Guarantees, Limits & Recovery Runbook`) for `meta.json` compatibility rules, clock-skew limits, and conflict/rollback steps.
- **Changelog:** See [`CHANGELOG.md`](CHANGELOG.md) for release notes and breaking changes.

### Status Bar Integration (`t3 status --json`)

`t3 status --json` prints a single-line JSON object without ANSI codes, ideal for Waybar, tmux, or Polybar scripts. All other read commands also expose stable, ANSI-free `--json` output (`list`, `project list`, `cycle list`, `label list`, `checklist list`, `note list`, `relation list`, `log list`, `agenda`, `goal`, `budget`, `report`, `review`, `sync status`, `doctor`, and `version`):

```json
{"active":true,"task_code":"INBOX-1","task_title":"Implement MCP server","project_key":"INBOX","elapsed_seconds":3060,"elapsed_formatted":"00:51:00","overdue":true,"pending_count":4}
```

---

## Interactive TUI Keybindings

Matches the keymap defined in [`internal/tui/keys.go`](internal/tui/keys.go) and [`internal/tui/update.go`](internal/tui/update.go):

### Main List View

| Key | Action |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Move selection down / up |
| Mouse (`Click` / `Double-click` / `Wheel`) | Select row / open detail / scroll (`Ctrl+Click` or `Right-click` toggles multi-select, `Shift+Click` selects range) |
| `g` / `Home`, `G` / `End` | Jump to top / bottom |
| `pgdn` / `J`, `pgup` / `K` | Page down / up |
| `1`, `2`, `3` | Switch view (`Activas`, `Todas`, `Backlog`) |
| `Tab` | Cycle through views |
| `P` | Open project selector (`ALL` + projects with task counts; `j`/`k`, `1`-`9`, `a` for all, `r` rename, `Enter` apply) |
| `c` | Toggle active cycle filter (ON by default at startup when a cycle is active) |
| `f` | Cycle due filter (`Todas` → `Hoy` → `Próximas` → `Vencidas`) |
| `L` | Cycle label filter |
| `Ctrl+K` | Open the command palette (actions, reports, export/import, and saved views) |
| `/` | Search by code, title, or status |
| `n` | Create a new task inline (supports `@PROJ`, `!priority`, `~estimate`, `#status`, `due:DATE`, `recur:RULE`, `label:x` / `+tag` tokens) |
| `C` | Create a new cycle (name, dates, activate, and close/migrate the active cycle) |
| `N` | Create a new project (2-8 character key and name) |
| `x` / `Del` | Delete selected task(s) (with confirmation) |
| `v` / `V` | Toggle multi-select on current task / select all filtered tasks |
| `M` / `A` | Bulk-assign cycle / bulk-add labels (when tasks are multi-selected) |
| `m` | Move current task or multi-selected tasks to another project |
| `Enter` / `e` | Open task detail panel |
| `←` / `h`, `→` / `l` | Switch focus between task list and detail pane in Split View |
| `t` / `Space` | Start or stop timer on selected task |
| `R` | Resume the last timer |
| `s` | Cycle task status |
| `p` | Cycle task priority |
| `d` | Mark task as `done` (stops active timer if running) |
| `o` | Toggle Pomodoro focus/break mode |
| `O` | Configure daily/weekly focus goals and break reminders |
| `r` | Open Daily Review modal |
| `a` | Open Daily Agenda & Timeline view (`Hoy` / `Mañana` / `Ayer`) |
| `T` | Open Time Reports view (`Hoy`, `Ayer`, `Semana`) |
| `E` | Open Eisenhower Matrix (2×2 urgency/importance overlay) |
| `S` | Open the Sync submenu from the top bar (Sync now, Pull, Push, Fetch status, Configure Git repo; pressing `S` inside syncs right away) |
| `Esc` | Clear active search or close open panel |
| `?` | Toggle full keybinding help |
| `q` / `Ctrl+C` | Quit TUI (active timer keeps running in SQLite) |

### Detail Panel & Daily Review

| Context | Key | Action |
| :--- | :--- | :--- |
| Detail Panel | `i` / `Enter` | Edit task title, description, estimate, due date, recurrence, labels (multi-select picker), cycle, status, priority, and project |
| Detail Panel | `c` / `v` / `b` / `Tab` | Add checklist item / toggle item done / add Bitácora note (`Tab` switches note kind inside form) / cycle `Checklist` → `Bitácora` → `Time Entries` |
| Idle prompt | `s` / `Enter` / `Esc` | Keep the timer running |
| Idle prompt | `t` | Trim the session to the last activity timestamp |
| Command palette | `↑` / `↓`, `Enter`, `Esc` | Move, execute, cancel |
| Detail Panel | `a` | Add manual time entry |
| Detail Panel | `e` | Edit selected time entry |
| Detail Panel | `x` | Delete selected checklist item, Bitácora note, or time entry |
| Detail Panel | `Esc` | Return to main list |
| Daily Review (`r`) | `Space` / `Enter` / `a` | Cycle carry-over action (`carry_over`, `backlog`, `done`, `keep`) |
| Daily Review (`r`) | `d` / `b` | Mark `done` / defer to `backlog` |
| Daily Review (`r`) | `c` | Close workday (stops timer unless configured, applies actions) |
| Daily Agenda (`a`) | `1` / `2` / `3`, `h` / `m` / `u` | Switch day (`Hoy`/`Mañana`/`Ayer`), schedule selected task (`Hoy`/`Mañana`/clear), `t` timer, `d` done |
| Reports (`T`) | `1` / `2` / `3`, `←` / `→`, `b` | Switch period (`Hoy` / `Ayer` / `Semana`), edit budget (`b`), `Esc` to close |

---

## AI Agent Integration (MCP)

`t3 mcp` exposes a Model Context Protocol (JSON-RPC 2.0 over `stdin`/`stdout`) server with all diagnostic logs sent strictly to `stderr`.

### Client Configuration (Zed, OpenCode, Claude Code, Cursor)

```json
{
  "mcpServers": {
    "t3": {
      "command": "t3",
      "args": ["mcp"]
    }
  }
}
```

Pass `--db /path/to/data.db` in `args` before `"mcp"` if you want to scope an agent to a dedicated database file.

### Exposed MCP Tools

| Tool | Description | Parameters |
| :--- | :--- | :--- |
| `t3_list_projects` | List available projects (`key`, `name`) | *(none)* |
| `t3_project` | Manage projects (`list`, `create`, `rename`, `delete`) | `action` (`list\|create\|rename\|delete`), `key`, `name` |
| `t3_cycle` | Manage sprints/cycles (`list`, `active`, `create`, `update`, `activate`, `close`, `delete`) | `action`, `id`, `name`, `start_date`, `end_date`, `active`, `next_cycle_id` |
| `t3_list_tasks` | List tasks with optional filters, search, `is_blocked`, and `blocked_by_count` | `project`, `status` (`backlog\|todo\|in_progress\|done\|canceled`), `cycle` (`active\|none\|<id>`), `due` (`today\|upcoming\|overdue\|YYYY-MM-DD`), `label`, `search`, `limit` |
| `t3_get_task` | Inspect full task context (description, labels, relations, checklist items, work log notes, time entries) | `code` *(required)* |
| `t3_create_task` | Create a new task (defaults to `INBOX` / `backlog`, or `todo` when `due`/`project`/`cycle` is set) | `title` *(required)*, `project`, `description`, `priority` (`none\|low\|medium\|high\|urgent`), `estimate_minutes`, `status` (`backlog\|todo`), `due`, `recurrence`, `labels`, `cycle`, `checklist` |
| `t3_update_task` | Edit task fields (supports `append_description`) | `code` *(required)*, `title`, `description`, `append_description`, `estimate_minutes`, `priority`, `status`, `due`, `recurrence`, `labels`, `project`, `cycle` |
| `t3_update_task_status` | Update a task's status by code | `code` *(required)*, `status` *(required: `backlog\|todo\|in_progress\|done\|canceled`)* |
| `t3_move_task` | Move task(s) between projects, status, priority, or cycle | `code` or `codes`, `project`, `status`, `priority`, `cycle` |
| `t3_delete_task` | Delete one or multiple tasks | `code` or `codes` |
| `t3_list_labels` | List reusable labels | *(none)* |
| `t3_checklist` | Manage task checklist items | `action` *(required: `add\|list\|toggle\|done\|undone\|delete`)*, `code`, `title`, `item_id` |
| `t3_note` | Manage structured work log notes on tasks | `action` *(required: `add\|list\|delete`)*, `code`, `kind` (`note\|decision\|blocker\|handoff`), `author`, `body`, `note_id` |
| `t3_relation` | Manage task relations (`blocked_by` / `related`) | `action` (`list\|add\|delete`), `code`, `kind` (`blocked_by\|related`), `target_code` |
| `t3_agenda` | Inspect daily agenda timeline (incl. CalDAV `calendar_events`) or plan tasks | `action` (`view\|plan`), `date`, `project`, `cycle`, `code`, `codes`, `target` |
| `t3_goal` | Inspect focus goal progress or configure targets/breaks | `action` (`status\|set`), `daily_minutes`, `weekly_minutes`, `break_every_minutes` |
| `t3_budget` | Manage project/cycle time budgets and burn-down series | `action` (`list\|show\|set\|delete`), `project`, `cycle`, `target_minutes` |
| `t3_report` | Generate time tracking & completion report | `period` (`today\|yesterday\|week\|custom`), `from`, `to`, `project`, `cycle` |
| `t3_review` | Daily review status or close-day carry-over actions | `action` (`status\|close`), `project`, `cycle`, `decisions`, `carry_all_pending`, `stop_active_timer` |
| `t3_sync` | On-demand multi-device sync status or run | `action` (`status\|pull\|push\|sync`), `fetch` |
| `t3_timer` | Control the active timer | `action` *(required: `start\|resume\|stop\|status`)*, `code` *(required when `action == "start"`)*, `note` |
| `t3_log` | Manage manual work time entries | `action` *(required: `add\|list\|edit\|delete`)*, `code`, `entry_id`, `duration`, `minutes`, `note` |

### Exposed MCP Resources

- `resources/list` and `resources/read` expose **`t3://context/active`**, a compact JSON snapshot with the active cycle, running timer, `in_progress` tasks, daily/weekly focus goal progress, and recent `handoff` notes.

### Recommended Agent Workflow

1. **Start of session:** inspect `t3://context/active` (or call `t3_list_tasks`) and `t3_get_task` on your target task to read prior `decision` and `handoff` notes.
2. **During work:** start `t3_timer` if tracking real effort, check off `t3_checklist` steps, and record key architectural decisions with `t3_note` (`kind: "decision"`).
3. **Handoff / blocker:** append an actionable `t3_note` (`kind: "handoff"` or `"blocker"`) with touched files, verification results, and next steps before stopping the timer. Run `t3_sync` explicitly when cross-device sync is needed.

---

## Configuration & Environment Variables

| Option / Variable | Precedence | Default Value | Purpose |
| :--- | :--- | :--- | :--- |
| `--db <path>` / `T3_DB_PATH` | 1. `--db`, 2. `T3_DB_PATH`, 3. `$XDG_DATA_HOME` | `~/.local/share/t3/data.db` | Path to local SQLite database |
| `XDG_DATA_HOME` | Used if `--db` and `T3_DB_PATH` are unset | `~/.local/share` | XDG base data directory (`$XDG_DATA_HOME/t3/data.db`) |
| `$XDG_CONFIG_HOME/t3/views.json` | Created on demand | `~/.config/t3/views.json` | Persisted saved views used by the command palette |
| `$XDG_CONFIG_HOME/t3/sync.json` | Created by `t3 sync init` | `~/.config/t3/sync.json` | Persistent multi-device sync config (`backend`, `remote`, `branch`, `local_dir`, `device_id`, `include_views`) |
| `$XDG_CONFIG_HOME/t3/caldav.json` | Optional (read-only CalDAV) | `~/.config/t3/caldav.json` | CalDAV endpoint/username/calendar config (mode `0600` recommended); override password with `T3_CALDAV_PASSWORD` |
| `T3_CALDAV_PASSWORD` | Env var overrides config file | *(none)* | CalDAV password/app-password (avoids storing plaintext in `caldav.json`) |
| `--backend` / `T3_SYNC_BACKEND` | 1. `--backend`, 2. `T3_SYNC_BACKEND`, 3. `sync.json` | `git` (or `rclone` if `T3_RCLONE_REMOTE` is used) | Sync backend (`git` or `rclone`) |
| `--remote` / `T3_SYNC_REMOTE` | 1. `--remote`, 2. `T3_SYNC_REMOTE`, 3. `sync.json` | *(none)* | Git repository URL/path for `t3 sync` |
| `--branch` / `T3_SYNC_BRANCH` | 1. `--branch`, 2. `T3_SYNC_BRANCH`, 3. `sync.json` | `main` | Git branch used by `t3 sync` |
| `--repo-dir` / `T3_SYNC_DIR` | 1. `--repo-dir`, 2. `T3_SYNC_DIR`, 3. `sync.json` | `~/.local/share/t3/sync-repo` | Local Git working tree for partitioned sync snapshots |
| `--remote <target>` / `T3_RCLONE_REMOTE` | 1. `--remote`, 2. `T3_RCLONE_REMOTE` | `gdrive:apps/t3/data.db` | Destination remote for `rclone` backend (`t3 sync push\|pull --backend rclone`) |

---

## Architecture & Development

See [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) for the strict package layering (`domain -> storage/sqlite -> service -> cli / tui / mcp`) and database/snapshot design decisions.

```bash
make vet      # Run go vet ./...
make test     # Run go test -v ./...
make build    # Build ./bin/t3 with version ldflags
make smoke    # Run isolated E2E smoke test against ./bin/t3
make dist     # Build multi-platform archives + checksums.txt in ./dist/
make release  # Validate, bump SemVer (BUMP=patch|minor|major), create tag, and build ./dist/
```

### Supported Platforms

All release binaries are built static (`CGO_ENABLED=0`) using pure-Go SQLite (`modernc.org/sqlite`):

| OS | Arch | Archive | Smoke Verification | Notes / Limitations |
|---|---|---|---|---|
| Linux | `amd64` | `.tar.gz` | Automated E2E (`scripts/smoke-e2e.sh` in CI & Release) | Primary development target; desktop alerts use `notify-send` when available |
| Linux | `arm64` | `.tar.gz` | Cross-compiled CGO-free + checksum verified | Same CLI/TUI/MCP behavior as `linux/amd64` |
| macOS (Darwin) | `amd64` | `.tar.gz` | Cross-compiled CGO-free + checksum verified | Desktop alerts fall back gracefully if no notifier is available |
| macOS (Darwin) | `arm64` | `.tar.gz` | Cross-compiled CGO-free + checksum verified | Apple Silicon native binary |
| Windows | `amd64` | `.zip` (`t3.exe`) | Cross-compiled CGO-free + checksum verified | Terminal colors/mouse depend on terminal emulator (Windows Terminal recommended); Git sync requires `git` on `PATH` |

Override `PLATFORMS` when needed (for example: `make dist PLATFORMS="linux/amd64"`).

`make smoke` runs [`scripts/smoke-e2e.sh`](scripts/smoke-e2e.sh) against an isolated temporary directory (`XDG_*` and `T3_DB_PATH`) and never touches real data. It validates: `version` (`--json`), project/cycle creation, task capture and cycle assignment, checklist CRUD, structured `note`, `relation` and `is_blocked`, `project`/`cycle`/`label`/`sync status` `--json`, `goal`, timer `start`/`status`/`stop` + manual `log` (`add`/`list`/`edit`/`delete`), `budget` + burn-down, `agenda`, `report` (`--json` with `budget`), `review` + `review close`, `snapshot` create/restore, JSON `export`/`import` round-trip (tasks, budgets, checklists, notes, relations) into a second DB, `t3 mcp` stdio smoke, and `doctor --json`.

Pushing a `v*` tag triggers the **Release** workflow, which runs tests, `smoke-e2e.sh`, builds the platform matrix, verifies `checksums.txt`, and publishes the GitHub Release. `make gh-release` remains available as a manual fallback.

---

## License

Released under the [MIT License](LICENSE) — Copyright (c) 2026 Fernando Merlo.
