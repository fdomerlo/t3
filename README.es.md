# t3 — Time & Task Tracker

[![CI](https://github.com/fdomerlo/t3/actions/workflows/ci.yml/badge.svg)](https://github.com/fdomerlo/t3/actions/workflows/ci.yml)

**Idioma:** [English](README.md) | **Español** · [Manual de Usuario](docs/USER_MANUAL.md)

Gestor de tareas, ciclos/sprints y seguimiento de tiempo (*time tracking*) **local-first** para terminal (CLI, TUI y MCP), escrito en Go puro sin CGO. Combina flujos ágiles tipo Linear con control de tiempo persistente, modo Pomodoro e integración nativa con agentes de IA.

![t3 demo](assets/demo.gif)

---

## Características principales

- **Gestión ágil de proyectos y ciclos**: soporte multi-proyecto con códigos correlativos (`INBOX-1`, `OPS-4`), ciclo de vida de sprints (`upcoming`, `active`, `closed`) y cierre transaccional con migración automática de tareas pendientes (`--next`).
- **Time tracking persistente**: invariante en SQLite de un único cronómetro activo (iniciar un timer nuevo cierra atómicamente el anterior), registros manuales retroactivos (`t3 log add`) y edición de sesiones desde la TUI.
- **Fechas límite y vistas temporales**: `due_date` por tarea con filtros `Hoy` / `Próximas` / `Vencidas`, resaltado de vencidas y paridad `t3 add/edit/list --due` en CLI y MCP.
- **Labels reutilizables**: catálogo compartido de etiquetas y tags por tarea con tokens de captura rápida (`label:` / `+tag`), filtros por label en la TUI y `t3 label add|list|delete` en la CLI.
- **TUI responsiva en Bubble Tea**: tabla con colores semánticos, alerta de sobre-estimación y badges de bloqueo (`⛔`), paginación y pestañas tipo botón (`Activas`, `Todas`, `Backlog` — Backlog omite el filtro de ciclo activo); vista dividida (*Split View*) con foco por panel y vista previa en vivo; Matriz de Eisenhower (`E`); selector interactivo multi-selección de etiquetas (`i` / `A`); captura rápida con tokens (`@PROJ`, `!prio`, `~30m`, `#backlog`, `due:mañana`, `label:bug`), barra inferior tipo *statusline*, ayuda contextual (`?`), paleta de comandos (`Ctrl+K`) con `doctor`, `budget`, `snapshot create/restore`, `relation`, exportar/importar y vistas guardadas, detección de inactividad del timer, modo Pomodoro (`--pomodoro`, `--break`), Resumen Diario interactivo (`r`), eventos CalDAV opcionales en Agenda (`a`) y formularios de alta de ciclos (`C`) y proyectos (`N`).
- **Salidas `--json` para scripts**: `t3 status --json` en una única línea sin códigos ANSI con detección de sesión excedida (`--warn-after`) para Waybar/tmux, además de `--json` en `list`, `report`, `review`, `import` y `version`.
- **Respaldos seguros y sincronización multi-dispositivo**: snapshots consistentes en caliente vía `VACUUM INTO` (`t3 snapshot`) con verificación de integridad, sincronización multi-dispositivo vía Git (`t3 sync init|status|pull|push` y `S` / `Ctrl+K` en la TUI) con snapshots JSON/JSONL deterministas particionados, tombstones y resolución automática de conflictos LWW, además de sincronización legacy con `rclone` (`--backend rclone`).
- **Servidor MCP nativo por stdio**: servidor JSON-RPC 2.0 sin dependencias externas (`t3 mcp`) que expone proyectos, tareas, cambios de estado y cronómetro a asistentes de IA.

---

## Instalación

### Con `go install` (Go 1.26+)

```bash
go install github.com/fdomerlo/t3/cmd/t3@latest
```

### Desde el código fuente

```bash
git clone https://github.com/fdomerlo/t3.git
cd t3

# Compilar binario estático sin CGO en ./bin/t3
make build

# Instalar en $GOPATH/bin (o ~/.local/bin si GOPATH no está definido)
make install
```

> **Herramientas opcionales en tiempo de ejecución:**
> - `git` en `$PATH` para sincronización multi-dispositivo vía Git (`t3 sync` y `S` / `Ctrl+K` en la TUI).
> - `rclone` en `$PATH` para sincronización legacy de archivo único (`t3 sync push|pull --backend rclone`).
> - `notify-send` en `$PATH` para notificaciones de escritorio al completar bloques Pomodoro en la TUI.

---

## Inicio rápido (CLI)

Ejecuta `t3` sin subcomandos para abrir la interfaz interactiva (opcionalmente con `--pomodoro 25m --break 5m`), o automatiza cualquier flujo desde consola:

### Tareas y proyectos

Desde la TUI, pulsa `N` para abrir el formulario "Nuevo proyecto" (clave y nombre). La clave se normaliza a mayúsculas y debe tener 2-8 caracteres alfanuméricos empezando por letra. Para borrar un proyecto vacío (sin tareas y distinto de `INBOX`), abre la paleta `Ctrl+K` y elige **"Eliminar proyecto vacío"**. También puedes gestionarlos desde la CLI:

```bash
# Crear proyectos (clave alfanumérica de 2 a 8 caracteres en mayúsculas; INBOX se crea por defecto)
t3 project add OPS "Operaciones"
t3 project list

# Crear tareas (-p proyecto, -e estimación, -s estado, -d descripción, --priority)
t3 add "Implementar servidor MCP stdio" -p INBOX -e 1h --priority high
t3 add "Auditar restauración de backups" -p OPS -e 30m -s backlog -d "Verificar limpieza de WAL"

# Listar y filtrar tareas (tabla o array JSON)
t3 list --status todo --project INBOX
t3 list --cycle active --json
t3 list --due today
t3 list --due upcoming --label backend

# Fechas límite y labels (se crean on demand y se reemplazan al editar)
t3 add "Revisar RFC" --due 2026-12-20 --label arquitectura,rfc
t3 add "Inbox zero" --due tomorrow
t3 label list
t3 label delete rfc

# Editar, mover, completar o eliminar una o varias tareas (acepta código INBOX-1 o ID numérico)
t3 edit INBOX-1 --title "Implementar servidor MCP" --estimate 90m --priority urgent
t3 edit INBOX-1 --due none --label backend
t3 move INBOX-1 INBOX-2 --project OPS --status in_progress --priority high --cycle active
t3 done INBOX-1 INBOX-2
t3 delete OPS-1

# Gestionar checklists por tarea (pasos embebidos con progreso agregado)
t3 checklist add INBOX-1 "Verificar migraciones"
t3 checklist list INBOX-1
t3 checklist toggle 1
t3 checklist done 1
t3 checklist delete 1

# Registrar bitácora estructurada en una tarea (note | decision | blocker | handoff)
t3 note add INBOX-1 "Decidimos mantener sync explícito bajo demanda" --kind decision --author antigravity
t3 note list INBOX-1 --json
t3 note delete 1

# Vincular relaciones entre tareas (blocked_by | related)
t3 relation add INBOX-1 blocked_by INBOX-2
t3 relation list INBOX-1 --json
t3 relation delete INBOX-1 blocked_by INBOX-2

# Tareas recurrentes y Agenda diaria (planificación "Hoy" / "Mañana")
t3 add "Daily standup" --due today --recur daily -e 15m
t3 agenda --date today
t3 agenda plan INBOX-2 --to tomorrow
```

### Ciclos / Sprints

Para **iniciar un ciclo nuevo desde la TUI**, pulsa `C`: se abre el formulario "Nuevo ciclo" con nombre, fecha de inicio (`YYYY-MM-DD`), fecha de fin, y las opciones `Activar` y `Cerrar ciclo activo y migrar tareas` (ambas activadas por defecto; si hay un ciclo activo, Enter crea el nuevo, cierra y migra las tareas pendientes del anterior, y activa el nuevo). También puedes hacerlo desde la CLI:

```bash
# 1. Crear el ciclo. Sin --start/--end usa hoy y hoy+14 días.
t3 cycle add "Sprint 2" --start 2026-12-15 --end 2026-12-28

# 2. Cerrar el ciclo anterior migrando sus tareas pendientes al nuevo.
t3 cycle close 1 --next 2

# 3. Activar el nuevo ciclo (o crearlo directamente con --active).
t3 cycle activate 2
t3 cycle list   # verifica el estado: upcoming | active | closed
```

`t3 cycle close 1 --next 2` mueve automáticamente las tareas en `backlog`, `todo` e `in_progress` al ciclo 2 y deja intactas las `done`/`canceled`. Solo puede haber un ciclo `active` a la vez. Las tareas nuevas en `INBOX` sin fecha límite ni estado explícito nacen en `backlog` (sin ensuciar el sprint activo); si especificás fecha (`due:hoy`), `#todo`/`-s todo` u otro proyecto (`@OPS`/`-p OPS`), entran en `todo` y se asocian al ciclo activo. Asignar una tarea `backlog` a un ciclo la promueve a `todo`.

Al iniciar, la TUI usa el proyecto `ALL` y activa el filtro de ciclo activo **ON** si existe un ciclo activo (si no existe queda **OFF** y la barra de contexto muestra `Sin ciclo activo`). Así el sprint actual es el foco inicial manteniendo la vista `Activas` (`todo` + `in_progress`); pulsa `c` para volver a mostrar todos los ciclos.

### Cronómetro, reportes y resumen diario

```bash
# Iniciar, consultar, reanudar y detener el cronómetro activo
t3 start INBOX-1 -n "Implementando handler JSON-RPC"
t3 status
t3 status --json --warn-after 50m
t3 stop
t3 resume   # reanuda el timer en la última tarea usada

# Registrar, consultar, editar o eliminar tiempo manual
t3 log add INBOX-1 --duration 45m -n "Revisión de diseño"
t3 log list INBOX-1 --json
t3 log edit 1 --duration 1h -n "Revisión extendida"
t3 log delete 1

# Reportes de tiempo, metas de foco y resumen diario
t3 report --period week --project INBOX
t3 report --from 2026-12-01 --to 2026-12-14 --json
t3 goal set --daily 4h --weekly 20h --break-every 50m
t3 goal --json
t3 budget set 10h --project INBOX
t3 budget set 20h --cycle active
t3 budget show --cycle active --json
t3 budget list
t3 review
t3 review close --carry-all --json
```

### Snapshots, exportación/importación y sincronización

```bash
# Snapshots SQLite consistentes en local
t3 snapshot create ./backups/t3.db --overwrite
t3 snapshot restore ./backups/t3.db

# Diagnóstico de salud (solo lectura, exit no-cero ante fallas)
t3 doctor
t3 doctor --json

# Exportar / importar en JSON (v2 preserva labels globales, vencimientos, recurrencia y checklists) o Markdown
t3 export -f json -o tasks.json
t3 export -f md -o tasks.md
t3 import tasks.md --on-conflict skip

# Sincronización multi-dispositivo vía Git (repo privado, JSON/JSONL particionado, merge LWW)
t3 sync init git@github.com:tu-usuario/t3-data.git
t3 sync status --fetch
t3 sync                  # export -> pull --rebase -> apply -> push
t3 sync pull             # bajar cambios remotos a SQLite local
t3 sync push             # exportar y subir cambios locales

# Sincronización legacy de archivo único SQLite con rclone
t3 sync push --backend rclone --remote gdrive:apps/t3/data.db
t3 sync pull --backend rclone --remote gdrive:apps/t3/data.db
```

### Respaldo, restauración y recuperación

- **Backup automático previo a migraciones:** Cada vez que `t3` abre una base existente con migraciones pendientes, genera un backup consistente junto a la DB llamado `<data.db>.pre-migration.<YYYYMMDD-HHMMSS>.bak` (permisos `0600`) **antes** de aplicar cambios. Si una migración falla, la transacción hace rollback y el backup queda intacto.
- **Diagnóstico (`t3 doctor`):** Verifica ruta de la DB, permisos, `PRAGMA integrity_check`, migraciones aplicadas/pendientes, configuración de sync (credenciales en URL redactadas) y herramientas opcionales (`git`, `rclone`, notificador). Retorna código distinto de cero ante fallas y mantiene salida JSON válida con `--json`.
- **Recuperación paso a paso:**
  1. Cerrá cualquier instancia abierta de `t3` (TUI o MCP).
  2. Ejecutá `t3 doctor` para identificar la ruta de la DB y el fallo.
  3. Ubicá el último snapshot o archivo `<data.db>.pre-migration.<timestamp>.bak`.
  4. Restaurá de forma atómica (verifica integridad, respalda la DB actual como `.bak.<timestamp>` y limpia residuos `-wal`/`-shm`):
     ```bash
     t3 snapshot restore /ruta/a/data.db.pre-migration.20261220-120000.bak
     ```
  5. Volvé a correr `t3 doctor` para confirmar cero fallas.
- **Garantías y runbook de sync:** Ver [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) (`Sync Format Versioning, Guarantees, Limits & Recovery Runbook`) para compatibilidad de `meta.json`, límites por reloj desfasado y pasos de recuperación/rollback.
- **Changelog:** Ver [`CHANGELOG.md`](CHANGELOG.md) para notas de versión y cambios incompatibles.

### Integración con barras de estado (`t3 status --json`)

`t3 status --json` imprime una única línea JSON válida sin códigos ANSI, lista para scripts de Waybar, tmux o Polybar. El resto de comandos de lectura también ofrecen salida `--json` estable y libre de ANSI (`list`, `project list`, `cycle list`, `label list`, `checklist list`, `note list`, `relation list`, `log list`, `agenda`, `goal`, `budget`, `report`, `review`, `sync status`, `doctor` y `version`):

```json
{"active":true,"task_code":"INBOX-1","task_title":"Implementar servidor MCP","project_key":"INBOX","elapsed_seconds":3060,"elapsed_formatted":"00:51:00","overdue":true,"pending_count":4}
```

---

## Atajos de teclado en la TUI

Coincide con los atajos definidos en [`internal/tui/keys.go`](internal/tui/keys.go) y [`internal/tui/update.go`](internal/tui/update.go):

### Lista principal

| Atajo | Acción |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Mover selección abajo / arriba |
| Mouse (`Click` / `Doble click` / `Rueda`) | Seleccionar fila / abrir detalle / scroll (`Ctrl+Click` o clic derecho alterna multiselección, `Shift+Click` selecciona rango) |
| `g` / `Home`, `G` / `End` | Ir al principio / final de la lista |
| `pgdn` / `J`, `pgup` / `K` | Bajar / subir página |
| `1`, `2`, `3` | Cambiar de vista (`Activas`, `Todas`, `Backlog`) |
| `Tab` | Rotar entre vistas |
| `P` | Abrir selector de proyectos (`ALL` + proyectos con conteo de tareas; `j`/`k`, `1`-`9`, `a` para todos, `r` renombrar, `Enter` aplicar) |
| `c` | Activar/desactivar filtro por ciclo activo (ON por defecto al iniciar si hay un ciclo activo) |
| `f` | Rotar filtro de fechas (`Todas` → `Hoy` → `Próximas` → `Vencidas`) |
| `L` | Rotar filtro por label |
| `Ctrl+K` | Abrir paleta de comandos (acciones, reportes, exportar/importar y vistas guardadas) |
| `/` | Buscar por código, título o estado |
| `n` | Crear tarea inline (acepta tokens `@PROJ`, `!prioridad`, `~estimación`, `#estado`, `due:FECHA`, `recur:REGLA`, `label:x` / `+tag`) |
| `C` | Crear un ciclo nuevo (nombre, fechas, activar y cerrar/migrar el ciclo activo) |
| `N` | Crear un proyecto nuevo (clave de 2-8 caracteres y nombre) |
| `x` / `Del` | Eliminar tarea(s) seleccionada(s) (con confirmación) |
| `v` / `V` | Marcar/desmarcar tarea en selección múltiple / seleccionar todas las visibles |
| `M` / `A` | Asignar ciclo / agregar labels en lote (con selección múltiple activa) |
| `m` | Mover tarea actual o tareas seleccionadas a otro proyecto |
| `Enter` / `e` | Abrir panel de detalle de la tarea |
| `←` / `h`, `→` / `l` | Cambiar foco entre lista y detalle en vista dividida (*Split View*) |
| `t` / `Space` | Iniciar o detener el cronómetro en la tarea seleccionada |
| `R` | Reanudar el último timer |
| `s` | Cambiar estado de la tarea |
| `p` | Cambiar prioridad de la tarea |
| `d` | Marcar tarea como `done` (detiene su timer si estaba activo) |
| `o` | Activar/desactivar modo Pomodoro (foco/descanso) |
| `O` | Configurar metas diarias/semanales de foco y recordatorios de pausa |
| `r` | Abrir modal de Resumen Diario |
| `a` | Abrir vista de Agenda diaria y Timeline (`Hoy` / `Mañana` / `Ayer`) |
| `T` | Abrir vista de Reportes de tiempo (`Hoy`, `Ayer`, `Semana`) |
| `E` | Abrir Matriz de Eisenhower (2×2 urgencia/importancia) |
| `S` | Abrir el submenú de Sync en la barra superior (Sincronizar ahora, Pull, Push, Ver estado, Configurar repo Git; pulsar `S` adentro sincroniza directo) |
| `Esc` | Limpiar búsqueda activa o cerrar panel abierto |
| `?` | Mostrar/ocultar ayuda completa |
| `q` / `Ctrl+C` | Salir de la TUI (el cronómetro activo sigue corriendo en SQLite) |

### Panel de detalle y Resumen Diario

| Contexto | Atajo | Acción |
| :--- | :--- | :--- |
| Panel de detalle | `i` / `Enter` | Editar título, descripción, estimación, fecha límite, recurrencia, labels (selector multi-selección), ciclo, estado, prioridad y proyecto |
| Panel de detalle | `c` / `v` / `b` / `Tab` | Agregar paso a checklist / marcar paso / agregar nota en Bitácora (`Tab` rota el tipo dentro del alta) / alternar entre `Checklist` → `Bitácora` → `Time Entries` |
| Aviso de inactividad | `s` / `Enter` / `Esc` | Mantener el timer corriendo |
| Aviso de inactividad | `t` | Recortar la sesión hasta la última actividad |
| Paleta de comandos | `↑` / `↓`, `Enter`, `Esc` | Mover, ejecutar, cancelar |
| Panel de detalle | `a` | Agregar registro manual de tiempo |
| Panel de detalle | `e` | Editar registro de tiempo seleccionado |
| Panel de detalle | `x` | Eliminar paso de checklist, nota de Bitácora o registro de tiempo seleccionado |
| Panel de detalle | `Esc` | Volver a la lista principal |
| Resumen Diario (`r`) | `Space` / `Enter` / `a` | Rotar acción de arrastre (`carry_over`, `backlog`, `done`, `keep`) |
| Resumen Diario (`r`) | `d` / `b` | Marcar `done` / enviar a `backlog` |
| Resumen Diario (`r`) | `c` | Cerrar jornada (detiene el timer activo y aplica decisiones) |
| Agenda diaria (`a`) | `1` / `2` / `3`, `h` / `m` / `u` | Cambiar día (`Hoy`/`Mañana`/`Ayer`), planificar tarea (`Hoy`/`Mañana`/quitar), `t` timer, `d` done |
| Reportes (`T`) | `1` / `2` / `3`, `←` / `→`, `b` | Cambiar período (`Hoy` / `Ayer` / `Semana`), editar presupuesto (`b`), `Esc` para volver |

---

## Integración con Agentes de IA (MCP)

`t3 mcp` levanta un servidor Model Context Protocol (JSON-RPC 2.0 sobre `stdin`/`stdout`) con todos los logs de diagnóstico dirigidos exclusivamente a `stderr`.

### Configuración en clientes MCP (Zed, OpenCode, Claude Code, Cursor)

```json
{
  "mcpServers": {
    "t3": {
      "command": "t3",
      "args": ["mcp"]
    }
  }
}
```

Si quieres aislar la base de datos usada por un agente, agrega `"--db", "/ruta/a/data.db"` antes de `"mcp"` en `args`.

### Herramientas MCP expuestas

| Tool | Descripción | Parámetros |
| :--- | :--- | :--- |
| `t3_list_projects` | Lista los proyectos disponibles (`key`, `name`) | *(ninguno)* |
| `t3_project` | Gestiona proyectos (`list`, `create`, `rename`, `delete`) | `action` (`list\|create\|rename\|delete`), `key`, `name` |
| `t3_cycle` | Gestiona ciclos/sprints (`list`, `active`, `create`, `update`, `activate`, `close`, `delete`) | `action`, `id`, `name`, `start_date`, `end_date`, `active`, `next_cycle_id` |
| `t3_list_tasks` | Lista tareas con filtros opcionales, búsqueda, `is_blocked` y `blocked_by_count` | `project`, `status` (`backlog\|todo\|in_progress\|done\|canceled`), `cycle` (`active\|none\|<id>`), `due` (`today\|upcoming\|overdue\|YYYY-MM-DD`), `label`, `search`, `limit` |
| `t3_get_task` | Consulta el detalle completo de una tarea (descripción, labels, relaciones, checklist, bitácora, logs de tiempo) | `code` *(requerido)* |
| `t3_create_task` | Crea una nueva tarea (por defecto `INBOX` / `backlog`, o `todo` si tiene `due`, proyecto o ciclo) | `title` *(requerido)*, `project`, `description`, `priority` (`none\|low\|medium\|high\|urgent`), `estimate_minutes`, `status` (`backlog\|todo`), `due`, `recurrence`, `labels`, `cycle`, `checklist` |
| `t3_update_task` | Edita campos de una tarea (incluye `append_description`) | `code` *(requerido)*, `title`, `description`, `append_description`, `estimate_minutes`, `priority`, `status`, `due`, `recurrence`, `labels`, `project`, `cycle` |
| `t3_update_task_status` | Cambia el estado de una tarea por su código | `code` *(requerido)*, `status` *(requerido: `backlog\|todo\|in_progress\|done\|canceled`)* |
| `t3_move_task` | Mueve una o varias tareas de proyecto, estado, prioridad o ciclo | `code` o `codes`, `project`, `status`, `priority`, `cycle` |
| `t3_delete_task` | Elimina una o varias tareas | `code` o `codes` |
| `t3_list_labels` | Lista los labels reutilizables | *(ninguno)* |
| `t3_checklist` | Gestiona pasos de checklist de una tarea | `action` *(requerido: `add\|list\|toggle\|done\|undone\|delete`)*, `code`, `title`, `item_id` |
| `t3_note` | Gestiona entradas de bitácora estructurada en una tarea | `action` *(requerido: `add\|list\|delete`)*, `code`, `kind` (`note\|decision\|blocker\|handoff`), `author`, `body`, `note_id` |
| `t3_relation` | Gestiona relaciones entre tareas (`blocked_by` / `related`) | `action` (`list\|add\|delete`), `code`, `kind` (`blocked_by\|related`), `target_code` |
| `t3_agenda` | Consulta timeline/agenda diaria (incl. `calendar_events` CalDAV) o planifica tareas | `action` (`view\|plan`), `date`, `project`, `cycle`, `code`, `codes`, `target` |
| `t3_goal` | Consulta progreso de metas o configura objetivos y pausas | `action` (`status\|set`), `daily_minutes`, `weekly_minutes`, `break_every_minutes` |
| `t3_budget` | Gestiona presupuestos de tiempo por proyecto/ciclo y burn-down | `action` (`list\|show\|set\|delete`), `project`, `cycle`, `target_minutes` |
| `t3_report` | Genera reporte de tiempo y completadas por período | `period` (`today\|yesterday\|week\|custom`), `from`, `to`, `project`, `cycle` |
| `t3_review` | Consulta revisión diaria o cierra la jornada con decisiones de arrastre | `action` (`status\|close`), `project`, `cycle`, `decisions`, `carry_all_pending`, `stop_active_timer` |
| `t3_sync` | Sincronización multi-dispositivo explícita bajo demanda | `action` (`status\|pull\|push\|sync`), `fetch` |
| `t3_timer` | Controla el cronómetro activo | `action` *(requerido: `start\|resume\|stop\|status`)*, `code` *(requerido cuando `action == "start"`)*, `note` |
| `t3_log` | Gestiona registros manuales de tiempo | `action` *(requerido: `add\|list\|edit\|delete`)*, `code`, `entry_id`, `duration`, `minutes`, `note` |

### MCP Resources expuestos

- `resources/list` y `resources/read` exponen **`t3://context/active`**, un snapshot JSON liviano con el ciclo activo, cronómetro en curso, tareas `in_progress`, progreso de metas de foco y últimas notas `handoff` recientes.

### Protocolo recomendado para agentes

1. **Al arrancar:** leer `t3://context/active` (o `t3_list_tasks`) y `t3_get_task` sobre la tarea objetivo para recuperar checklist y notas `decision`/`handoff` previas.
2. **Durante la ejecución:** iniciar `t3_timer` cuando corresponda tracking real, actualizar `t3_checklist` y registrar decisiones relevantes con `t3_note` (`kind: "decision"`).
3. **Al cerrar o quedar bloqueado:** dejar un `t3_note` (`kind: "handoff"` o `"blocker"`) con archivos modificados, checks ejecutados y siguiente paso concreto antes de detener el timer. Ejecutar `t3_sync` explícitamente cuando se requiera sincronizar entre equipos.

---

## Configuración y variables de entorno

| Opción / Variable | Prioridad | Valor por defecto | Uso |
| :--- | :--- | :--- | :--- |
| `--db <ruta>` / `T3_DB_PATH` | 1. `--db`, 2. `T3_DB_PATH`, 3. `$XDG_DATA_HOME` | `~/.local/share/t3/data.db` | Ruta al archivo SQLite local |
| `XDG_DATA_HOME` | Usada si `--db` y `T3_DB_PATH` están vacías | `~/.local/share` | Directorio base XDG (`$XDG_DATA_HOME/t3/data.db`) |
| `$XDG_CONFIG_HOME/t3/views.json` | Se crea on demand | `~/.config/t3/views.json` | Vistas guardadas usadas por la paleta de comandos |
| `$XDG_CONFIG_HOME/t3/sync.json` | Creado por `t3 sync init` | `~/.config/t3/sync.json` | Configuración persistente de sync (`backend`, `remote`, `branch`, `local_dir`, `device_id`, `include_views`) |
| `$XDG_CONFIG_HOME/t3/caldav.json` | Opcional (CalDAV solo lectura) | `~/.config/t3/caldav.json` | Configuración CalDAV (permisos `0600` recomendados); preferir `T3_CALDAV_PASSWORD` para la contraseña |
| `T3_CALDAV_PASSWORD` | Env var sobrescribe el archivo | *(ninguno)* | Contraseña/app-password de CalDAV (evita guardarla en texto plano en `caldav.json`) |
| `--backend` / `T3_SYNC_BACKEND` | 1. `--backend`, 2. `T3_SYNC_BACKEND`, 3. `sync.json` | `git` (o `rclone` si se usa `T3_RCLONE_REMOTE`) | Backend de sincronización (`git` o `rclone`) |
| `--remote` / `T3_SYNC_REMOTE` | 1. `--remote`, 2. `T3_SYNC_REMOTE`, 3. `sync.json` | *(ninguno)* | URL o ruta de repositorio Git para `t3 sync` |
| `--branch` / `T3_SYNC_BRANCH` | 1. `--branch`, 2. `T3_SYNC_BRANCH`, 3. `sync.json` | `main` | Rama Git utilizada por `t3 sync` |
| `--repo-dir` / `T3_SYNC_DIR` | 1. `--repo-dir`, 2. `T3_SYNC_DIR`, 3. `sync.json` | `~/.local/share/t3/sync-repo` | Working tree local de Git para snapshots particionados |
| `--remote <destino>` / `T3_RCLONE_REMOTE` | 1. `--remote`, 2. `T3_RCLONE_REMOTE` | `gdrive:apps/t3/data.db` | Destino remoto para el backend `rclone` (`t3 sync push\|pull --backend rclone`) |

---

## Arquitectura y desarrollo

Consulta [`docs/ARCHITECTURE.md`](docs/ARCHITECTURE.md) para ver la separación estricta de capas (`domain -> storage/sqlite -> service -> cli / tui / mcp`) y las decisiones de diseño de SQLite, snapshots y MCP.

```bash
make vet      # Ejecuta go vet ./...
make test     # Ejecuta go test -v ./...
make build    # Compila ./bin/t3 con metadatos de versión
make smoke    # Ejecuta smoke test E2E aislado sobre ./bin/t3
make dist     # Genera paquetes multiplataforma + checksums.txt en ./dist/
make release  # Valida, incrementa SemVer (BUMP=patch|minor|major), crea tag y genera ./dist/
```

### Plataformas soportadas

Todos los binarios de release se compilan estáticos (`CGO_ENABLED=0`) usando SQLite en Go puro (`modernc.org/sqlite`):

| SO | Arquitectura | Artefacto | Smoke test | Notas / Limitaciones |
|---|---|---|---|---|
| Linux | `amd64` | `.tar.gz` | E2E automatizado (`scripts/smoke-e2e.sh` en CI y Release) | Plataforma principal; alertas de escritorio vía `notify-send` si está disponible |
| Linux | `arm64` | `.tar.gz` | Compilación cruzada CGO-free + checksum verificado | Mismo comportamiento CLI/TUI/MCP que `linux/amd64` |
| macOS (Darwin) | `amd64` | `.tar.gz` | Compilación cruzada CGO-free + checksum verificado | Alertas de escritorio degradan sin error si no hay notificador |
| macOS (Darwin) | `arm64` | `.tar.gz` | Compilación cruzada CGO-free + checksum verificado | Binario nativo Apple Silicon |
| Windows | `amd64` | `.zip` (`t3.exe`) | Compilación cruzada CGO-free + checksum verificado | Colores/mouse dependen de la terminal (Windows Terminal recomendado); Git sync requiere `git` en `PATH` |

Se puede sobrescribir `PLATFORMS` (por ejemplo: `make dist PLATFORMS="linux/amd64"`).

`make smoke` ejecuta [`scripts/smoke-e2e.sh`](scripts/smoke-e2e.sh) sobre un directorio temporal aislado (`XDG_*` y `T3_DB_PATH`) sin tocar datos reales. Valida: `version` (`--json`), creación de proyecto y ciclo, captura y asignación a ciclo, checklist, `note` estructurada, `relation` e `is_blocked`, `project`/`cycle`/`label`/`sync status` `--json`, `goal`, timer `start`/`status`/`stop` + `log` manual (`add`/`list`/`edit`/`delete`), `budget` + burn-down, `agenda`, `report` (`--json` con `budget`), `review` + `review close`, `snapshot` create/restore, round-trip `export`/`import` JSON (tareas, presupuestos, checklists, notas y relaciones) hacia una segunda DB, smoke stdio de `t3 mcp` y `doctor --json`.

Al pushear un tag `v*` se dispara el workflow **Release**, que corre los tests, `smoke-e2e.sh`, compila la matriz de plataformas, verifica `checksums.txt` y publica la GitHub Release. `make gh-release` queda disponible como fallback manual.

---

## Licencia

Publicado bajo licencia [MIT](LICENSE) — Copyright (c) 2026 Fernando Merlo.
