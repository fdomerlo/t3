# Roadmap — `tui-task-traker` (`t3`)

Roadmap orientado a cerrar brechas concretas frente a **Linear** (estructura ágil) y **SuperProductivity** (planificación diaria y control de tiempo), manteniendo la premisa local-first, keyboard-first y de binario único.

## Estado de partida

Ya implementado: proyectos, ciclos con cierre y migración, tareas con estado/prioridad/estimación, timer único transaccional, logs manuales, reportes, Daily Review, Pomodoro, búsqueda, split view, import/export JSON y Markdown, snapshots/rclone, servidor MCP y releases automáticas por tag.

Todo lo que sigue son capacidades **pendientes**, ordenadas por valor esperado y esfuerzo.

## P0 — Mayor impacto inmediato

### 1. Fechas límite y vistas temporales
- Campo `due_date` en `Task` (migración, CLI `--due`, edición en TUI, MCP).
- Vistas `Hoy`, `Próximas` y `Vencidas`, además de resaltado de vencidas.
- Valor: convierte backlog y ciclos en un plan diario real (Linear + SuperProductivity).
- Esfuerzo: medio.

### 2. Labels/tags reutilizables
- Entidades `Label` y relación `task_labels`; filtros por label en TUI/CLI/MCP.
- Tokens de captura rápida para etiquetar sin abrir el detalle.
- Valor: clasificación transversal a proyectos y ciclos (Linear).
- Esfuerzo: medio.

### 3. Command palette y vistas guardadas
- `Ctrl+K` para ejecutar acciones y saltar a tareas/proyectos/ciclos.
- Persistir combinaciones de filtros (proyecto + ciclo + label + estado + búsqueda).
- Valor: reduce la carga de memorizar atajos y acelera la navegación (Linear).
- Esfuerzo: bajo-medio.

### 4. Detección de inactividad del timer
- Prompt “¿seguís trabajando?” tras un período sin actividad, con opción de recortar o mantener el tiempo.
- Reanudar el último timer desde la TUI.
- Valor: mejora la precisión del time tracking, firma de SuperProductivity.
- Esfuerzo: medio.

## P1 — Profundidad de producto

### 5. Subtareas y checklists
- Jerarquía (`parent_id`) o checklist embebida con progreso roll-up en la tarea padre.
- Valor: descomponer trabajo sin crear ruido de tareas de primer nivel (Linear + SuperProductivity).
- Esfuerzo: medio-alto.

### 6. Agenda diaria y planificación “para hoy”
- Timeline del día con sesiones reales y tareas planificadas; mover tareas a Hoy/Mañana.
- Valor: une planificación y ejecución en una sola vista (SuperProductivity).
- Esfuerzo: medio-alto.

### 7. Tareas recurrentes y hábitos
- Reglas de recurrencia diaria/semanal/mensual con próxima fecha de aparición.
- Valor: rutinas y mantenimiento periódico sin recompensas manuales (SuperProductivity).
- Esfuerzo: medio.

### 8. Multiselección y acciones masivas
- Selección múltiple para cambiar estado, prioridad, ciclo o borrar en lote.
- Valor: operaciones reales sobre listas largas (Linear).
- Esfuerzo: medio.

## P2 — Escala y análisis

### 9. Relaciones entre tareas
- `blocked_by` / `related` con indicadores en lista y detalle.
- Valor: dependencias locales sin herramienta externa (Linear).
- Esfuerzo: medio.

### 10. Presupuesto de tiempo y burn-down
- Objetivo de tiempo por proyecto/ciclo y reporte estimado vs. real acumulado.
- Valor: salud del ciclo y planificación de capacidad (Linear + SuperProductivity).
- Esfuerzo: medio.

### 11. Metas de tiempo y pausas
- Objetivos diarios/semanales de foco y recordatorios de descanso configurables.
- Valor: sostenibilidad del trabajo (SuperProductivity).
- Esfuerzo: bajo.

### 12. Integración con calendario (CalDAV)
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
