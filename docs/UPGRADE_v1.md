# Upgrade Guide — `v0.13` / `v0.14` → `v1.0.0`

This guide covers upgrading existing **t3 — Time & Task Tracker** workstations (formerly `tui-task-traker`) to `v1.0.0`, rolling back safely, and the versioning policy going forward.

## Breaking Changes

1. **Product identity:** Canonical name is **`t3 — Time & Task Tracker`** (legacy name `tui-task-traker` is retired from visible branding).
2. **Go module path:** Moved from `github.com/fdomerlo/tui-task-traker` to `github.com/fdomerlo/t3`.
   - Update installs to:
     ```bash
     go install github.com/fdomerlo/t3/cmd/t3@latest
     ```
3. **XDG directory paths (with safe legacy fallback):**
   - New default paths:
     - Database: `$XDG_DATA_HOME/t3/data.db` (`~/.local/share/t3/data.db`)
     - Sync repo: `$XDG_DATA_HOME/t3/sync-repo` (`~/.local/share/t3/sync-repo`)
     - Sync config: `$XDG_CONFIG_HOME/t3/sync.json` (`~/.config/t3/sync.json`)
     - Saved views: `$XDG_CONFIG_HOME/t3/views.json` (`~/.config/t3/views.json`)
   - **Precedence rule:** For each path independently, `t3` prefers the new `t3/` path if it exists, falls back to legacy `tui-task-traker/` if only the legacy path exists, and defaults to `t3/` on fresh installs. Legacy files are **never deleted or moved automatically**.
4. **Git sync snapshot contract (`meta.json`):**
   - Writes `format: "t3-git-sync"`, `schema_version: 2`, `min_compatible_version: 1`.
   - Snapshots from newer/incompatible versions are rejected **before** modifying local SQLite, and a `.pre-sync.<timestamp>.bak` backup is saved.

## Step-by-Step Upgrade

1. **Stop running instances** of `t3` (TUI and any MCP server process).
2. **Take a manual snapshot** (optional safety belt in addition to automatic pre-migration backups):
   ```bash
   t3 snapshot create ~/backups/t3-pre-v1.db --overwrite
   ```
3. **Install `t3 v1.0.0`** via release archive (matching your OS/arch from `checksums.txt`) or:
   ```bash
   go install github.com/fdomerlo/t3/cmd/t3@v1.0.0
   ```
4. **Verify version and health:**
   ```bash
   t3 version
   t3 doctor
   ```
   - `t3` automatically detects pending migrations (e.g. `011_time_budgets.sql`) on first open/write and writes `<data.db>.pre-migration.<YYYYMMDD-HHMMSS>.bak` before upgrading.
5. ***(Optional)* Migrate legacy XDG directories** when you are ready:
   ```bash
   mkdir -p ~/.local/share/t3 ~/.config/t3
   cp -a ~/.local/share/tui-task-traker/data.db ~/.local/share/t3/data.db
   cp -a ~/.config/tui-task-traker/sync.json ~/.config/t3/sync.json
   cp -a ~/.config/tui-task-traker/views.json ~/.config/t3/views.json
   cp -a ~/.local/share/tui-task-traker/sync-repo ~/.local/share/t3/sync-repo
   t3 doctor
   ```
   Remove `~/.local/share/tui-task-traker` and `~/.config/tui-task-traker` only after verifying everything works.
6. **If using Git multi-device sync:** Upgrade `t3` on all workstations before running `t3 sync` so every device speaks `schema_version: 2`.

## Rollback

If you need to revert to `v0.14.0` / `v0.13.0`:

1. Close `t3` TUI/MCP processes.
2. Restore your pre-upgrade backup (either `~/backups/t3-pre-v1.db` or the automatic `<data.db>.pre-migration.<timestamp>.bak`):
   ```bash
   t3 snapshot restore /path/to/data.db.pre-migration.<timestamp>.bak
   ```
3. Reinstall the previous binary tag and verify with `t3 list`.

## Versioning Policy

- **Binary & CLI/MCP (`SemVer`):** `MAJOR.MINOR.PATCH`.
  - Breaking changes to `--json` keys, MCP tool contracts, module path, or snapshot compatibility increment `MAJOR`.
  - Backward-compatible features and new optional fields/tools increment `MINOR`.
  - Bug fixes, hardening, and docs increment `PATCH`.
- **SQLite schema (`migrations/*.sql`):** Strictly append-only. Executed migrations are never renamed or renumbered. Automatic `VACUUM INTO` backups run before applying pending migrations to existing DBs.
- **Git sync format (`meta.json`):** Tracked independently via `schema_version` and `min_compatible_version`. Incompatible remote snapshots fail fast without mutating local SQLite.
