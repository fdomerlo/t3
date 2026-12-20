# Changelog

All notable changes to **t3 — Time & Task Tracker** are documented in this file.
This project adheres to [Semantic Versioning](https://semver.org/).

## [1.0.0] — Unreleased (Release Candidate Ready)

### Breaking Changes

- **Identity & Go module rename:** The canonical product name is now **t3 — Time & Task Tracker** and the Go module path moved from `github.com/fdomerlo/tui-task-traker` to `github.com/fdomerlo/t3`. Update `go install` commands to `go install github.com/fdomerlo/t3/cmd/t3@latest`.
- **XDG paths (with safe legacy fallback):** New installations use `$XDG_DATA_HOME/t3/` (`data.db`, `sync-repo`) and `$XDG_CONFIG_HOME/t3/` (`sync.json`, `views.json`). Existing installations continue to fall back automatically to legacy `tui-task-traker/` paths without deleting data.

### Added

- **Time budgets & burn-down (`T3-13`–`T3-17`):** Project, cycle, and project+cycle budgets (`011_time_budgets.sql`), `BudgetService` with estimated-vs-actual and cycle burn-down series, `t3 budget` CLI (`list`/`show`/`set`/`delete`, `--json`), optional `budget` field in `t3 report --json` and `t3_report`, MCP tool `t3_budget` (21 tools total), and TUI Reports visualization.
- **Multi-platform release matrix & E2E smoke test (`T3-18`–`T3-21`):** Static `CGO_ENABLED=0` builds for `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, and `windows/amd64` with SHA256 checksums, plus `scripts/smoke-e2e.sh` (`make smoke`) wired into CI and Release workflows. Fallback version bumped to `v1.0.0`.
- **Automatic pre-migration backups & diagnostics (`T3-22`–`T3-25`):** `VACUUM INTO` safety backups (`<data.db>.pre-migration.<timestamp>.bak`, `0600`) before pending schema migrations, upgrade tests from `v0.8`/`v0.10`/`v0.13` fixtures, and read-only `t3 doctor` (`--json` + URL credential redaction).
- **Sync hardening (`T3-26`–`T3-28`):** Versioned `meta.json` (`format`, `schema_version: 2`, `min_compatible_version: 1`), `ValidateSyncSnapshotMeta` with pre-sync backups (`<data.db>.pre-sync.<timestamp>.bak`), multi-device tests for skewed clocks/active timers/partial failures, and recovery runbook in `docs/ARCHITECTURE.md`.
- **CLI/MCP contracts & UX (`T3-29`–`T3-32`):** `--json` added to `t3 project list`, `t3 cycle list`, `t3 label list`, and new `t3 log list <code|id> [--json]`; TUI/CLI/MCP parity matrix documented; typed contract tests for JSON and MCP error codes; polished empty states and contextual Reports help.
- **Upgrade guide & versioning policy (`T3-37`):** Added [`docs/UPGRADE_v1.md`](docs/UPGRADE_v1.md) and documented SemVer/DB/sync compatibility policy.

### Earlier Releases

- **v0.14.0:** Roadmap to `v1.0.0` and TUI cycle column.
- **v0.11.0–v0.13.0:** Structured work-log notes (`TaskNote`), MCP Fase 3 (`t3_report`, `t3_review`, `t3_sync`, `t3://context/active`), project selector/rename modals, and idempotent migration `008_sync_identity.sql`.
- **v0.10.0 and earlier:** Projects, cycles, tasks, labels, due dates, checklists, recurrence, daily agenda, focus goals & break alerts, Pomodoro, idle timer detection, daily review, multi-select batch actions, Git multi-device sync, snapshots/rclone, and JSON/Markdown transfer.
