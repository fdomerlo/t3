# Plan de Integración — `feat-git-sync` sobre `main` (`v0.8.1`)

## Descripción del Objetivo

Integrar la sincronización multi-dispositivo vía Git (diseñada en [`docs/PLAN.md`](PLAN.md) y prototipada sobre `v0.5.0` en la rama `feat-git-sync`, commit `79b4e3a`) directamente desde la rama **`main` (`v0.8.1`, `9e28850`)**, **sin romper ninguna funcionalidad de `v0.6.0`–`v0.8.1`** y garantizando fidelidad completa para las entidades agregadas después de `v0.5.0`.

> [!NOTE]
> **Por qué construir desde `main` (`v0.8.1`) minimiza errores:**
> - En `main` ya existen migraciones `005`–`007` (`task_checklists`, `recurrence`, `focus_settings`), `AgendaService`, `GoalService`, `ChecklistService`, multiselección/acciones masivas, `AssignTaskToProject`, mouse en TUI y `TransferService` con `Recurrence`/`Checklist`.
> - Rebasar `feat-git-sync` (`v0.5.0`) ciegamente produciría pérdidas silenciosas de `recurrence`, `checklist` y `focus_settings` durante `sync`.
> - Los **13 archivos nuevos** de `feat-git-sync` (`79b4e3a`) están desacoplados y pueden reutilizarse vía `git show feat-git-sync:<ruta>` como base probada sobre `main`.

```mermaid
flowchart LR
    M["main (v0.8.1 / 9e28850)\ndocs/PLAN.md + docs/IMPLEMENTATION_PLAN.md"] --> B["rama feat/git-sync-v08\n(desde main)"]
    F["feat-git-sync (79b4e3a)\n13 archivos reutilizables"] -. "git show + adaptación v0.8.1" .-> B
    B --> V["make vet + go test -race ./...\n+ make build"]
```

---

## Mapa de Reutilización vs Adaptación desde `feat-git-sync` (`79b4e3a`)

### Archivos reutilizables directamente (sin conflictos con `main`)
Pueden traerse desde `feat-git-sync` (`79b4e3a`) como punto de partida y luego ampliarse donde aplique:
- `internal/domain/sync.go`
- `internal/sync/config/config.go` y `internal/sync/config/config_test.go`
- `internal/sync/git/git.go` y `internal/sync/git/git_test.go`
- `internal/service/sync_service.go`
- `internal/storage/sqlite/sync.go` y `internal/storage/sqlite/sync_test.go` *(adaptando `taskSelectCols`, `UpsertTaskBySyncID` y `GetTaskBySyncID` a `Recurrence` y `ChecklistProgress` de `main`)*
- `internal/service/sync_snapshot.go`, `sync_snapshot_test.go`, `sync_conflict.go`, `sync_service_test.go` *(adaptados a `Recurrence`, `Checklist` y `FocusSettings`)*

### Archivos de `main` que requieren integración cuidadosa (`21` superpuestos)

| Área | Qué cambió en `main` (`v0.6.0`–`v0.8.1`) | Qué ajustar al integrar `t3 sync` |
| :--- | :--- | :--- |
| **Migraciones** | Ya existen `005_task_checklists.sql`, `006_task_recurrence.sql`, `007_focus_goals.sql` | Usar **`008_sync_identity.sql`** (no `005`) |
| **`internal/domain`** | `Task.Recurrence`, `Task.Checklist`, `ChecklistRepository`, `FocusGoalRepository`, `AssignTaskToProject` | Sumar `SyncID`, `DeviceID`, `SyncRepository` y `ReplaceTaskChecklist` sin perder campos |
| **`internal/storage/sqlite`** | `store.go` ya extrajo `nextTaskCodeTx` y lee `recurrence` + `ChecklistProgress`; `checklist.go` maneja `task_checklists` | Incluir `sync_id` + `recurrence` en queries/scanners; **actualizar `tasks.updated_at` en mutaciones de `checklist.go`** |
| **`internal/service/transfer_service.go`** | Ya soporta `DueDate`, `Recurrence`, `Labels` por tarea y `Checklist` | Solo sumar `ExportBundle.Labels` global y subir `Version: 2` (retrocompat v1) |
| **`internal/mcp/tools.go`** | Ya usa `s.clock().UTC()` en `ParseDueDate` | **No tocar** (ya corregido en `main`) |
| **`internal/cli/root.go`** | Cablea `AgendaSvc`, `GoalSvc`, `ChecklistSvc`, `TransferSvc`, `Version` | Sumar `SyncSvc` y flags/opts de test preservando todos los servicios de `main` |
| **`internal/tui/*`** | Overlays `agendaOpen`, `reportsOpen`, `goalOpen`, `bulkSelection`, `mouse.go`, header con versión | Tecla `S` está libre en `main:keys.go`; sumar `modeSyncInit`, `Ctrl+K`, `renderFooter` y respetar overlays + `mouse.go` |
| **`README*.md` y `docs/*`** | Documentan `v0.6.0`–`v0.8.1` | Fusionar secciones de `t3 sync` sin borrar docs de `v0.6.0`–`v0.8.1` |

---

## Puntos Críticos de Implementación (Hallazgos en `main`)

> [!IMPORTANT]
> **1. `task_checklists` y LWW (`updated_at`):**
> En `main:internal/storage/sqlite/checklist.go`, `AddChecklistItem`, `ToggleChecklistItem`, `UpdateChecklistItem` y `DeleteChecklistItem` no actualizan `tasks.updated_at`. Al implementar Fase 1, las 4 operaciones deben actualizar `tasks.updated_at` dentro de la misma transacción SQLite; de lo contrario, marcar un ítem de checklist en un dispositivo no ganará el LWW frente a otro equipo.

> [!IMPORTANT]
> **2. Reasignación de proyecto (`AssignTaskToProject`):**
> En `v0.7.1`, mover una tarea a otro proyecto actualiza `project_id`, `code` y `updated_at`. Al importar por `sync_id`, cuando cambia `Code`, `ImportFromDir` debe borrar el `code` anterior de `taskByCode` antes de ejecutar `UpsertTaskBySyncID`.

> [!WARNING]
> **3. Rama de trabajo recomendada:**
> Antes de empezar la Fase 0 en código, crear una rama desde `main` (ej. `git checkout -b feat/git-sync-v08`), implementar las Fases 0–5 de [`docs/PLAN.md`](PLAN.md), validar la suite completa y recién ahí decidir el merge a `main` y el push a `origin`.

---

## Plan de Verificación

### Tests Automatizados
```bash
make vet
go test -race -count=1 ./...
make build
./bin/t3 --version
```

### Verificación Manual Recomendada
1. Abrir una base SQLite existente de `v0.8.1` (con tareas recurrentes, checklists, labels y `focus_settings`) y verificar migración limpia a `008_sync_identity.sql`.
2. Conectar dos directorios locales contra un repo bare (`git init --bare`) mediante `t3 sync init` y verificar:
   - Tareas concurrentes + colisión de códigos `CORE-N`.
   - Modificación de checklist y recurrencia en paralelo.
   - Metas de foco (`focus_settings.json`), sesiones de tiempo (`time_entries/<device_id>.jsonl`) y tombstones.
   - Flujo completo en TUI (`S`, `Ctrl+K`, `modeSyncInit`) junto a Agenda (`a`), Checklists (`c`/`v`), Metas (`O`) y Mouse.
