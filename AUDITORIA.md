# Auditoría Técnica Integral — `t3` (Time & Task Tracker)

**Fecha:** 2026-12-21  
**Base revisada:** `main` @ `71ae10f` (2 commits por delante del tag `v1.1.0` / `2860dfa`)  
**Alcance:** Revisión completa de solo lectura sobre todo el repositorio (`cmd/`, `internal/`, `scripts/`, `.github/`, migraciones SQL, documentación y `skill/`), contrastada contra las 47 tareas marcadas `done` en T3 (`T3-1`..`T3-47`).  
**Estado:** Ningún archivo de código ni documentación existente fue modificado. Este documento constituye el informe previo y plan de acción ejecutable.

---

## 1. Resumen Ejecutivo y Estado Base

- **Tamaño del código Go (sin tests):** ~36.565 LOC.
- **Estado de verificación automática:** `go vet ./...` y `go test -race ./...` pasan al 100% (11 paquetes con tests; `cmd/t3` e `internal/doctor` sin tests directos).
- **Tareas en T3 revisadas:** 47 tareas cerradas (`T3-1`..`T3-47`, todas en estado `done`).
- **Diagnóstico global:** La arquitectura en capas es limpia y el baseline de CI/tests es sólido, pero la aceleración entre `v1.0.0 → v1.1.0 → HEAD` dejó:
  1. **Brechas críticas de sincronización Git:** `time_budgets` ausente por completo del árbol Git, `task_relations` sin tombstones (resurrección de borrados y aristas `related` duplicadas), pérdida de `task_notes` concurrentes por LWW de archivo completo, ausencia de conflict resolver para `time_entries/*.jsonl` / `tombstones/*.jsonl`, y `resolveMetaConflict` destruyendo `MinCompatibleVersion`.
  2. **Riesgos de concurrencia y seguridad:** transacciones `BEGIN DEFERRED` bajo WAL multi-proceso (bypass de `busy_timeout`), carrera de arranque en migraciones, `RedactSecrets` roto para múltiples URLs y passwords con `@`, fugas de credenciales en errores de `caldav`/`git`/`sync status`, y snapshot temporal world-readable (`0644`) con TOCTOU en `rclone`.
  3. **Desvíos reales contra tareas cerradas en T3:** `T3-39` se cerró con la Matriz de Eisenhower en lugar del selector de etiquetas; `T3-43` solo implementa crear snapshot (no restaurar desde TUI); `T3-46` no implementa bloqueo de tiempo de foco y MCP `t3_agenda` descarta el resultado de CalDAV; `T3-47` tiene un bug en `countByFilter`.
  4. **Bugs en la nueva Matriz de Eisenhower y TUI:** tecla `q` sale de toda la aplicación en `eisenhower.go` y `doctor.go`; overflow horizontal de 4 columnas en 2×2; cursor off-screen sin scroll; panic potencial en `bulk.go:424`; 5 llamadas I/O bloqueantes en `Update()`; 4 modales nuevos sin reserva en `visibleTaskRows()`.
  5. **Deriva documental:** conteos desactualizados de migraciones (11 vs 12) y tools MCP (20/21 vs 22), enlace roto a `docs/UPGRADE_v1.md`, sección `v1.1.0` faltante en `CHANGELOG.md`, y ausencia de documentación para Eisenhower, `t3 relation` y CalDAV.

---

## 2. Punto 1 — Comparativa contra Tareas Realizadas en T3 (`T3-1`..`T3-47`)

| Tareas T3 | Área | Estado real | Brechas / Bugs verificados (CLI / TUI / MCP) |
| :--- | :--- | :--- | :--- |
| **`T3-39`** | Selector de etiquetas en lugar de escritura libre | **INCUMPLIDA** *(cerrada con otra feature)* | Cerrada con nota #74 describiendo la Matriz de Eisenhower 2×2. En toda la TUI el alta/edición de labels sigue siendo escritura libre: `editLabelsInput` (`internal/tui/update.go:1717, 1791`), `batchLabelInput` (`internal/tui/bulk.go:349-388, 536-542`) y quick-capture (`internal/tui/model.go:1167-1197`). Además, el commit `7b55cc0` tiene mensaje engañoso (*"feat: add labels clasification to Eisenhower Matrix"*), cuando en realidad añade wiring de CalDAV + Eisenhower sin usar labels (`classifyEisenhower` en `internal/tui/eisenhower.go:59-74` usa solo `DueDate` y `Priority`). |
| **`T3-43`** | Snapshots locales (crear/restaurar) desde `Ctrl+K` | **PARCIAL** | Solo implementa **crear** (`internal/tui/snapshot.go`). Restaurar es un texto estático (`snapshot.go:128`) pidiendo cerrar la TUI y correr `t3 snapshot restore <ruta>`. Además, `updateSnapshotCreateMode` hace `os.Stat` síncrono (`snapshot.go:73`) y `modeSnapshotCreate` falta en `visibleTaskRows()` (`model.go:951-1025`). |
| **`T3-46`** | Integración CalDAV (importar eventos + bloquear foco) | **PARCIAL + BUGS** | Eventos read-only integrados en CLI `t3 agenda` (`internal/cli/agenda.go:127-134, 176-214, 273-290`) y TUI Agenda (`internal/tui/agenda.go:491-508`). **Sin bloqueo de tiempo de foco** (quedaron símbolos muertos `WorkStart`, `WorkEnd`, `MinFocusMinutes`, `DefaultWorkStart/End/MinFocusMn`, `ParseClock` en `internal/calendar/caldav.go:29-31, 44-47, 132-139`). **MCP `t3_agenda` ejecuta la petición HTTP bloqueante y descarta `CalendarEvents`/`CalendarError`** (`internal/mcp/tools.go:1471-1519`). Sin flags CLI, sin check en `doctor` y sin documentación de `caldav.json` / `T3_CALDAV_PASSWORD`. |
| **`T3-47`** | Backlog sin filtro de ciclo activo | **CON BUG** | `matchesContext` sí omite ciclo en `FilterBacklog` (`model.go:817`), pero `countByFilter(mode)` (`internal/tui/model.go:902-920`) llama a `m.matchesContext(t)` evaluando `m.filterMode != FilterBacklog` (la pestaña *actual*) en lugar del argumento `mode`. Resultado: desde Activas/Todas muestra `Backlog (0)`, y al entrar a Backlog saltan los contadores de las 3 pestañas. |
| **`T3-45`** | Relaciones entre tareas (`blocked_by` / `related`) | **PARCIAL** | Implementada en SQLite/Service/CLI/MCP/TUI. Gaps: `t3 relation list --json` devuelve `"relations": null` vacío (`internal/cli/relation.go:67-76`); ni `t3 list --json` (`internal/cli/list.go:21-150`) ni `t3_list_tasks` (`internal/mcp/tools.go:810-895`) exponen `is_blocked`/`blocked_by_count`; sin tombstones en Git Sync (resurrección de borrados) y con aristas `related` duplicadas por normalizar con `TaskID` local en vez de `SyncID`; `TransferService` no auto-detecta `TaskRelationRepository` (`transfer_service.go:242-261`) y en `ConflictNew` enlaza a tareas preexistentes (`978-1002`); `relations.go:23,68,116` usa `SelectedTask()` en lugar de `DetailTask()`; ausente en `smoke-e2e.sh` y docs. |
| **`T3-13`..`T3-17`, `T3-40`** | Presupuestos y burn-down | **PARCIAL EN SYNC/TUI** | Operativos en SQLite, Service, CLI, MCP y TUI. Gaps: **`time_budgets` ausente por completo en Git Sync** (`sync_snapshot.go`, `sync_conflict.go`, `domain/sync.go`) pese a tener `sync_id` en `011_time_budgets.sql`; ausente en Markdown transfer; truncamiento DST en burn-down (`budget_service.go:412`); `modeBudget` ausente en `visibleTaskRows()`; race en `budgetListLoadedMsg` (`update.go:811-818`); `palette.go:117` sugiere atajo `"b"` inexistente en modo normal. |
| **`T3-1`..`T3-7`** | Bitácora `TaskNote` | **BRECHAS EN SYNC/TUI** | Operativa en todas las capas. Brechas: notas concurrentes entre dispositivos se pierden por LWW de archivo completo (`sync_conflict.go:53-77`, `sync_snapshot.go:1226-1247`); en TUI el clic en líneas envueltas del cuerpo de una nota no la selecciona (`view.go:980`); borrar la última nota deja el foco en `Bitácora (0)` aunque exista checklist (`update.go:2051-2065`). |
| **`T3-8`, `T3-9`, `T3-11`, `T3-12`** | MCP Fase 3 (`t3_report`, `t3_review`, `t3_sync`, `t3://context/active`) | **CON BUGS** | `t3://context/active` (`internal/mcp/resources.go:118-170`) serializa `*service.FocusProgress` sin tags JSON (PascalCase + `time.Duration` en nanosegundos) y hace N+1 queries en notas (`135-156`). `t3_sync` y `t3 sync` (bare) no pueden usar `rclone` (`cli/root.go:169-182` nunca pasa `WithSyncRcloneBackend`). `t3_review close` difiere en defaults respecto a CLI `t3 review close` (`carry_all_pending` y `stop_active_timer`: `false` vs `true`). |
| **`T3-24`, `T3-41`** | `t3 doctor` y Modal Doctor TUI | **CON BUGS** | `RedactSecrets` (`internal/doctor/doctor.go:280-301`) falla con múltiples URLs y passwords con `@`; no verifica `caldav.json` ni advierte migraciones desconocidas/futuras. En TUI: `q` cierra toda la app (`doctor.go:59` pisa línea `79`), `modeDoctor` falta en `visibleTaskRows()`, `doctorViewport` no se redimensiona en `WindowSizeMsg`, rueda de mouse muerta (`mouse.go:14`), recarga `r` sin sequence guard. |
| **`T3-29`, `T3-31`** | Contratos `--json` y MCP | **PARCIAL** | Todos los comandos CLI de lectura tienen `--json`, pero faltan 9 en `internal/cli/contracts_test.go` (`version`, `goal`, `review`, `review close`, `note list`, `checklist list`, `budget list`, `relation list`, `sync status`). `internal/mcp/tools.go:28-33` no usa `DisallowUnknownFields()`, invalidando en runtime el `"additionalProperties": false` de todos los schemas. Faltan `t3 log edit`/`delete` en CLI y un comando de inspección individual equivalente a `t3_get_task`. Deriva de nombres: `*_seconds` vs `*_sec`, `*_hms` vs `*_human`. |
| **`T3-20`** | `scripts/smoke-e2e.sh` | **PARCIAL** | No cubre `t3 relation`, smoke stdio de `t3 mcp`, `t3 goal`, `t3 review close`, `t3 log list --json`, `label/project/cycle list --json`, `sync status --json`, ni aserciones de checklists/notas tras export/import. |
| **`T3-42`** | Avisos de backup pre-migración / pre-sync | **PARCIAL** | En CLI no-TUI los avisos pre-migración se silencian (`internal/cli/root.go:118-130`, `snapshot.go:37`). En TUI `StartupNotice` dura solo 4–8s y `truncateText` puede recortar el timestamp de la ruta en terminales angostas. |
| **Commits `7b55cc0` / `71ae10f`** | Matriz de Eisenhower (2×2) | **TUI-ONLY CON BUGS** | `q` cierra toda la app (`eisenhower.go:155` pisa `209`); overflow de 4 columnas en 2×2 (`355-367`); cursor sale de pantalla sin scroll (`177, 322`); cajas desalineadas con `+N más` (`346-352`); desync Backlog+ciclo en `Enter` (`199-205`); `E` fuera de `KeyMap`/Help y colisiona con `EditTask` (`keys.go:254`); tab `Activas` sigue marcada (`view.go:240`); `countByFilter` y `SavedView` ignoran `matrixFilter`; sin mouse, CLI, MCP ni docs. |

---

## 3. Punto 2 — Inconsistencias y Bugs por Capa

### 3.1 SQLite y Concurrencia (`internal/storage/sqlite/`)

- **[HIGH] Carrera de arranque en migraciones (`migrations.go:199-231`):** `SELECT COUNT(*) FROM schema_migrations` se ejecuta *fuera* de la transacción y luego abre `BEGIN DEFERRED`. Dos procesos concurrentes (TUI + MCP/CLI) ven `exists == 0` y el segundo falla re-aplicando `ALTER TABLE`. *Fix:* `BEGIN IMMEDIATE` con el check dentro de la transacción.
- **[HIGH] `BEGIN DEFERRED` bajo WAL ignora `busy_timeout` (`store.go:81-94`):** Todas las escrituras usan `db.BeginTx(ctx, nil)` (`DEFERRED`), leen primero y luego intentan escalar a write lock. En SQLite WAL multi-proceso, esa escalada devuelve `SQLITE_BUSY` **inmediatamente** sin esperar los 5.000 ms de `busy_timeout`. *Fix:* `_txlock=immediate` o `BEGIN IMMEDIATE` para transacciones de escritura.
- **[HIGH] Ordenamiento léxico roto por `time.RFC3339Nano` (`store.go:2025-2027, 2064`, `sync.go:89`, `notes.go:88`):** `RFC3339Nano` recorta ceros finales. Como ASCII `'Z'` (90) > `'.'` (46), `'...00Z' > '...00.5Z'` resulta `TRUE` en SQLite. Afecta `sync_tombstones` (`deleted_at >=`), `GetLatestTimeEntry`, `ORDER BY created_at` en notas, y fuerza full table scans en `ListTimeEntriesInRange`/`ListCompletedTasksInRange` (`store.go:1734-1884`), dejando `idx_time_entries_started_at` sin usar.
- **[HIGH] `SetTaskLabels` no actualiza `tasks.updated_at` (`labels.go:93-142`):** A diferencia de `checklist.go` y `notes.go`, nunca invoca `bumpTaskUpdatedAtTx`. Las ediciones de solo-labels (incluyendo bulk `A`) son descartadas silenciosamente por Git Sync LWW.
- **[HIGH] `RestoreSnapshot` pierde commits WAL no checkpointed (`snapshot.go:199-245`):** Copia únicamente `data.db` para generar `.bak` y luego elimina `-wal` y `-shm`. *Fix:* checkpoint o `VACUUM INTO` antes de borrar los sidecars.
- **[HIGH] `CreateSnapshotWithOptions(..., Overwrite: true)` destruye el snapshot previo antes de `VACUUM INTO` (`snapshot.go:64-74`):** Ejecuta `os.Remove(absDest)` antes de `VACUUM INTO` y no aplica `chmod 0600`. *Fix:* `VACUUM INTO` temporal + `chmod 0600` + `os.Rename`.
- **[HIGH] `ApplyTombstone(SyncEntityTask)` borra timers activos locales (`sync.go:510-513`):** `DELETE FROM tasks` hace `ON DELETE CASCADE` sobre `time_entries` incluyendo el timer activo (`ended_at IS NULL`). Además, para `project/INBOX` omite borrar el proyecto (`532`) pero igualmente inserta el tombstone (`552`).
- **[MEDIUM] Desfase UTC en `Cycle.StartDate`/`EndDate` (`store.go:400-401, 546-547, 2038-2040`, `sync.go:179-180, 195-196`):** `formatDate` llama `t.UTC().Format(time.DateOnly)` sin envolver en `domain.DateOnly`, desplazando 1 día atrás las medianoches locales en zonas UTC+.
- **[MEDIUM] Trampa de clock-skew en `time_entries` (`store.go:1209-1219, 1303, 1363, 1584, 1644`):** `StartTimer`/`StopActiveTimer` no hacen clamp `now >= started_at`. Si se persiste `ended_at < started_at`, `UpdateTimeEntry` y `DeleteTimeEntry` ejecutan `existing.Validate()` y bloquean para siempre editar/borrar la entrada rota.
- **[MEDIUM] Colisión potencial en `nextTaskCodeTx` tras `CORE`→`INBOX` (`store.go:1066-1081`):** Filtra por `WHERE project_id = ? AND SUBSTR(...)`. Si se crea un nuevo proyecto con clave `CORE`, `MAX` da 0 y colisiona con `CORE-1` heredados de la migración `009`.
- **[MEDIUM] `isUniqueViolation` mal atribuida (`store.go:407, 451, 687`, `sync.go:184, 200, 303, 337`, `relations.go:47`):** Colisiones de `sync_id` se reportan como `ErrActiveCycleExists`, `task code` duplicado o `ErrRelationExists`.
- **[MEDIUM] Otros gaps SQLite:** `UpdateCycle` ignora `Status` (`store.go:530-559`); `UpdateTask` omite `Validate()` e ignora campos silenciosamente (`880-952`); URIs `file:` no-memory tratadas como rutas locales (`store.go:46-63`); faltan `PRAGMA busy_timeout` en `InspectMigrations`/`VerifyDatabaseIntegrity`; `seedDefaultProject` sin `ON CONFLICT DO NOTHING` (`store.go:189-214`); índices faltantes en `tasks(completed_at)` y `time_budgets(cycle_id)`.

### 3.2 Seguridad (`doctor`, `calendar`, `sync/git`, `sync/rclone`, `cli/sync`)

- **[CRITICAL/HIGH] `RedactSecrets` con fugas (`internal/doctor/doctor.go:280-301`):** El bucle reinicia en índice `0` y hace `break` en la primera URL sin `@`, filtrando credenciales de cualquier URL posterior (e incluso tras redactar la primera a `***`). Además usa `strings.Index(rest, "@")` en lugar de `LastIndex`, filtrando passwords que contienen `@` (`https://user:p@ss@host` → `https://***@ss@host`).
- **[HIGH] Fuga de credenciales en errores CalDAV (`internal/calendar/caldav.go:104, 203-205`):** Envuelve `*url.Error` con `%w` conteniendo la URL sin redactar (`user:pass@`), exponiéndola en `Agenda.CalendarError` (CLI tabla, `--json` y TUI).
- **[HIGH] Fuga de credenciales e inyección de flags en Git (`internal/sync/git/git.go:137, 198, 202, 568`):** `runWithEnv` incluye `args` y `stderr` crudos en el error; faltan `--` antes de `remoteURL` en `ls-remote`, `clone` y `remote add/set-url`.
- **[HIGH] Match por prefijo de rama en `git.go:196-197`:** `strings.Contains(headsOut, "refs/heads/"+branch)` hace que `main` matchee `refs/heads/main-v2` o `maintenance`.
- **[HIGH] TOCTOU y snapshot world-readable en `rclone` (`internal/sync/rclone/rclone.go:86, 92-103, 111`):** Crea temp en `os.TempDir()`, lo borra y deja que `VACUUM INTO` recree un archivo con umask (`0644`) en `/tmp`. Además `PushWithOutput` abre la DB con `sqlite.Open` mutándola durante un push, y falta `--` antes del remoto en `copyto`.
- **[MEDIUM] `st.Remote` sin redactar en `t3 sync status` y MCP `t3_sync`** (`internal/cli/sync.go:263-276`, `internal/mcp/tools_workflow.go:457-474`).

### 3.3 Git Sync y Transfer (`internal/service/`)

- **[CRITICAL] `time_budgets` ausente de Git Sync (`sync_snapshot.go:203-216`, `sync_conflict.go:20-41`, `domain/sync.go:13-19`):** Nunca se exportan, importan ni registran tombstones. La columna `sync_id` de `011_time_budgets.sql` es hoy peso muerto.
- **[CRITICAL] `task_relations` resucita borrados y duplica aristas `related` (`sync_snapshot.go:629-663, 1342-1375`, `sync_conflict.go:180-209`, `sqlite/relations.go:16-18, 63-91`):** Sin `SyncEntityRelation` ni tombstones. Además, `related` se canonicaliza por `TaskID` entero local en vez de `SyncID`, generando pares inversos `(X,Y)` y `(Y,X)` con distinto `SyncID` entre dispositivos.
- **[CRITICAL] `meta.json` `schema_version` no incrementado + `resolveMetaConflict` corrupto (`sync_snapshot.go:20-26`, `sync_conflict.go:258-272`):** No se subió `SyncSnapshotSchemaVersion` al agregar `relations.json` (v1.0.0 lo ignora y falla en rebase). `resolveMetaConflict` inicializa `winner` con `MinCompatibleVersion: 0`, borrándolo en empates y silenciando errores de `json.Unmarshal`.
- **[CRITICAL] Falta conflict resolver para `time_entries/*.jsonl` y `tombstones/*.jsonl` (`sync_conflict.go:20-41`):** Ediciones/borrados cross-device en archivos ajenos (`reconcileForeignTimeEntryFiles`) provocan `git.ErrConflict` irresoluble.
- **[CRITICAL] Pérdida de `task_notes` concurrentes (`sync_conflict.go:53-77`, `sync_snapshot.go:1226-1247`):** Aunque cada nota tiene `SyncID`, la resolución LWW es por archivo de tarea completo y `ReplaceTaskNotes` descarta las notas del lado más antiguo.
- **[HIGH] Falsa colisión de códigos en sync (`sync_snapshot.go:1075-1279`):** Los tombstones de tareas se aplican *después* de procesar `incomingTasks`, causando renumeración espuria cuando un dispositivo borra y reutiliza el último código correlativo.
- **[HIGH] Regex de recurrencia rota en Markdown transfer (`transfer_service.go:1143, 1203, 1350-1355`):** `mdTagRe` omite `recur|recurrence`. El `case` queda muerto y `[recur:daily]` se concatena literalmente al título al reimportar. Además, Markdown omite `Budgets` y `Relations`.
- **[HIGH] Bugs en `TransferService`:** No auto-detecta `TaskRelationRepository` (`242-261`); `ConflictUpdate` olvida `et.Checklist` (`793-838`); `ConflictNew` resuelve relaciones contra toda la DB en vez de `importedTasksByCode` (`978-1002`); permite `TargetMinutes == 0` (`936`); `--project` inexistente exporta bundle vacío sin error (`322`).
- **[MEDIUM] Otros gaps de Sync:** `writeJSONAtomic` usa sufijo fijo `.tmp` en vez de `os.CreateTemp` (`sync_snapshot.go:1563`); `SyncService.Init` persiste `sync.json` antes de validar/importar/pushear (`sync_service.go:275-277`); `ensureDeviceID` ignora error de `config.Save` (`608`); label tombstones bloquean re-creación para siempre (`sync_snapshot.go:793, 819`); `resolveProjectConflict` favorece el nombre más largo, revirtiendo renames cortos (`sync_conflict.go:138-145`).

### 3.4 Servicios y CalDAV (`internal/service/`, `internal/calendar/`)

- **[HIGH] `ParseICS` corrompe eventos con `VALARM` (`caldav.go:254-277`):** No controla profundidad `BEGIN:VALARM`/`END:VALARM`; el `SUMMARY`/`DURATION` de la alarma sobrescribe al del `VEVENT`.
- **[HIGH] Eventos all-day (`VALUE=DATE`) sangran al día adyacente (`caldav.go:332-335`, `agenda_service.go:144-147, 267-281`):** Se parsean en UTC (`00:00Z`), por lo que en UTC-3 los eventos all-day de mañana caen en hoy.
- **[HIGH] Eventos recurrentes (`RRULE`) invisibles (`caldav.go:168-178`):** La query `REPORT` omite `<C:expand start="..." end="..."/>` (RFC 4791 §9.6.5); los servidores devuelven solo el `VEVENT` maestro con `DTSTART` histórico que luego se filtra.
- **[MEDIUM] Otros bugs CalDAV:** `parseICSLine` rompe con `:`/`;` dentro de parámetros entre comillas (`310-325`); `parseICSDuration` acepta `"P"`, `"PT"`, `"PT15"` y usa `24h` en vez de `AddDate` (`381-424`); `TZID` Windows/no-IANA caen silenciosamente a `time.Local` (`340-346`); `BuildAgenda` traga `ctx.Err()` en `CalendarError` (`agenda_service.go:267-270`).
- **[HIGH] `ReviewService.CloseDay` (`review_service.go:228-327`):** Detiene el timer activo *antes* de validar `input.Decisions` (`231-258`) y llama `s.tasks.UpdateTaskStatus` directo en `ActionDone`, saltándose la generación de recurrencia (`315-327`).
- **[HIGH] `BudgetService` burn-down truncado en DST (`budget_service.go:412`):** `int(endDay.Sub(startDay).Hours()/24) + 1` pierde 1 día al cruzar cambio de horario primavera. También marca `IsFuture: true` en ciclos cerrados (`479`) y excluye canceladas de `EstimatedMinutes` pero incluye su tiempo en `Tracked` (`336-364`).
- **[MEDIUM] `RelationService` (`relation_service.go`):** `SummaryByTask` (`246-254`) trata un `TargetTaskID` faltante como abierto (blocker fantasma); `Add` (`101-130`) devuelve orden distinto al guardado cuando se invierte `related`; `Remove` no normaliza en service; `ListByTaskID` (`164`) hace `ListTasks` completo; TOCTOU entre check de ciclos y `AddRelation`.
- **[MEDIUM] `Task`/`Timer`/`Project`/`Cycle`:** `spawnNextRecurrence` copia `CycleID` incluso si el ciclo está cerrado (`task_service.go:283`); `ResumeLast` con timer activo crea un segmento duplicado de brecha 0 (`timer_service.go:203-214`); `StartTimer` permite iniciar en `done`/`canceled`; `TrimActiveTimer` no rechaza `endAt > now`; `ProjectService.Update`/`Delete` ignoran ID numérico pese a firma `keyOrID` (`project_service.go:82-88`); `CycleService.Create` usa fecha UTC en lugar de local (`cycle_service.go:55`); `AssignTask` permite asignar a ciclos cerrados.
- **[LOW] Atomicidad:** `ImportFromDir`, `TransferService.Import`, `BatchUpdate`, `BatchDelete`, `CreateTask`, `UpdateTask`, `PlanTasks` y `CloseDay` realizan múltiples escrituras sin una transacción envolvente.

### 3.5 CLI & MCP (`internal/cli/`, `internal/mcp/`)

- **[HIGH] `t3 edit` con escritura parcial no atómica (`internal/cli/edit.go:63-147`):** Persiste `UpdateTask` en línea 98 *antes* de validar `--priority` (116) y `--status` (127). Un `--status invalido` deja los demás cambios guardados.
- **[HIGH] `t3 mcp` descarta `Options.Clock` y `Options.Location` (`internal/cli/mcp.go:21-39`).**
- **[HIGH] `decodeToolArgs` ignora `"additionalProperties": false` (`internal/mcp/tools.go:28-33`):** Usa `json.Unmarshal` en vez de `DisallowUnknownFields()`.
- **[MEDIUM] `t3 move` multi-tarea con estado posicional roto (`internal/cli/move.go:31`):** Solo chequea `len(args) == 2`; `t3 move T1 T2 done` falla tratando `done` como tarea.
- **[MEDIUM] `t3_agenda` ignora `cycle: "none"` silenciosamente (`internal/mcp/tools.go:1463-1470`).**
- **[MEDIUM] Errores JSON-RPC inconsistentes:** `handleBudget` (`tools_workflow.go:169`) devuelve `-32602` mientras las demás tools devuelven `IsError: true`; `resources/read` (`server.go:321-324`) mapea *todos* los errores (incluso DB) a `-32602` en vez de `-32002`/`-32603`.
- **[MEDIUM] Timezone y formato JSON:** `cli/log.go:88` y `cli/project.go:88` usan `.Local()` en vez de `rt.location`; `SetEscapeHTML(false)` omitido en `version.go`, `report.go`, `review.go`, `sync.go`, `transfer.go`; `t3_log` y `t3_relation` devuelven el `code` crudo cuando se pasa ID numérico.

### 3.6 TUI (`internal/tui/`)

- **[CRITICAL] `q` cierra toda la aplicación en lugar de cerrar el modal** en `eisenhower.go:155` (sombra línea `209`) y `doctor.go:59` (sombra línea `79`).
- **[CRITICAL] Panic potencial por slice out-of-bounds en `bulk.go:424`:** `m.projects[m.batchProjectIdx]` no tiene guarda de límite superior si un refresh externo reduce `m.projects`. Índices también sin guarda en `update.go:2412, 2447`, `palette.go:187` y `budget.go:235`.
- **[HIGH] 5 llamadas de I/O bloqueante dentro de `Update()`:** `update.go:3247` y `3486` (invocan `m.syncSvc.Status` con subproceso `git`), `update.go:868` (`viewStore.Load`), `palette.go:514` (`viewStore.Save`), `snapshot.go:73` (`os.Stat`).
- **[HIGH] 4 modales nuevos omitidos de `visibleTaskRows()` (`model.go:951-1025`):** `modeBudget`, `modeDoctor`, `modeSnapshotCreate` y `modeRelation` empujan feedback/footer/ayuda fuera de pantalla. Además `WindowSizeMsg` (`update.go:665-690`) no redimensiona sus inputs ni `doctorViewport`.
- **[HIGH] Bugs de `relations.go`:** Usa `m.SelectedTask()` en lugar de `m.DetailTask()` (`relations.go:23, 68, 116`); `detailRelations` no se limpia al cambiar/cerrar detalle (`update.go:1697, 2097, 2315, 2544, 3002`); errores de carga tragados silenciosamente (`update.go:302-306, 404-412`).
- **[HIGH] Bugs en `eisenhower.go`:** Overflow de 4 columnas en 2×2 (`355-367`), altura desigual con `+N más` (`346-352`), cursor off-screen sin scroll (`177, 322`), desync Backlog+ciclo al abrir con `Enter` (`199-205`), `E` hardcoded fuera de `KeyMap`/Help y colisiona con `EditTask`, header deja `Activas` activa (`view.go:240`), `SavedView` no limpia `matrixFilter`.
- **[MEDIUM] Mouse hit-testing (`mouse.go`):** Sin soporte en `modeEisenhower`, `modeDoctor` (rueda muerta pese a `MouseWheelEnabled=true`), `modePalette`, `modeBudget`, `modeRelation`, `modeSnapshotCreate`; tabs de Reports no clickeables; offsets Y hardcoded en `project_menu.go:295` y `mouse.go:453`; clic en separador split enfoca detalle (`mouse.go:130-136`).

---

## 4. Punto 3 — ¿Unificar Migraciones (`001`–`012`)?

**Veredicto: NO unificar ni reemplazar `001`–`012` en un único archivo inicial.**

### Por qué NO hacerlo en una app ya liberada (`v1.0.0` / `v1.1.0`)
1. **Rompe `schema_migrations` (`migrations.go:201`):**
   - Si se reutiliza `001_init.sql`, toda DB existente ya tiene `'001_init.sql'` registrada y **omitirá** el nuevo archivo completo (crash en runtime + `doctor` reportando `OK`).
   - Si se renombra (ej. `001_baseline.sql`), toda DB `v1.0/v1.1` ejecutará un backup `.pre-migration.*.bak` innecesario y `CREATE TABLE IF NOT EXISTS` no aplicará columnas faltantes de `ALTER TABLE` (`due_date`, `recurrence`, `sync_id`, `device_id`) en DBs previas.
2. **Rompe la protección histórica de `008_sync_identity.sql` (`migrations.go:258-313`):** Necesaria para estaciones afectadas por el incidente `005`→`008`.
3. **`009_default_project_inbox.sql` es migración de datos stateful:** Renombra `CORE`→`INBOX` y emite tombstone; no es DDL puro.
4. **Rompe tests de regresión (`upgrade_test.go`, `sync_test.go`):** Verifican upgrades reales desde snapshots `v0.8`, `v0.10` y `v0.13`.
5. **Costo irrelevante:** Las 12 migraciones suman ~180 líneas SQL y se aplican en <2 ms sobre una DB nueva.

### Estrategia recomendada para una DB sólida desde el primer uso
1. Mantener `001`–`012` **estrictamente inmutables (append-only)**.
2. Endurecer el runner en `migrations.go`: verificar `schema_migrations` dentro de `BEGIN IMMEDIATE`, agregar `PRAGMA busy_timeout = 5000` en `InspectMigrations`, y reportar versiones desconocidas/futuras en `t3 doctor`.
3. Agregar **`013_indexes.sql`** con los índices faltantes:
   - `CREATE INDEX IF NOT EXISTS idx_tasks_completed_at ON tasks(completed_at) WHERE completed_at IS NOT NULL;`
   - `CREATE INDEX IF NOT EXISTS idx_time_budgets_cycle_id ON time_budgets(cycle_id);`
4. Solo en un eventual `v2.0` (40+ migraciones) considerar un *dual-path baseline* (DB nueva ejecuta baseline y siembra `001`..`0NN` en `schema_migrations`; DBs existentes siguen la ruta incremental).

---

## 5. Punto 4 — Referencias a `tui-task-traker` / `tui-task-tracker`

- **Código Go, scripts, `skill/` y `.github/`:** **0 referencias** (limpiadas en commit `2ebd800`).
- **Documentación del repositorio:** Solo en `CHANGELOG.md:10-11` (entrada histórica de `v1.0.0`). *Ojo:* la línea 11 sigue afirmando que existe fallback automático a `tui-task-traker/`, lo cual dejó de ser cierto tras `2ebd800` y debe aclararse en la sección `v1.1.0`.
- **Instancia viva de T3 (fuera del repo):** El proyecto `T3` en la base local aún se llama `"tui-task-tracker"` (`{"key":"T3","name":"tui-task-tracker"}`). Recomendación manual: `t3 project rename T3 "t3 — Time & Task Tracker"`.
- **Referencias legítimas a `CORE`:** Conservadas intencionalmente en `009_default_project_inbox.sql` (para upgrades pre-`v0.10`) y nombres de variables locales en tests.

---

## 6. Punto 5 — Código Obsoleto, Muerto y Duplicado

- **Archivo duplicado en raíz:** `demo.tape` (guion obsoleto de v0.2) duplica `assets/demo.tape` (usado por `Makefile`).
- **TUI (`internal/tui/`):**
  - `EisenhowerQuadrant.shortTag()` (`eisenhower.go:44-55`) — 0 callers.
  - `case "q":` inalcanzables (`eisenhower.go:209`, `doctor.go:79`).
  - 7 opciones `WithClock`/`WithLocation`/`WithPomodoroDurations`/`WithNotifier`/`WithIdleThreshold`/`WithViewStore`/`WithBell` (`model.go:131-188`) — duplicadas por `tui.Config`, 0 callers.
  - `taskTableWidth()` (`model.go:936-942`) — 0 callers.
  - `case modeIdlePrompt:` inalcanzable (`update.go:1106`) y chequeo redundante (`mouse.go:14-19`).
  - Rama `if/else` idéntica en `goals.go:199-203`.
- **CalDAV (`internal/calendar/caldav.go`):** `DefaultWorkStart`, `DefaultWorkEnd`, `DefaultMinFocusMn`, `Config.WorkStart`, `Config.WorkEnd`, `Config.MinFocusMinutes`, `Config.InsecureSkipTLS`, `Provider`, `ParseClock` (`lines 29-31, 44-47, 62-64, 132-139`).
- **Services (`internal/service/`):** `ReviewService.projects` (`review_service.go:107, 133, 141`), `SyncService.now`/`WithSyncClock` (`sync_service.go:80, 132-137, 188`), `TaskService.CreateProject`/`ListProjects` (`task_service.go:88-102`), `LabelOption` (`label_service.go:14`), `case "recur", "recurrence":` inalcanzable (`transfer_service.go:1350-1355`), aliases redundantes `syncSnapshotFormat`/`syncSnapshotSchemaVersion` (`sync_snapshot.go:24-25`).
- **Domain / Storage / Sync / MCP:** `ParseCycleStatus` (`domain/models.go:35`), `GetRelationBySyncID` (`domain/repository.go:107`, `sqlite/relations.go:126`), `EmbeddedMigrationNames` (`migrations.go:47`), `DefaultRepoDir` (`sync/config/config.go:89`), `Server.initialized` (`mcp/server.go:79, 280`), `label.Validate()` inalcanzable (`sqlite/labels.go:116-119`), `rclone.EnvRemote`/`DefaultRemote` duplicando `config`, y métodos internos filtrados en `domain/repository.go` (`ListTaskLabels`, `ListLabelsForTasks`, `ChecklistProgressForTasks`, `GetCycleBySyncID`, `GetNoteByID`, `RecordTombstone`).
- **Duplicación estructural:**
  - 4 copias de resolución `--cycle` en `internal/cli/` (`budget.go:254`, `review.go:147`, `report.go:38`, `move.go:125`) en lugar de reusar `CycleService.ResolveFilter`.
  - `writeJSON` escondido en `budget.go:353` + `writeSyncJSON` + 9 bloques `json.NewEncoder` inline inconsistentes.
  - 4 copias de resolución de rutas XDG entre `internal/sync/config/config.go` e `internal/calendar/caldav.go`.

---

## 7. Aportes Adicionales de Senior Go Engineer

1. **God Object en `internal/tui/`:** `update.go` tiene **3.641 LOC**, `model.go` **1.589 LOC** (148 campos, 36 `InputMode`, 23 `textinput.Model`, 5 `viewport.Model`) y `view.go` **1.523 LOC**. Conviene dividir `update.go` por modo y agrupar `Model` en sub-structs (`detailState`, `syncState`, `reportState`, `matrixState`, `filterState`).
2. **Bloat en `domain/repository.go` + falta de `TxManager`:** 12 interfaces / 62 métodos implementados por `*sqlite.Store`, sin un contrato `WithTx(ctx, fn)` para garantizar atomicidad en operaciones multi-repositorio de `service`.
3. **Versión fallback desfasada:** `DefaultVersion = "v1.0.0"` (`internal/version/version.go:12`, `Makefile:8`) estando ya en tag `v1.1.0` + 2 commits.
4. **CI y calidad estática:** `.github/workflows/ci.yml` solo prueba en `ubuntu-latest` (sin macOS/Windows pese al matrix de `release.yml`), y no corre `shellcheck scripts/smoke-e2e.sh` ni `staticcheck`.
5. **Deriva documental:**
   - `README.md` y `README.es.md`: tabla MCP lista **20 tools** (faltan `t3_budget` y `t3_relation`); falta documentar Eisenhower, `t3 relation`, CalDAV y modales TUI v1.1.
   - `docs/ARCHITECTURE.md`: dice **11 migraciones** (son 12) y **21 tools** (son 22), omite `BudgetService`/`RelationService`/`internal/doctor`/`internal/calendar`, y marca `doctor` como *CLI-only*.
   - `docs/PROJECT_FOUNDATION.md`: conserva mención a `roadmap` eliminado y omite entidades/paquetes `v1+`.
   - `CHANGELOG.md`: falta sección `v1.1.0`/Unreleased y mantiene enlace roto a `docs/UPGRADE_v1.md` (eliminado en `T3-44`).
   - `skill/.agents/skills/t3-manager/references/tools.md`: omite `relations` en `t3_get_task` y subcomandos CLI nuevos.

---

## 8. Plan de Acción Priorizado (18 Tareas Atómicas → T3)

| Fase | Orden | Prioridad | Est. | Tarea atómica |
| :--- | :---: | :---: | :---: | :--- |
| **P0 — Seguridad y Datos** | 1 | `urgent` | 45m | `[Auditoría][Seguridad]` Corregir redacción de credenciales en doctor, caldav, git y sync status |
| **P0 — Seguridad y Datos** | 2 | `high` | 60m | `[Auditoría][SQLite]` Usar BEGIN IMMEDIATE, migraciones atómicas y corregir timestamps/fechas |
| **P0 — Seguridad y Datos** | 3 | `high` | 45m | `[Auditoría][Datos]` Blindar snapshots locales y rclone (WAL-safe, atómico, 0600) |
| **P1 — Sync, Transfer y Servicios** | 4 | `high` | 75m | `[Auditoría][Sync]` Agregar `time_budgets` y tombstones de `task_relations` a Git Sync |
| **P1 — Sync, Transfer y Servicios** | 5 | `high` | 75m | `[Auditoría][Sync]` Resolver conflictos en `time_entries/*.jsonl`, fusionar notas y proteger timers |
| **P1 — Sync, Transfer y Servicios** | 6 | `high` | 50m | `[Auditoría][Transfer]` Corregir regex recurrencia MD, `ConflictUpdate` checklists y relaciones |
| **P1 — Sync, Transfer y Servicios** | 7 | `high` | 60m | `[Auditoría][Service]` Corregir bugs en Review, Budget, Relation, Timer, Project y Cycle |
| **P1 — Sync, Transfer y Servicios** | 8 | `high` | 75m | `[Auditoría][CalDAV]` Corregir parser ICS (`VALARM`, all-day TZ, `RRULE`) y exponer en MCP y doctor |
| **P1 — TUI & MCP Críticos** | 9 | `high` | 75m | `[Auditoría][TUI]` Corregir bugs críticos: tecla `q`, `countByFilter`, panic bulk, layout y blocking I/O |
| **P1 — TUI & MCP Críticos** | 10 | `high` | 60m | `[Auditoría][MCP]` Corregir `t3://context/active`, `DisallowUnknownFields`, clock y rclone |
| **P2 — Paridad, UX y Contratos** | 11 | `medium` | 60m | `[Auditoría][TUI]` Corregir layout 2×2, scroll, cursor y atajos de Matriz de Eisenhower |
| **P2 — Paridad, UX y Contratos** | 12 | `medium` | 75m | `[Auditoría][T3-39]` Implementar selector interactivo de etiquetas en TUI (edición y bulk) |
| **P2 — Paridad, UX y Contratos** | 13 | `medium` | 50m | `[Auditoría][TUI]` Completar/aclarar restore de snapshots (`T3-43`) y corregir mouse/Budget race |
| **P2 — Paridad, UX y Contratos** | 14 | `medium` | 60m | `[Auditoría][CLI]` Corregir `t3 edit` atómico, `t3 move` multi-tarea, `relation --json` y `t3 log edit/delete` |
| **P2 — Paridad, UX y Contratos** | 15 | `medium` | 50m | `[Auditoría][Calidad]` Ampliar tests de contrato (`--json`/MCP), `smoke-e2e.sh` y linters en CI |
| **P3 — Limpieza, Docs y Refactor** | 16 | `low` | 45m | `[Auditoría][Limpieza]` Eliminar código muerto, `demo.tape` duplicado, helpers repetidos y actualizar versión |
| **P3 — Limpieza, Docs y Refactor** | 17 | `low` | 45m | `[Auditoría][Docs]` Alinear README, CHANGELOG, ARCHITECTURE, PROJECT_FOUNDATION y skill con v1.1+ |
| **P3 — Limpieza, Docs y Refactor** | 18 | `low` | 90m | `[Auditoría][Refactor]` Modularizar `internal/tui/update.go` (3.6k LOC) y desagregar `Model` (148 campos) |
