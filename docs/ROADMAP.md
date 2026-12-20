# Roadmap — `tui-task-traker` (`t3`)

Roadmap orientado a cerrar brechas concretas frente a **Linear** (estructura ágil) y **SuperProductivity** (planificación diaria y control de tiempo), manteniendo la premisa local-first, keyboard-first y de binario único.

## Estado de partida

Ya implementado: proyectos, ciclos con cierre y migración, tareas con estado/prioridad/estimación, timer único transaccional, logs manuales, reportes, Daily Review, Pomodoro, búsqueda, split view, import/export JSON y Markdown, snapshots/rclone, servidor MCP y releases automáticas por tag.

Completado recientemente (post `v0.13.0`):

- **Filtro de ciclo activo al iniciar:** la TUI arranca en proyecto `ALL` + vista `Activas` (`todo` + `in_progress`) con el filtro de ciclo activo **ON** si existe un ciclo activo (o **OFF** con `Sin ciclo activo` si no existe). Se aplica solo en la primera carga para no pisar toggles del usuario ni vistas guardadas.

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

---

## v1.0.0 — Objetivos de completitud y plan de implementación

### Definición de v1.0.0

**v1.0.0 no se define por una fecha ni por acumular features, sino por un contrato de estabilidad:** el conjunto funcional principal queda congelado, la actualización de datos es segura y reversible, la distribución es reproducible en las plataformas soportadas y la documentación permite migrar desde versiones previas sin adivinar.

El núcleo funcional ya cubre el ciclo completo:

`captura → planificación (proyecto/ciclo/agenda) → ejecución (timer/Pomodoro) → revisión diaria → reporte → backup/snapshot → sync multi-dispositivo`

Por lo tanto, el trabajo previo a v1.0.0 se concentra en **cerrar el alcance de producto, endurecer datos/sync/distribución y formalizar contratos**, no en sumar muchas capacidades nuevas.

### Alcance funcional de v1.0.0

**Incluido en v1.0.0:**

- Todo el núcleo existente (proyectos, ciclos, tareas, labels, fechas límite, checklists, recurrencia, timer, reportes, Daily Review, Agenda, metas, Pomodoro, MCP, sync Git, snapshots/export/import).
- **Presupuesto de tiempo y burn-down** (ítem 6 del roadmap): objetivo de tiempo por proyecto/ciclo y reporte de estimado vs. real acumulado, con paridad CLI/MCP/TUI. Se incluye porque conecta las dos dimensiones centrales de `t3` —ciclos ágiles y seguimiento de tiempo— y permite evaluar capacidad real del sprint.

**Diferido a 1.x (post-v1.0.0):**

- **Relaciones entre tareas** (`blocked_by`/`related`).
- **Integración con calendario (CalDAV)**.
- Cualquier capacidad listada como fuera de alcance.

No se agregan nuevas capacidades de producto después del feature freeze de v1.0.0; solo correcciones, hardening, documentación y release.

### Propuesta de identidad para v1.0.0

Queda como propuesta a ejecutar dentro del plan de v1.0.0, no antes:

- **Nombre/marca canónica:** `t3`.
- **Descriptor:** `Time & Task Tracker` (en español: `t3 — gestor local-first de tareas, ciclos y tiempo` cuando se necesite más contexto).
- **Repo y módulo Go objetivo:** `github.com/fdomerlo/t3` (en lugar de `github.com/fdomerlo/tui-task-traker`).
- **Motivo:** `t3` ya es el binario, la marca de uso diario y el identificador de CLI/MCP; no encasilla el producto como “TUI” ni como simple “task tracker”. `tui-task-traker` es histórico, tiene un error ortográfico (`traker`) y quedó desactualizado; `Time and Task Tracker` es descriptor, no nombre.
- **Estrategia de migración propuesta:**
  - El cambio de module path es un **breaking change** para `go install github.com/fdomerlo/tui-task-traker/cmd/t3@latest`: se ejecuta una sola vez antes del tag `v1.0.0` y se documenta en la guía de upgrade; no se mantiene un doble módulo.
  - Las rutas XDG legacy (`tui-task-traker` para DB, configuración, vistas y sync) deben conservar **fallback de lectura o migración segura** hacia `t3`, sin borrar datos legacy automáticamente.
  - Los binarios/releases pasan a titularse `t3 vX.Y.Z` y los enlaces/badges apuntan al repo nuevo.
  - La propuesta se considera formalmente aprobada al completar T3-33..T3-37 y verificada en el gate T3-38.

### Brechas actuales y objetivos por área

| Área | Estado actual | Objetivo de completitud v1.0.0 |
|---|---|---|
| **Alcance funcional** | Núcleo completo + presupuesto/burn-down implementado (`T3-13`–`T3-17`, commit `c908705`) | Congelar features y pasar al endurecimiento previo a `v1.0.0` |
| **Distribución** | Matriz `linux/amd64`, `linux/arm64`, `darwin/amd64`, `darwin/arm64`, `windows/amd64` compilada CGO-free; `make dist`, `make smoke` y `release.yml` actualizados (`T3-18`–`T3-21`) | Verificar GitHub Release final en tag `v1.0.0` |
| **Datos y migraciones** | Backup automático pre-migración (`VACUUM INTO`), fixtures de upgrade `v0.8`/`v0.10`/`v0.13`, `t3 doctor` (`--json` + redacción de secretos) y docs de recuperación listos (`T3-22`–`T3-25`) | Enlazar guía final de upgrade v1.0.0 en Fase 6 (`T3-37`) |
| **Sync multi-dispositivo** | LWW, tombstones, resolución de colisiones de códigos y sync in-process en TUI | Versionar/validar compatibilidad del snapshot sync, ampliar tests multi-dispositivo (incluyendo fallos parciales y reloj desfasado) y documentar garantías/límites/runbook |
| **Contratos CLI/MCP/TUI** | Buena cobertura de tests y paridad amplia, con gaps de `--json` en algunos comandos de lectura | Completar `--json` faltante, fijar esquemas de salida y errores MCP con tests de contrato, documentar matriz de paridad y diferencias intencionales |
| **UX/Accesibilidad terminal** | TUI keyboard-first + mouse y layouts responsivos | Pulir estados vacíos, mensajes de error y ayuda contextual; alinear documentación de atajos con `keys.go` |
| **Identidad y documentación** | Documentación bilingüe; identidad mixta `t3`/`tui-task-traker`; sin `CHANGELOG` ni guía de upgrade v1 | Aplicar propuesta de identidad, migrar módulo/rutas con compatibilidad, crear guía de upgrade, changelog/política de versiones y documentar límites conocidos |
| **Calidad y release** | 137 tests, `go vet`, `go test -race`, CI en Ubuntu y release por tag | Smoke test E2E del binario release, checks de build de matriz y gate final v1.0.0 con verificación de GitHub Release |

### Criterios de salida (gate v1.0.0)

No se taguea `v1.0.0` hasta confirmar todos estos puntos:

1. El alcance funcional está congelado y el roadmap tiene explícito qué queda para 1.x.
2. Presupuesto/burn-down está implementado y cubierto en dominio, CLI, MCP y TUI.
3. La matriz de plataformas soportadas está definida, documentada y los artefactos de release se generan con checksums.
4. Existe un upgrade probado desde bases de datos de versiones previas (`v0.8`, `v0.10`, `v0.13`), con backup automático previo y restore verificado.
5. `t3 doctor` permite diagnosticar DB, migraciones, permisos, sync y dependencias opcionales sin adivinar.
6. El flujo completo pasa en un smoke test E2E sobre el binario release usando una DB temporal: captura → planificación → timer → checklist → review → reporte → snapshot → export/import → doctor.
7. Sync tiene contrato de compatibilidad versionado, tests de conflictos/recuperación y runbook de recuperación documentado.
8. Los contratos `--json` y MCP están cubiertos por tests y la matriz de paridad TUI/CLI/MCP está documentada.
9. La identidad `t3 — Time & Task Tracker` está aplicada, el repo/módulo/rutas migrados con fallback de datos legacy y la guía de upgrade + changelog + política de versiones publicados.
10. No hay bugs conocidos de pérdida/corrupción de datos ni regresiones críticas abiertas.

### Plan de implementación en tareas atómicas

El plan está creado y se sigue en **dogfooding dentro de `t3`**, proyecto `T3`, tareas **T3-13 a T3-38** (26 tareas atómicas, estimación inicial ~17 h, labels `v1` + área, cada una con descripción y checklist de aceptación). Orden sugerido por fases; T3-38 es el gate final y depende de todas.

#### Fase 1 — Producto: presupuesto de tiempo y burn-down

- **T3-13 — Dominio y migración SQLite para presupuestos de tiempo**
  - Entidad/validaciones de presupuesto por proyecto/ciclo, migración `011`, repositorio SQLite e integración en Store/transfer.
  - Aceptación: migración idempotente, persistencia y validaciones testeadas, DBs existentes intactas.
- **T3-14 — Servicio de presupuesto y cálculo de burn-down**
  - Cálculo de objetivo, estimado, real acumulado, porcentaje consumido y serie/datos de burn-down por proyecto/ciclo.
  - Aceptación: bordes cubiertos (sin objetivo, sin estimaciones, sobreconsumo, ciclo cerrado) con clock inyectado.
- **T3-15 — CLI `t3 budget` y salida `--json` en reportes**
  - Subcomando `set`/`show`/`list`, validación de entrada y campos de presupuesto/burn-down en `t3 report --json` sin romper claves existentes.
  - Aceptación: tests CLI y documentación en README EN/ES.
- **T3-16 — MCP: exponer presupuesto y burn-down**
  - Tool MCP para configurar/consultar presupuestos y burn-down en `t3_report` o recurso equivalente; actualizar referencia de tools y skill.
  - Aceptación: esquemas claros, errores JSON-RPC consistentes y tests.
- **T3-17 — TUI: visualización de presupuesto y burn-down**
  - Render de objetivo/real/estimado/porcentaje en reportes y/o barra de contexto, manteniendo keyboard-first y responsive.
  - Aceptación: estados vacíos, sin desbordes y tests TUI.

#### Fase 2 — Distribución y calidad de release

- **T3-18 — Definir matriz de plataformas soportadas**
  - Validar compilación CGO-free y documentar matriz/limitaciones (propuesta: Linux/Darwin `amd64`+`arm64`, Windows `amd64`).
  - Aceptación: matriz en README EN/ES y ROADMAP, smoke tests aplicables definidos.
- **T3-19 — Ampliar `make dist` y Release workflow a la matriz**
  - Generar tarballs/zip y checksums por plataforma manteniendo `PLATFORMS` overridable y nombres consistentes.
  - Aceptación: build local de matriz y verificación de artefactos/checksums.
- **T3-20 — Smoke test E2E del binario release**
  - Script/Make target con DB temporal aislada que recorra el flujo principal y se ejecute en CI/Release.
  - Aceptación: no toca datos reales, falla ante errores, rápido y documentado.
- **T3-21 — Actualizar versión fallback y metadatos a v1.0.0**
  - Alinear `internal/version.DefaultVersion` y `Makefile DEFAULT_VERSION`; verificar `t3 version` y `--json`.
  - Aceptación: build sin tag reporta v1.0.0 y tests ajustados.

#### Fase 3 — Datos, migraciones y diagnóstico

- **T3-22 — Backup automático antes de migraciones pendientes**
  - Detectar migraciones pendientes antes de escribir y crear snapshot/backup consistente con timestamp, registrando su ruta.
  - Aceptación: DB nueva sin backup, upgrade con backup, fallo de migración preserva backup.
- **T3-23 — Tests de upgrade desde fixtures `v0.8`/`v0.10`/`v0.13`**
  - Fixtures representativos de DBs previas y verificación de preservación de proyectos, ciclos, tareas, labels, checklists, notes, timers y `sync_id`.
  - Aceptación: integridad OK, reapertura idempotente y backup previo verificado.
- **T3-24 — Implementar `t3 doctor` con salida legible y `--json`**
  - Checks de ruta DB, permisos, `integrity_check`, migraciones aplicadas/pendientes, sync, disponibilidad de `git`/`rclone` y notifier; códigos de salida no-cero ante fallas.
  - Aceptación: sin filtrar secretos, tests con DB sana/corrupta/config sync.
- **T3-25 — Documentar backup, restore, upgrade y recuperación**
  - Actualizar README EN/ES y documentación técnica con comandos, advertencias y recuperación paso a paso.
  - Aceptación: enlazado desde la guía de upgrade v1.

#### Fase 4 — Endurecimiento de sync

- **T3-26 — Versionar y validar compatibilidad del snapshot Git**
  - Metadato de versión de formato/schema en el árbol de sync; validación en pull/sync con error claro y backup local ante incompatibilidad.
  - Aceptación: tests de formato compatible e incompatible sin corrupción local.
- **T3-27 — Tests de integración multi-dispositivo y recuperación**
  - Escenarios deterministas de conflictos LWW, tombstones, colisión de códigos, reloj desfasado, timer activo local y fallo parcial de pull/push.
  - Aceptación: recuperación con backup y estado consistente, sin red externa.
- **T3-28 — Documentar garantías, límites y runbook de sync**
  - Actualizar `docs/ARCHITECTURE.md` y README con garantías, límites, formato/versionado y runbook de conflictos/recuperación.
  - Aceptación: enlazado desde README y `t3 doctor`.

#### Fase 5 — Contratos y UX

- **T3-29 — Completar `--json` en CLI de lectura y fijar contrato**
  - Auditar comandos de lectura y agregar `--json` faltante (por ejemplo `project list`, `cycle list`, `label list`, `log list` si corresponde).
  - Aceptación: salida ANSI-free, estable, documentada y con tests de esquema.
- **T3-30 — Matriz de paridad TUI/CLI/MCP y diferencias intencionales**
  - Relevar herramientas MCP, subcomandos CLI y flujos TUI; documentar equivalencias y gaps intencionales.
  - Aceptación: tabla actualizada incluyendo presupuesto, doctor y contratos v1; `references/tools.md` y skill actualizados.
- **T3-31 — Tests de contrato para `--json` y MCP**
  - Tests tipados de payloads JSON principales (`status`, `list`, `report`, `agenda`, `doctor`, `budget`) y tools/errores MCP.
  - Aceptación: detectan cambios incompatibles, sin red y ejecutados en CI.
- **T3-32 — Pulir estados vacíos, errores y ayuda contextual**
  - Auditoría de primera vez y estados vacíos/error en TUI/CLI; alinear atajos y ayuda con `keys.go` y README.
  - Aceptación: textos autoexplicativos, sin regresiones visuales y tests ajustados.

#### Fase 6 — Identidad, upgrade y release v1.0.0

- **T3-33 — Unificar branding a `t3 — Time & Task Tracker`**
  - Actualizar README EN/ES, docs, descripción CLI, títulos de release y skill; retirar `tui-task-traker` de la marca visible y marcar referencias legacy.
  - Aceptación: sin referencias visibles residuales y legacy explicitado.
- **T3-34 — Renombrar módulo Go a `github.com/fdomerlo/t3`**
  - Cambiar `go.mod`, imports, `VERSION_PKG`, CI, badges/enlaces y documentación técnica.
  - Aceptación: `go mod tidy`, `go vet` y tests completos sin referencias al módulo viejo.
- **T3-35 — Migración/fallback de rutas XDG legacy**
  - Precedencia explícita entre rutas nuevas `t3` y legacy `tui-task-traker` para DB, config, views y sync, con migración segura sin pérdida.
  - Aceptación: tests de ambos orígenes y documentación en guía de upgrade.
- **T3-36 — Renombrar repo GitHub a `t3` y verificar distribución**
  - Renombrar repo, actualizar remoto/URLs/badges, probar `go install github.com/fdomerlo/t3/cmd/t3@latest` y verificar release candidate con assets/checksums.
  - Aceptación: instalación y release funcionan con la nueva identidad.
- **T3-37 — Guía de upgrade a v1.0.0, CHANGELOG y política de versiones**
  - Documentar breaking changes (identidad/módulo/rutas XDG/sync), pasos de upgrade desde `v0.13`, rollback, changelog/resumen y política SemVer/esquema DB/sync.
  - Aceptación: pasos verificables y política explícita publicada.
- **T3-38 — Gate final y publicación de v1.0.0**
  - Confirmar los 10 criterios de salida, correr `gofmt`, `go vet`, `go test -race`, smoke E2E y build de matriz; crear tag `v1.0.0`, publicar y verificar GitHub Release/assets/checksums; instalar localmente y validar flujo básico.
  - Aceptación: release verificada y checklist del gate completa.

### Dependencias y secuencia sugerida

- `T3-13 → T3-14 → T3-15/T3-16/T3-17` (presupuesto).
- `T3-18 → T3-19`, en paralelo con `T3-20` y `T3-21` (distribución/release).
- `T3-22 → T3-23` y `T3-22 → T3-24 → T3-25` (datos/diagnóstico).
- `T3-26 → T3-27 → T3-28` (sync).
- `T3-29 → T3-30 → T3-31` y `T3-32` (contratos/UX).
- `T3-33 → T3-34 → T3-35 → T3-36 → T3-37 → T3-38` (identidad y release final; T3-38 espera además todo lo anterior).

---

## Post-v1.0.0 (1.x) — Capacidades pendientes

Las siguientes capacidades quedan **fuera del alcance de v1.0.0** y se evaluarán para 1.x:

### Relaciones entre tareas (ex ítem 5)
- `blocked_by` / `related` con indicadores en lista y detalle.
- Valor: dependencias locales sin herramienta externa (Linear).
- Esfuerzo: medio.

### Integración con calendario (CalDAV) (ex ítem 8)
- Importar eventos y bloquear tiempo de foco.
- Valor: agenda realista sin depender de la nube de t3 (SuperProductivity).
- Esfuerzo: alto.

> El ítem 6 (presupuesto de tiempo y burn-down) fue promovido al alcance de v1.0.0: ver T3-13..T3-17.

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
5. Para v1.0.0: feature freeze tras completar el alcance definido; primero estabilidad, seguridad de datos, distribución y documentación.
