# Roadmap — `tui-task-traker` (`t3`)

Roadmap orientado a cerrar brechas concretas frente a **Linear** (estructura ágil) y **SuperProductivity** (planificación diaria y control de tiempo), manteniendo la premisa local-first, keyboard-first y de binario único.

## Estado de partida

Ya implementado: proyectos, ciclos con cierre y migración, tareas con estado/prioridad/estimación, timer único transaccional, logs manuales, reportes, Daily Review, Pomodoro, búsqueda, split view, import/export JSON y Markdown, snapshots/rclone, servidor MCP y releases automáticas por tag.

Completado en P0:

- **Fechas límite y vistas temporales:** `due_date` date-only con migración, filtros `Hoy`/`Próximas`/`Vencidas`, resaltado de vencidas, `--due` en CLI y MCP.
- **Labels reutilizables:** entidades `Label`/`task_labels`, filtros por label en TUI/CLI/MCP y tokens de captura rápida (`label:x`, `+tag`).
- **Command palette y vistas guardadas:** `Ctrl+K` con acciones, filtros y vistas persistidas en `$XDG_CONFIG_HOME/tui-task-traker/views.json`.
- **Inactividad del timer:** prompt “¿seguís trabajando?” con opción de mantener o recortar hasta la última actividad, más `R` / `t3 resume` para reanudar el último timer.
- **Multiselección y acciones masivas:** selección múltiple en TUI (`v`/`V`/`Esc`) con cambios en lote de estado (`s`), prioridad (`p`), ciclo (`M`), labels (`A`), completar (`d`), borrar (`x`) y paleta `Ctrl+K`, más soporte multi-referencia en `t3 move`, `t3 done` y `t3 delete`.

Completado en P1:

- **Subtareas y checklists:** checklists embebidas en `task_checklists` (migración `005_task_checklists.sql`), progreso roll-up `done/total` en la tarea padre (lista TUI, `--json`, `t3_list_tasks`), CRUD completo en panel de detalle TUI (`c`, `v`, `Tab`, `x`), CLI (`t3 checklist`), MCP (`t3_checklist`) e import/export JSON y Markdown.
- **Agenda diaria y planificación “para hoy”:** `AgendaService` con timeline cronológico real (`TimeEntry`) + tareas vencidas/planificadas/sin fecha, movimientos directos a Hoy/Mañana/sin fecha en TUI (`a`, `h`, `m`, `u`, `Ctrl+K`), CLI (`t3 agenda`, `t3 agenda plan`) y MCP (`t3_agenda`).
- **Tareas recurrentes y hábitos:** columna `recurrence` (migración `006_task_recurrence.sql`), soporte para `daily`/`weekdays`/`weekly`/`monthly`/`Nd`/`Nw`/`Nm`, generación automática de la próxima ocurrencia al completar (`done`) clonando labels y checklist, paridad en `n` (`recur:daily`), editor TUI (`i`), `--recur` en CLI, `t3_create_task` y JSON/Markdown import/export.
- **Mejoras de flujo y usabilidad (`v0.7.1`–`v0.7.2`):** reasignación individual y en lote entre proyectos (`m`, `Proy` en `i`, `t3 move -p`, `t3 edit -p`, `t3_move_task`), estabilización de foco/scroll ante cargas asíncronas y ticks, selección/multiselección con mouse y versión visible en header TUI.

Completado en P2:

- **7. Metas de tiempo y pausas:** configuración singleton en SQLite (`focus_settings`, migración `007_focus_goals.sql`), `GoalService`, configuración y seguimiento en TUI (`O`, `Ctrl+K`, barra de contexto, vista de reportes y alertas de pausa continua), CLI (`t3 goal`, `t3 goal set`, campos opcionales en `t3 status --json`) y MCP (`t3_goal`).
- **Sincronización multi-dispositivo vía Git (CLI + TUI):** identidad estable `sync_id` y `sync_tombstones` (migración `008_sync_identity.sql` con backfill automático, incluyendo tombstones de proyectos vacíos), exportación/importación determinista particionada (`projects.json`, `labels.json`, `cycles.json`, `focus_settings.json`, `tasks/<sync_id>.json` con `recurrence` y `checklist` embebidos, `time_entries/YYYY-MM.jsonl`, `tombstones.json`, `views.json`), JSON v2 con labels globales en `TransferService`, resolución automática LWW y de colisiones de `code`, configuración XDG (`sync.json`), CLI (`t3 sync`, `init`, `status`, `pull`, `push` + `--backend rclone` legacy) e integración TUI (botón `[S Sync]` en barra superior con submenú interactivo, `Ctrl+K` + `"Eliminar proyecto vacío"`, formulario de configuración y badge de estado). Diseño vigente en [`docs/ARCHITECTURE.md`](ARCHITECTURE.md).

Todo lo que sigue son capacidades **pendientes**, ordenadas por valor esperado y esfuerzo.

## P2 — Escala y análisis

### 5. Relaciones entre tareas
- `blocked_by` / `related` con indicadores en lista y detalle.
- Valor: dependencias locales sin herramienta externa (Linear).
- Esfuerzo: medio.

### 6. Presupuesto de tiempo y burn-down
- Objetivo de tiempo por proyecto/ciclo y reporte estimado vs. real acumulado.
- Valor: salud del ciclo y planificación de capacidad (Linear + SuperProductivity).
- Esfuerzo: medio.

### 8. Integración con calendario (CalDAV)
- Importar eventos y bloquear tiempo de foco.
- Valor: agenda realista sin depender de la nube de t3 (SuperProductivity).
- Esfuerzo: alto.

## Fuera de alcance por ahora

- Assignees, equipos y permisos: la app es local-first y de un solo usuario.
- Workflows/estados personalizados por proyecto: los estados fijos cubren el flujo actual.
- Comentarios/actividad social: bajo valor en uso individual.
- Sync en tiempo real por servidor propio y conectores GitHub/Linear: la sincronización multi-dispositivo vía Git (`t3 sync`), snapshots + `rclone` e import/export ya cubren el trabajo offline-first sin infraestructura centralizada.

## Principios de priorización

1. Local-first y sin dependencias de servicios externos.
2. Keyboard-first: toda función nueva debe ser usable sin mouse.
3. Cambios de dominio con migración SQLite y cobertura de tests.
4. Paridad TUI + CLI + MCP cuando la capacidad tenga sentido fuera de la TUI.
