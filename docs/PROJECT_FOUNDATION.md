# Project Foundation — `t3` (Time & Task Tracker)

## 1. Visión y Propósito
`t3` (*Time & Task Tracker*) es una herramienta de gestión de proyectos ágil y seguimiento de tiempo (*time tracking*) diseñada para terminal, orientada a ofrecer la velocidad de teclado y claridad estructural de **Linear** combinadas con el enfoque diario y control de tiempo de **SuperProductivity**.

## 2. Principios de Arquitectura
- **Binario único y portable (`t3`):** compilado en Go sin dependencias externas en tiempo de ejecución (driver SQLite en Go puro para evitar CGO y facilitar compilación cruzada).
- **Local-First:** toda operación de lectura/escritura ocurre contra una base de datos SQLite local (`$XDG_DATA_HOME/t3/data.db`, o ruta configurable vía `--db` / `T3_DB_PATH`), con snapshots consistentes y sincronización multi-dispositivo vía Git (`t3 sync`) o `rclone` (`--backend rclone`).
- **Dualidad TUI + CLI + MCP:**
  - Ejecutar `t3` sin argumentos abre la interfaz interactiva (**TUI**).
  - Los subcomandos (`t3 add`, `t3 list`, `t3 move`, `t3 edit`, `t3 start`, `t3 stop`, `t3 status`, `t3 done`, `t3 checklist`, `t3 note`, `t3 relation`, `t3 log`, `t3 agenda`, `t3 goal`, `t3 budget`, `t3 report`, `t3 review`, `t3 cycle`, `t3 project`, `t3 label`, `t3 doctor`, `t3 export`, `t3 import`, `t3 snapshot`, `t3 sync [init|status|pull|push]`) permiten automatización desde scripts, hooks o barras de estado (Waybar, tmux, etc.).
  - `t3 mcp` expone proyectos, tareas, estados y timers a asistentes de IA mediante JSON-RPC 2.0 sobre stdio.
- **Separación estricta de capas:** la lógica de dominio y persistencia no importa paquetes de Bubble Tea ni Lip Gloss.
- **Distribución reproducible:** releases publicadas automáticamente al pushear un tag `v*`, con binarios compilados mediante `make dist` y checksums.

## 3. Stack Tecnológico
- **Lenguaje:** Go 1.26+
- **TUI Framework:** `github.com/charmbracelet/bubbletea`
- **Componentes TUI:** `github.com/charmbracelet/bubbles` (`textinput`, `viewport`, `help`, `key`)
- **Estilos:** `github.com/charmbracelet/lipgloss`
- **CLI Parsing:** `github.com/spf13/cobra`
- **Persistencia:** SQLite local mediante `modernc.org/sqlite` (sin CGO) + migraciones SQL embebidas (`embed`).
- **MCP:** servidor JSON-RPC 2.0 sobre stdin/stdout usando solo la biblioteca estándar.
- **Sincronización opcional:** `git` en `$PATH` para sincronización multi-dispositivo (`t3 sync`) y `rclone` para backend legacy de archivo único (`--backend rclone`).
- **Notificaciones opcionales:** `notify-send` en `$PATH` para alertas Pomodoro.

## 4. Modelo de Dominio

### Entidades
1. **`Project`**
   - `id` (INTEGER PK)
   - `key` (TEXT UNIQUE, ej: `"INBOX"`, `"OPS"`) — prefijo para identificadores legibles (`INBOX-12`).
   - `name` (TEXT)
   - `created_at` (DATETIME)

2. **`Cycle` (Sprint / Iteración)**
   - `id` (INTEGER PK)
   - `sync_id` (TEXT UNIQUE) — identidad estable multi-dispositivo (UUIDv4)
   - `name` (TEXT, ej: `"Sprint 1"`)
   - `start_date` (DATE)
   - `end_date` (DATE)
   - `status` (TEXT: `upcoming`, `active`, `closed`)

3. **`Task` (Issue)**
   - `id` (INTEGER PK)
   - `sync_id` (TEXT UNIQUE) — identidad estable multi-dispositivo (UUIDv4)
   - `project_id` (FK -> `projects.id`)
   - `cycle_id` (FK nullable -> `cycles.id`)
   - `code` (TEXT UNIQUE, ej: `"INBOX-1"`)
   - `title` (TEXT)
   - `description` (TEXT)
   - `status` (TEXT: `backlog`, `todo`, `in_progress`, `done`, `canceled`)
   - `priority` (INTEGER: `0=none`, `1=low`, `2=medium`, `3=high`, `4=urgent`)
   - `estimate_minutes` (INTEGER default 0)
   - `due_date` (DATE NULL) — fecha límite sin hora, normalizada a medianoche UTC.
   - `recurrence` (TEXT NOT NULL DEFAULT `''`) — regla opcional de recurrencia (`daily`, `weekdays`, `weekly`, `monthly`, `Nd`, `Nw`, `Nm`).
   - `labels` (relación N:M vía `task_labels`)
   - `created_at`, `updated_at`, `completed_at` (DATETIME)

4. **`Label`**
   - `id` (INTEGER PK)
   - `name` (TEXT UNIQUE, minúsculas, `[a-z0-9][a-z0-9._/-]{0,31}`)
   - Relación `task_labels(task_id, label_id)` con `ON DELETE CASCADE`.

5. **`TimeEntry`**
   - `id` (INTEGER PK)
   - `sync_id` (TEXT UNIQUE) — identidad estable multi-dispositivo (UUIDv4)
   - `device_id` (TEXT) — origen del dispositivo para diagnóstico en sync
   - `task_id` (FK -> `tasks.id`)
   - `started_at` (DATETIME NOT NULL)
   - `ended_at` (DATETIME NULL) — si es `NULL`, es el timer activo (no se exporta a sync hasta detenerse).
   - `note` (TEXT)

6. **`ChecklistItem`**
   - `id` (INTEGER PK)
   - `task_id` (FK -> `tasks.id` con `ON DELETE CASCADE`)
   - `title` (TEXT NOT NULL)
   - `done` (BOOLEAN NOT NULL)
   - `position` (INTEGER NOT NULL)
   - `created_at` (DATETIME)

7. **`FocusSettings`**
   - Fila singleton (`id = 1`) en `focus_settings`
   - `daily_goal_minutes`, `weekly_goal_minutes`, `break_every_minutes` (INTEGER >= 0, `0` desactiva la regla)
   - `updated_at` (DATETIME)

8. **`TaskNote` (`task_notes`)**
   - `id`, `sync_id` (UUIDv4), `task_id` (FK -> `tasks.id`), `kind` (`note`, `decision`, `blocker`, `handoff`), `author`, `body`, `created_at`

9. **`TimeBudget` (`time_budgets`)**
   - `id`, `sync_id` (UUIDv4), `project_id` (nullable), `cycle_id` (nullable), `target_minutes` (> 0), `updated_at`

10. **`TaskRelation` (`task_relations`)**
    - `id`, `sync_id` (UUIDv4), `source_task_id`, `target_task_id`, `kind` (`blocked_by`, `related`), `created_at`

11. **`Tombstone` (`sync_tombstones`)**
    - `entity_type` (`task`, `cycle`, `time_entry`, `label`, `project`, `budget`, `relation`)
    - `entity_key` (`sync_id`, `project.key` o `label.name`)
    - `deleted_at` (DATETIME UTC) — propaga eliminaciones entre dispositivos sin perder coherencia.

### Reglas de Negocio Invariantes
- **Checklists embebidas:** cada tarea puede tener pasos en `task_checklists` (sin contaminar la vista principal como subtareas sueltas), con progreso roll-up `done/total` calculado en consulta y preservado al exportar/importar JSON, Markdown y snapshots de sync Git. Toda mutación de checklist actualiza `tasks.updated_at` para preservar la semántica LWW en sincronización.
- **Identidad estable y sincronización Git:** migración `008_sync_identity.sql` asigna `sync_id` inmutable a ciclos, tareas y sesiones cerradas y registra `sync_tombstones` al eliminar entidades. El árbol de sincronización particionado (`projects.json`, `labels.json`, `cycles.json`, `focus_settings.json`, `tasks/<sync_id>.json`, `time_entries/YYYY-MM.jsonl`, `tombstones.json`, `views.json`) evita conflictos binarios y resuelve colisiones de `code` o ediciones concurrentes de forma determinista.
- **Recurrencia automática:** al completar (`done`) una tarea recurrente por primera vez, se genera automáticamente la siguiente ocurrencia (`todo`) preservando proyecto, ciclo, labels, checklists (reiniciados) y calculando su próximo `due_date`.
- **Agenda diaria:** `AgendaService` combina tareas vencidas, planificadas para el día, abiertas sin fecha y el timeline cronológico real del día trabajado en zona horaria local.
- **Reasignación entre proyectos:** mover una o varias tareas a otro proyecto recalcula su `code` correlativo en el proyecto destino dentro de una transacción preservando `id`, sesiones de tiempo, labels y checklists.
- **Metas de foco y pausas:** objetivos diario y semanal evaluados contra los reportes locales en la zona horaria del usuario y recordatorio periódico cuando una sesión continua supera `break_every_minutes`.
- **Soporte TUI keyboard-first + mouse:** toda la operativa sigue siendo 100% utilizable por teclado, complementada con selección por click, doble-click para detalle, `Ctrl`/`Shift+Click` para multiselección y scroll con rueda.
- **Bandeja `INBOX` -> `Backlog` -> Ciclo/Activas:** crear una tarea en `INBOX` sin fecha límite, ciclo ni estado explícito entra en `backlog` (sin contaminar el ciclo activo); especificar otro proyecto (`@OPS`), fecha (`due:`) o `#todo`/`-s todo` la crea en `todo` (y en el ciclo activo si existe). Asignar una tarea `backlog` a un ciclo la promueve automáticamente a `todo` (salvo que se indique `backlog`).
- **Un solo timer activo:** solo puede existir un registro en `time_entries` con `ended_at IS NULL` a la vez. Iniciar un timer nuevo cierra automáticamente el anterior en la misma transacción.
- **Un solo ciclo activo:** solo puede existir un ciclo con estado `active` a la vez (índice único parcial en SQLite).
- **Transición automática:** iniciar el timer en una tarea `backlog` o `todo` la pasa automáticamente a `in_progress`.
- **Cierre de ciclo:** las tareas `backlog`, `todo` e `in_progress` pueden migrarse al siguiente ciclo; `done` y `canceled` quedan archivadas en el ciclo cerrado.
- **Tiempos en UTC:** todas las marcas temporales se almacenan en UTC (RFC3339) y se formatean a zona horaria local solo en la capa de presentación.
- **Fechas límite date-only:** `due_date` se guarda como `YYYY-MM-DD` (medianoche UTC); las vistas `Hoy`/`Próximas`/`Vencidas` comparan contra el día local del usuario y excluyen tareas `done`/`canceled` de "Vencidas".
- **Labels normalizados:** se guardan en minúsculas, sin duplicados y ordenados; crear una tarea con labels inexistentes los crea on demand.
- **Recorte por inactividad:** al aceptar el recorte, el `ended_at` del timer activo se fija en la última interacción del usuario (nunca antes de `started_at`); el tiempo posterior no se imputa.

## 5. Estructura de Directorios

```text
t3/
├── cmd/
│   └── t3/                 # Entrypoint del binario
│       └── main.go
├── internal/
│   ├── domain/             # Entidades, errores e interfaces de repositorio
│   ├── service/            # Casos de uso y orquestación transaccional
│   ├── storage/
│   │   └── sqlite/         # Repositorios SQLite, migraciones y snapshots
│   ├── cli/                # Subcomandos Cobra y salidas --json
│   ├── tui/                # Model-Update-View, keymap y estilos
│   ├── mcp/                # Servidor JSON-RPC 2.0 sobre stdio
│   ├── calendar/           # Cliente CalDAV solo lectura e intérprete ICS
│   ├── doctor/             # Diagnóstico de salud y redacción de credenciales
│   ├── xdg/                # Resolución compartida de rutas XDG
│   ├── sync/
│   │   ├── config/         # Configuración XDG (sync.json) y device_id
│   │   ├── git/            # Cliente Git CLI (clone, pull --rebase, push, conflictos)
│   │   └── rclone/         # Push/pull legacy de snapshots SQLite vía rclone
│   └── version/            # Metadatos de versión
├── docs/                   # Visión y arquitectura
├── assets/                 # Demo y recursos del README
├── .github/workflows/      # CI y Release por tag
├── Makefile                # build, test, dist, release
├── go.mod
└── README.md
```

## 6. Distribución
- `make build` compila `./bin/t3` con metadatos inyectados por `ldflags`.
- `make dist` genera el paquete distribuible y `checksums.txt` en `./dist/`.
- `make release BUMP=patch|minor|major` valida, crea el tag SemVer y compila los assets.
- Pushear un tag `v*` dispara el workflow **Release**, que corre tests, compila y publica la GitHub Release.
- `make gh-release` queda como fallback manual (`GH_TOKEN=<token> make gh-release`, sin guardar el token en la configuración de `gh`).
