# `t3` MCP & CLI Reference

## MCP Resource
- **`t3://context/active`** (`resources/list`, `resources/read`): lightweight JSON snapshot containing `generated_at`, `active_cycle`, `active_timer`, `in_progress_tasks`, `focus_progress`, and up to 5 recent `handoff` notes.

## MCP Tools (22)

| Tool | Purpose | Key Parameters |
| :--- | :--- | :--- |
| `t3_list_projects` | List projects (`key`, `name`) | *(none)* |
| `t3_relation` | List, add, or delete task relations (`blocked_by` / `related`) | `action` (`list\|add\|delete`), `code`, `kind`, `target_code` |
| `t3_project` | Create, rename, or delete empty projects | `action` (`list\|create\|rename\|delete`), `key`, `name` |
| `t3_cycle` | Manage sprints/cycles (`close` migrates open tasks) | `action` (`list\|active\|create\|update\|activate\|close\|delete`), `id`, `name`, `start_date`, `end_date`, `active`, `next_cycle_id` |
| `t3_list_tasks` | Query tasks with filters, search, `is_blocked`, and `blocked_by_count` | `project`, `status`, `cycle` (`active\|none\|<id>`), `due` (`today\|upcoming\|overdue\|YYYY-MM-DD`), `label`, `search`, `limit` |
| `t3_get_task` | Full context (`description`, `labels`, `relations`, `checklist_items`, `notes`, `time_entries`) | `code` *(required)* |
| `t3_create_task` | Create task (`INBOX` defaults to `backlog` unless due/status/project/cycle set) | `title` *(required)*, `project`, `description`, `priority`, `estimate_minutes`, `status`, `due`, `recurrence`, `labels`, `cycle`, `checklist` |
| `t3_update_task` | Update fields (`append_description: true` appends with `\n\n`) | `code` *(required)*, `title`, `description`, `append_description`, `estimate_minutes`, `priority`, `status`, `due`, `recurrence`, `labels`, `project`, `cycle` |
| `t3_update_task_status` | Transition status (`backlog\|todo\|in_progress\|done\|canceled`) | `code` *(required)*, `status` *(required)* |
| `t3_move_task` | Batch/single move across project, status, priority, cycle | `code` or `codes`, `project`, `status`, `priority`, `cycle` |
| `t3_delete_task` | Delete one or more tasks (records sync tombstones) | `code` or `codes` |
| `t3_list_labels` | List reusable labels | *(none)* |
| `t3_checklist` | Manage embedded checklist steps | `action` (`add\|list\|toggle\|done\|undone\|delete`), `code`, `title`, `item_id` |
| `t3_note` | Manage structured work log (`TaskNote`) | `action` (`add\|list\|delete`), `code`, `kind` (`note\|decision\|blocker\|handoff`), `author`, `body`, `note_id` |
| `t3_agenda` | Inspect daily agenda timeline or schedule `due_date` | `action` (`view\|plan`), `date`, `project`, `cycle`, `code`, `codes`, `target` |
| `t3_goal` | Inspect or set daily/weekly focus goals & break interval | `action` (`status\|set`), `daily_minutes`, `weekly_minutes`, `break_every_minutes` |
| `t3_budget` | Inspect, list, set, or delete project/cycle time budgets and burn-down | `action` (`list\|show\|set\|delete`), `project`, `cycle`, `target_minutes` |
| `t3_report` | Time & completion report by project/task (includes `budget` & burn-down when filtered by project/cycle) | `period` (`today\|yesterday\|week\|custom`), `from`, `to`, `project`, `cycle` |
| `t3_review` | Daily review status or close workday carry-over | `action` (`status\|close`), `project`, `cycle`, `decisions`, `carry_all_pending`, `stop_active_timer` |
| `t3_sync` | Explicit on-demand Git/rclone sync | `action` (`status\|pull\|push\|sync`), `fetch` |
| `t3_timer` | Start, resume, stop, or inspect active timer | `action` (`start\|resume\|stop\|status`), `code`, `note` |
| `t3_log` | Add, list, edit, or delete manual time entries | `action` (`add\|list\|edit\|delete`), `code`, `entry_id`, `duration`, `minutes`, `note` |

### CLI `--json` Read Contract

All CLI read commands support clean, ANSI-free `--json` output: `t3 status --json`, `t3 list --json`, `t3 project list --json`, `t3 cycle list --json`, `t3 label list --json`, `t3 checklist list <code> --json`, `t3 note list <code> --json`, `t3 relation list <code> --json`, `t3 log list <code> --json`, `t3 agenda --json`, `t3 goal --json`, `t3 budget [list|show] --json`, `t3 report --json`, `t3 review --json`, `t3 sync status --json`, `t3 doctor --json`, and `t3 version --json`.

## Common CLI Equivalents
- Tasks: `t3 list [--project P] [--status S] [--cycle active] [--json]`, `t3 add "<title>" -p PROJ -s todo`, `t3 edit <code> ...`, `t3 move <code>... [status]`, `t3 done <code>`
- Checklist: `t3 checklist add <code> "<step>"`, `t3 checklist list <code> [--json]`, `t3 checklist done <id>`
- Relations: `t3 relation add <src> <blocked_by|related> <dst>`, `t3 relation list <code> [--json]`, `t3 relation delete <src> <kind> <dst>`
- Work log (`Bitácora`): `t3 note add <code> "<body>" --kind <note|decision|blocker|handoff> --author <name>`, `t3 note list <code> [--json]`, `t3 note delete <id>`
- Timer & logs: `t3 start <code> -n "<note>"`, `t3 stop`, `t3 status --json`, `t3 log add <code> --duration 30m -n "<note>"`, `t3 log list <code> [--json]`, `t3 log edit <id> --duration 45m [-n "<note>"]`, `t3 log delete <id>`
- Planning, budgets & diagnostics: `t3 agenda --date today [--json]`, `t3 goal [set] [--json]`, `t3 budget [list|show|set|delete] [--json]`, `t3 report --period week [--json]`, `t3 review`, `t3 sync [status|pull|push]`, `t3 doctor [--json]`
