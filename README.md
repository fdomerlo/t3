# `tui-task-traker` (`t3`)

Gestor de tareas y seguimiento de tiempo (*time tracking*) **local-first** para terminal, escrito en Go. Combina la agilidad de teclado y claridad de **Linear** con el enfoque diario y control de tiempo de **SuperProductivity** en un único binario portable (`t3`) sin dependencias externas ni CGO.

---

## Características

- **Binario único sin CGO:** SQLite embebido en Go puro (`modernc.org/sqlite`) con migraciones automáticas (`embed`) y creación automática del proyecto por defecto `CORE`.
- **Dualidad TUI + CLI:**
  - Ejecutar `t3` sin subcomandos abre la **interfaz interactiva (TUI)** con Bubble Tea.
  - Los subcomandos (`add`, `list`, `start`, `stop`, `status`, `done`) permiten automatización desde scripts, hooks o barras de estado (Waybar, tmux, Polybar).
- **Invariante transaccional de cronómetro:** solo puede haber un `TimeEntry` activo (`ended_at IS NULL`) a la vez; iniciar un timer nuevo cierra automáticamente el anterior con la misma marca temporal UTC y pasa la tarea de `backlog`/`todo` a `in_progress`.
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

También puedes ejecutar o instalar directamente con Go:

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
# o indicando una base de datos específica:
t3 --db ./proyecto.db
```

### Atajos de teclado

| Tecla | Acción |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Mover selección abajo / arriba |
| `g` / `Home`, `G` / `End` | Ir al inicio / final de la lista |
| `1` / `2` / `3` / `Tab` | Cambiar vista: **Activas** (`todo` + `in_progress`), **Todas**, **Backlog** |
| `/` | Filtrar tareas por texto (código, título, descripción o estado) |
| `t` o `Space` | Iniciar / detener (*toggle*) el timer de la tarea seleccionada |
| `n` | Abrir modal inline para crear una tarea nueva (`Enter` guarda, `Esc` cancela) |
| `s` | Ciclar estado (`backlog` → `todo` → `in_progress` → `done` → `backlog`) |
| `p` | Ciclar prioridad (`none` → `low` → `medium` → `high` → `urgent` → `none`) |
| `d` | Marcar tarea como `done` (si tenía el timer activo, lo detiene) |
| `?` | Mostrar / ocultar ayuda completa |
| `Esc` | Limpiar búsqueda activa o cerrar panel de ayuda |
| `q` / `Ctrl+C` | Salir de la TUI conservando el timer activo en SQLite |

La barra inferior muestra en tiempo real el cronómetro activo actualizado cada segundo (`● CORE-1 — Título [00:12:34]` o `○ Sin timer activo`).

---

## Uso de la CLI

Todos los subcomandos aceptan referencias de tarea por código (`CORE-1`, insensible a mayúsculas) o por ID numérico (`1`).

### Crear y listar tareas

```bash
# Crear tarea en el proyecto por defecto (CORE)
t3 add "Diseñar esquema SQLite" -e 30m --priority high

# Flags disponibles en add:
#   -p, --project      Clave de proyecto (por defecto CORE)
#   -e, --estimate     Estimación (ej: 30m, 1h30m, o minutos)
#   -d, --description  Descripción de la tarea
#       --priority     none | low | medium | high | urgent (o 0..4)
#   -s, --status       backlog | todo | in_progress | done | canceled

# Listar tareas (con filtros opcionales)
t3 list
t3 list --status in_progress
t3 list -p CORE -s todo
```

### Control del cronómetro y estado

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

# Marcar una tarea como completada (y detener su timer si estaba activo)
t3 done CORE-1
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
│   ├── service/            # Casos de uso (TaskService, TimerService)
│   ├── storage/
│   │   └── sqlite/         # Repositorios SQLite, resolución de ruta y migraciones embebidas
│   ├── cli/                # Subcomandos Cobra (add, list, start, stop, status, done)
│   └── tui/                # Interfaz Bubble Tea (model, update, view, keys, styles)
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