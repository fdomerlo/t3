# Plan de Implementación — Sincronización Multi-Dispositivo vía Git (`t3 sync`) sobre `main` (`v0.8.1`)

Este documento define el diseño determinista, las decisiones cerradas (ADRs) y las fases de implementación para agregar sincronización multi-dispositivo basada en un repositorio Git privado (GitHub o cualquier remoto Git) a **CLI y TUI** en `tui-task-traker` (`t3`), partiendo del estado actual de `main` (`v0.8.1`, migraciones `001`–`007`).

> **Base reutilizable:** existe una implementación previa completa sobre `v0.5.0` en la rama local `feat-git-sync` (`79b4e3a`). Los módulos autocontenidos (`internal/sync/config/*`, `internal/sync/git/*`, `internal/domain/sync.go`, `internal/service/sync_service.go`) pueden traerse directamente desde `feat-git-sync` vía `git show feat-git-sync:<ruta>` y adaptarse a las entidades de `v0.8.1` según este plan.

---

## 1. Objetivo

Permitir que un único usuario trabaje con `t3` desde múltiples equipos (PC de escritorio, laptop, etc.), incluso offline de forma cruzada, cumpliendo cuatro metas:

1. **Historial completo y auditable:** cada sincronización queda versionada en Git (diffs legibles en JSON, trazabilidad y rollback gratuito).
2. **Trabajo cruzado con merge real:** editar tareas distintas, checklists, recurrencias o registrar tiempo en dos equipos offline debe fusionarse automáticamente sin perder datos.
3. **Configuración simple y sin scripts externos:** conectar un equipo toma un único comando (`t3 sync init <url>`) o formulario en la TUI, reutilizando las credenciales Git/SSH ya configuradas en el sistema.
4. **Paridad CLI + TUI:** toda herramienta indispensable de sincronización (`init`, `status`, `pull`, `push`, `sync`) debe ser operable desde la TUI sin salir a la terminal ni romper las vistas de `v0.8.1` (Agenda, Reportes, Metas de foco, Multiselección y Mouse).

---

## 2. Decisiones Cerradas (ADRs)

Las siguientes decisiones quedan fijadas para evitar re-discusiones durante la implementación.

### ADR-1: Backend principal = Git + JSON determinista particionado (Propuesta 2A)
- **Decisión:** sincronizar el estado mediante archivos JSON/JSONL deterministas particionados por entidad en un repositorio Git privado, aplicando `git pull --rebase` y `git push`.
- **Razón:** frente a subir el binario SQLite (`rclone` o Git LFS), JSON particionado permite historial legible y auto-merge nativo en Git cuando dos equipos editan entidades distintas offline. Frente a un event-sourcing completo, reduce drásticamente el esfuerzo y la superficie de bugs.
- **Compatibilidad:** el backend `rclone` existente en `internal/sync/rclone` **se conserva intacto** y sigue seleccionable mediante `--backend rclone` o `sync.json`.

### ADR-2: Delegar transporte y autenticación en el binario `git` del sistema (`os/exec`)
- **Decisión:** no agregar `go-git` ni SDKs de GitHub a `go.mod`; invocar `git` del `$PATH` mediante `os/exec`, igual que `internal/sync/rclone` invoca `rclone`.
- **Razón:**
  - Mantiene el binario estático chico y libre de dependencias de red/criptografía externas.
  - Hereda automáticamente `~/.ssh/`, `ssh-agent`, `~/.ssh/config`, `gh auth setup-git` y cualquier `credential.helper` del sistema.
  - `t3` **nunca** solicita, lee ni persiste tokens, PATs ni contraseñas.

### ADR-3: Configuración persistente en XDG (`sync.json`) + `t3 sync init` nativo
- **Decisión:** reemplazar la necesidad de scripts externos o exportar variables en cada shell por un archivo de configuración XDG (`$XDG_CONFIG_HOME/tui-task-traker/sync.json`, fallback `~/.config/tui-task-traker/sync.json`) creado y mantenido por `t3 sync init` (CLI) y su formulario equivalente en la TUI (`modeSyncInit`).
- **Precedencia de configuración:**
  1. Flags CLI (`--backend`, `--remote`, `--branch`, `--repo-dir`).
  2. Variables de entorno (`T3_SYNC_BACKEND`, `T3_SYNC_REMOTE`, `T3_SYNC_BRANCH`, `T3_SYNC_DIR`; y `T3_RCLONE_REMOTE` si el backend resuelto es `rclone`).
  3. Archivo `$XDG_CONFIG_HOME/tui-task-traker/sync.json`.
  4. Defaults (`backend: "rclone"` solo si no hay `sync.json` y se invoca legacy `push`/`pull` con `rclone`; `branch: "main"`; `local_dir: "$XDG_DATA_HOME/tui-task-traker/sync-repo"`).
- **Esquema de `sync.json`:**
  ```json
  {
    "backend": "git",
    "remote": "git@github.com:usuario/t3-data.git",
    "branch": "main",
    "local_dir": "/home/usuario/.local/share/tui-task-traker/sync-repo",
    "device_id": "workstation-a1b2c3d4",
    "include_views": true
  }
  ```
- **Generación de `device_id`:** se genera una única vez en `init` como `<hostname-sanitizado>-<8-hex-aleatorios>` (minúsculas `[a-z0-9-]`) y se persiste en `sync.json`.

### ADR-4: Identidad estable (`sync_id` UUIDv4) + Tombstones para borrados
- **Decisión:** introducir un `sync_id` (UUIDv4 generado con `crypto/rand` de stdlib, sin dependencias nuevas) en `tasks`, `cycles` y `time_entries`, más una tabla `sync_tombstones` para registrar eliminaciones (migración `008_sync_identity.sql`, dado que `main` ya utiliza `001`–`007`).
- **Razón:**
  - Los `id` enteros autoincrementales y los códigos correlativos (`CORE-15`) son locales a cada base SQLite. Si dos equipos offline crean una tarea en `CORE`, ambos producirían `CORE-15`.
  - Sin tombstones, una tarea borrada en la PC volvería a aparecer al hacer `pull` desde la laptop.
- **Identidad por entidad:**
  - `Project`: identificado por `key` (única, ej. `CORE`, `OPS`).
  - `Label`: identificado por `name` (único en minúsculas).
  - `Cycle`: identificado por `sync_id` (UUIDv4).
  - `Task`: identificado por `sync_id` (UUIDv4). Incluye `Recurrence` y `Checklist` embebida.
  - `TimeEntry`: identificado por `sync_id` (UUIDv4) + `device_id` de origen.
  - `FocusSettings`: singleton (`id = 1`) resuelto por LWW usando `updated_at`.
- **Resolución determinista de colisión de `code` (`CORE-15` creado offline en dos equipos o tras `AssignTaskToProject`):**
  - Como cada archivo se nombra `tasks/<sync_id>.json`, **no hay conflicto de archivo en Git**.
  - Al importar en SQLite, pre-cargar todas las tareas entrantes ordenadas por `(created_at, sync_id)` y reservar los códigos entrantes para evitar doble renumeración en una misma tanda.
  - Si un `code` entrante está ocupado por otra tarea con distinto `sync_id`: conserva el código la tarea con menor `created_at` UTC (desempate: menor `sync_id` lexicográfico) y la otra se renumera al siguiente código libre del proyecto (`<KEY>-<max+1>`), actualizando su `updated_at` y emitiendo warning (`renumbered duplicate code ...`).
  - Cuando una tarea cambia de proyecto vía `AssignTaskToProject` (`v0.7.1`), `UpsertTaskBySyncID` actualiza tanto `project_id` como `code` (liberando previamente el `code` anterior en el mapa en memoria).
- **Resolución determinista de borrados (tombstones):**
  - Borrar una `Task`, `Cycle`, `TimeEntry` o `Label` registra/actualiza una fila en `sync_tombstones (entity_type, sync_id, deleted_at, device_id)`.
  - Al aplicar un tombstone remoto durante `ImportFromDir`, usar `ApplyTombstone` en transacción preservando el `deleted_at` y `device_id` originales (sin pisar con `time.Now()`).
  - Regla LWW: si `deleted_at >= updated_at`, gana la eliminación; si `updated_at > deleted_at`, gana la edición posterior.

### ADR-5: Layout determinista y particionado del repositorio Git (esquema `v0.8.1`)
- **Decisión:** el repositorio local (`local_dir`) mantiene la siguiente estructura exacta:
  ```text
  sync-repo/
  ├── .gitattributes             # * text=auto eol=lf
  ├── meta.json                  # {"format":"t3-git-sync","schema_version":2}
  ├── projects/
  │   └── <KEY>.json             # 1 archivo por proyecto (ej. CORE.json; conserva min(created_at) si nombre coincide)
  ├── cycles/
  │   └── <sync_id>.json         # 1 archivo por ciclo
  ├── labels.json                # array JSON ordenado alfabéticamente
  ├── tasks/
  │   └── <sync_id>.json         # 1 archivo por tarea (incluye due_date, recurrence, labels, checklist, updated_at)
  ├── time_entries/
  │   └── <device_id>.jsonl      # 1 archivo JSONL por dispositivo (solo sesiones cerradas, ordenadas por started_at, sync_id)
  ├── tombstones/
  │   └── <device_id>.jsonl      # 1 archivo JSONL por dispositivo (ordenado por entity_type, sync_id)
  ├── focus_settings.json        # metas diarias/semanales y pausa continua (LWW por updated_at)
  └── views.json                 # copia ordenada por name de views.json (si include_views == true)
  ```
- **Reglas para entidades de `v0.7.0`–`v0.8.0`:**
  - **Checklists (`task_checklists`):** se serializan dentro de `tasks/<sync_id>.json` como `checklist: [{"title": ..., "done": ..., "position": ..., "created_at": ...}]` ordenados por `(position, created_at, title)`. Toda mutación de checklist en SQLite (`AddChecklistItem`, `ToggleChecklistItem`, `UpdateChecklistItem`, `DeleteChecklistItem`) **debe actualizar `tasks.updated_at`** en la misma transacción para que LWW propague el cambio entre dispositivos.
  - **Recurrencia (`tasks.recurrence`):** se serializa dentro de `tasks/<sync_id>.json` (`recurrence,omitempty`) y se persiste en `UpsertTaskBySyncID`.
  - **Metas de foco (`focus_settings`):** se exporta en `focus_settings.json` cuando existe (`!UpdatedAt.IsZero()`), y se importa solo si `remote.UpdatedAt.After(local.UpdatedAt)`.
- **Reglas de determinismo (obligatorias para evitar diffs ruidosos y commits vacíos):**
  - Todo `.json` se serializa con `json.MarshalIndent(..., "", "  ")` + `\n` final.
  - Todo `.jsonl` tiene un objeto JSON compacto por línea + `\n` final, ordenado determinísticamente.
  - Todos los timestamps se serializan en UTC RFC3339/RFC3339Nano; `due_date` y fechas de ciclo en `YYYY-MM-DD`.
  - Arrays internos (`labels`, `views`, `checklist`) siempre en orden determinista.
  - Antes de `git commit`, si `git status --porcelain` está vacío, **no se crea commit**.

### ADR-6: Manejo de invariantes SQLite y conflictos Git
1. **Timer activo (`ended_at IS NULL`):**
   - **Nunca se exporta** una `TimeEntry` activa al repo Git. Solo se exportan sesiones cerradas (`ended_at IS NOT NULL`).
   - Hacer `sync` / `push` con un timer corriendo está permitido: sincroniza todo el resto y devuelve un warning (`active timer on <CODE> excluded until stopped`).
   - Hacer `pull` nunca detiene ni pisa un timer activo local.
2. **Ciclo activo único (`idx_cycles_single_active`):**
   - Si tras fusionar dos equipos aparecen dos ciclos con `status = "active"`, gana el de mayor `start_date` (desempate: mayor `sync_id` lexicográfico). El perdedor se degrada primero en SQLite a `closed` (si `end_date < today`) o `upcoming`, emitiendo warning.
3. **Conflicto Git en la misma entidad:**
   - Por defecto `t3` ejecuta `git pull --rebase origin <branch>`.
   - Si un archivo entra en conflicto durante el rebase:
     - En modo por defecto (auto-resolve LWW), `t3` lee `:2:` vs `:3:`, elige la versión ganadora (`updated_at` mayor en `tasks/*.json` y `focus_settings.json`; reglas estructurales en `cycles/` y `projects/`; unión ordenada en `labels.json` y `views.json`), ejecuta `git add` + `GIT_EDITOR=true git rebase --continue` y reporta los archivos resueltos.
     - Con `--no-auto-resolve`, ejecuta `git rebase --abort` y devuelve error explicando los archivos en conflicto.
   - Ante cualquier fallo durante un rebase, `t3` siempre ejecuta `git rebase --abort` para no dejar `sync-repo` en estado corrupto.

### ADR-7: Paridad CLI + TUI y convivencia con `v0.8.1`
- **Decisión:** la sincronización vive en `internal/service` (`SyncService`) y se consume tanto desde `internal/cli` como desde `internal/tui`.
- **Razón:** al ejecutarse `pull`/`sync` dentro de la TUI usando el mismo `*sqlite.Store` abierto por el proceso (mediante transacciones SQLite normales), no hay reemplazo de archivo en disco ni riesgo de corrupción WAL; tras terminar el `tea.Cmd` asíncrono, la TUI recarga datos y `views.json` en caliente sin bloquear la interfaz.
- **Integración específica con TUI `v0.8.1`:**
  - Tecla `S` (verificada libre en `main:internal/tui/keys.go`) + 5 acciones en `Ctrl+K`.
  - Si están abiertos los overlays `agendaOpen`, `reportsOpen`, `goalOpen` o `reviewOpen`, al abrir `modeSyncInit` o disparar sync se cierran los modales incompatibles (o se recarga todo limpiamente al finalizar).
  - `mouse.go` (`updateMouseMsg`) ya ignora eventos de mouse cuando `m.mode != modeNormal`, protegiendo `modeSyncInit` sin cambios extra (solo asegurar que `header` / `footer` no rompan hit-testing).
  - El badge compacto (`sync: ok|⟳|↑|↓|!`) convive con `pomoBadge` a la derecha de `renderFooter(w)`.

### ADR-8: Separación estricta de capas
- `internal/domain`: `NewSyncID()`, `SyncEntityType`, `Tombstone`, campo `SyncID` en `Cycle`/`Task`/`TimeEntry`, `DeviceID` en `TimeEntry`, `SyncRepository`. Cero dependencias externas.
- `internal/storage/sqlite`: migración `008_sync_identity.sql`, backfill de `sync_id` en filas existentes, tombstones en deletes, `sync.go` (`SyncRepository` con `Recurrence`), `checklist.go` (`ReplaceTaskChecklist` + bump `tasks.updated_at`).
- `internal/sync/config`: carga, guardado atómico (`0600`) y precedencia de `sync.json`.
- `internal/sync/git`: cliente sobre `git` CLI (`CheckInstalled`, `VerifyRemote`, `InitOrClone`, `Status`, `CommitAll`, `PullRebase`, `Push`), testeable contra `git init --bare` en `t.TempDir()`.
- `internal/service`: `TransferService` (`ExportBundle.Labels` global + v2 compat v1) y `SyncService` / `SyncSnapshotStore` / `resolveSyncConflict`. Sin importar `internal/storage/sqlite` ni `internal/tui`.
- `internal/cli` e `internal/tui`: adaptadores finos preservando todos los servicios de `v0.8.1` (`AgendaSvc`, `GoalSvc`, `ChecklistSvc`, `TransferSvc`, `Version`).

---

## 3. Fases y Tareas de Implementación

### Fase 0 — Completar catálogo global de labels en `TransferService`
**Objetivo:** en `main` (`v0.8.1`), `TransferService` ya soporta `DueDate`, `Recurrence`, `Labels` por tarea y `Checklist`; solo falta preservar labels globales sin tareas asociadas y mantener compatibilidad v1/v2.

- [ ] **0.1.** Agregar `Labels []string` (`labels,omitempty`, normalizados y ordenados) a `ExportBundle` en `internal/service/transfer_service.go` y subir `ExportBundle.Version` a `2` manteniendo lectura retrocompatible de `Version <= 1`.
- [ ] **0.2.** Poblar `bundle.Labels` en `Export` (todos los labels de `s.labels.ListLabels` si no hay filtro, o los usados por las tareas filtradas) y asegurar su creación on-demand en `Import` mediante `s.labels.GetOrCreateLabel`.
- [ ] **0.3.** Agregar test en `internal/service/transfer_test.go` verificando preservación de label global sin uso y compatibilidad con `Version: 1` (sin perder `Recurrence` ni `Checklist` existentes en `main`).

**Criterio de aceptación (DoD):** `go test ./internal/service/...` pasa con v1, v2, checklists, recurrencia, due dates y labels globales.

---

### Fase 1 — Identidad estable (`sync_id`), Tombstones y Bump de `updated_at` en Checklists
**Objetivo:** dar identidad global estable a ciclos, tareas y sesiones, rastrear borrados y garantizar que editar checklists actualice `tasks.updated_at`.

- [ ] **1.1.** Traer `internal/domain/sync.go` desde `feat-git-sync` (`79b4e3a`) y actualizar `internal/domain/models.go` (`SyncID` en `Cycle`, `Task`, `TimeEntry`; `DeviceID` en `TimeEntry` preservando `Recurrence` y `Checklist` de `main`).
- [ ] **1.2.** Agregar `SyncRepository` (con `ApplyTombstone`) y `ReplaceTaskChecklist(ctx context.Context, taskID int64, items []ChecklistItem) error` en `internal/domain/repository.go`.
- [ ] **1.3.** Crear migración `internal/storage/sqlite/migrations/008_sync_identity.sql` (renombrada desde `005` para no colisionar con `005`–`007` de `main`).
- [ ] **1.4.** Integrar `internal/storage/sqlite/sync.go`:
  - `backfillSyncIDs` en `Open` (`store.go`).
  - Actualizar `taskSelectCols`, `scanTask`, `GetActiveTimer` y `ListTimeEntriesInRange` en `store.go` incluyendo **tanto `COALESCE(sync_id, '')` como `recurrence`**.
  - Actualizar `UpsertTaskBySyncID` para leer/persistir `Recurrence` y adjuntar `ChecklistProgress` en `GetTaskBySyncID`.
  - Asignar `SyncID` automático en `CreateCycle`, `CreateTask`, `StartTimer`, `CreateManualTimeEntry` y registrar tombstones en `DeleteCycle`, `DeleteTask`, `DeleteTimeEntry` y `DeleteLabel` (`labels.go`).
- [ ] **1.5.** En `internal/storage/sqlite/checklist.go`:
  - Actualizar `tasks.updated_at` (en UTC) dentro de las transacciones de `AddChecklistItem`, `ToggleChecklistItem`, `UpdateChecklistItem` y `DeleteChecklistItem`.
  - Implementar `ReplaceTaskChecklist` (borra e inserta ítems ordenados de la tarea padre en una única transacción sin alterar `tasks.updated_at` cuando se usa desde `ImportFromDir`).
- [ ] **1.6.** Tests en `internal/domain/domain_test.go` e `internal/storage/sqlite/sync_test.go` cubriendo migración `008` sobre DB `v0.8.1` (con `005`–`007` pobladas), `Recurrence` + `Checklist` + bump de `tasks.updated_at`, unicidad de `sync_id` y tombstones.

**Criterio de aceptación (DoD):** abrir una DB creada en `v0.8.1` migra limpiamente a `008`, todas las filas previas reciben `sync_id` UUIDv4 único y mutar un ítem de checklist actualiza `tasks.updated_at`.

---

### Fase 2 — Configuración XDG (`sync.json`) y Serializador Determinista `v0.8.1`
**Objetivo:** configurar el sync en XDG y traducir determinísticamente todas las entidades de `v0.8.1` entre SQLite y `sync-repo`.

- [ ] **2.1.** Traer paquete `internal/sync/config` (`config.go` y `config_test.go`) desde `feat-git-sync` (`79b4e3a`).
- [ ] **2.2.** Adaptar `internal/service/sync_snapshot.go` al modelo completo de `main` (`v0.8.1`):
  - Inyectar opcionalmente `domain.ChecklistRepository` y `domain.FocusGoalRepository` en `SyncSnapshotStore`.
  - Extender `syncTaskFile` con `Recurrence` y `Checklist` (`[]syncChecklistItem`), exportando ítems ordenados por `(position, created_at, title)` e invocando `ReplaceTaskChecklist` cuando una tarea es creada o actualizada por LWW.
  - Exportar `focus_settings.json` cuando `!settings.UpdatedAt.IsZero()` e importarlo aplicando LWW (`remote.UpdatedAt.After(local.UpdatedAt)`).
  - Conservar todas las reglas deterministas probadas: pre-reserva de `reservedCodes` en una sola pasada, preservación de `min(created_at)` en `projects/<KEY>.json`, `time_entries/<device_id>.jsonl`, `tombstones/<device_id>.jsonl`, exclusión de timer activo, resolución de doble ciclo activo y merge de `views.json`.
- [ ] **2.3.** Extender `internal/service/sync_snapshot_test.go` para validar determinismo byte-a-byte, colisión de códigos, tombstones, timers activos, doble ciclo activo, y además **round-trip + LWW de `Recurrence`, `Checklist` y `FocusSettings`**.

**Criterio de aceptación (DoD):** dos SQLite independientes con tareas recurrentes, checklists y metas de foco convergen determinísticamente al mismo estado sin diffs espurios.

---

### Fase 3 — Backend Git (`internal/sync/git`) y Orquestador `SyncService`
**Objetivo:** encapsular Git CLI y exponer `SyncService` listo para CLI y TUI.

- [ ] **3.1.** Traer paquete `internal/sync/git` (`git.go` y `git_test.go`) desde `feat-git-sync` (`79b4e3a`).
- [ ] **3.2.** Adaptar `internal/service/sync_conflict.go`:
  - Mantener LWW para `tasks/*.json` (preservando `Recurrence` y `Checklist` en el ganador), `cycles/*.json`, `projects/*.json`, `labels.json`, `views.json`, `meta.json` y `.gitattributes`.
  - Agregar resolución LWW por `updated_at` para `focus_settings.json`.
- [ ] **3.3.** Traer `internal/service/sync_service.go` (`Init`, `Status`, `Pull`, `Push`, `Sync`, `Snapshot`) y ampliar `internal/service/sync_service_test.go` (simulando 2 dispositivos contra `git init --bare` con tareas recurrentes, checklists modificados offline, sesiones simultáneas, renumeración por colisión/reasignación de proyecto y propagación de tombstones).

**Criterio de aceptación (DoD):** `go test -race ./internal/sync/... ./internal/service/...` pasa al 100% sin acceso a red.

---

### Fase 4 — Paridad CLI + TUI sobre `v0.8.1`
**Objetivo:** exponer `t3 sync ...` en CLI y TUI preservando intactas todas las features de `v0.8.1`.

#### 4A. CLI (`internal/cli/root.go`, `internal/cli/sync.go`, `internal/cli/cli_test.go`)
- [ ] **4.1.** Cablear `SyncService` en `internal/cli/root.go` preservando `AgendaSvc`, `GoalSvc`, `ChecklistSvc`, `TransferSvc` y `Version` de `main`.
- [ ] **4.2.** Integrar `internal/cli/sync.go` (`t3 sync`, `init`, `status`, `pull`, `push` con soporte Git y retrocompatibilidad `rclone`).
- [ ] **4.3.** Agregar `TestCLIGitSyncInitStatusPullPush` en `internal/cli/cli_test.go` manteniendo los tests existentes de `agenda`, `checklist`, `goal` y `rclone`.

#### 4B. TUI (`internal/tui/`)
- [ ] **4.4.** Inyectar `SyncSvc *service.SyncService` en `tui.Config` y `Model` (`internal/tui/tui.go`, `internal/tui/model.go`).
- [ ] **4.5.** Agregar `Sync` en tecla `S` en `internal/tui/keys.go` (sin colisionar con `a`, `T`, `O`, `v`, `V`, `m`, `M`, `A` de `v0.8.1`) e incluirlo en `FullHelp()` / `activeHelpMap()`.
- [ ] **4.6.** Agregar acciones de sync en `internal/tui/palette.go` (`Ctrl+K`: Sincronizar ahora, Pull, Push, Ver estado, Configurar repo).
- [ ] **4.7.** Implementar `modeSyncInit`, `syncStatusMsg`, `syncDoneMsg`, `triggerSync*` y badge en `renderFooter` en `internal/tui/update.go` y `internal/tui/view.go`, asegurando convivencia limpia con `agendaOpen`, `reportsOpen`, `goalOpen`, `reviewOpen`, `bulkSelection` y `mouse.go`.
- [ ] **4.8.** Agregar `TestTUISyncInitRunAndErrorHandling` en `internal/tui/tui_test.go` (verificando también que no interfiera con `mouse.go` ni vistas de `v0.8.1`).

**Criterio de aceptación (DoD):** `go test -race ./...` verde en `internal/cli` e `internal/tui`, con paridad completa CLI + TUI.

---

### Fase 5 — Documentación, Verificación Integral y Merge Seguro
**Objetivo:** consolidar documentación de `v0.8.1` + `t3 sync` y validar build estático.

- [ ] **5.1.** Actualizar `README.md` y `README.es.md` conservando toda la documentación de `v0.6.0`–`v0.8.1` (agenda, checklists, recurrencia, multiselección, mouse, metas de foco) y sumando la guía rápida de `t3 sync` con GitHub, atajo `S` y variables `T3_SYNC_*`.
- [ ] **5.2.** Actualizar `docs/ARCHITECTURE.md` (migración `008`, `SyncService`, `internal/sync/config`, `internal/sync/git`, `AgendaService`, `GoalService`, `ChecklistService`) y `docs/PROJECT_FOUNDATION.md`.
- [ ] **5.3.** Actualizar `docs/ROADMAP.md` marcando la sincronización multi-dispositivo vía Git como completada.
- [ ] **5.4.** Ejecutar `make vet`, `go test -race -count=1 ./...` y `make build`, verificando `./bin/t3 --version` (`v0.8.1+`).

---

## 4. Riesgos Conocidos y Mitigaciones

| Riesgo | Mitigación determinista definida en este plan |
| :--- | :--- |
| Colisión de número de migración `005` con `main` | Usar `008_sync_identity.sql` (después de `005`–`007` de `main`). |
| Editar checklist en un equipo y que no propague por LWW | Actualizar `tasks.updated_at` en toda mutación de `sqlite/checklist.go`; usar `ReplaceTaskChecklist` en import. |
| Pérdida de `Recurrence` o `FocusSettings` al sincronizar | Serializar `recurrence` en `tasks/<sync_id>.json` y `focus_settings.json` con LWW por `updated_at`. |
| Dos equipos offline crean el mismo código `CORE-N` o reasignan proyecto | Pre-reservar códigos entrantes en `ImportFromDir` y renumerar en una pasada por `(created_at, sync_id)`. |
| Tarea borrada en un equipo reaparece desde el otro | `sync_tombstones` + `tombstones/<device_id>.jsonl` con `ApplyTombstone` preservando `deleted_at` original. |
| Corrupción de SQLite WAL con TUI abierta | La TUI aplica el import en caliente sobre el mismo `*sqlite.Store` abierto en proceso. |
| Timer activo duplicado o sesión fantasma | Sesiones con `ended_at IS NULL` nunca se exportan y `pull` nunca pisa el timer activo local. |
| Commits ruidosos o rebase roto | JSON canónico (`eol=lf`), `git status --porcelain` antes de commitear y `git rebase --abort` garantizado ante error. |
