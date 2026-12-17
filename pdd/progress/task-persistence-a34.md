# Plan: [A34.1] Auditar persistencia y contratos CRUD de tareas actuales

Status: progress

## 1. Descripción y alcance

[A34.1] Auditar persistencia y contratos CRUD de tareas actuales, primera
unidad de la épica #68 (Persistencia y casos de uso de tareas, M3). Se ejecuta
en una rama apilada sobre A33 (`feat/audit-task-identity-a33`, `b15329b`), que
ya contiene la auditoría de identidad y el ADR 0033.

Tamaño estimado: M (~250-400 líneas).

Estrategia de entrega: Single Pull Request sobre la rama inmediata de A33
(apilada), solo documentación y datos de fixture (máx. 600 líneas frente a su
base inmediata).

El objetivo es inventariar cómo se persisten y escriben hoy las tareas de PDD
(esquema SQLite, CLI/MCP, import/export, lectores y límites), dejar un fixture
de compatibilidad de tareas existentes y confirmar o ajustar el alcance de
A34.2 (migración `tasks.revision` v13) y A34.3 (CAS + CLI) según ADR 0033. No
se implementa la revisión, no se migra ninguna base y no se toca código de
producción.

## 2. Dependencias previas

- Épica A34 #68; unidad A34.1. Dependencia declarada: A33.1, completada por `pdd/progress/task-identity-audit-a33.md`.
- A33.2, completada en esta misma rama: `docs/decisions/0033-task-revision-and-authority.md` (contrato de revisión y autoridad) y `docs/architecture/task-identity-a33.md` (decisión de identidad).
- ADR 0030 (columnas canónicas; `pdd/tasks/<slug>.md` es la especificación de feature), ADR 0016 (PDD), ADR 0027 (índice `board.md` retirado).
- Base observada: rama `feat/task-persistence-a34` en `b15329b`, apilada sobre `feat/audit-task-identity-a33`; la base de desarrollo es `origin/develop` en `98f4c98`. No se reutiliza el modelo de job/attempt/lineage sin contrastarlo.

## 3. Specs numeradas

- **S1**: Inventariar el esquema — Documentar tablas `tasks`/`subtasks`, restricciones, índices, versión de workspace y el mecanismo de migración/backup con referencias archivo:línea.
- **S2**: Inventariar CLI/MCP y casos de uso — Registrar `pandorx task`, `pandorx pdd`, el puerto `board.Repository`, los adaptadores SQLite y la superficie MCP existente (o su ausencia).
- **S3**: Inventariar import/export, lectores y límites — Documentar `import-pdd`/`export-pdd`, la precedencia de `resolveTicket`, el join de `status` y los límites de tamaño, ítems y revisión.
- **S4**: Registrar lagunas y compatibilidad — Tabular lagunas de persistencia/CRUD con evidencia, impacto y unidad candidata; preservar los contratos observables de tareas existentes (markdown legacy, filas SQLite, salidas CLI/JSON).
- **S5**: Entregar fixture y confirmar unidades — Crear el fixture de compatibilidad (markdown, seeds SQL v12/v13, workspace inválido), confirmar o ajustar A34.2/A34.3 según ADR 0033 y validar el PDD.

## 4. Contrato de entrada

- Épica #68 y su criterio para A34.1: inventario de esquema, CLI/MCP, import/export y límites; fixture de compatibilidad de tareas existentes.
- ADR 0033 y `docs/architecture/task-identity-a33.md` como decisiones ya tomadas.
- Código del worktree en `b15329b`: `internal/shared/platform/sqlite`, `internal/pdd/**`, `cmd/pandorx/task_cmd.go`, `pdd_cmd.go`, `plan_cmd.go`, `pdd_items.go`, `internal/orchestration/app/delegate`, `internal/orchestration/app/run_flow`, `internal/project/**`.
- Sin acceso a bases de datos reales del usuario ni a datos de proyectos.

## 5. Contrato de salida

- `docs/architecture/task-persistence-a34.md`: inventario con archivo:línea, lagunas, límites y compatibilidad.
- `docs/architecture/fixtures/task-persistence/v1/`: fixture de datos (workspace válido, workspace inválido, seed v12, seed v13, README con escenarios y resultados esperados).
- `pdd/tasks/task-persistence-a34.md`: ticket de la unidad.
- `pdd/progress/task-persistence-a34.md`: este plan con el resumen de evidencia, el alcance confirmado de A34.2/A34.3 y los límites.
- No se modifica código de producción ni se ejecutan migraciones o pruebas destructivas.

## 6. Seguridad y resiliencia

Auditoría read-only del código y los documentos del worktree. No se abren bases reales, no se ejecutan workers ni providers, no se manipulan procesos del usuario y el fixture es texto plano (markdown y SQL) que los tests de A34.2/A34.3 copiarán a directorios temporales.

- Destructive Testing Plan:
  No destructive tests in this unit. Read-only source inspection inside the worktree; the user's project SQLite database is never opened and no runtime process is started. The fixture seeds are data files, applied only to temporary databases in later units.

## 7. Archivos afectados

- `docs/architecture/task-persistence-a34.md` (nuevo)
- `docs/architecture/fixtures/task-persistence/v1/README.md` (nuevo)
- `docs/architecture/fixtures/task-persistence/v1/workspace/pdd/**` (nuevo)
- `docs/architecture/fixtures/task-persistence/v1/workspace_invalid/pdd/review/*.md` (nuevo)
- `docs/architecture/fixtures/task-persistence/v1/workspace_v12_seed.sql` (nuevo)
- `docs/architecture/fixtures/task-persistence/v1/workspace_v13_seed.sql` (nuevo)
- `pdd/tasks/task-persistence-a34.md` (nuevo)
- `pdd/progress/task-persistence-a34.md` (nuevo)

## 8. Inventario y evidencia

El inventario completo, con todas las referencias archivo:línea, está en
`docs/architecture/task-persistence-a34.md`; el fixture está descrito en
`docs/architecture/fixtures/task-persistence/v1/README.md`. Resumen:

- **Esquema:** `tasks` con `slug` UNIQUE y sin revisión; `subtasks` con FK cascade y sin `UNIQUE(task_id, seq)` (`schema_workspace.go:321-352`); workspace v12 (`engine.go:24`), migración transaccional (`engine.go:301-347`) y backup previo (`engine.go:231-249`).
- **CRUD:** el puerto solo expone upsert y lecturas, sin borrado (`board.go:68-75`); los upserts sobrescriben sin CAS (`board_store_sqlite.go:51-64`, `:152-166`) y `updated_at` no es token de concurrencia.
- **CLI/MCP:** `pandorx task` (create/list/show/subtask/import/export, `task_cmd.go:14-28`) y `pandorx pdd` (move/doctor/validate/list/read/next); no existe superficie MCP de CRUD de tareas.
- **Import/export:** `import-pdd` toma el estado de la columna, no del documento, y no es atómico (`board.go:100-150`); `export-pdd` sobrescribe el documento y puede duplicarlo en otra columna con un `Status:` contradictorio (`board.go:172-213`, `:228-250`).
- **Lectores:** `resolveTicket` prefiere SQLite (`service.go:1024-1069`); `status` cruza por título (`status/service.go:58-73`); `pdd search` y relaciones parsean `## Tasks` por su cuenta (`pddsearch.go:48-51`; `pdd_index.go:20-24`).
- **Límites:** 2 MiB al validar un plan (`pdd_plan_validator.go:14-15`), 500 ítems y 1 MiB en `pdd doctor` (`service.go:11-13`; `workspace_reader_git.go:16-21`), sin límites en el board; `revision` será int64.

## 9. Decisión, unidades siguientes y límites

### 9.1 Unidades A34.2/A34.3: confirmadas con ajustes

**A34.2 (esquema, migración, fixture, límites) — confirmada.**

- Añadir `tasks.revision INTEGER NOT NULL DEFAULT 0` a la DDL base (`schema_workspace.go:321-332`), subir `workspaceSchemaVersion` a 13 (`engine.go:24`) y migrar en `engine.go:330-347` siguiendo `migrateDelegationAttemptsTx`.
- Probar upgrade y rollback en base temporal construida desde `workspace_v12_seed.sql`; el backup automático (`engine.go:231-249`) forma parte de lo esperado.
- Ajustes detectados: decidir `task show --db` (G11: hoy migra bases ajenas), validar el vocabulario de estado en el store (G3) y añadir `UNIQUE(task_id, seq)` (G4) si D7 lo necesita; `GetTaskBySlug` sin transacción (G10).
- `pdd doctor` gana R5 para `Revision:` duplicada, no numérica y desbordada (workspace inválido del fixture) y se documenta el límite int64.

**A34.3 (caso de uso) — confirmada.**

- CAS read-modify-write para markdown y espejo, `RevisionConflictError` tipado, flags y salida CLI, y la lista de pruebas de ADR 0033 (`0033-task-revision-and-authority.md:129-133`).
- Ajustes detectados: import atómico (G6), slug duplicado (G7), export que no duplica documento ni pisa `Status` divergente (G8), secciones del board en el documento vivo (G9), `resolveTicket` markdown-first también en la reanudación de revisión (G14) y el parser de `Revision:` (G15).
- Decidir el borrado (G2): implementarlo en A34.3 o diferirlo explícitamente (ADR 0033 ya define su semántica).
- La corrección de entradas descartadas del work log (D8, G12) no está en los criterios de A34.2/A34.3; se recomienda una A34.4 propia para mantener cada PR bajo 600 líneas.
- Regla de nombres (G13): la revisión de tarea es `tasks.revision`/`Revision:`; el contador de aprobación de plan sigue siendo `PlanRevision` (`lineage.go:181-243`; `run_flow/service.go:700-701`).

### 9.2 Fixture de compatibilidad

`docs/architecture/fixtures/task-persistence/v1/` contiene sólo datos:
`workspace/` (same-slug, solo markdown, Status divergente, `active/` legacy y
feature spec), `workspace_v12_seed.sql` (forma v12 con fila solo-SQLite y
subtareas con estado de ejecución), `workspace_v13_seed.sql` (revisiones del
espejo), `workspace_invalid/` (`Revision:` duplicada, no numérica y desbordada)
y `README.md` con la matriz de escenarios (S1-S8, V1-V3).

### 9.3 Preguntas abiertas

1. ¿`pandorx task show --db` sobrevive al criterio "sin acceso de cliente directo a SQLite"?
2. ¿Borrado en A34.3 o diferido?
3. ¿Export materializa filas solo-SQLite o las omite?
4. ¿Qué revisión imprime `pandorx task show` cuando existen las dos representaciones?
5. ¿La corrección de D8 va en A34.4 (recomendado) o en A34.3?

### 9.4 Límites

- Auditoría de código y documentos; no se ejecutaron tests de Go, no se abrieron bases reales y no se lanzaron procesos.
- Evidencia del worktree en `b15329b`; el fixture es texto plano (sin bases binarias ni código de producción).
- No se reabren las decisiones de A33; A34.2/A34.3 se confirman o ajustan según ADR 0033.

## 10. A34.2 implementada

- Esquema workspace v13 aditivo: `tasks.revision INTEGER NOT NULL DEFAULT 0` (filas existentes en 0, sin backfill) e índice único `idx_subtasks_task_seq` sobre `(task_id, seq)`; los duplicados abortan la migración sin borrar datos y se conserva el backup previo (`VACUUM INTO`).
- `task show --db` abre el fichero ajeno en solo lectura y rechaza una versión distinta de la esperada sin migrarlo; el store valida el vocabulario de estado y `GetTaskBySlug` lee tarea y subtareas en una transacción.
- `pdd doctor` gana R5 para `Revision:` duplicada, no numérica o fuera de int64 (máximo documentado en `domain.MaxRevision`). El fixture v12 migra a v13 conservando datos y la forma fresh/migrado es equivalente (lectores antiguos con columnas explícitas siguen funcionando; rollback sin eliminar la columna).
- Pendientes: D7 (subtasks derivadas de `## Tasks` en import) y borrado CAS.

## 11. A34.3 implementada en dos unidades apiladas

- **A34.3a (CAS + error tipado + CLI de tarea):** primitivas de revisión en el dominio (`DocumentRevision`, `RewriteStatusAndRevision`, `RevisionConflictError`, `RevisionRequired`, código `revision_conflict`), CAS transaccional del espejo SQLite (`UPDATE ... WHERE revision = ?`, escritura ciega rechazada, no-op sin incremento, subtareas guardadas por la revisión del padre), campos de revisión en `board.Task`/`board.Subtask` y `task create`/`task show` con `--expected-revision`.
- **A34.3b (markdown, import/export, autoridad y lectores):** CAS markdown con lock exclusivo y relectura en `pdd move --expected-revision`; import atómico que valida Status de columna, `Revision:` y slug único; export que rechaza Status divergente, no duplica documento y conserva cuerpo y Status; `task subtask`/`export-pdd` con `--expected-revision`; `resolveTicket` y la reanudación de revisión comparten `resolvePlanTicket` markdown-first.
- **Decisiones:** borrado (G2) diferido porque el puerto no expone `Delete`; export solo actualiza `Revision:` del documento existente o lo crea desde el espejo; `pdd doctor --fix` queda fuera del CAS (reparación no concurrente).
- **Pendientes:** D7 (subtasks derivadas de `## Tasks`) y borrado CAS.
- **Límites:** contenido recortado en pruebas y comentarios para caber en las 600 líneas por PR; en 3a el import sobre filas existentes sigue siendo ciego hasta 3b; sin superficie MCP de CRUD de tareas.

## 12. A34.4 implementada

- **Emisor del work log (D8, G12):** `run_flow` ya no copia el estado de lineage al campo `status` del work log: lo mapea al vocabulario del contrato (`approved`→`done`; `escalated`, `invalidated`, checkpoints de aprobación y `needs_input`→`blocked`; `planning`→`open`; implementación, revisión y corrección→`in_progress`). El resumen de costo se registra como `note` en `done` en vez del kind inválido `orchestrator_cost` con estado `completed`, y la decisión del post-hook usa `done` en vez de `completed`.
- **Rechazo no silencioso:** `recordWork` y el respaldo de decisión reportan en stderr la entrada rechazada y el error del recorder. No se hace fallar la ejecución: el trabajo ya se hizo y el contrato existente documenta que un recorder que falla no invalida el run.
- **Pruebas con SQLite temporal y `-race`:** una entrada v1 escrita antes del run queda byte-idéntica (payload crudo comparado); las entradas de tarea y costo se persisten y validan contra `pandorx.work_log_entry/v1`. Cobertura unitaria del mapeo de los diez estados, del costo y del aviso de rechazo.
- **Sin DDL:** `workspaceSchemaVersion` no cambia; el rango 14-15 de origin/develop no aplica porque A34.4 no añade migración.
- Límites: el aviso va a stderr porque el `Run` síncrono no tiene event sink; no se reinterpretan payloads v1 ya escritos ni se extiende el vocabulario del contrato.
