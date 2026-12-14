# Roadmap — `tui-task-traker` (`t3`)

Roadmap orientado a cerrar brechas concretas frente a **Linear** (estructura ágil) y **SuperProductivity** (planificación diaria y control de tiempo), manteniendo la premisa local-first, keyboard-first y de binario único.

## Estado de partida

Ya implementado: proyectos, ciclos con cierre y migración, tareas con estado/prioridad/estimación, timer único transaccional, logs manuales, reportes, Daily Review, Pomodoro, búsqueda, split view, import/export JSON y Markdown, snapshots/rclone, servidor MCP y releases automáticas por tag.

Completado en P0:

- **Fechas límite y vistas temporales:** `due_date` date-only con migración, filtros `Hoy`/`Próximas`/`Vencidas`, resaltado de vencidas, `--due` en CLI y MCP.
- **Labels reutilizables:** entidades `Label`/`task_labels`, filtros por label en TUI/CLI/MCP y tokens de captura rápida (`label:x`, `+tag`).
- **Command palette y vistas guardadas:** `Ctrl+K` con acciones, filtros y vistas persistidas en `$XDG_CONFIG_HOME/tui-task-traker/views.json`.
- **Inactividad del timer:** prompt “¿seguís trabajando?” con opción de mantener o recortar hasta la última actividad, más `R` / `t3 resume` para reanudar el último timer.

Todo lo que sigue son capacidades **pendientes**, ordenadas por valor esperado y esfuerzo.

## P1 — Profundidad de producto

### 1. Subtareas y checklists
- Jerarquía (`parent_id`) o checklist embebida con progreso roll-up en la tarea padre.
- Valor: descomponer trabajo sin crear ruido de tareas de primer nivel (Linear + SuperProductivity).
- Esfuerzo: medio-alto.

### 2. Agenda diaria y planificación “para hoy”
- Timeline del día con sesiones reales y tareas planificadas; mover tareas a Hoy/Mañana.
- Valor: une planificación y ejecución en una sola vista (SuperProductivity).
- Esfuerzo: medio-alto.

### 3. Tareas recurrentes y hábitos
- Reglas de recurrencia diaria/semanal/mensual con próxima fecha de aparición.
- Valor: rutinas y mantenimiento periódico sin recreación manual (SuperProductivity).
- Esfuerzo: medio.

### 4. Multiselección y acciones masivas
- Selección múltiple para cambiar estado, prioridad, ciclo o borrar en lote.
- Valor: operaciones reales sobre listas largas (Linear).
- Esfuerzo: medio.

## P2 — Escala y análisis

### 5. Relaciones entre tareas
- `blocked_by` / `related` con indicadores en lista y detalle.
- Valor: dependencias locales sin herramienta externa (Linear).
- Esfuerzo: medio.

### 6. Presupuesto de tiempo y burn-down
- Objetivo de tiempo por proyecto/ciclo y reporte estimado vs. real acumulado.
- Valor: salud del ciclo y planificación de capacidad (Linear + SuperProductivity).
- Esfuerzo: medio.

### 7. Metas de tiempo y pausas
- Objetivos diarios/semanales de foco y recordatorios de descanso configurables.
- Valor: sostenibilidad del trabajo (SuperProductivity).
- Esfuerzo: bajo.

### 8. Integración con calendario (CalDAV)
- Importar eventos y bloquear tiempo de foco.
- Valor: agenda realista sin depender de la nube de t3 (SuperProductivity).
- Esfuerzo: alto.

## Fuera de alcance por ahora

- Assignees, equipos y permisos: la app es local-first y de un solo usuario.
- Workflows/estados personalizados por proyecto: los estados fijos cubren el flujo actual.
- Comentarios/actividad social: bajo valor en uso individual.
- Sync en tiempo real multi-dispositivo y conectores GitHub/Linear: snapshots + rclone e import/export ya cubren el caso local.

## Principios de priorización

1. Local-first y sin dependencias de servicios externos.
2. Keyboard-first: toda función nueva debe ser usable sin mouse.
3. Cambios de dominio con migración SQLite y cobertura de tests.
4. Paridad TUI + CLI + MCP cuando la capacidad tenga sentido fuera de la TUI.
