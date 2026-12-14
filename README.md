# `tui-task-traker` (`t3`)

Gestor de tareas, ciclos/sprints, snapshots seguros y seguimiento de tiempo (*time tracking*) **local-first** para terminal, escrito en Go. Combina la agilidad de teclado y claridad estructural de **Linear** con el enfoque diario, Pomodoro y control de tiempo de **SuperProductivity** en un único binario portable (`t3`) sin dependencias externas ni CGO.

---

## Tabla de contenidos

- [Características principales](#características-principales)
- [Instalación y compilación](#instalación-y-compilación)
- [Configuración, rutas y variables de entorno](#configuración-rutas-y-variables-de-entorno)
- [Manual de uso de la CLI](#manual-de-uso-de-la-cli)
  - [Referencia rápida de comandos](#referencia-rápida-de-comandos)
  - [Flags globales y referencias de tareas](#flags-globales-y-referencias-de-tareas)
  - [Proyectos (`t3 project`)](#proyectos-t3-project)
  - [Ciclos / Sprints (`t3 cycle`)](#ciclos--sprints-t3-cycle)
  - [Tareas (`t3 add`, `t3 list`, `t3 done`)](#tareas-t3-add-t3-list-t3-done)
  - [Cronómetro y registros manuales (`t3 start`, `t3 stop`, `t3 status`, `t3 log`)](#cronómetro-y-registros-manuales-t3-start-t3-stop-t3-status-t3-log)
  - [Reportes de tiempo (`t3 report`)](#reportes-de-tiempo-t3-report)
  - [Snapshots y restauración segura (`t3 snapshot`)](#snapshots-y-restauración-segura-t3-snapshot)
  - [Sincronización remota con `rclone` (`t3 sync`)](#sincronización-remota-con-rclone-t3-sync)
  - [Autocompletado de shell (`t3 completion`)](#autocompletado-de-shell-t3-completion)
- [Manual de la TUI (Interfaz interactiva)](#manual-de-la-tui-interfaz-interactiva)
  - [Lanzamiento y parámetros Pomodoro](#lanzamiento-y-parámetros-pomodoro)
  - [Atajos de teclado: Lista principal](#atajos-de-teclado-lista-principal)
  - [Atajos de teclado: Panel de detalle (`Enter` o `e`)](#atajos-de-teclado-panel-de-detalle-enter-o-e)
  - [Atajos en formularios, búsqueda y confirmaciones](#atajos-en-formularios-búsqueda-y-confirmaciones)
  - [Modo Pomodoro y Resumen Diario (`r`)](#modo-pomodoro-y-resumen-diario-r)
- [Flujos de trabajo e integraciones](#flujos-de-trabajo-e-integraciones)
- [Manual de ayuda rápida y solución de problemas](#manual-de-ayuda-rápida-y-solución-de-problemas)
- [Arquitectura del proyecto](#arquitectura-del-proyecto)
- [Desarrollo y tests](#desarrollo-y-tests)
- [Documentación adicional y licencia](#documentación-adicional-y-licencia)

---

## Características principales

- **Binario único sin CGO:** SQLite embebido en Go puro (`modernc.org/sqlite`) con migraciones automáticas embebidas (`embed`) y creación automática del proyecto por defecto `CORE`.
- **Dualidad TUI + CLI:**
  - Ejecutar `t3` sin subcomandos inicia la **interfaz interactiva (TUI)** con Bubble Tea.
  - Los subcomandos permiten automatización completa desde terminal, scripts o barras de estado (`Waybar`, `tmux`, `Polybar`).
- **Multi-proyecto y Ciclos/Sprints:** soporte para múltiples proyectos (`CORE`, `OPS`, `WEB`, etc.), ciclos con restricción de un único ciclo `active` a la vez y cierre transaccional con migración automática de tareas pendientes (`backlog`, `todo`, `in_progress`) al siguiente ciclo.
- **Invariante transaccional de cronómetro:** solo puede haber un `TimeEntry` activo (`ended_at IS NULL`) a la vez; iniciar un timer nuevo cierra automáticamente el anterior con la misma marca temporal UTC y pasa la tarea de `backlog`/`todo` a `in_progress`.
- **Reportes, Pomodoro y Resumen Diario:** reportes filtrables por período (`today`, `yesterday`, `week`, `--from`/`--to`) en tabla o `--json` ajustados a zona horaria local, modo Pomodoro (`--pomodoro 25m --break 5m`) y vista de resumen diario en TUI.
- **Snapshots seguros y sincronización `rclone`:** respaldos compactos y consistentes en caliente vía `VACUUM INTO`, verificación `PRAGMA integrity_check`, restauración atómica con copia previa `.bak` y sincronización `push`/`pull` mediante `rclone`.
- **Persistencia entre sesiones:** salir de la TUI (`q` / `Ctrl+C`) no detiene el cronómetro activo; el tiempo sigue corriendo en SQLite.

---

## Instalación y compilación

Requisitos para compilar desde el código fuente: **Go 1.26+** (el binario generado es estático con `CGO_ENABLED=0` y no requiere SQLite ni CGO en tiempo de ejecución).

```bash
# 1. Clonar el repositorio
git clone https://github.com/fdomerlo/tui-task-traker.git
cd tui-task-traker

# 2. Compilar el binario en ./bin/t3 (CGO_ENABLED=0, con metadatos de versión)
make build

# Opcional: generar paquete distribuible + checksums.txt en ./dist/ (linux/amd64)
make dist

# Opcional: incrementar SemVer (patch|minor|major), crear tag y generar ./bin/t3 + ./dist/
make release BUMP=minor

# 3. Instalar en $GOPATH/bin (o ~/.local/bin si GOPATH no está definido)
make install
```

También puedes ejecutar sin instalar usando Go directamente:

```bash
go run ./cmd/t3 --help
```

> **Dependencia opcional en tiempo de ejecución:**
> - `rclone` (en `$PATH`): requerido únicamente si utilizas `t3 sync push` o `t3 sync pull`.
> - `notify-send` (en `$PATH`): opcional para notificaciones de escritorio al completar bloques Pomodoro en la TUI.

---

## Configuración, rutas y variables de entorno

### Ubicación de la base de datos SQLite

La ruta del archivo SQLite se resuelve en este orden de prioridad:

1. Flag global `--db <ruta>`
2. Variable de entorno `T3_DB_PATH`
3. `$XDG_DATA_HOME/tui-task-traker/data.db`
4. Por defecto: `~/.local/share/tui-task-traker/data.db`

Al abrir una base de datos nueva o vacía, `t3` ejecuta automáticamente las migraciones SQL embebidas y crea el proyecto por defecto `CORE` (`Default`).

### Destino remoto para sincronización (`rclone`)

Para `t3 sync push` y `t3 sync pull`, el destino remoto se resuelve en este orden:

1. Flag `--remote <remote:ruta>`
2. Variable de entorno `T3_RCLONE_REMOTE`
3. Por defecto: `gdrive:apps/t3/data.db`

### Variables de entorno soportadas

| Variable | Uso | Valor por defecto |
| :--- | :--- | :--- |
| `T3_DB_PATH` | Ruta al archivo de base de datos SQLite | `$XDG_DATA_HOME/tui-task-traker/data.db` o `~/.local/share/tui-task-traker/data.db` |
| `XDG_DATA_HOME` | Directorio base XDG para datos locales | `~/.local/share` |
| `T3_RCLONE_REMOTE` | Destino remoto por defecto para `t3 sync` | `gdrive:apps/t3/data.db` |

---

## Manual de uso de la CLI

### Referencia rápida de comandos

| Comando | Descripción |
| :--- | :--- |
| `t3` | Abre la interfaz interactiva (TUI) |
| `t3 add <título...>` | Crea una nueva tarea |
| `t3 list` | Lista tareas con filtros por estado, proyecto y ciclo (`--json` opcional) |
| `t3 move <code\|id> [estado]` | Mueve una tarea de estado y/o ciclo (`--status`, `--cycle`) |
| `t3 edit <code\|id>` | Edita título, descripción, estimación, prioridad, estado o ciclo |
| `t3 delete <code\|id>` | Elimina una tarea y sus registros de tiempo asociados |
| `t3 start <code\|id>` | Inicia el cronómetro en una tarea (cierra cualquier otro activo) |
| `t3 stop` | Detiene el cronómetro activo actual |
| `t3 status` | Muestra el timer activo en formato compacto o `--json` (con `--warn-after`) |
| `t3 done <code\|id>` | Marca una tarea como `done` (y detiene su timer si estaba activo) |
| `t3 project add \| list \| update \| delete` | Crea, lista, renombra o elimina proyectos vacíos |
| `t3 cycle add \| list \| activate \| close \| update \| delete` | Gestiona ciclos/sprints, edición, cierre con migración y borrado |
| `t3 log add <code\|id>` | Registra manualmente tiempo pasado en una tarea |
| `t3 report` | Genera reportes de tiempo por período, proyecto, ciclo y tarea (`--json` opcional) |
| `t3 review [close]` | Muestra el resumen diario y cierra la jornada con arrastre de pendientes |
| `t3 export \| import` | Exporta e importa proyectos, ciclos, tareas y registros en JSON o Markdown |
| `t3 snapshot create \| restore` | Crea snapshots consistentes (`VACUUM INTO`) y restaura con verificación y `.bak` |
| `t3 sync push \| pull` | Sube o descarga la base de datos mediante `rclone` de forma segura |
| `t3 mcp` | Inicia el servidor Model Context Protocol (MCP) JSON-RPC 2.0 por stdio |
| `t3 completion <shell>` | Genera autocompletado para `bash`, `zsh`, `fish` o `powershell` |
| `t3 version` | Muestra versión, commit, fecha de compilación, Go y plataforma (`--json` opcional) |
| `t3 help [comando]` | Muestra la ayuda integrada de cualquier comando o subcomando |

### Flags globales y referencias de tareas

- **Flag global disponible en todos los subcomandos:**
  - `--db <ruta>`: sobrescribe `T3_DB_PATH` y la ruta XDG por defecto.
  - `-h, --help`: muestra la ayuda del comando actual.
- **Flag disponible en el comando raíz:**
  - `--version`: muestra la versión resumida del binario (`t3 v0.1.0 ...`).
- **Formato de referencia `<code|id>`:** los comandos que operan sobre una tarea aceptan tanto el código legible (`CORE-1`, insensible a mayúsculas/minúsculas como `core-1`) como el ID numérico interno (`1`).
- **Valores válidos de dominio:**
  - **Estados (`status`):** `backlog`, `todo`, `in_progress` (acepta alias `in-progress`), `done`, `canceled`.
  - **Prioridades (`priority`):** `none` (`0`), `low` (`1`), `medium` (`2`), `high` (`3`), `urgent` (`4`).
  - **Estimaciones / duraciones:** sintaxis Go (`30m`, `1h30m`, `2h`) o minutos enteros en estimaciones (ej. `45` → `45m`).

---

### Proyectos (`t3 project`)

Cada proyecto tiene una clave alfanumérica única de **2 a 8 caracteres en mayúsculas** (por ejemplo: `CORE`, `OPS`, `WEB`).

```bash
# Crear un proyecto
t3 project add OPS "Operaciones"
t3 project add WEB "Portal Web"

# Listar proyectos existentes
t3 project list

# Renombrar un proyecto existente
t3 project update OPS "Operaciones e Infra"

# Eliminar un proyecto vacío (no permite borrar CORE ni proyectos con tareas)
t3 project delete WEB
```

---

### Ciclos / Sprints (`t3 cycle`)

Solo puede existir **un único ciclo activo (`active`)** simultáneamente (garantizado a nivel de base de datos). Si creas una tarea con estado distinto de `backlog` mientras hay un ciclo activo, la tarea se asocia automáticamente a ese ciclo.

```bash
# Crear un ciclo y activarlo de inmediato (si no se pasan fechas, inicia hoy y dura 14 días)
t3 cycle add "Sprint 1" --start 2026-12-01 --end 2026-12-14 --active

# Crear un ciclo futuro en estado planificado
t3 cycle add "Sprint 2" --start 2026-12-15 --end 2026-12-28

# Listar todos los ciclos
t3 cycle list

# Editar nombre y/o fechas de un ciclo
t3 cycle update 2 --name "Sprint 2 (Navidad)" --end 2026-12-30

# Activar un ciclo por su ID
t3 cycle activate 2

# Cerrar un ciclo y migrar automáticamente tareas pendientes (backlog, todo, in_progress)
# Las tareas en done o canceled permanecen en el ciclo histórico cerrado
t3 cycle close 1 --next 2

# Eliminar un ciclo (desasocia las tareas sin borrarlas)
t3 cycle delete 2
```

**Flags de `t3 cycle add`:**
- `--start YYYY-MM-DD`: fecha de inicio (por defecto hoy).
- `--end YYYY-MM-DD`: fecha de fin (por defecto `start + 14 días`).
- `--active`: crea el ciclo directamente como ciclo activo.

**Flags de `t3 cycle update <id>`:**
- `--name <nombre>`: nuevo nombre del ciclo.
- `--start YYYY-MM-DD` / `--end YYYY-MM-DD`: nuevas fechas.

**Flags de `t3 cycle close <id>`:**
- `--next <id_destino>`: ID del ciclo al cual migrar tareas en estado `backlog`, `todo` o `in_progress`.

---

### Tareas (`t3 add`, `t3 list`, `t3 move`, `t3 edit`, `t3 done`, `t3 delete`)

```bash
# Crear tareas
t3 add "Diseñar esquema SQLite" -e 30m --priority high
t3 add "Configurar backups automáticos" -p OPS -s backlog -d "Usar snapshots diarios"
t3 add "Refactorizar API" --project WEB --estimate 1h30m --priority urgent --status todo

# Listar tareas (filtros combinables)
t3 list
t3 list --status in_progress
t3 list --project OPS --cycle active
t3 list --cycle 2
t3 list --cycle none

# Mover una tarea de estado y/o ciclo
t3 move CORE-1 in_progress
t3 move CORE-1 --status todo --cycle active
t3 move CORE-1 --cycle none

# Editar campos de una tarea existente
t3 edit CORE-1 --title "Nuevo título" -d "Detalle actualizado" -e 1h --priority urgent

# Marcar tarea como completada (si tenía el timer corriendo, lo detiene)
t3 done CORE-1
t3 done 1

# Eliminar una tarea y sus registros de tiempo
t3 delete CORE-1
```

**Flags principales:**
- **`t3 add <título...>`:** `-p/--project`, `-e/--estimate`, `-d/--description`, `--priority`, `-s/--status`.
- **`t3 list`:** `-s/--status`, `-p/--project`, `--cycle <active|<id>|none>`.
- **`t3 move <code|id> [status]`:** `-s/--status`, `--cycle <active|<id>|none>`.
- **`t3 edit <code|id>`:** `--title`, `-d/--description`, `-e/--estimate`, `--priority`, `-s/--status`, `--cycle <active|<id>|none>`.

---

### Cronómetro y registros manuales (`t3 start`, `t3 stop`, `t3 status`, `t3 log`)

```bash
# Iniciar cronómetro en una tarea (cierra cualquier otro timer activo en una sola transacción)
t3 start CORE-1
t3 start 1 -n "Sesión de enfoque profundo"

# Consultar estado actual (pensado para scripts, tmux o Waybar)
t3 status
# Salida si hay timer activo:  CORE-1 [00:24:15]
# Salida si no hay timer:      idle

# Detener el cronómetro activo
t3 stop
# Salida: Stopped CORE-1 [00:24:15]

# Registrar tiempo trabajado manualmente (pasado)
t3 log add CORE-1 --duration 45m --note "Revisión de PR"
```

**Flags:**
- `t3 start <code|id>`: `-n, --note <texto>` (nota opcional para el `TimeEntry`).
- `t3 log add <code|id>`: `--duration <duración>` (obligatorio y positivo, ej. `45m`, `1h30m`), `-n, --note <texto>`.

---

### Reportes de tiempo (`t3 report`)

Agrega tiempo invertido usando la zona horaria local y recortando los intervalos al rango consultado, mostrando totales, desglose por proyecto y comparación estimación vs. tiempo real por tarea (`%` de cumplimiento).

```bash
# Reporte del día actual
t3 report --period today

# Reporte de ayer o de la semana actual
t3 report --period yesterday
t3 report --period week

# Filtrado por proyecto y ciclo activo
t3 report --period week --project OPS --cycle active

# Rango de fechas locales personalizado (ambos inclusive)
t3 report --from 2026-12-01 --to 2026-12-14

# Exportación en formato JSON para automatizaciones
t3 report --period today --json
```

**Flags de `t3 report`:**
- `--period <today|yesterday|week>`: período predefinido.
- `--from YYYY-MM-DD` / `--to YYYY-MM-DD`: rango de fechas locales personalizado.
- `-p, --project <KEY>`: filtra por proyecto.
- `--cycle <active|id>`: filtra por ciclo activo o por ID.
- `--json`: imprime la salida estructurada en JSON.

---

### Cierre de jornada y arrastre de pendientes (`t3 review`)

Resume el día actual (tiempo total, tareas completadas, desglose por proyecto, timer activo y lista de pendientes) y permite ejecutar el cierre de jornada con arrastre de pendientes al día siguiente.

```bash
# Ver el Daily Review de hoy (tabla o JSON)
t3 review
t3 review --project OPS --cycle active --json

# Cerrar jornada: detiene timer activo y arrastra pendientes (in_progress -> todo)
t3 review close

# Cerrar jornada con decisiones específicas por tarea
t3 review close --backlog CORE-2 --done CORE-3 --carry-all

# Cerrar jornada conservando un timer activo sin detenerlo
t3 review close --keep-timer --carry-all --json
```

**Flags de `t3 review close`:**
- `--carry <code|id,...>`: arrastra tareas a mañana (`in_progress` pasa a `todo`).
- `--backlog <code|id,...>`: pospone tareas a `backlog`.
- `--done <code|id,...>`: marca tareas como `done`.
- `--keep <code|id,...>`: deja tareas sin cambios.
- `--carry-all`: arrastra todas las pendientes restantes (`todo` / `in_progress`; activo por defecto si no se indican flags por tarea).
- `--keep-timer`: no detener el cronómetro activo al cerrar la jornada.
- `-p/--project`, `--cycle <active|<id>>`, `--json`.

---

### Exportación e importación en Markdown y JSON (`t3 export`, `t3 import`)

Permite respaldar, compartir o migrar proyectos, ciclos, tareas y `TimeEntry` en **JSON** o en **Markdown** legible (compatible también con checklists GFM `- [ ]` / `- [x]`).

```bash
# Exportar todo a JSON o Markdown (detecta formato por extensión -o)
t3 export -o respaldo.json
t3 export -o tablero.md
t3 export --format md --project OPS --cycle active

# Importar desde JSON o Markdown (o desde stdin usando "-")
t3 import respaldo.json
t3 import notas-reunion.md --project CORE

# Estrategias ante códigos duplicados: skip (defecto), update o new
t3 import respaldo.json --on-conflict update --json
```

**Flags principales:**
- **`t3 export`:** `-f/--format <json|md>`, `-o/--output <archivo>`, `-p/--project <KEY>`, `--cycle <active|<id>|none>`, `-s/--status <estado>`.
- **`t3 import <archivo|->`:** `-f/--format <json|md>`, `-p/--project <KEY>` (proyecto por defecto en checklists Markdown), `--on-conflict <skip|update|new>`, `--json`.

---

### Snapshots y restauración segura (`t3 snapshot`)

Permite generar copias compactas y transaccionalmente consistentes de la base SQLite sin bloquear lecturas concurrentes (`VACUUM INTO`), y restaurar respaldos validando su integridad antes de reemplazar la base activa.

```bash
# Crear un snapshot en una ruta específica (crea directorios padre si no existen)
t3 snapshot create ~/backups/t3-2026-12-14.db

# Sobrescribir explícitamente un snapshot existente en esa ruta
t3 snapshot create ~/backups/t3-latest.db --overwrite

# Restaurar un snapshot verificando integridad y creando respaldo previo automático
t3 snapshot restore ~/backups/t3-2026-12-14.db
```

**¿Qué hace `t3 snapshot restore <src_path>` internamente?**
1. Verifica `<src_path>` en modo solo lectura (`?mode=ro`), comprobando `PRAGMA integrity_check == "ok"` y la presencia de las tablas base (`projects`, `tasks`, `time_entries`, `schema_migrations`). Si falla, aborta sin tocar la base local.
2. Si la base local destino existe, crea un respaldo automático en `<db_destino>.bak.<YYYYMMDD-HHMMSS>`.
3. Copia el snapshot a un archivo temporal en el directorio destino, fuerza `Sync()`, limpia posibles archivos residuales `-wal` / `-shm` y realiza un reemplazo atómico (`os.Rename`).

> ⚠️ **Importante:** Cierra cualquier instancia interactiva de la TUI antes de ejecutar `t3 snapshot restore`. El comando CLI no abre el `Store` destino durante la restauración para evitar bloqueos.

---

### Sincronización remota con `rclone` (`t3 sync`)

Wrapper desacoplado sobre el binario `rclone` (vía `rclone copyto`) para sincronizar tu base SQLite entre dispositivos mediante un remoto configurado en `rclone` (Google Drive, S3, Dropbox, etc.).

**Requisito previo:** tener `rclone` instalado en `$PATH` y un remoto configurado (`rclone config`).

```bash
# Subir snapshot consistente al remoto por defecto (gdrive:apps/t3/data.db o $T3_RCLONE_REMOTE)
t3 sync push

# Subir a un remoto específico
t3 sync push --remote gdrive:backups/work-t3.db

# Descargar desde el remoto, verificar integridad y restaurar atómicamente (creando .bak)
t3 sync pull
t3 sync pull --remote gdrive:backups/work-t3.db
```

**Comportamiento seguro de `t3 sync`:**
- **`push`:** genera un snapshot temporal consistente en el directorio temporal del sistema con `VACUUM INTO`, cierra la conexión SQLite, sube el snapshot con `rclone copyto` mostrando destino y tamaño, y elimina siempre el archivo temporal al finalizar.
- **`pull`:** descarga el remoto a un archivo temporal, valida integridad con `PRAGMA integrity_check` y esquema SQLite, respalda la base actual en `.bak.<YYYYMMDD-HHMMSS>`, reemplaza atómicamente y limpia archivos temporales/`-wal`/`-shm`. Si la descarga o validación falla, la base local no se modifica.

---

### Autocompletado de shell (`t3 completion`)

Generado automáticamente por Cobra para `bash`, `zsh`, `fish` y `powershell`:

```bash
# Ejemplo en Bash (sesión actual)
source <(t3 completion bash)

# Ejemplo en Zsh
t3 completion zsh > "${fpath[1]}/_t3"

# Ejemplo en Fish
t3 completion fish > ~/.config/fish/completions/t3.fish

# Ver instrucciones completas para tu shell
t3 completion --help
```

---

## Manual de la TUI (Interfaz interactiva)

### Lanzamiento y parámetros Pomodoro

Ejecuta `t3` sin subcomandos para abrir la TUI:

```bash
t3
# Con base de datos específica y tiempos Pomodoro personalizados:
t3 --db ./proyecto.db --pomodoro 25m --break 5m
```

**Flags exclusivos del modo TUI (comando raíz `t3`):**
- `--pomodoro <duración>`: duración del bloque de foco (por defecto `25m`).
- `--break <duración>`: duración del bloque de descanso (por defecto `5m`).

**Estructura de la pantalla:**
1. **Cabecera:** título `t3` y pestañas de filtro con conteo en vivo: `[1] Activas`, `[2] Todas`, `[3] Backlog`.
2. **Barra de contexto:** proyecto seleccionado (`ALL` o clave activa) y estado del ciclo activo (`[ON]` si el filtro de ciclo está activado).
3. **Área principal (responsiva):**
   - En terminales anchas (`>= 110` columnas) con detalle abierto: **vista dividida (split view)** con la tabla a la izquierda y el panel de detalle a la derecha.
   - En terminales más angostas: vista completa de tabla o vista completa de detalle.
4. **Barra de estado inferior (footer):** cronómetro en vivo actualizado cada 1 segundo (`● CORE-1 — Título [00:12:34]` o `○ Sin timer activo`) e indicador Pomodoro (`🍅 FOCO 24:59` / `☕ DESCANSO 04:59`).
5. **Ayuda contextual:** barra inferior resumida o panel completo al pulsar `?`.

### Atajos de teclado: Lista principal

| Tecla | Acción |
| :--- | :--- |
| `j` / `↓`, `k` / `↑` | Mover selección abajo / arriba |
| `PgDn` / `J`, `PgUp` / `K` | Avanzar / retroceder una página en la tabla (`bubbles/table`) |
| `g` / `Home`, `G` / `End` | Ir al inicio / final de la lista |
| `1` / `2` / `3` / `Tab` | Cambiar vista: **Activas** (`todo` + `in_progress`), **Todas**, **Backlog** |
| `P` | Ciclar filtro por proyecto (`ALL` → `CORE` → `OPS` → …) |
| `c` | Activar / desactivar filtro por ciclo activo |
| `/` | Filtrar tareas por texto (código, título, descripción o estado) |
| `Enter` o `e` | Abrir panel de detalle y edición de la tarea seleccionada |
| `t` o `Space` | Iniciar / detener (*toggle*) el timer de la tarea seleccionada |
| `o` | Activar / desactivar modo Pomodoro |
| `r` | Abrir / cerrar modal de **Resumen Diario** (*Daily Review*) |
| `n` | Abrir modal para crear una tarea nueva |
| `s` | Ciclar estado (`backlog` → `todo` → `in_progress` → `done` → `backlog`) |
| `p` | Ciclar prioridad (`none` → `low` → `medium` → `high` → `urgent` → `none`) |
| `d` | Marcar tarea como `done` (detiene su timer si estaba activo) |
| `?` | Mostrar / ocultar ayuda completa de atajos |
| `Esc` | Limpiar búsqueda activa, alerta o cerrar paneles/ayuda |
| `q` / `Ctrl+C` | Salir de la TUI conservando el timer activo en SQLite |

### Atajos de teclado: Panel de detalle (`Enter` o `e`)

| Tecla | Acción |
| :--- | :--- |
| `i` / `E` / `Enter` | Editar tarea (título, descripción, estimación y ciclo asignado) |
| `j` / `↓`, `k` / `↑` | Navegar por el historial de `TimeEntry` (con scroll automático en `bubbles/viewport`) |
| `PgDn` / `J`, `PgUp` / `K`, `g` / `G` | Desplazar contenido largo del panel de detalle |
| `a` | Agregar un registro manual de tiempo (duración y nota) |
| `e` | Editar la duración y nota del `TimeEntry` seleccionado |
| `x` | Eliminar el `TimeEntry` seleccionado (solicita confirmación) |
| `t` / `Space` | Iniciar / detener el timer de la tarea |
| `Esc` | Volver a la lista (o cerrar el panel en split view) |

### Atajos en formularios, búsqueda y confirmaciones

| Contexto | Teclas |
| :--- | :--- |
| **Nueva tarea (`n`)** | Escribir título · `Enter` guardar · `Esc` cancelar |
| **Búsqueda (`/`)** | Filtrado en vivo al escribir · `Enter` fijar filtro · `Esc` limpiar y salir |
| **Editar tarea (`i` / `E` / `Enter` en detalle)** | `Tab` / `Shift+Tab` / `↑` / `↓` mover entre Título, Descripción, Estimación (`30m`, `1h30m`) y Ciclo · `←` / `→` cambiar ciclo asignado · `Enter` guardar · `Esc` cancelar |
| **Agregar/Editar `TimeEntry` (`a` / `e` en detalle)** | `Tab` alternar entre Duración y Nota · `Enter` guardar · `Esc` cancelar |
| **Confirmar borrado de log (`x` en detalle)** | `y` confirmar eliminación · `n` o `Esc` cancelar |
| **Resumen Diario (`r`)** | `↑` / `↓` seleccionar pendiente (o scroll) · `Space` / `Enter` / `a` ciclar acción (`→ Mañana`, `○ Backlog`, `✓ Done`, `· Mantener`) · `d` marcar `Done` · `b` pasar a `Backlog` · `c` **cerrar jornada y aplicar** · `PgDn`/`PgUp` desplazar · `r` o `Esc` volver |

### Modo Pomodoro y Resumen Diario (`r`)

- **Modo Pomodoro (`o`):** durante la fase `🍅 FOCO`, la cuenta regresiva avanza mientras haya un timer de tarea activo; al llegar a `00:00`, pasa automáticamente a `☕ DESCANSO` (y viceversa), emite una campana de terminal (`\a`), muestra un banner de aviso visual en pantalla y ejecuta `notify-send` de forma no bloqueante si está disponible en `$PATH`. Pulsa `Esc` para limpiar la alerta en pantalla.
- **Resumen Diario y Cierre de Jornada (`r`):** muestra para el día local actual el tiempo total invertido, tareas completadas hoy, desglose por proyecto, estimación vs. tiempo real y las tareas pendientes (`todo` / `in_progress`) con selector interactivo de arrastre al día siguiente (`[→ Mañana]`, `[○ Backlog]`, `[✓ Done]`, `[· Mantener]`). Pulsar `c` detiene el timer activo (si hay uno) y ejecuta el cierre de jornada.

---

## Flujos de trabajo e integraciones

### 1. Flujo diario recomendado

```bash
# Planificar ciclo y tareas por la mañana
t3 cycle list
t3 add "Implementar caché de sesiones" -e 1h30m --priority high

# Trabajar desde la TUI con Pomodoro de 25/5
t3 --pomodoro 25m --break 5m

# Al final del día: revisar reporte y respaldar en la nube
t3 report --period today
t3 sync push
```

### 2. Integración con barras de estado (`tmux`, `Waybar`, `Polybar`)

`t3 status` responde en una sola línea limpia (`CORE-1 [00:24:15]` o `idle`), ideal para ejecutarse periódicamente sin abrir bloqueos de escritura largos:

```bash
# Ejemplo en ~/.tmux.conf
set -g status-right "#(t3 status) | %H:%M"
```

```jsonc
// Ejemplo en configuración de Waybar (custom module)
"custom/t3": {
  "exec": "t3 status",
  "interval": 5,
  "format": "⏱ {}"
}
```

### 3. Trabajo multi-equipo con `t3 sync`

```bash
# En el equipo B antes de empezar a trabajar (descarga + verify + backup .bak + restore)
t3 sync pull

# Trabajar normalmente...
t3

# Al terminar la jornada en el equipo B
t3 sync push
```

---

## Manual de ayuda rápida y solución de problemas

### Ver ayuda integrada en terminal

```bash
t3 --help
t3 help cycle
t3 snapshot create --help
t3 sync --help
```

### Problemas frecuentes

| Situación | Causa habitual y solución |
| :--- | :--- |
| **`rclone` no encontrado al ejecutar `t3 sync`** | Instala `rclone` en tu sistema y asegúrate de que esté en `$PATH`. Luego configura un remoto con `rclone config` o define `T3_RCLONE_REMOTE` / `--remote`. |
| **`destination file already exists` en `t3 snapshot create`** | Por seguridad, `VACUUM INTO` no sobrescribe archivos existentes. Elige una nueva ruta con fecha o añade `--overwrite`. |
| **¿Cómo deshacer una restauración (`snapshot restore` o `sync pull`)?** | Cada restauración respalda automáticamente la base previa junto a la original con el sufijo `.bak.<YYYYMMDD-HHMMSS>`. Cierra `t3` y restaura ese archivo `.bak` si necesitas volver atrás. |
| **Salí de la TUI con `q` y el tiempo siguió contando** | Comportamiento esperado: el timer persiste en SQLite entre sesiones. Ejecuta `t3 stop` o vuelve a abrir `t3` y pulsa `t` / `Space`. |
| **Formato de duración inválido** | Usa unidades estándar como `30m`, `1h`, `1h30m` (o minutos enteros como `45` en estimaciones `--estimate`). |

---

## Arquitectura del proyecto

```text
tui-task-traker/
├── cmd/
│   └── t3/                     # Entrypoint del binario
│       └── main.go
├── internal/
│   ├── domain/                 # Entidades, validaciones, errores e interfaces (solo stdlib)
│   ├── service/                # Casos de uso (TaskService, TimerService, ProjectService, CycleService, ReportService)
│   ├── storage/
│   │   └── sqlite/             # Repositorios SQLite, resolución de ruta, migraciones embebidas (001, 002) y snapshots/restore
│   ├── sync/
│   │   └── rclone/             # Wrapper desacoplado de rclone (resolución de remoto, push/pull con verificación)
│   ├── cli/                    # Subcomandos Cobra (add, list, start, stop, status, done, project, cycle, log, report, snapshot, sync)
│   └── tui/                    # Interfaz Bubble Tea (model, update, view, keys, styles, Pomodoro y Daily Review)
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

# Ejecutar análisis estático (go vet ./...)
make vet

# Compilar binario estático en ./bin/t3
make build

# Limpiar artefactos compilados (bin/)
make clean
```

---

## Documentación adicional y licencia

- [docs/PROJECT_FOUNDATION.md](docs/PROJECT_FOUNDATION.md) — Visión, principios de arquitectura y modelo de dominio.
- [docs/ROADMAP.md](docs/ROADMAP.md) — Hoja de ruta por fases.
- [docs/PLAN.md](docs/PLAN.md) — Plan de implementación del MVP.

Distribuido bajo los términos de la licencia incluida en [LICENSE](LICENSE).