# Plan: `t3` como Bitácora de Trabajo para Agentes de IA

> **Estado:** Fases 1 y 4 implementadas sobre `main` (pendientes Fases 2 y 3).  
> **Principio rector:** **TUI para el humano, MCP y CLI para el agente**, compartiendo una única base SQLite local con sincronización multi-dispositivo vía Git.

---

## Lo ya implementado (base actual)

- **Fase 1 — Paridad CRUD en MCP (`16` tools en [`internal/mcp/`](../internal/mcp/tools.go)):**
  - `t3_project` (`list | create | rename | delete`) y `t3_list_projects`
  - `t3_cycle` (`list | active | create | update | activate | close | delete`, con migración `next_cycle_id`)
  - `t3_list_tasks` (filtros + `search` + `limit`), `t3_get_task` (contexto completo con descripción, `checklist_items` y `time_entries`)
  - `t3_create_task` (con `cycle` y `checklist` iniciales), `t3_update_task` (incluye `append_description: true`), `t3_update_task_status`, `t3_move_task`, `t3_delete_task`
  - `t3_checklist`, `t3_agenda`, `t3_goal`, `t3_list_labels`, `t3_timer` (`note` en `start`), `t3_log` (`add | list | edit | delete`)
- **Fase 4 — Live reload en TUI vía `PRAGMA data_version`:**
  - [`Store.DataVersion`](../internal/storage/sqlite/store.go) + polling no bloqueante cada `2s` en [`internal/tui/update.go`](../internal/tui/update.go).
  - La TUI detecta commits externos hechos por `t3 mcp` o CLI sin tocar tu cursor (`navSeq`) ni resetear el detector de inactividad (`lastActivity`), y sin re-renderizar si no hubo cambios.

---

## Fase 2 — Bitácora de trabajo estructurada (`TaskNote`)

### Motivación de diseño
Evitar dos antipatrones comunes al usar un task tracker como memoria de agente:
- **No pisar `tasks.description`** en cada avance (destruye historial y timestamps).
- **No usar `time_entries`** para notas sin tiempo real (ensucia reportes de horas).

La bitácora vive en una entidad separada append-only con autor y tipo de entrada, dentro del detalle de la tarea (sin ensuciar la tabla principal de la TUI).

### 1. Dominio (`internal/domain/`)
- Nueva entidad `TaskNote`:
  - `ID int64`
  - `SyncID string` (UUIDv4 inmutable para sync multi-dispositivo)
  - `TaskID int64`
  - `Kind NoteKind`: `note` | `decision` | `blocker` | `handoff`
  - `Author string`: p. ej. `"human"`, `"antigravity"`, `"opencode"`, `"zed"` (default `"human"` si viene vacío)
  - `Body string`: contenido markdown/texto no vacío
  - `CreatedAt time.Time` (UTC RFC3339)
- Interfaz `NoteRepository` en `internal/domain/repository.go`:
  - `CreateNote`, `ListNotesByTask`, `GetNoteByID`, `DeleteNote`, `ReplaceTaskNotes` (para importación LWW en Git sync sin alterar `tasks.updated_at`).

### 2. SQLite + Migración (`internal/storage/sqlite/`)
- Nueva migración **`010_task_notes.sql`**:
  - Tabla `task_notes(id, sync_id, task_id, kind, author, body, created_at)` con `FOREIGN KEY (task_id) REFERENCES tasks(id) ON DELETE CASCADE` y `CHECK (kind IN ('note', 'decision', 'blocker', 'handoff'))`.
  - Índice por `(task_id, created_at)` y unique index por `sync_id`.
- En mutaciones (`CreateNote`, `DeleteNote`): usar **`bumpTaskUpdatedAtTx`** (igual que `task_checklists`) para garantizar que `tasks.updated_at` avance y el merge LWW en Git sync propague las notas nuevas.

### 3. Git Sync (`internal/service/sync_snapshot.go`)
- Extender `syncTaskFile` (`tasks/<sync_id>.json`) con un slice ordenado `Notes []syncTaskNote` (`sync_id`, `kind`, `author`, `body`, `created_at`).
- En `ImportFromDir`, cuando gana la versión remota por LWW (o se crea la tarea), sincronizar vía `ReplaceTaskNotes` sin alterar `tasks.updated_at`.
- Extender `TransferService` (JSON v2 + Markdown) si se desea incluir bitácora en export/import completos.

### 4. Servicio (`internal/service/note_service.go`)
- `NoteService`: `Add(ctx, ref, kind, author, body)`, `List(ctx, ref)`, `Delete(ctx, noteID)` con validación de `Kind`, `Body` no vacío y resolución por código/ID de tarea.

### 5. CLI, MCP y TUI
- **CLI (`internal/cli/note.go`):**
  - `t3 note add <code|id> <texto...> [--kind note|decision|blocker|handoff] [--author nombre]`
  - `t3 note list <code|id> [--json]`
  - `t3 note delete <note-id>`
- **MCP (`internal/mcp/`):**
  - Nueva tool **`t3_note`**: `action: add | list | delete`, `code`, `kind`, `author`, `body`, `note_id`.
  - Incluir `notes` (las entradas de bitácora ordenadas cronológicamente) dentro de la respuesta de **`t3_get_task`** para que el agente recupere descripción + checklist + bitácora + tiempo en una sola llamada.
- **TUI (`internal/tui/`):**
  - Nueva sección **Bitácora** dentro del panel de detalle (ciclo de `Tab`: `Checklist` → `Bitácora` → `Time Entries`).
  - Atajo para agregar nota rápida (`b` o `N` en detalle) y eliminar (`x`), mostrando badge de tipo (`[handoff]`, `[decision]`, `[blocker]`, `[note]`) y fecha/autor.

---

## Fase 3 — Reportes, Review, Sync y Contexto MCP

### 1. Nuevas tools MCP sobre servicios ya existentes (`internal/mcp/`)
- **`t3_report`**: expone `ReportService` (`period: today | yesterday | week` o `from`/`to`, filtros `project` y `cycle`) devolviendo resumen por proyecto/tarea, cumplimiento de estimación y tareas completadas. Útil para que el agente redacte standups, changelogs o cierre de sprint.
- **`t3_review`**: expone `ReviewService` (`action: status | close`, decisiones de arrastre `carry_over | backlog | done | keep`) para cierre de jornada asistido por IA.
- **`t3_sync`**: expone `SyncService` (`action: status | pull | push | sync`, `fetch: bool`).
  - **Nota de diseño:** mantener siempre `t3_sync` **bajo demanda explícita**, nunca automático dentro de cada `t3_create_task` o `t3_update_task`, para evitar latencia de red/Git y commits ruidosos en cada operación de tool.

### 2. MCP Resources (opcional, según soporte de clientes)
- Agregar soporte en `internal/mcp/server.go` para `resources/list` y `resources/read` sin dependencias externas:
  - **`t3://context/active`**: snapshot JSON liviano con proyecto/ciclo activo, cronómetro en curso, tareas `in_progress`, metas de foco del día y últimos `handoff` recientes.

---

## Protocolo recomendado para agentes (Skill `t3-manager` / OpenCode / Zed)

1. **Al arrancar una sesión de código:** consultar `t3_list_tasks` (`status: "in_progress"` o `cycle: "active"`) y `t3_get_task` sobre la tarea asignada para leer checklist y notas `handoff`/`decision` previas.
2. **Durante la ejecución:** activar `t3_timer` (`action: "start"`) si corresponde tracking real, marcar pasos en `t3_checklist`, y registrar decisiones de arquitectura relevantes en `t3_note` (`kind: "decision"`).
3. **Al cerrar o quedar bloqueado:** dejar un resumen accionable en `t3_note` (`kind: "handoff"` o `"blocker"`) con archivos tocados, checks corridos y próximo paso concreto antes de detener el timer.

---

## Criterio de verificación al retomar

- Sin nuevas dependencias externas en `go.mod` y sin imports de Charmbracelet fuera de `internal/tui`.
- Tests unitarios para migración `010_task_notes.sql`, bump de `tasks.updated_at`, roundtrip en `sync_snapshot_test.go`, handlers MCP en `internal/mcp/server_test.go` y UI de detalle en `internal/tui/tui_test.go`.
- Suite completa limpia: `make vet && go test -race -count=1 ./... && make build`.
