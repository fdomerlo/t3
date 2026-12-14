# Project Foundation — `tui-task-traker` (`t3`)

## 1. Visión y Propósito
`tui-task-traker` (`t3`) es una herramienta de gestión de proyectos ágil y seguimiento de tiempo (*time tracking*) diseñada para terminal, orientada a ofrecer la velocidad de teclado y claridad estructural de **Linear** combinadas con el enfoque diario y control de tiempo de **SuperProductivity**.

## 2. Principios de Arquitectura
- **Binario único y portable (`t3`):** compilado en Go sin dependencias externas en tiempo de ejecución (driver SQLite en Go puro para evitar CGO y facilitar compilación cruzada).
- **Local-First:** toda operación de lectura/escritura ocurre contra una base de datos SQLite local (`$XDG_DATA_HOME/tui-task-traker/data.db` o ruta configurable vía `--db` / `T3_DB_PATH`).
- **Dualidad TUI + CLI:**
  - Ejecutar `t3` sin argumentos abre la interfaz interactiva (**TUI**).
  - Ejecutar subcomandos (`t3 add`, `t3 start`, `t3 stop`, `t3 status`, `t3 done`, `t3 report`) permite automatización desde scripts, hooks o barras de estado (Waybar, tmux, etc.).
- **Separación estricta de capas:** la lógica de dominio y persistencia no importa paquetes de Bubble Tea ni Lip Gloss.

## 3. Stack Tecnológico
- **Lenguaje:** Go (1.22+)
- **TUI Framework:** `github.com/charmbracelet/bubbletea`
- **Componentes TUI:** `github.com/charmbracelet/bubbles` (`list`, `table`, `textinput`, `viewport`, `help`)
- **Estilos:** `github.com/charmbracelet/lipgloss`
- **CLI Parsing:** `github.com/spf13/cobra`
- **Persistencia:** SQLite local mediante `modernc.org/sqlite` (sin CGO) + migraciones SQL embebidas (`embed`).

## 4. Modelo de Dominio (Núcleo v1)

### Entidades
1. **`Project`**
   - `id` (INTEGER PK)
   - `key` (TEXT UNIQUE, ej: `"CORE"`, `"OPS"`) — prefijo para identificadores legibles (`CORE-12`).
   - `name` (TEXT)
   - `created_at` (DATETIME)

2. **`Cycle` (Sprint / Iteración)**
   - `id` (INTEGER PK)
   - `name` (TEXT, ej: `"Cycle 1"`)
   - `start_date` (DATE)
   - `end_date` (DATE)
   - `status` (TEXT: `upcoming`, `active`, `closed`)

3. **`Task` (Issue)**
   - `id` (INTEGER PK)
   - `project_id` (FK -> `projects.id`)
   - `cycle_id` (FK nullable -> `cycles.id`)
   - `code` (TEXT UNIQUE, ej: `"CORE-1"`)
   - `title` (TEXT)
   - `description` (TEXT)
   - `status` (TEXT: `backlog`, `todo`, `in_progress`, `done`, `canceled`)
   - `priority` (INTEGER: `0=none`, `1=low`, `2=medium`, `3=high`, `4=urgent`)
   - `estimate_minutes` (INTEGER default 0)
   - `created_at`, `updated_at`, `completed_at` (DATETIME)

4. **`TimeEntry`**
   - `id` (INTEGER PK)
   - `task_id` (FK -> `tasks.id`)
   - `started_at` (DATETIME NOT NULL)
   - `ended_at` (DATETIME NULL) — si es `NULL`, es el timer activo.
   - `note` (TEXT)

### Reglas de Negocio Invariantes
- **Un solo timer activo:** solo puede existir un registro en `time_entries` con `ended_at IS NULL` a la vez. Iniciar un timer nuevo cierra automáticamente el anterior en la misma transacción.
- **Transición automática opcional:** iniciar el timer en una tarea en estado `backlog` o `todo` la pasa automáticamente a `in_progress`.
- **Tiempos en UTC:** todas las marcas temporales se almacenan en UTC (RFC3339) y se formatean a zona horaria local solo en la capa de presentación.

## 5. Estructura de Directorios Propuesta
```text
tui-task-traker/
├── cmd/
│   └── t3/                 # Entrypoint del binario
│       └── main.go
├── internal/
│   ├── domain/             # Entidades, errores de dominio e interfaces de repositorio
│   ├── service/            # Casos de uso (TaskService, TimerService, CycleService)
│   ├── storage/
│   │   └── sqlite/         # Implementación SQLite, conexión y migraciones embebidas
│   ├── cli/                # Subcomandos CLI (start, stop, status, add, report)
│   └── tui/                # Arquitectura Bubble Tea (models, views, keys, styles)
├── docs/                   # Documentación de arquitectura y planificación
├── go.mod
└── README.md
