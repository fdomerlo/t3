# Changelog

All notable changes to **t3 — Time & Task Tracker** are documented in this file.
This project adheres to [Semantic Versioning](https://semver.org/).

## [Unreleased]

### Security & Integrity

- **Credential redaction & Git/rclone hardening (`T3-50`, `T3-49`):** Fixed `doctor.RedactSecrets` for multiple URLs and passwords containing `@`; sanitized `*url.Error` in CalDAV and remote/message output in CLI/MCP `sync`; hardened Git and `rclone` commands with `--` separators and exact `refs/heads/<branch>` matching; made local and `rclone` snapshots WAL-safe, atomic, and mode `0600` via `sqlite.SnapshotFile`.
- **SQLite concurrency, dates & indexes (`T3-48`):** Enabled `_txlock=immediate` and `_busy_timeout=5000`, moved `schema_migrations` check inside the migration transaction, fixed-width UTC timestamps with `julianday()` ordering, `domain.DateOnly` cycle dates, clamped timer stops, and added migration `013_indexes.sql`.
- **Git Sync snapshot schema v3 (`T3-51`, `T3-52`):** Added `time_budgets` (`budgets.json`) and `task_relations` tombstones, canonicalized `related` edges by `SyncID`, preserved `MinCompatibleVersion` in `resolveMetaConflict`, added JSONL conflict resolvers (`time_entries/*.jsonl`, `tombstones/*.jsonl`), merged concurrent `task_notes`, applied task tombstones before code collision checks, protected active local timers from tombstones, and bumped `tasks.updated_at` on `SetTaskLabels`.

### Added & Improved

- **Interactive TUI Label Picker (`T3-58` / `T3-39`):** Replaced free-text label inputs in task editing (`i`) and bulk labeling (`A`) with a reusable keyboard-first multi-select picker supporting `j/k`, `Space`, live filtering, and quick creation (`/`).
- **Safe local snapshot restore from `Ctrl+K` (`T3-59` / `T3-43`):** Added two-step verified restore (`PRAGMA integrity_check` + confirmation) with a clean close-restore-reopen loop in `internal/cli/root.go`.
- **Eisenhower Matrix polish (`T3-57`) & TUI fixes (`T3-56`, `T3-59`):** Fixed 2×2 Lip Gloss width overflow, uniform box heights with scroll window, Backlog+cycle `Enter` desync, `q` closing modals instead of quitting, `countByFilter` context accuracy, non-blocking I/O commands, `budgetTargetDirty` race, Bitácora wrapped-line click hit-testing, Doctor mouse wheel & sequence guard.
- **CLI, MCP, CalDAV & Services parity (`T3-53`, `T3-54`, `T3-55`, `T3-60`, `T3-61`):** Added `t3 log edit`/`delete`, atomic flag validation in `t3 edit`, multi-task positional `t3 move`, `[]` for empty `t3 relation list --json`, `is_blocked`/`blocked_by_count` in `t3 list --json` and `t3_list_tasks`, pre-migration backup notice on `stderr`, unified `writeJSON`/`writeCompactJSON`, `DisallowUnknownFields()` in MCP, snake_case `focus_progress` in `t3://context/active`, CalDAV `<C:expand>`/`VALARM`/all-day local TZ fixes and `doctor` checks.
- **Quality & cleanup (`T3-62`, `T3-63`):** Expanded CLI/MCP contract tests, `scripts/smoke-e2e.sh` (including `relation`, `goal`, `log edit/delete`, `review close`, and `t3 mcp` stdio smoke), added `shellcheck` and `staticcheck` to CI, removed dead code and obsolete root `demo.tape`, unified `--cycle` resolvers and `internal/xdg` helpers, and bumped fallback version to `v1.1.0`.

## [1.1.0] — 2026-12-20

### Added

- **Task relations (`T3-45`):** `012_task_relations.sql` (`blocked_by` / `related`), `RelationService`, CLI `t3 relation`, MCP `t3_relation` (22 tools total), TUI blocked badges and link/unlink modal.
- **CalDAV read-only calendar integration (`T3-46`):** Imports events from `$XDG_CONFIG_HOME/t3/caldav.json` (`T3_CALDAV_PASSWORD`) into daily Agenda.
- **Eisenhower Matrix (2×2):** Derived urgency/importance overlay (`E`) in the TUI.
- **TUI v1.1 modals & Backlog behavior (`T3-41`–`T3-43`, `T3-47`):** Added in-TUI `doctor`, `budget`, and `snapshot create` modals, pre-migration/pre-sync startup feedback, and Backlog view ignoring active cycle filtering.

### Changed

- **Legacy path fallback removed (`2ebd800`):** Removed automatic fallback to legacy `tui-task-traker/` XDG directories introduced temporarily in `v1.0.0`. Only `$XDG_DATA_HOME/t3/` and `$XDG_CONFIG_HOME/t3/` are used.

## [1.0.0] — 2026-12-20

### Breaking Changes

- **Identity & Go module rename:** The canonical product name is now **t3 — Time & Task Tracker** and the Go module path moved from `github.com/fdomerlo/tui-task-traker` to `github.com/fdomerlo/t3`. Update `go install` commands to `go install github.com/fdomerlo/t3/cmd/t3@latest`.
- **XDG paths (with safe legacy fallback):** New installations use `$XDG_DATA_HOME/t3/` (`data.db`, `sync-repo`) and `$XDG_CONFIG_HOME/t3/` (`sync.json`, `views.json`). Existing installations continue to fall back automatically to legacy `tui-task-traker/` paths without deleting data.

### Added

- **Time budgets & burn-down (`T3-13`–`T3-17`):** Project, cycle, and project+cycle budgets (`011_time_budgets.sql`), `BudgetService` with estimated-vs-actual and cycle burn-down series, `t3 budget` CLI (`list`/`show`/`set`/`delete`, `--json`), optional `budget` field in `t3 report --json` and `t3_report`, MCP tool `t3_budget` (21 tools total), and TUI Reports visualization.
- **Multi-platform release matrix & E2E smoke test (`T3-18`–`T3-21`):** Static `CGO_ENABLED=0` builds for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, and `windows/amd64` with SHA256 checksums, plus `scripts/smoke-e2e.sh` (`make smoke`) wired into CI and Release workflows. Fallback version bumped to `v1.0.0`.
- **Automatic pre-migration backups & diagnostics (`T3-22`–`T3-25`):** `VACUUM INTO` safety backups (`<data.db>.pre-migration.<timestamp>.bak`, `0600`) before pending schema migrations, upgrade tests from `v0.8`/`v0.10`/`v0.13` fixtures, and read-only `t3 doctor` (`--json` + URL credential redaction).
- **Sync hardening (`T3-26`–`T3-28`):** Versioned `meta.json` (`format`, `schema_version: 2`, `min_compatible_version: 1`), `ValidateSyncSnapshotMeta` with pre-sync backups (`<data.db>.pre-sync.<timestamp>.bak`), multi-device tests for skewed clocks/active timers/partial failures, and recovery runbook in `docs/ARCHITECTURE.md`.
- **CLI/MCP contracts & UX (`T3-29`–`T3-32`):** `--json` added to `t3 project list`, `t3 cycle list`, `t3 label list`, and new `t3 log list <code|id> [--json]`; TUI/CLI/MCP parity matrix documented; typed contract tests for JSON and MCP error codes; polished empty states and contextual Reports help.
- **Release documentation (`T3-37`):** Documented SemVer/DB/sync compatibility policy and recovery runbook in `docs/ARCHITECTURE.md` and `CHANGELOG.md` (the temporary `UPGRADE_v1.md` guide was later consolidated and removed in `T3-44`).

### Earlier Releases

- **v0.14.0:** Roadmap to `v1.0.0` and TUI cycle column.
- **v0.11.0–v0.13.0:** Structured work-log notes (`TaskNote`), MCP Fase 3 (`t3_report`, `t3_review`, `t3_sync`, `t3://context/active`), project selector/rename modals, and idempotent migration `008_sync_identity.sql`.
- **v0.10.0 and earlier:** Projects, cycles, tasks, labels, due dates, checklists, recurrence, daily agenda, focus goals & break alerts, Pomodoro, idle timer detection, daily review, multi-select batch actions, Git multi-device sync, snapshots/rclone, and JSON/Markdown transfer.
