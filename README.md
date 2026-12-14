# `tui-task-traker` (`t3`)

Gestor de tareas, sprints/ciclos y seguimiento de tiempo (*time tracking*) **local-first** para terminal, escrito en Go. Combina la agilidad de teclado y claridad estructural de **Linear** con el enfoque diario, Pomodoro y control de tiempo de **SuperProductivity** en un único binario portable (`t3`) sin dependencias externas ni CGO.

---

## Características

- **Binario único sin CGO:** SQLite embebido en Go puro (`modernc.org/sqlite`) con migraciones automáticas embebidas (`embed`) y creación automática del proyecto por defecto `CORE`.
- **Dualidad TUI + CLI:**
  - Ejecutar `t3` sin subcomandos abre la **interfaz interactiva (TUI)** con Bubble Tea.
  - Los subcomandos (`add`, `list`, `start`, `stop`, `status`, `done`, `project`, `cycle`, `log`, `report`) permiten automatización desde scripts, hooks o barras de estado (Waybar, tmux, Polybar).
- **Multi-proyecto y Ciclos/Sprints:** soporte para múltiples proyectos (`CORE`, `OPS`, `WEB`, etc.), ciclos con restricción de un único ciclo `active` y cierre transaccional con migración automática de tareas pendientes (`backlog`, `todo`, `in_progress`) al siguiente ciclo.
- **Invariante transaccional de cronómetro:** solo puede haber un `TimeEntry` activo (`ended_at IS NULL`) a la vez; iniciar un timer nuevo cierra automáticamente el anterior con la misma marca temporal UTC y pasa la tarea de `backlog`/`todo` a `in_progress`.
- **Reportes, Pomodoro y Resumen Diario:** reportes por período (`today`, `yesterday`, `week`, `--from`/`--to`) en tabla o `--json` ajustados a zona horaria local, modo Pomodoro (`--pomodoro 25m --break 5m`) sincronizado con el timer activo (con `\a` y `notify-send` opcional) y vista de resumen diario en TUI.
- **Persistencia entre sesiones:** salir de la TUI (`q` / `Ctrl+C`) no detiene el cronómetro activo; el tiempo sigue corriendo en SQLite y puede consultarse o detenerse desde la CLI o al volver a abrir `t3`.

---

## Compilación e instalación

Requisitos: **Go 1.26+** (solo para compilar; el binario generado es estático con `CGO_ENABLED=0`).

```bash
# Clonar el repositorio
git clone https://github.com/fdomerlo/tui-task-traker.git
cd tui-task-traker

# Compilar el binario en ./bin/t3 (CGO_ENABLED=0)
make build

# Instalar en $GOPATH/bin (o ~/.local/bin si GOPATH no está definido)
make install
```

También puedes ejecutar directamente con Go:

```bash
go run ./cmd/t3 --help
```

---

## Ubicación de la base de datos

La ruta del archivo SQLite se resuelve en el siguiente orden de prioridad:

1. Flag global `--db <ruta>`
2. Variable de entorno `T3_DB_PATH`
3. `$XDG_DATA_HOME/tui-task-traker/data.db`
4. Por defecto: `~/.local/share/tui-task-traker/data.db`

Al iniciar con una base de datos vacía, `t3` aplica las migraciones embebidas y crea automáticamente el proyecto `CORE` (`Default`).

---

## Uso de la TUI

Ejecuta `t3` sin subcomandos para abrir la interfaz interactiva:

```bash
t3
# Con base de datos específica y tiempos Pomodoro personalizados:
t3 --db ./proyecto.db --pomodoro 25m --break 5m
```

### Atajos de teclado (Lista principal)

| Tecla | Acción |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Mover selección abajo / arriba |
| `g` / `Home`, `G` / `End` | Ir al inicio / final de la lista |
| `1` / `2` / `3` / `Tab` | Cambiar vista: **Activas** (`todo` + `in_progress`), **Todas**, **Backlog** |
| `P` | Ciclar filtro por proyecto (`ALL` → `CORE` → `OPS` → …) |
| `c` | Activar / desactivar filtro por ciclo activo |
| `/` | Filtrar tareas por texto (código, título, descripción o estado) |
| `Enter` o `e` | Abrir panel de detalle/edición (split view si `>= 110` cols, vista completa en terminales angostas) |
| `t` o `Space` | Iniciar / detener (*toggle*) el timer de la tarea seleccionada |
| `o` | Activar / desactivar modo Pomodoro (sincronizado con el timer activo) |
| `r` | Abrir / cerrar resumen diario (*Daily Review*) |
| `n` | Abrir modal inline para crear una tarea nueva (`Enter` guarda, `Esc` cancela) |
| `s` | Ciclar estado (`backlog` → `todo` → `in_progress` → `done` → `backlog`) |
| `p` | Ciclar prioridad (`none` → `low` → `medium` → `high` → `urgent` → `none`) |
| `d` | Marcar tarea como `done` (si tenía el timer activo, lo detiene) |
| `?` | Mostrar / ocultar ayuda completa |
| `Esc` | Limpiar alerta/búsqueda activa o cerrar ayuda |
| `q` / `Ctrl+C` | Salir de la TUI conservando el timer activo en SQLite |

### Atajos dentro del panel de detalle (`Enter` o `e`)

| Tecla | Acción |
| :--- | :--- |
| `i` / `E` / `Enter` | Editar título, descripción, estimación (`30m`, `1h30m`) y ciclo asignado |
| `j` / `k` | Navegar entre los `TimeEntry` de la tarea |
| `a` | Agregar registro manual de tiempo (duración y nota) |
| `e` | Editar duración y nota del `TimeEntry` seleccionado |
| `x` | Eliminar el `TimeEntry` seleccionado (pide confirmación `y`/`n`) |
| `t` / `Space` | Iniciar / detener timer de la tarea |
| `Esc` | Volver a la lista de tareas |

La barra inferior muestra en tiempo real el cronómetro activo actualizado cada segundo (`● CORE-1 — Título [00:12:34]` o `○ Sin timer activo`) y, si el modo Pomodoro está activo, el bloque actual (`🍅 FOCO 24:59` / `☕ DESCANSO 04:59`).

---

## Uso de la CLI

Todos los subcomandos aceptan referencias de tarea por código (`CORE-1`, insensible a mayúsculas) o por ID numérico (`1`).

### Proyectos y ciclos

```bash
# Crear y listar proyectos (clave alfanumérica de 2-8 caracteres en mayúsculas)
t3 project add OPS "Operaciones"
t3 project list

# Crear ciclos/sprints y gestionarlos
t3 cycle add "Sprint 1" --start 2026-12-01 --end 2026-12-14 --active
t3 cycle add "Sprint 2" --start 2026-12-15 --end 2026-12-28
t3 cycle list

# Cerrar un ciclo migrando tareas pendientes (backlog, todo, in_progress) al siguiente
t3 cycle close 1 --next 2
t3 cycle activate 2
```

### Crear y listar tareas

```bash
# Crear tarea (si hay un ciclo activo y no es backlog, se asocia automáticamente)
t3 add "Diseñar esquema SQLite" -e 30m --priority high
t3 add "Configurar backups" -p OPS -s backlog

# Flags disponibles en add:
#   -p, --project      Clave de proyecto (por defecto CORE)
#   -e, --estimate     Estimación (ej: 30m, 1h30m, o minutos)
#   -d, --description  Descripción de la tarea
#       --priority     none | low | medium | high | urgent (o 0..4)
#   -s, --status       backlog | todo | in_progress | done | canceled

# Listar tareas con filtros combinables
t3 list
t3 list --status in_progress
t3 list -p OPS --cycle active
t3 list --cycle none
```

### Control del cronómetro y registro manual

```bash
# Iniciar timer en una tarea (cierra automáticamente cualquier otro timer activo)
t3 start CORE-1
t3 start 1 -n "Sesión de enfoque"

# Consultar estado actual (salida limpia ideal para Waybar / tmux / scripts)
t3 status
# Salida activa: CORE-1 [00:24:15]
# Salida inactiva: idle

# Detener el timer activo
t3 stop
# Salida: Stopped CORE-1 [00:24:15]

# Registrar tiempo pasado manualmente
t3 log add CORE-1 --duration 45m --note "Revisión de PR"

# Marcar una tarea como completada (y detener su timer si estaba activo)
t3 done CORE-1
```

### Reportes de tiempo

```bash
# Reporte tabular por período (today | yesterday | week) o rango personalizado
t3 report --period today
t3 report --period week --project OPS --cycle active
t3 report --from 2026-12-01 --to 2026-12-14

# Salida en JSON para scripts y automatizaciones
t3 report --period today --json
```

---

## Arquitectura del proyecto

```text
tui-task-traker/
├── cmd/
│   └── t3/                 # Entrypoint del binario
│       └── main.go
├── internal/
│   ├── domain/             # Entidades, validaciones, errores e interfaces (solo stdlib)
│   ├── service/            # Casos de uso (TaskService, TimerService, ProjectService, CycleService, ReportService)
│   ├── storage/
│   │   └── sqlite/         # Repositorios SQLite, resolución de ruta y migraciones embebidas (001, 002)
│   ├── cli/                # Subcomandos Cobra (add, list, start, stop, status, done, project, cycle, log, report)
│   └── tui/                # Interfaz Bubble Tea (model, update, view, keys, styles, Pomodoro y Daily Review)
├── docs/
│   ├── PROJECT_FOUNDATION.md
│   ├── ROADMAP.md
│   └── PLAN.md
├── Makefile
├── go.mod
└── README.md
```

---

## Desarrollo y tests

```bash
# Ejecutar todos los tests unitarios
make test

# Ejecutar análisis estático
make vet

# Limpiar artefactos compilados (bin/)
make clean
```

---

## Documentación adicional

- [docs/PROJECT_FOUNDATION.md](docs/PROJECT_FOUNDATION.md) — Visión, principios de arquitectura y modelo de dominio.
- [docs/ROADMAP.md](docs/ROADMAP.md) — Hoja de ruta por fases.
- [docs/PLAN.md](docs/PLAN.md) — Plan de implementación del MVP.

## Licencia

Distribuido bajo los términos de la licencia incluida en [LICENSE](LICENSE).