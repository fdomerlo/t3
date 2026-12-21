#!/usr/bin/env bash
set -euo pipefail

BIN="${1:-./bin/t3}"
if [ ! -x "${BIN}" ]; then
  echo "error: binary not found or not executable: ${BIN}" >&2
  exit 1
fi

TMP_ROOT="$(mktemp -d "${TMPDIR:-/tmp}/t3-smoke-XXXXXX")"
trap 'rm -rf "${TMP_ROOT}"' EXIT

export XDG_CONFIG_HOME="${TMP_ROOT}/config"
export XDG_DATA_HOME="${TMP_ROOT}/data"
export T3_DB_PATH="${TMP_ROOT}/data.db"
IMPORT_DB="${TMP_ROOT}/import.db"
SNAP_DIR="${TMP_ROOT}/snapshots"
EXPORT_JSON="${TMP_ROOT}/export.json"
mkdir -p "${XDG_CONFIG_HOME}" "${XDG_DATA_HOME}" "${SNAP_DIR}"

run() {
  "${BIN}" "$@"
}

assert_contains() {
  local haystack="$1"
  local needle="$2"
  local label="$3"
  if [[ "${haystack}" != *"${needle}"* ]]; then
    echo "FAIL [${label}]: expected output to contain '${needle}'" >&2
    echo "--- output ---" >&2
    echo "${haystack}" >&2
    exit 1
  fi
}

echo "[smoke] using binary: ${BIN}"
echo "[smoke] isolated temp root: ${TMP_ROOT}"

# 1. Version metadata
ver_out="$(run version)"
assert_contains "${ver_out}" "t3 " "version"
ver_json="$(run version --json)"
assert_contains "${ver_json}" '"version"' "version --json"

# 2. Project & active cycle
run project add OPS "Operations" >/dev/null
run cycle add "Sprint 1" --start 2026-12-01 --end 2026-12-14 --active >/dev/null

# 3. Capture & planning
add_out="$(run add "Smoke test task" -p OPS -e 2h --due today --label smoke)"
assert_contains "${add_out}" "OPS-1" "add task"
run move OPS-1 --cycle active >/dev/null

# 4. Checklist & structured work log note
cl_out="$(run checklist add OPS-1 "Verify flow")"
assert_contains "${cl_out}" "Verify flow" "checklist add"
cl_json="$(run checklist list OPS-1 --json)"
assert_contains "${cl_json}" '"Verify flow"' "checklist list --json"
cl_id="$(printf '%s' "${cl_json}" | sed -n 's/.*"id":[[:space:]]*\([0-9][0-9]*\).*/\1/p' | head -n1)"
if [ -z "${cl_id}" ]; then
  echo "FAIL [checklist id]: could not parse item id from ${cl_json}" >&2
  exit 1
fi
run checklist "done" "${cl_id}" >/dev/null

run note add OPS-1 "Smoke decision recorded" --kind decision --author smoke >/dev/null
note_json="$(run note list OPS-1 --json)"
assert_contains "${note_json}" "Smoke decision recorded" "note list --json"

# 4b. Relations & blocked flags
add2_out="$(run add "Smoke blocker" -p OPS)"
assert_contains "${add2_out}" "OPS-2" "add blocker task"
run relation add OPS-1 blocked_by OPS-2 >/dev/null
rel_json="$(run relation list OPS-1 --json)"
assert_contains "${rel_json}" "OPS-2" "relation list --json"
blocked_list="$(run list -p OPS --json)"
assert_contains "${blocked_list}" '"is_blocked": true' "list --json is_blocked"

# 4c. Projects, cycles, labels & sync status JSON
proj_json="$(run project list --json)"
assert_contains "${proj_json}" '"OPS"' "project list --json"
cyc_json="$(run cycle list --json)"
assert_contains "${cyc_json}" '"Sprint 1"' "cycle list --json"
lbl_json="$(run label list --json)"
assert_contains "${lbl_json}" '"smoke"' "label list --json"
sync_json="$(run sync status --json)"
assert_contains "${sync_json}" '"configured"' "sync status --json"

# 4d. Goals
run goal set --daily 2h >/dev/null
goal_json="$(run goal --json)"
assert_contains "${goal_json}" '"daily_goal_minutes": 120' "goal --json"

# 5. Timer + manual log (add, list, edit, delete)
run start OPS-1 -n "smoke run" >/dev/null
st_json="$(run status --json)"
assert_contains "${st_json}" '"active":true' "status --json active"
assert_contains "${st_json}" '"OPS-1"' "status --json code"
run stop >/dev/null
run log add OPS-1 --duration 30m -n "manual smoke entry" >/dev/null
log_json="$(run log list OPS-1 --json)"
assert_contains "${log_json}" "manual smoke entry" "log list --json"
manual_id="$(run log add OPS-1 --duration 10m -n "temp entry" | sed -n 's/.*entry #\([0-9][0-9]*\).*/\1/p')"
if [ -z "${manual_id}" ]; then
  echo "FAIL [log add id]: could not parse entry id" >&2
  exit 1
fi
run log edit "${manual_id}" --duration 15m -n "edited entry" >/dev/null
log_after_edit="$(run log list OPS-1 --json)"
assert_contains "${log_after_edit}" "edited entry" "log edit"
run log delete "${manual_id}" >/dev/null

# 6. Budget & burn-down
run budget set 1h --cycle active >/dev/null
budget_json="$(run budget show --cycle active --json)"
assert_contains "${budget_json}" '"target_minutes": 60' "budget show --json"
assert_contains "${budget_json}" '"burndown"' "budget burndown"

# 7. Agenda, report & daily review
agenda_json="$(run agenda --json)"
assert_contains "${agenda_json}" "OPS-1" "agenda --json"

report_json="$(run report --period week --cycle active --json)"
assert_contains "${report_json}" '"budget"' "report --json budget"

review_json="$(run review --json)"
assert_contains "${review_json}" '"pending_tasks"' "review --json"

# 8. Snapshot creation & restore into a separate DB
SNAP_FILE="${SNAP_DIR}/backup.db"
RESTORE_DB="${TMP_ROOT}/restored.db"
snap_out="$(run snapshot create "${SNAP_FILE}" --overwrite)"
assert_contains "${snap_out}" "backup.db" "snapshot create"
run --db "${RESTORE_DB}" snapshot restore "${SNAP_FILE}" >/dev/null
restore_list="$(run --db "${RESTORE_DB}" list -p OPS --json)"
assert_contains "${restore_list}" "OPS-1" "snapshot restore"

# 9. Export & import round-trip into a separate DB (including checklists, notes, relations, budgets)
run export --format json -o "${EXPORT_JSON}" >/dev/null
import_out="$(run --db "${IMPORT_DB}" import "${EXPORT_JSON}" --json)"
assert_contains "${import_out}" '"tasks_created": 2' "import --json"
import_list="$(run --db "${IMPORT_DB}" list -p OPS --json)"
assert_contains "${import_list}" "OPS-1" "imported task list"
import_budget="$(run --db "${IMPORT_DB}" budget list --json)"
assert_contains "${import_budget}" '"target_minutes": 60' "imported budget list"
import_cl="$(run --db "${IMPORT_DB}" checklist list OPS-1 --json)"
assert_contains "${import_cl}" "Verify flow" "imported checklist"
import_note="$(run --db "${IMPORT_DB}" note list OPS-1 --json)"
assert_contains "${import_note}" "Smoke decision recorded" "imported note"
import_rel="$(run --db "${IMPORT_DB}" relation list OPS-1 --json)"
assert_contains "${import_rel}" "OPS-2" "imported relation"

# 9b. Close day on IMPORT_DB (keeps primary DB state untouched for MCP check)
close_json="$(run --db "${IMPORT_DB}" review close --json)"
assert_contains "${close_json}" '"carried_over"' "review close --json"

# 9c. MCP stdio smoke
mcp_out="$(printf '%s\n%s\n%s\n%s\n' \
  '{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2024-11-05","capabilities":{},"clientInfo":{"name":"smoke","version":"1.0"}}}' \
  '{"jsonrpc":"2.0","id":2,"method":"tools/list"}' \
  '{"jsonrpc":"2.0","id":3,"method":"resources/list"}' \
  '{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"t3_list_tasks","arguments":{}}}' \
  | run mcp)"
assert_contains "${mcp_out}" '"t3_relation"' "mcp tools/list"
assert_contains "${mcp_out}" '"t3://context/active"' "mcp resources/list"
assert_contains "${mcp_out}" 'OPS-1' "mcp t3_list_tasks"

# 10. Health diagnostics (read-only)
doctor_json="$(run doctor --json)"
assert_contains "${doctor_json}" '"failed_count": 0' "doctor --json"

echo "[smoke] PASS"
