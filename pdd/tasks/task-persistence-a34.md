# Task: [A34.1] Auditar persistencia y contratos CRUD de tareas actuales

Slug: task-persistence-a34
Status: active
Date: 2026-12-17

## Context

[A34.1] de la épica #68 (Persistencia y casos de uso de tareas, M3), apilada
sobre la rama de A33. A33 decidió qué es una tarea y ADR 0033 fijó el contrato
de revisión y autoridad entre el documento vivo markdown y el espejo SQLite.
Esta unidad inventaría cómo se persisten y escriben hoy las tareas, confirma o
ajusta el alcance de A34.2 (migración `tasks.revision` v13) y A34.3 (CAS + CLI)
y entrega un fixture de compatibilidad. Es documental: no toca producción.

## Specs

S1. Inventariar el esquema: tablas `tasks`/`subtasks`, restricciones, índices, versión de workspace y migración/backup con archivo:línea.
S2. Inventariar CLI/MCP y casos de uso: `pandorx task`, `pandorx pdd`, el puerto `board.Repository`, los adaptadores SQLite y la superficie MCP existente (o su ausencia).
S3. Inventariar import/export, lectores y límites: `import-pdd`/`export-pdd`, precedencia de `resolveTicket`, join de `status` y límites de tamaño, ítems y revisión.
S4. Registrar lagunas y compatibilidad: tabla de lagunas de persistencia/CRUD con evidencia, impacto y unidad candidata; preservar los contratos observables.
S5. Entregar fixture y confirmar unidades: fixture de compatibilidad, confirmación de A34.2/A34.3 según ADR 0033 y validación del PDD.

## Tasks

- [x] T1: Inventariar esquema, repositorio y superficie CLI/MCP
- [x] T2: Inventariar import/export, lectores, precedencia y límites
- [x] T3: Registrar lagunas, riesgos y criterios de compatibilidad
- [x] T4: Crear el fixture de compatibilidad de tareas existentes
- [x] T5: Confirmar el alcance de A34.2/A34.3, validar el PDD y commitear
- [x] T6: A34.3a: primitivas de revisión, CAS del espejo SQLite, `RevisionConflictError` y CLI `task create/show`
- [x] T7: A34.3b: CAS markdown de `pdd move`, import atómico, export con autoridad y lectores markdown-first
- [x] T8: Pruebas de ADR 0033 (`-race`), validación del PDD y commits apilados de A34.3
- [x] T9: Corregir las entradas descartadas del work log (A34.4)

## Log

- L1: Task scaffolded for slug "task-persistence-a34": [A34.1] Auditar persistencia y contratos CRUD de tareas actuales.
- L2: Auditoría documental read-only sobre feat/task-persistence-a34 (base A33 b15329b): esquema v12, CRUD sin borrado ni CAS, CLI task/pdd, import/export sin autoridad y límites.
- L3: Fixture de compatibilidad en docs/architecture/fixtures/task-persistence/v1/ (workspace válido, workspace inválido, seeds v12/v13).
- L4: A34.2/A34.3 confirmadas con ajustes: transacción de import, export sin duplicar documento, `task show --db` migra bases ajenas, colisión de nombre con `PlanRevision` y D8 como unidad aparte. Sin cambios de producción.
- L5: A34.2 implementada: esquema v13 aditivo (`tasks.revision`, único `(task_id, seq)`), `task show --db` sin migrar bases ajenas, R5 de doctor y fixture v12 migrado en bases temporales.
- L6: A34.3a: primitivas de revisión, CAS del espejo SQLite con `revision_conflict` y pruebas de conflicto/no-op.
- L7: A34.3b: CAS markdown de `pdd move`, import atómico, export sin duplicado ni Status divergente, `resolveTicket` markdown-first; borrado diferido (el puerto no expone Delete).
- L8: A34.4: `run_flow` mapea el estado de lineage al vocabulario del work log, registra el costo como `note`/`done` y reporta en stderr los rechazos en vez de descartarlos. Pruebas con SQLite temporal verifican la persistencia de las entradas antes perdidas y que las existentes no se mutan.
