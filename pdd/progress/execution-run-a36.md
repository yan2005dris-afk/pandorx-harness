# Plan: [A36] ExecutionRun: identidad, revisión congelada y autorización de ejecución

Slug: execution-run-a36
Status: progress
Fecha: 2026-12-18
Issue: [#70](https://github.com/yan2005dris-afk/pandorx-harness/issues/70)
Base: `origin/develop` `8a5f33e` · Worktree: `.pandorx/worktrees/a36-execution-run-audit` (`feat/a36-execution-run-audit`)
Auditoría: `docs/architecture/execution-run-a36.md`
ADR: `docs/decisions/0040-execution-run-authorization.md`

## 1. Descripción y alcance

Definir qué es un ExecutionRun, persistirlo congelado con referencia a Job y
autorizar su inicio solo desde una revisión de tarea aprobada y autorizada, sin
duplicar Job, Attempt, Lineage, Step, el ledger de A35 ni la revisión de A34.
La auditoría confirma que esas identidades existen por separado y que ninguna
sobrevive a las demás; el ADR 0040 fija el contrato.

Alcance:

1. Identidad del run y límites con las identidades existentes (A36.1).
2. Persistencia del run congelado y su referencia a Job/Attempt/Lineage (A36.2).
3. Autorización e inicio idempotente desde una revisión aprobada (A36.3).
4. Concurrencia por CAS, fallo y recuperación desde estado durable.
5. Visibilidad, doctor y compatibilidad con el manifiesto de contexto.

Fuera de alcance: implementar las WUs, redefinir Attempt o el ledger de A35,
prometer exactly-once externo, cerrar la épica #70 y publicar un PR.

Tamaño estimado: L (~2,300–2,800 líneas con pruebas para las WUs; este PR documental es S).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU5), cada una ≤600 líneas contra su base inmediata; esta entrega documental va en dos commits apilados (documentos y plan), cada uno ≤600 contra su base.

## 2. Dependencias previas

Verificado en `origin/develop` `8a5f33e`:

| Capacidad | Dónde existe hoy |
|---|---|
| Revisión de tarea con CAS markdown y espejo | `internal/pdd/domain/revision.go:17-62`; `internal/pdd/app/pdd_doctor/adapters/git/revision_file.go:15-105`; `internal/pdd/adapters/sqlite/board_store_sqlite.go:68-126` |
| Ledger de aprobaciones y proyección | `internal/shared/platform/sqlite/schema_workspace.go:376-395`; `internal/pdd/adapters/sqlite/approval_store_sqlite.go:29-169`; `internal/pdd/app/refinement/projection.go:30-158` |
| Aprobación como puerta del checkpoint | `internal/orchestration/app/run_flow/approval.go:14-87`; `internal/orchestration/app/delegate/service.go:782-817` |
| Idempotencia de Job (clave + hash + UNIQUE) | `schema_workspace.go:186`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:215-236,276-310`; `internal/project/app/delegate_jobs/request_hash.go:18-95` |
| Identidad por intento y fencing | `internal/project/domain/delegate_attempt.go:27-43`; `schema_workspace.go:191-209`; `delegate_job_repository_sqlite.go:636-683` |
| Comprobación compartida de autorización (A40.2) | `internal/orchestration/app/run_flow/delegated_context.go:12-26`; `internal/governance/domain/delegation.go:59-82`; `cmd/pandorx/auto_review_guard.go:17-30` |
| Persistencia de lineage sin CAS | `internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:37-125` |
| Grupos y lotes | `schema_workspace.go:211-248`; `internal/project/adapters/sqlite/delegate_job_group_repository_sqlite.go:33-65` |

A12 (#38), A13 (#39), A33.2/A34 (#67/#68) y A35 (#69) están integradas. A36.1
hereda ADR 0033 (`docs/decisions/0033-task-revision-and-authority.md:135-140`)
y la interfaz del manifiesto de ADR 0034 §9.

## 3. Specs numeradas

- **S1 — Identidad del run.** `run_id` opaco y propio sobre Job, Attempt, Lineage y Step; referencias opacas, sin FK ni columna nueva en `delegation_jobs`; solo las cardinalidades que la auditoría prueba.
- **S2 — Revisión congelada.** Al autorizar se guarda `(slug, representación, revisión, status, plan_hash)`; el despacho no relee la tarea; la deriva se reporta con error tipado.
- **S3 — Configuración congelada.** Rol, provider/modelo, skills, capacidades requeridas, presupuesto, timeout, lentes, rama base y política PDD en JSON canónico con hash.
- **S4 — Autorización explícita.** Base registrada (`approval` o `legacy_task_status`), `approval_id` y decisión de política (`allowed`, `scope`, `source`, `reason`) consumiendo A40.2.
- **S5 — Idempotencia.** Clave y hash del request con `UNIQUE(idempotency_key)` y `UNIQUE(approval_id)`; misma clave y hash devuelve el run, otra solicitud es conflicto tipado; un reintento no duplica run ni Job.
- **S6 — Concurrencia.** Creación `ON CONFLICT DO NOTHING` + relectura y transiciones CAS por `state` y `generation`; nunca se usa `lineages.Save` para exclusión.
- **S7 — Fallo y recuperación.** Aceptación distinta de transición confirmada; reconciliación explícita desde filas durables; intento perdido = `indeterminate`; sin exactly-once externo.
- **S8 — Compatibilidad y migración.** Migración aditiva v18 -> v19, idempotente, sin backfill de runs históricos; binarios viejos ignoran la tabla.
- **S9 — Visibilidad y gobernanza.** Lectura por CLI, `pdd doctor` de solo lectura, manifiesto con `execution_run_id` opaco; ningún código cierra issues y no hay MCP nuevo.
- **S10 — Entrega documental.** Este PR: auditoría, ADR, ticket y plan validados; sin código de producción, sin push, sin PR y sin cerrar issues.

## 4. Contrato de entrada

Épica #70 y unidades A36.1/A36.2/A36.3; dependencias A12 #38, A13 #39,
A33.2/A34.2, A35 y A40.2. Base `origin/develop` `8a5f33e`, worktree
`feat/a36-execution-run-audit`. Contratos vigentes: ADR 0033 (revisión y
autoridad), ADR 0034 §9 (manifiesto), ADR 0035/0036/0038 (árbol, journal y
escritor del Job), ADR 0039 (aprobaciones) y ADR 0040 (este contrato). Se
requiere aprobación humana del plan PDD antes de implementar.

## 5. Contrato de salida

Este PR entrega auditoría, ADR, ticket y este plan con evidencia. Las WUs
futuras entregan: tabla `execution_runs` en v19, run congelado con referencias,
autorización e inicio idempotentes, CAS y recuperación probados, y visibilidad
de solo lectura, con pruebas de concurrencia, fallo inyectado y puntos de crash.
No se promete exactly-once para efectos externos.

## 6. Seguridad y resiliencia

Trabajo documental en este PR: solo lectura. Las WUs tocan una base SQLite del
workspace y despachan Jobs, por eso el plan exige pruebas destructivas
explícitas.

- Destructive Testing Plan:
  Solo bases SQLite temporales (`t.TempDir`), tareas y documentos sintéticos,
  providers falsos, reloj y fallos inyectados. Verificar la migración v18 -> v19
  y la equivalencia de esquema fresco/migrado sobre copias efímeras, con
  rollback a la forma anterior. Ejecutar concurrencia con dos conexiones
  independientes: dos inicios simultáneos del mismo run, replay de la misma
  clave, colisión de clave con otro request y dos aprobaciones de la misma
  revisión. Inyectar crash después de insertar el run y antes de encolar,
  después de encolar y antes de enlazar, después del claim y antes del lineage,
  y después del terminal del Job y antes de cerrar el run; reconciliar en cada
  caso sin repetir el trabajo del proveedor. Ninguna prueba abre la base, los
  jobs, los worktrees ni los procesos reales del usuario, y cada recurso se
  limpia incluso al fallar.
- El run no es una frontera de seguridad: la cuenta del SO lo es (ADR 0032) y
  `RequireParentOrchestrator` es un guardarraíl de coherencia. La autorización
  registrada no amplía permisos; documenta una decisión que ya debía existir.
- Efectos externos: como máximo un despacho aceptado por clave y fencing por
  intento. Un crash puede dejar una llamada hecha sin resultado conocido: se
  marca `indeterminate`, nunca se reintenta a ciegas ni se declara exactly-once.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/execution-run-a36.md`
- `docs/decisions/0040-execution-run-authorization.md`
- `pdd/tasks/execution-run-a36.md`
- `pdd/progress/execution-run-a36.md`

WUs futuras (por contexto, sin tocar en este PR): `internal/shared/platform/sqlite/`
(`schema_workspace.go`, `engine.go`, migración v19), `internal/project/{domain,app/delegate_jobs,adapters/sqlite}/`,
`internal/pdd/{domain,app/refinement,adapters/sqlite}/`,
`internal/orchestration/{domain,app/run_flow,app/delegate,adapters/{sqlite,cli}}/`,
`internal/governance/`, `cmd/pandorx/` (`delegate_cmd.go`, `worker_cmd.go`,
comandos de consulta) y sus pruebas.

## 8. Estado actual verificado

Detalle en `docs/architecture/execution-run-a36.md`:

- Job, Attempt, Lineage, Step y grupo/lote son entidades separadas; Job ->
  Attempt es `1:N` y no hay un "run".
- La revisión de tarea tiene CAS markdown/SQLite y el ledger de A35 proyecta una
  aprobación a exactamente una revisión.
- El Job congela su request hash y el lineage guarda puntero, política y
  presupuesto, pero no la revisión ni el hash del plan.
- La política de delegación es booleana y del tool; A40.2 ya centralizó la
  guarda de rol. No hay autorización por ejecución.
- Hay idempotencia en Job y aprobación, no en una ejecución; `lineages.Save` es
  un upsert ciego sin CAS.

## 9. Unidades propuestas

### WU1 - ExecutionRun: dominio, esquema v19 y repositorio
- **Base:** `develop`. **Alcance:** S1, S5, S6, S8.
- **Diseño:**
  - Dominio `execution_run.go`: `RunID` (`run_` + hex), `RunState`
    (`authorized|dispatched|running|paused|succeeded|failed|cancelled|expired|indeterminate`),
    `FrozenTask{Slug, Representation, Revision, Status, PlanHash}`,
    `Authorization{Basis, ApprovalID, Scope, Source, Reason}`, referencias
    opcionales `{JobID, AttemptID, LineageID, StepID}`, `IdempotencyKey`,
    `RequestHash`, `Generation`.
  - `execution_runs` v19: `id` PK, columnas consultables y payload; índices
    `UNIQUE(idempotency_key)`, `UNIQUE(approval_id) WHERE approval_id IS NOT NULL AND approval_id <> ''`,
    `(task_slug, task_revision)`, `(job_id)`, `(state, created_at)`.
  - Repositorio SQLite: `Create` (`INSERT ... ON CONFLICT DO NOTHING` +
    relectura; misma clave y hash devuelve, otra solicitud
    `ErrRunIdempotencyConflict`), `Get`, `GetByApproval`, `ListByTask`,
    `Transition` CAS (`WHERE id = ? AND state = ? AND generation = ?`) y
    `AttachJob`.
  - Migración aditiva e idempotente con backup; equivalencia fresco/migrado.
- **Archivos y estimación:** `schema_workspace.go`, `engine.go`,
  `internal/project/domain/execution_run.go`,
  `internal/project/app/delegate_jobs/execution_run_repository.go`,
  `internal/project/adapters/sqlite/execution_run_repository_sqlite.go` y
  pruebas; 500-600 líneas.

### WU2 - Congelar la revisión de tarea y la configuración resuelta
- **Base:** WU1. **Alcance:** S2, S3.
- **Diseño:**
  - Lector `FrozenTask` que prefiere el documento vivo sobre el espejo
    (ADR 0033 D2), devuelve `(representación, revisión, status, sha256 del
    contenido)` y errores tipados de ausencia, ambigüedad o divergencia.
  - `FrozenConfig` canónico (rol, provider/modelo, skills, capacidades
    requeridas, presupuesto, timeout, lentes, base, política PDD, revisión
    obligatoria) con hash versionado.
  - `resolveTicket`/`resolvePlanTicket` dejan de descartar la fuente y la
    revisión; el lineage persiste `execution_run_id`, `frozen_task` y
    `config_hash` como campos aditivos del payload, sin DDL de lineage.
  - `Drift(current, frozen)` devuelve `RevisionDriftError`/`ContentDriftError`;
    la reanudación de revisión se niega a revisar un plan más nuevo sin una
    decisión explícita.
- **Archivos y estimación:** `internal/orchestration/app/delegate/service.go`,
  `internal/orchestration/domain/lineage.go`,
  `internal/orchestration/app/run_flow/`, `internal/pdd/...` y pruebas;
  450-550 líneas.

### WU3 - Autorizar e iniciar el run
- **Base:** WU2. **Alcance:** S4, S5, S6.
- **Diseño:**
  - Caso de uso `Authorize(ctx, request)`: ejecuta la comprobación compartida de
    A40.2, exige `DelegationAllowed` y registra la `DelegationDecision`; resuelve
    la aprobación aplicada para la propuesta y revisión congeladas y exige
    `approval.TaskRevision == frozen.Revision` (o base `legacy_task_status`
    registrada); crea el run con clave derivada de
    `(task_slug, revisión, approval_id, rol)`; encola el Job con
    `idempotency_key = "run:" + run.ID` y la configuración congelada; hace CAS
    `authorized -> dispatched` enlazando `job_id`.
  - Errores tipados: revisión no aprobada, aprobación de otra revisión, deriva,
    política denegada, rol delegado.
  - `pandorx delegate` usa el caso de uso; `--run-id`/`--idempotency-key` reutilizan.
- **Archivos y estimación:** `internal/orchestration/app/delegate/service.go`,
  `internal/project/app/delegate_jobs/`, `cmd/pandorx/delegate_cmd.go` y
  pruebas; 500-600 líneas.

### WU4 - Fallo, concurrencia y recuperación
- **Base:** WU3. **Alcance:** S6, S7.
- **Diseño:**
  - Máquina de estados del run con transiciones CAS y `generation` como fencing.
  - `Reconcile(ctx, runID)`: lee run/Job/Attempt/Lineage durables; cierra
    terminales, enlaza lo existente y solo re-despacha sin Job ni lease vivo y
    si la política lo permite; nunca repite el trabajo del proveedor.
  - Pruebas de crash inyectado en los cuatro puntos del plan; intento perdido
    -> `indeterminate`; dos inicios simultáneos -> un run y un Job.
- **Archivos y estimación:** repositorio del run, `cmd/pandorx/worker_cmd.go`
  (observación y reconciliación, sin cambiar el writer), pruebas; 450-550 líneas.

### WU5 - Visibilidad, doctor y documentación
- **Base:** WU4. **Alcance:** S9.
- **Diseño:**
  - `pandorx run show <run_id>` y `list --task`; `task show` imprime el último run.
  - `pdd doctor` R7 de solo lectura: aprobación aplicada sin run, run despachado
    sin Job, run con revisión distinta de la actual y run terminal con Job vivo.
  - El manifiesto de contexto rellena `execution_run_id` como valor opaco
    (ADR 0034 §9), sin acoplar la composición del prompt.
  - Documentación en `docs/pdd/README.md` y la auditoría; pruebas.
- **Archivos y estimación:** `cmd/pandorx/`, `internal/pdd/app/pdd_doctor/`,
  `internal/orchestration/app/run_flow/`, `docs/` y pruebas; 400-500 líneas.

## 10. Orden, dependencias y entrega

WU1 -> WU2 -> WU3 -> WU4 -> WU5, en Stacked PRs. Cada WU se mide contra su base
inmediata con `pdd pr-size` y no supera 600 líneas. Total estimado:
2,300-2,800 líneas con pruebas. La entrega documental se parte en dos commits
apilados -documentos (auditoría, ADR, ticket) y este plan- porque la suma supera
600 líneas; cada commit se mide contra su base. No se hace push, no se abre PR y
no se cierra la épica.

## 11. Riesgos

- **R1 - Duplicar Attempt o Lineage con el run.** Se mitiga con referencias opacas y sin copiar ciclos de vida (D1).
- **R2 - Fijar una cardinalidad no probada.** No se añade `run_id` a `delegation_jobs` ni FK.
- **R3 - Confundir aceptación con ejecución.** Estados separados y reconciliación explícita (D6/D7).
- **R4 - Romper tareas sin historial de aprobación.** Ventana `legacy_task_status` explícita y retirable (D3).
- **R5 - Prometer exactly-once.** Prohibido en el contrato y en la documentación (D8).
- **R6 - Confundir los contadores de propuesta, tarea y run.** Cada registro nombra representación y revisión (ADR 0033 D3, ADR 0039 D5).
- **R7 - Colisión del número de ADR.** 0040 está libre en el worktree; si otra rama lo toma, se renumera al integrar.
- **R8 - Convertir el run en segunda fuente del estado del Job.** El run proyecta; el Job y su writer conservan la autoridad (ADR 0038).

## 12. Decisiones propuestas para aprobación humana

- **D1:** Aceptar el ADR 0040 como contrato de A36.1-A36.3.
- **D2:** Política para tareas sin aprobación: ventana `legacy_task_status` con criterio de retirada, o exigir aprobación desde el primer día.
- **D3:** Si se crea un run para toda delegación o solo para las ligadas a tarea/checkpoint.
- **D4:** Si `execution_run_id` se persiste en el payload del lineage, solo en la tabla del run, o en ambos.
- **D5:** Mantener `UNIQUE(approval_id)`: una aprobación autoriza como máximo un run.
- **D6:** Superficie de consulta: `pandorx run` frente a extender `pandorx job`.

## 13. Evidencia de exploración

Lecturas y comprobaciones en `feat/a36-execution-run-audit` sobre
`origin/develop` `8a5f33e`:

- `gh issue view 70`: objetivo, unidades A36.1-A36.3 y dependencias #38/#39 confirmados.
- Lectura de `schema_workspace.go`, `delegate_job.go`, `delegate_attempt.go`, `lineage.go`, `lineage_store_sqlite.go`, `delegate/service.go`, `run_delegated.go`, `run_flow/service.go`, `approval.go`, `ledger.go`, `projection.go`, `approval_store_sqlite.go`, `board_store_sqlite.go`, `revision.go`, `delegation.go`, `delegation_policy_store_fs.go`, `delegated_context.go`, `worker_cmd.go` y `pdd_items.go`.
- Contraste con ADR 0033, 0034 §9, 0035, 0036, 0038 y 0039; auditorías A33, A34, A35 y A40; planes A12 y A13.
- `go run ./cmd/pandorx pdd validate plan pdd/progress/execution-run-a36.md`: pasa la estructura canónica.
- `go run ./cmd/pandorx pdd pr-size --base origin/develop --head 9441659`: 461/600.
- `go run ./cmd/pandorx pdd pr-size --base 9441659 --head HEAD`: 278/600.

## 14. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/execution-run-a36.md` | passed |
| Whitespace | Sí | `git diff --cached --check` antes de cada commit | passed |
| Tamaño commit 1 (documentos) | Sí | `pdd pr-size --base origin/develop --head 9441659` | passed 461/600 |
| Tamaño commit 2 (plan) | Sí | `pdd pr-size --base 9441659 --head HEAD` | passed 278/600 |
| Alcance del worktree | Sí | `git status --short --branch` | 4 archivos previstos |
| CI | No | Ninguno; no se inicia | not_run |
| Reviewer automático | No | Ninguno; no se inicia | not_run |

## 15. Mapa criterio de aceptación de la épica → prueba

Cada criterio de [#70](https://github.com/yan2005dris-afk/pandorx-harness/issues/70)
y del ADR 0040 se mide con una prueba ejecutable o una evidencia documental
concreta.

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A36.1: el contrato distingue tarea, revisión congelada, Job, intento y linaje sin asumir cardinalidades | Auditoría §1-2 y ADR 0040 D1; `TestExecutionRunCreateIsIdempotent` | A36.1/WU1 |
| A36.2: editar la tarea activa no cambia la revisión ni la configuración del run; lectura y recuperación probadas | `TestFrozenTaskDriftNamesTheCause`, `TestResolvePlanTicketFreezesMarkdownAndReportsDrift`, `TestReconcileRecoversCrashPoints` | WU2/WU4 |
| A36.3: solo una revisión aprobada y autorizada inicia; la solicitud idempotente no duplica run ni Job | `TestAuthorizeRunRequiresAnApprovedRevision`, `TestAuthorizeRunIsIdempotent`, `TestAuthorizeRunTwoConnectionsDispatchOnce` | WU3 |
| A36.3: concurrencia, fallo y recuperación sin prometer exactly-once | `TestExecutionRunTransitionCAS`, `TestReconcileTwoConnectionsObserveOnce`, `TestReconcileProjectsClaimAndLostAttempt`, `TestReconcileBoundJobVanished` | WU1/WU4 |
| Épica: auditar y documentar con ADR, resolver unidades con evidencias y preservar compatibilidad sin cerrar issues | Auditoría y ADR 0040; §9 y esta tabla; `TestWorkspaceV18MigratesExecutionRuns`; #70 sigue abierta | A36.1-WU5 |
| S9: visibilidad, doctor y `execution_run_id` opaco en el manifiesto | `TestRunShowAndListDoNotMigrate`, `TestPddDoctorReportsRunFindings`; `Lineage.ExecutionRunID` (ADR 0034 §9) | WU5 |
