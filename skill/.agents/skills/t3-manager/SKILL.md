---
name: t3-manager
description: >-
  Manage projects, cycles, tasks, checklists, structured work-log notes (`t3_note`
  / `t3 note`), timers, reports, daily reviews, and on-demand Git sync in `t3`
  (Time & Task Tracker, legacy `tui-task-traker`) via MCP or CLI. Use when starting a work session, tracking
  progress, recording architectural decisions, blockers, or handoffs, or
  closing tasks and workdays tracked in `t3`.
---

# `t3-manager` — Operational Protocol for `t3`

`t3` follows one core split: **TUI for the human, MCP and CLI for the agent**, sharing the same local SQLite database (`$XDG_DATA_HOME/t3/data.db`, with automatic fallback to legacy `tui-task-traker/data.db`, overridden by `--db` or `T3_DB_PATH`). The TUI automatically reloads external MCP/CLI commits via `PRAGMA data_version`.

- **Prefer MCP tools** (`t3_*` and `t3://context/active`) when connected to `t3 mcp`.
- **Use CLI (`t3 ... --json`)** as fallback or in shell scripts/automation (pass `--json` to read commands for clean, ANSI-free JSON).

For the full parameter reference of all 21 MCP tools and CLI equivalents, see [references/tools.md](./references/tools.md).

---

## Standard Session Workflow

### 1. Start of Session (Orient Before Editing)
1. Read MCP resource **`t3://context/active`** (`resources/read`) for the active cycle, running timer, `in_progress` tasks, focus progress, and recent `handoff` notes.
   - CLI fallback: `t3 status --json`, `t3 cycle list --json`, `t3 list --status in_progress --json`.
2. Load full context for your target task via **`t3_get_task`** (`code`): it returns `description`, `checklist_items`, chronological `notes` (`note`, `decision`, `blocker`, `handoff`), and `time_entries`.
   - CLI fallback: `t3 checklist list <code> --json` and `t3 note list <code> --json`.
3. If active work should be time-tracked, start the timer with **`t3_timer`** (`action: "start"`, `code`, `note`) or `t3 start <code> -n "..."`. Starting a timer moves `backlog`/`todo` tasks to `in_progress` automatically.

### 2. During Execution (Checklist + Structured Work Log)
- **Update steps:** check off items as verified using **`t3_checklist`** (`action: "done"` or `"toggle"`, `item_id`) or `t3 checklist done <id>`.
- **Keep history intact (anti-patterns to avoid):**
  - Never overwrite `tasks.description` on every progress update; use `t3_update_task` with `append_description: true` only for permanent requirement/spec additions.
  - Never log synthetic `time_entries` (`t3_log`) just to store text notes without real elapsed work.
- **Record structured notes (`TaskNote`):** use **`t3_note`** (`action: "add"`, `code`, `kind`, `author`, `body`) or:
  ```bash
  t3 note add <code|id> "<message>" --kind <note|decision|blocker|handoff> --author <agent-name>
  ```
  - Always identify your `author` clearly (e.g. `antigravity`, `opencode`, `zed`, `claude`; empty defaults to `human`).
  - Use `kind: "decision"` for non-obvious design/architecture choices so future sessions do not re-litigate them.
  - Note payload text field is consistently **`body`** across domain, SQLite, JSON, CLI, and MCP.

### 3. Completion, Blockers & Handoff
- If blocked or stopping before completion, record an actionable **`blocker`** or **`handoff`** note containing:
  1. Files created/modified
  2. Commands/tests executed and exact outcomes
  3. Concrete next step or blocking dependency
- If stopping active work, stop the timer via **`t3_timer`** (`action: "stop"`) or `t3 stop`.
- Mark a task `done` (`t3_update_task_status` / `t3 done <code>`) only after verifying all acceptance criteria and checklist items are met.
- For daily/sprint wrap-up or standups, use **`t3_report`** and **`t3_review`** (`status` / `close`).

---

## Multi-Device Sync & Safety Rules

1. **Sync on demand only:** never invoke `t3_sync` automatically after every task edit. Run **`t3_sync`** (`action: "status"|"pull"|"push"|"sync"`) or `t3 sync` only when explicitly requested or at clear session boundaries. Note edits bump `tasks.updated_at` so LWW Git sync propagates them reliably.
2. **Never delete historical logs/tasks without intent:** deletes emit `sync_tombstones` that propagate across devices.
3. **Branch/test isolation when developing `t3` itself:** always test unmerged builds against `--db /tmp/test.db` or `T3_DB_PATH`, never against the live production `data.db`.
