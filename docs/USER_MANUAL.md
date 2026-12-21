# Manual de Usuario — `t3` (Time & Task Tracker)

Guía práctica completa para usar **`t3`** en el día a día desde la **TUI** (interfaz interactiva en terminal), la **CLI** (comandos y scripts) y el servidor **MCP** (integración con asistentes de IA).

---

## 1. Conceptos clave

`t3` es una herramienta **local-first**: todos tus datos viven en una base SQLite local en tu equipo, sin servidores obligatorios ni dependencias externas en runtime.

| Concepto | Qué es | Ejemplo |
| :--- | :--- | :--- |
| **Proyecto** | Agrupa tareas bajo una clave corta (2–8 caracteres alfanuméricos, mayúsculas). Cada tarea recibe un código correlativo. | `INBOX` (creado por defecto), `OPS` → `OPS-1`, `OPS-2` |
| **Ciclo / Sprint** | Iteración con fecha de inicio, fin y estado (`upcoming`, `active`, `closed`). Solo puede haber **un ciclo activo** a la vez. | `Sprint 1` (`2026-12-01` .. `2026-12-14`) |
| **Tarea** | Unidad de trabajo con estado (`backlog`, `todo`, `in_progress`, `done`, `canceled`), prioridad (`none`..`urgent`), estimación, vencimiento, recurrencia, labels, checklist, bitácora y relaciones. | `INBOX-1` |
| **Timer activo** | Solo puede existir **un cronómetro corriendo** a la vez. Iniciar uno nuevo cierra automáticamente el anterior en la misma transacción. Al salir de la TUI, el timer sigue corriendo en SQLite. | `OPS-1 [00:24:15]` |
| **Checklist** | Pasos embebidos dentro de una tarea con progreso `done/total`. | `[✓] Verificar migraciones` |
| **Bitácora (`TaskNote`)** | Notas estructuradas por tarea con tipo: `note`, `decision`, `blocker` o `handoff`. | `[decision] Mantener sync bajo demanda` |
| **Relaciones** | Dependencias o vínculos entre tareas: `blocked_by` (bloqueada por) y `related` (relacionada). | `INBOX-1 blocked_by INBOX-2` (`⛔1`) |
| **Presupuesto (`Budget`)** | Límite de tiempo para un proyecto, un ciclo o ambos, con cálculo de consumo y *burn-down*. | `20h` para `Sprint 1` |

### Cómo funciona el flujo `INBOX` → `Backlog` → `Activas`

- Al crear una tarea en `INBOX` **sin fecha límite, ciclo ni estado explícito**, entra en **`backlog`** (fuera del ciclo activo) para no contaminar el sprint en curso.
- Si indicás otro proyecto (`-p OPS` / `@OPS`), una fecha límite (`--due today` / `due:hoy`), un estado (`-s todo` / `#todo`) o un ciclo (`--cycle active`), la tarea entra en **`todo`** (y se asigna al ciclo activo si existe).
- La vista **`Backlog`** omite automáticamente el filtro de ciclo activo para que nunca pierdas tareas pendientes sin sprint asignado.
- Iniciar el timer sobre una tarea en `backlog` o `todo` la pasa automáticamente a **`in_progress`**.

### Zonas horarias y fechas

- Los timestamps internos se almacenan en **UTC** y se muestran en tu zona horaria local.
- Las fechas límite (`due_date`) son *date-only* (`YYYY-MM-DD`): `Hoy`, `Próximas` y `Vencidas` se calculan contra tu día local. Las tareas `done` o `canceled` nunca cuentan como vencidas.

---

## 2. Instalación y archivos en disco

### Instalación

```bash
# Opción 1: con Go 1.26+
go install github.com/fdomerlo/t3/cmd/t3@latest

# Opción 2: desde el repositorio
git clone https://github.com/fdomerlo/t3.git
cd t3
make build
make install   # instala en $GOPATH/bin o ~/.local/bin
```

Herramientas opcionales en `$PATH`:
- **`git`**: sincronización multi-dispositivo (`t3 sync`).
- **`rclone`**: sincronización legacy de archivo único (`--backend rclone`).
- **`notify-send`**: notificaciones de escritorio al terminar bloques Pomodoro o pausas sugeridas.

### Dónde se guardan los datos (XDG)

| Archivo | Ruta por defecto | Propósito |
| :--- | :--- | :--- |
| Base de datos | `$XDG_DATA_HOME/t3/data.db` (`~/.local/share/t3/data.db`) | Fuente de verdad SQLite |
| Repo Git de sync | `$XDG_DATA_HOME/t3/sync-repo` | Working tree particionado para `t3 sync` |
| Config de sync | `$XDG_CONFIG_HOME/t3/sync.json` (`~/.config/t3/sync.json`) | Remoto, rama, backend y `device_id` |
| Vistas guardadas | `$XDG_CONFIG_HOME/t3/views.json` | Filtros guardados de `Ctrl+K` |
| Config CalDAV | `$XDG_CONFIG_HOME/t3/caldav.json` | Eventos de calendario de solo lectura (opcional) |

> **Tip:** para probar sin tocar tus datos reales, pasá `--db /ruta/test.db` o exportá `T3_DB_PATH=/ruta/test.db`.

---

## 3. Guía de la TUI (interfaz interactiva)

Ejecutá `t3` sin subcomandos para abrir la interfaz interactiva (podés personalizar Pomodoro con `t3 --pomodoro 25m --break 5m`).

### 3.1 Anatomía de la pantalla

1. **Barra superior (clickeable con mouse):**
   - Pestañas de vista: `Activas`, `Todas`, `Backlog`.
   - Botones de vistas/overlays: `a Agenda`, `r Resumen`, `T Reportes`, `E Matriz`, `S Sync`.
   - Podés hacer clic entre cualquiera de ellos directamente, incluso estando dentro de otra vista (incluida **Matriz**).
2. **Barra de contexto:** muestra pills clickeables del proyecto actual, ciclo activo, filtro de fecha, filtro por label y vencidas.
3. **Panel principal:** tabla de tareas (o *Split View* cuando la terminal tiene al menos **110 columnas**, con lista a la izquierda y detalle en vivo a la derecha).
4. **Barra inferior (*statusline*):** timer activo, metas de foco, feedback de operaciones y ayuda contextual (`?` despliega la ayuda completa).

### 3.2 Captura rápida inline (`n`)

Presioná `n` para crear una tarea con tokens en una sola línea:

```text
Corregir timeout en sync @OPS !urgent ~45m #todo due:hoy recur:weekly +backend +sync
```

| Token | Efecto |
| :--- | :--- |
| `@PROJ` | Proyecto destino (ej. `@OPS`, `@INBOX`) |
| `!prio` | Prioridad: `!none`, `!low`, `!medium`, `!high`, `!urgent` |
| `~dur` | Estimación: `~30m`, `~1h30m`, `~2h` |
| `#estado` | Estado inicial: `#backlog`, `#todo`, `#in_progress` |
| `due:FECHA` | Fecha límite: `hoy`/`today`, `mañana`/`tomorrow`, `+7d`, `-1d`, `YYYY-MM-DD` |
| `recur:REGLA` | Recurrencia: `daily`, `weekdays`, `weekly`, `monthly`, `Nd`, `Nw`, `Nm` |
| `+tag` / `label:tag` | Asigna uno o varios labels (se crean si no existen) |

### 3.3 Navegación, filtros y selección múltiple

| Atajo | Acción |
| :--- | :--- |
| `j`/`↓`, `k`/`↑`, `g`/`G`, `J`/`K` (`pgdn`/`pgup`) | Moverse en la lista / ir al inicio o fin / paginar |
| `1` / `2` / `3` / `Tab` | Cambiar entre `Activas`, `Todas` y `Backlog` |
| `P` | Selector de proyectos (`j`/`k`, `1`–`9`, `a` todos, `r` renombrar) |
| `c` | Activar/desactivar filtro por ciclo activo |
| `f` | Rotar filtro por fecha (`Todas` → `Hoy` → `Próximas` → `Vencidas`) |
| `L` | Rotar filtro por label |
| `/` | Buscar por código, título o estado |
| `v` / `V` | Marcar/desmarcar tarea / seleccionar todas las filtradas |
| `m` | Mover tarea actual o seleccionadas a otro proyecto (recalcula código) |
| `M` / `A` | Asignar ciclo en lote / **agregar labels en lote** (selector interactivo) |
| `s` / `p` / `d` / `x` | Rotar estado / prioridad / marcar `done` / eliminar (con confirmación) |
| `C` / `N` | Crear nuevo ciclo (permite cerrar y migrar el activo) / nuevo proyecto |
| `←`/`h`, `→`/`l` | Cambiar foco entre lista y detalle en *Split View* |
| `Click` / `Doble click` / `Rueda` | Seleccionar / abrir detalle / scroll (`Ctrl+Click` o clic derecho multi-selección, `Shift+Click` rango) |
| `Esc` / `q` / `Ctrl+C` | Volver/limpiar filtro / salir (los modales se cierran con `q` o `Esc` sin cerrar la app) |

### 3.4 Panel de detalle y edición (`Enter` / `e`)

Dentro del detalle tenés 3 secciones navegables con `Tab`: **Checklist**, **Bitácora** y **Time Entries**, además de la lista de relaciones si existen.

- **Editar tarea (`i` o `Enter`):** formulario unificado de 10 campos (`Título`, `Desc`, `Est`, `Vence`, `Recur`, `Labels`, `Ciclo`, `Estado`, `Prio`, `Proy`).
  - **Selector interactivo de etiquetas (`Labels`, campo 6 y bulk `A`):**
    - `j`/`k` (o `←`/`→` en edición) para moverse por el catálogo existente.
    - `Space` para marcar/desmarcar etiquetas.
    - `/` (o `+` / `n`) para filtrar en vivo o **crear etiquetas nuevas** (separadas por coma si son varias). `Enter` añade y vuelve a la lista; si el catálogo está vacío en bulk `A`, podés escribir directo y aplicar con `Enter`.
- **Checklist:** `c` agregar paso, `v` marcar/desmarcar, `x` borrar paso.
- **Bitácora:** `b` agregar nota (`Tab` cambia el tipo entre `note`, `decision`, `blocker` y `handoff`), `x` borrar nota.
- **Time Entries:** `a` agregar registro manual, `e` editar registro cerrado, `x` borrar registro.
- **Relaciones:** se gestionan desde `Ctrl+K` (`Relación: vincular tarea` / `quitar vínculo`) tomando como origen la tarea abierta en detalle (o la seleccionada).

### 3.5 Matriz de Eisenhower (`E`)

Clasifica automáticamente tus tareas abiertas según **urgencia** (`due_date` vencida o hoy) e **importancia** (prioridad `high` o `urgent`):

| Cuadrante | Criterio | Uso |
| :--- | :--- | :--- |
| **Q1 Hacer** | Urgente + Importante | Atender primero |
| **Q2 Planificar** | No urgente + Importante | Agendar foco |
| **Q3 Delegar** | Urgente + No importante | Resolver rápido o delegar |
| **Q4 Diferir** | No urgente + No importante | Revisar o posponer |

Atajos dentro de la Matriz:
- `h`/`j`/`k`/`l` o flechas: moverse entre filas (con scroll automático) y cuadrantes.
- `Tab` / `Shift+Tab`: saltar entre cuadrantes.
- `1`–`4`: filtrar la lista principal a ese cuadrante; `f`: filtrar al cuadrante en foco; `0` / `c`: limpiar filtro.
- `Enter`: abrir la tarea seleccionada en el detalle (limpia el filtro de ciclo si la tarea no pertenece al ciclo activo).
- `E`, `q`, `Esc` o clic en otro botón superior: salir o cambiar de vista.

### 3.6 Agenda (`a`), Reportes (`T`), Presupuestos (`b`) y Resumen Diario (`r`)

- **Agenda diaria (`a`):** muestra vencidas, planificadas, timeline real y eventos CalDAV (si están configurados). Usá `1`/`2`/`3` para `Hoy`/`Mañana`/`Ayer`, `h`/`m`/`u` para planificar/desplanificar la tarea, `t` para timer y `d` para completar.
- **Reportes (`T`):** desglose por proyecto, tarea y completadas. `1`/`2`/`3` cambian período (`Hoy`/`Ayer`/`Semana`), `←`/`→` navegan períodos, **`b`** abre el modal de presupuesto de tiempo (poner `0` o vaciar el input elimina el presupuesto).
- **Resumen Diario (`r`):** revisá el día y decidí el arrastre de cada tarea pendiente (`Space`/`Enter`/`a` cicla `carry_over`, `backlog`, `done`, `keep`; `d` completa; `b` manda a backlog; `c` cierra la jornada deteniendo el timer activo y aplicando las decisiones).
- **Pomodoro y metas (`o` / `O`):** `o` alterna bloques foco/descanso; `O` configura meta diaria, semanal y alerta de pausa continua. Si un timer queda sin interacción más de 30 minutos, aparece el aviso de inactividad (`s`/`Enter`/`Esc` seguir, `t` recortar hasta la última actividad).

### 3.7 Paleta de comandos (`Ctrl+K`) y vistas guardadas

Desde `Ctrl+K` podés buscar acciones, saltar directo a cualquier tarea o proyecto, guardar/aplicar combinaciones de filtros (*vistas guardadas*) y abrir los modales operativos:

- **Diagnóstico de salud (`doctor`)**: ejecuta checks en vivo con scroll por rueda/flechas y recarga con `r` (credenciales en URL siempre redactadas).
- **Presupuestos de tiempo** (`T→b` o `Ctrl+K`).
- **Snapshot: Crear copia local**: genera un archivo SQLite consistente con `VACUUM INTO` y opción de sobrescribir.
- **Snapshot: Restaurar copia local**: flujo seguro en dos pasos (verifica `PRAGMA integrity_check` → pide confirmación explícita → cierra SQLite, respalda la DB actual, restaura atómicamente y reabre la TUI con el estado restaurado).
- **Relación: vincular / quitar vínculo** (`blocked_by` / `related`).
- **Exportar / Importar** tareas (JSON v2 o Markdown).
- **Sync** (`Sync now`, `Pull`, `Push`, `Ver estado`, `Configurar repositorio Git`).

---

## 4. Guía de la CLI

Todos los comandos de lectura aceptan **`--json`** con salida limpia sin códigos ANSI.

### 4.1 Proyectos y ciclos

```bash
t3 project add OPS "Operaciones"
t3 project list --json
t3 project update OPS "Operaciones y SRE"
t3 project delete OPS                     # solo si está vacío y no es INBOX

t3 cycle add "Sprint 2" --start 2026-12-15 --end 2026-12-28 --active
t3 cycle list --json
t3 cycle close 1 --next 2                 # migra backlog/todo/in_progress al ciclo 2
t3 cycle activate 2
```

### 4.2 Tareas, checklists, bitácora y relaciones

```bash
# Crear y consultar
t3 add "Implementar webhooks" -p OPS -e 2h --priority high --due +3d --label api,backend
t3 add "Daily standup" --due today --recur weekdays -e 15m
t3 list --project OPS --status todo --due upcoming --json
# list --json incluye is_blocked y blocked_by_count

# Editar (validación atómica antes de guardar) y mover (una o varias tareas)
t3 edit OPS-1 --title "Webhooks v2" --estimate 90m --priority urgent --label api
t3 move OPS-1 OPS-2 done                  # estado posicional con múltiples tareas
t3 move OPS-1 --project INBOX --cycle active --status in_progress
t3 done OPS-1 OPS-2
t3 delete OPS-2

# Checklists
t3 checklist add OPS-1 "Definir payload"
t3 checklist list OPS-1 --json
t3 checklist toggle 1
t3 checklist done 1
t3 checklist delete 1

# Bitácora estructurada (note | decision | blocker | handoff)
t3 note add OPS-1 "Usar firma HMAC-SHA256" --kind decision --author dev
t3 note list OPS-1 --json
t3 note delete 1

# Relaciones entre tareas (blocked_by | related)
t3 relation add OPS-1 blocked_by OPS-2
t3 relation list OPS-1 --json             # devuelve [] si no hay vínculos
t3 relation delete OPS-1 blocked_by OPS-2
```

### 4.3 Tiempo, agenda, metas, presupuestos, reportes y revisión

```bash
# Timer persistente
t3 start OPS-1 -n "Implementando firma"
t3 status
t3 status --json --warn-after 50m         # una línea, ideal para Waybar/tmux
t3 stop
t3 resume

# Logs manuales (add | list | edit | delete)
t3 log add OPS-1 --duration 45m -n "Revisión"
t3 log list OPS-1 --json
t3 log edit 1 --duration 1h -n "Revisión extendida"
t3 log delete 1

# Agenda, metas y presupuestos
t3 agenda --date today --json
t3 agenda plan OPS-1 --to tomorrow
t3 goal set --daily 4h --weekly 20h --break-every 50m
t3 goal --json
t3 budget set 10h --cycle active
t3 budget show --cycle active --json
t3 budget list --json

# Reportes y cierre de jornada
t3 report --period week --cycle active --json
t3 review --json
t3 review close --carry-all --json
```

### 4.4 Exportación, importación y diagnóstico

```bash
t3 export -f json -o tareas.json          # JSON v2 preserva labels, recurrencia, checklists, notas, budgets y relaciones
t3 export -f md -o tareas.md
t3 import tareas.json --on-conflict skip --json   # skip | update | new
t3 doctor                                 # solo lectura, exit != 0 ante fallas
t3 doctor --json
t3 version --json
```

### 4.5 Ejemplo para barra de estado (Waybar / tmux)

`t3 status --json` imprime una sola línea JSON sin ANSI:

```json
{"active":true,"task_code":"OPS-1","task_title":"Webhooks v2","project_key":"OPS","elapsed_seconds":3060,"elapsed_formatted":"00:51:00","overdue":true,"pending_count":4}
```

---

## 5. Calendario CalDAV (opcional, solo lectura)

Podés mostrar tus reuniones/eventos del día dentro de `t3 agenda` y la vista Agenda (`a`) de la TUI.

1. Creá `~/.config/t3/caldav.json` con permisos restrictivos (`chmod 600 ~/.config/t3/caldav.json`):

```json
{
  "url": "https://cal.example.com/dav/calendars/usuario/personal/",
  "username": "usuario"
}
```

2. Exportá la contraseña o *app-password* en la variable de entorno (recomendado en vez de guardarla en el archivo):

```bash
export T3_CALDAV_PASSWORD="tu-app-password"
```

3. Verificá la configuración con `t3 doctor` (chequea JSON válido, permisos `0600` si hay contraseña en texto plano y redacta credenciales en URLs).

Notas: la integración es **solo lectura**, expande eventos recurrentes (`RRULE`) con `<C:expand>`, ignora subcomponentes `VALARM` y filtra eventos de día completo en tu fecha local.

---

## 6. Sincronización multi-dispositivo (Git y rclone)

### 6.1 Git Sync (recomendado)

Mantiene SQLite como fuente de verdad local y sincroniza un árbol determinista de archivos JSON/JSONL (`schema_version: 3`) en `$XDG_DATA_HOME/t3/sync-repo`:

- `meta.json` (versión de formato y compatibilidad)
- `projects.json`, `labels.json`, `cycles.json`, `focus_settings.json`, `budgets.json`, `relations.json`, `views.json` (opcional)
- `tasks/<sync_id>.json` (incluye labels, recurrencia, checklist y notas)
- `time_entries/YYYY-MM.jsonl` (solo sesiones cerradas; timers activos quedan locales)
- `tombstones/*.jsonl` (propaga borrados de tareas, ciclos, entradas, labels, proyectos, budgets y relaciones)

```bash
# 1. Inicializar en cada estación (usá un repo Git privado)
t3 sync init git@github.com:tu-usuario/t3-data.git

# 2. Uso diario (también con 'S' en la TUI)
t3 sync status --fetch
t3 sync                 # export -> commit -> pull --rebase -> apply -> push
t3 sync pull
t3 sync push
```

Conflictos concurrentes se resuelven automáticamente (LWW por `updated_at`, unión de JSONL, merge de notas por `SyncID` y protección de timers activos locales). Si preferís abortar manualmente ante un conflicto, usá `--no-auto-resolve`.

### 6.2 `rclone` (backend legacy de archivo único)

```bash
t3 sync push --backend rclone --remote gdrive:apps/t3/data.db
t3 sync pull --backend rclone --remote gdrive:apps/t3/data.db
```

---

## 7. Respaldos, restauración y recuperación

- **Crear snapshot manual:**
  ```bash
  t3 snapshot create ./backups/t3-$(date +%Y%m%d).db --overwrite
  ```
  También desde la TUI en `Ctrl+K` → **Snapshot: Crear copia local**.
- **Restaurar snapshot:**
  - Desde la TUI: `Ctrl+K` → **Snapshot: Restaurar copia local** (verifica integridad, pide confirmación, respalda la DB actual, restaura y reabre).
  - Desde CLI (cerrando antes instancias de TUI/MCP):
    ```bash
    t3 snapshot restore ./backups/t3-20261221.db
    ```
- **Backups automáticos:** antes de migraciones pendientes o pulls de sync se crean `<data.db>.pre-migration.<timestamp>.bak` y `<data.db>.pre-sync.<timestamp>.bak` (permisos `0600`). En CLI no-TUI el aviso se imprime en `stderr` para no romper salidas `--json`.
- **Si algo falla:** ejecutá `t3 doctor`, ubicá el último backup válido y restauralo con `t3 snapshot restore`. Detalles técnicos en [`docs/ARCHITECTURE.md`](ARCHITECTURE.md).

---

## 8. Integración con agentes de IA (MCP)

Configurá el servidor stdio en tu cliente MCP (OpenCode, Zed, Claude Code, Cursor):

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

Expone el recurso `t3://context/active` y **22 tools**: `t3_list_projects`, `t3_project`, `t3_cycle`, `t3_list_tasks`, `t3_get_task`, `t3_create_task`, `t3_update_task`, `t3_update_task_status`, `t3_move_task`, `t3_delete_task`, `t3_list_labels`, `t3_checklist`, `t3_note`, `t3_relation`, `t3_agenda`, `t3_goal`, `t3_budget`, `t3_report`, `t3_review`, `t3_sync`, `t3_timer` y `t3_log`.

Flujo sugerido para sesiones con agentes:
1. Leer `t3://context/active` y `t3_get_task` para recuperar contexto, checklist, relaciones y notas previas.
2. Registrar decisiones técnicas con `t3_note --kind decision` y avanzar pasos con `t3_checklist`.
3. Al cerrar o pausar, dejar una nota `handoff` o `blocker` con archivos tocados, pruebas ejecutadas y siguiente paso.

Referencia compacta: [`skill/.agents/skills/t3-manager/references/tools.md`](../skill/.agents/skills/t3-manager/references/tools.md).

---

## 9. Solución de problemas

- **Error `database is locked`:** verificá si hay otro proceso ejecutando operaciones largas y corré `t3 doctor`. `t3` usa WAL, `_txlock=immediate` y `_pragma=busy_timeout(5000)` para convivencia segura entre TUI, CLI y MCP.
- **Credenciales en errores de sync/CalDAV:** `t3` redacta automáticamente tokens y passwords en URLs (`***`), pero es recomendable usar SSH para Git y `T3_CALDAV_PASSWORD` para CalDAV.
- **`t3` no muestra tareas nuevas en la vista `Activas`:** revisá si están en `Backlog` (`3`), filtradas por otro proyecto (`P`) o fuera del ciclo activo (`c`). Presioná `Ctrl+K` → **Limpiar filtros** para restablecer.
- **No se ven eventos de CalDAV en Agenda:** ejecutá `t3 doctor` y confirmá que `T3_CALDAV_PASSWORD` esté exportada en la misma sesión donde lanzás `t3`.
- **Sincronización rechaza `meta.json`:** el repo remoto fue escrito por una versión más nueva de `t3`; actualizá el binario antes de volver a ejecutar `t3 sync`.
