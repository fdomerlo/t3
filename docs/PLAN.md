# Plan de Trabajo — Iteración 1 (MVP Funcional)

## Objetivo de la Iteración
Construir una primera versión compilable y probada del binario `t3` que resuelva la persistencia SQLite, la lógica de negocio de tareas/timers y una TUI funcional con navegación por teclado y cronómetro en vivo.

## Hitos y Tareas

### Hito 1: Cimientos y Base de Datos
1. Configurar `go.mod` con `modernc.org/sqlite`, `bubbletea`, `lipgloss`, `bubbles` y `cobra`.
2. Crear paquete `internal/domain` con structs (`Project`, `Cycle`, `Task`, `TimeEntry`) y reglas de validación.
3. Implementar `internal/storage/sqlite` con migración inicial (`001_init.sql`) y creación automática de un proyecto por defecto (`CORE` / `Default`) si la base está vacía.
4. Escribir tests unitarios sobre almacenamiento y transacciones de timer (verificar que iniciar un timer cierre cualquier timer previo).

### Hito 2: Capa de Servicios y Subcomandos CLI
1. Implementar `TaskService` y `TimerService` en `internal/service`.
2. Exponer comandos CLI básicos en `t3`:
   - `t3 add "Título de tarea" [-p project] [-e 30m]`
   - `t3 list [--status ...] [--project ...]`
   - `t3 start <code|id>` / `t3 stop` / `t3 status`
   - `t3 done <code|id>`
3. Soportar ruta de base de datos configurable vía flag global `--db` o variable de entorno `T3_DB_PATH` (default: `$XDG_DATA_HOME/tui-task-traker/data.db`).
4. Verificar salida limpia del comando `t3 status` para consumo desde scripts externos (ej: `CORE-4 [00:24:15]`).

### Hito 3: Interfaz TUI Principal
1. Implementar `internal/tui` siguiendo arquitectura Elm (Model-Update-View) con submodelos desacoplados:
   - Lista principal de tareas con badges de estado, prioridad, estimación y tiempo acumulado.
   - Barra de estado inferior con el timer activo ticking cada 1 segundo (`tea.Tick`).
   - Formulario rápido inline/modal para crear tareas (`n`).
   - Selector rápido de estado (`s`) y prioridad (`p`).
2. Configurar `keys.go` con soporte de ayuda contextual (`?`).

### Hito 4: Validación y Empaquetado
1. Ejecutar `go test ./...` y pruebas manuales de flujo completo (crear tarea -> iniciar timer -> cambiar de tarea -> detener -> revisar tiempos).
2. Agregar `Makefile` o script de build para generar el binario portable `t3`.
