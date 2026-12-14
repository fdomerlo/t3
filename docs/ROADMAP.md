# Roadmap — `tui-task-traker` (`t3`)

## Fase 1: Núcleo CLI + Persistencia SQLite (MVP Base)
- [ ] Inicialización del proyecto Go, esquema SQLite y sistema de migraciones automáticas.
- [ ] CRUD de proyectos, ciclos y tareas desde subcomandos CLI (`t3 add`, `t3 list`, `t3 move`, `t3 done`).
- [ ] Motor de *time tracking* con garantía transaccional de un único timer activo (`t3 start <code|id>`, `t3 stop`, `t3 status`).
- [ ] Reporte básico por consola de tiempo invertido por día y por tarea.

## Fase 2: TUI Interactiva (Experiencia Linear + SuperProductivity)
- [ ] Layout principal en Bubble Tea: vista de tareas filtrables + barra superior/inferior persistente con timer activo en tiempo real.
- [ ] Atajos de teclado rápidos (`j/k` navegar, `n` nueva tarea, `s` cambiar estado, `p` prioridad, `t` toggle timer, `/` búsqueda).
- [ ] Vista de enfoque diario ("Today / Active Cycle") vs. vista de Backlog.
- [ ] Panel lateral o modal de detalle de tarea (descripción, estimación vs. tiempo real acumulado, historial de sesiones).

## Fase 3: Productividad Avanzada (Estilo SuperProductivity)
- [ ] Modo Pomodoro / bloques de trabajo configurables con alertas visuales en TUI y notificaciones de escritorio opcionales (`notify-send`).
- [ ] Registro manual y edición de `TimeEntry` (corregir olvidos de inicio/fin de cronómetro).
- [ ] Resumen de cierre de jornada (*Daily Review*): tareas completadas, tiempo total y arrastre de pendientes al día siguiente.

## Fase 4: Escala Ágil y Sincronización (Estilo Linear)
- [ ] Gestión completa de ciclos/sprints (cierre de ciclo con migración automática de tareas no completadas).
- [ ] Importación/exportación en Markdown y JSON.
- [ ] Conectores opcionales de sincronización (GitHub Issues / Linear API / CalDAV) manteniendo SQLite como caché local-first.