# ExecutionRun: identidad, revisión congelada y autorización (A36.1)

- **Estado:** Propuesta de auditoría (sin código de producción; contrato en [ADR 0040](../decisions/0040-execution-run-authorization.md))
- **Fecha:** 2026-12-18
- **Base observada:** `origin/develop` en `8a5f33e` (worktree `a36-execution-run-audit`, rama `feat/a36-execution-run-audit`)
- **Épica:** [#70 - A36 ExecutionRun y autorización de ejecución](https://github.com/yan2005dris-afk/pandorx-harness/issues/70)
- **Entradas:** auditorías [A33](task-identity-a33.md), [A34](task-persistence-a34.md), [A35](versioned-refinement-a35.md), [A40](authorization-boundaries-a40.md); ADR 0033, 0034 §9, 0035, 0036, 0038, 0039; planes A12/A13
- **Plan y evidencia:** [`pdd/progress/execution-run-a36.md`](../../pdd/progress/execution-run-a36.md)

A36 pide definir qué es un ExecutionRun, persistirlo congelado con referencia a
un Job y autorizar su inicio solo desde una revisión aprobada y autorizada, de
forma idempotente y recuperable, sin prometer efectos externos exactamente una
vez. "Run" ya nombra cosas distintas: `Service.Run` y `RunDelegated` son métodos
del motor (`internal/orchestration/app/run_flow/service.go:698`;
`run_delegated.go:224`), `running` es una fase del Job y el recibo de un lineage
se llama "run" en la telemetría. Esta auditoría separa esas acepciones de la
entidad que la épica propone.

## 1. Lo que ya existe

### 1.1 Cinco identidades de ejecución, y ninguna es un "run"

- **Job** - `delegation_jobs` (`internal/shared/platform/sqlite/schema_workspace.go:139-181`)
  y `DelegateJob` (`internal/project/domain/delegate_job.go:32-171`). `id`
  (`job-<nano>`, `internal/orchestration/app/delegate/service.go:1569-1571`)
  identifica la solicitud durable de despacho y sobrevive a la muerte del
  cliente. Guarda `idempotency_key`/`request_hash` (`delegate_job.go:111-117`),
  estado, lease y `lease_generation` como fencing token (`:158-164`).
- **Attempt** - `delegation_attempts` (`schema_workspace.go:191-209`) y
  `DelegateAttempt` (`internal/project/domain/delegate_attempt.go:27-43`): un
  row por claim aceptado, ID `da_...`, `UNIQUE(job_id, lease_generation)` y
  `attempt_number = lease_generation`. No prueba que el proveedor arrancó
  (A12/A13).
- **Lineage** - `lineages` (`schema_workspace.go:8-17`) y `Lineage`
  (`internal/orchestration/domain/lineage.go:34-122`). ID aleatorio
  (`NewLineageID`, `lineage.go:756-762`), pasos sellados, checkpoints de plan y
  revisión; se persiste con un upsert ciego
  (`internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:37-125`).
- **Step** - `step_records` (`schema_workspace.go:19-34`), ID `s_...`, sellado
  con identidad y hash (`lineage.go:358-405`). Es una invocación de proveedor.
- **Grupo/lote** - `delegation_job_groups` (`schema_workspace.go:222-226`),
  `delegation_child_decisions` (`:211-220`), `delegation_jobs.group_id`
  (`:148`) y el journal append-only `delegation_group_events` (`:228-248`). El
  árbol de delegaciones se deriva de esas filas (ADR 0035).
- **Revisión de tarea y aprobación** - `tasks.revision`
  (`schema_workspace.go:337-351`), `Revision:` en el documento vivo (ADR 0033) y
  `refinement_approvals` (`schema_workspace.go:376-395`) con clave de
  idempotencia, hash del request y proyección a la revisión
  (`internal/pdd/app/refinement/projection.go:30-77`).

### 1.2 Qué distingue cada identidad y qué no

| Identidad | Se crea | Cardinalidad observada | Qué no prueba |
|---|---|---|---|
| Job | Al encolar (`delegate_job_repository_sqlite.go:170`) | Job -> Attempt `1:N`; Job -> lineage es un puntero actual (A12) | Que el trabajo empezara o que la tarea siga siendo la misma |
| Attempt | En cada claim aceptado (`:636-683`) | `1:N` por Job | Que el proveedor fuera invocado (A13) |
| Lineage | Al iniciar o reanudar (`run_delegated.go:395-399`) | Lineage -> Step `1:N`; reanudable desde otra invocación | Qué Job o revisión de tarea lo originó |
| Step | Al sellar una invocación | `1:N` por lineage | Qué configuración autorizada lo permitió |
| Grupo/lote | Al crear el Job hijo (`delegate_job_group_repository_sqlite.go:33-65`) | Grupo -> Job `1:N` | Que el lote completara |
| Revisión de tarea | En cada escritura CAS aceptada (`board_store_sqlite.go:68-126`) | Tarea -> Revisiones `1:N` (histórico en Git/ledger) | Qué ejecución la consumió |
| Aprobación | Al decidir un checkpoint (`approval_store_sqlite.go:29-90`) | `1:1` por revisión de propuesta | Qué run inició; no tiene `job_id` ni `run_id` |
| ExecutionRun | **No existe** | - | - |

Ninguna entidad combina revisión de tarea, configuración resuelta,
autorización y Job, ni sobrevive a las tres. Un reintento de la misma
aprobación devuelve la fila guardada sin re-ejecutar (`ledger.go:39-66`), pero
no hay identidad de la ejecución que esa aprobación habilitó.

### 1.3 Qué se congela hoy y qué se vuelve a resolver

- El **Job** congela la solicitud efectiva (rol, provider, modelo, tarea,
  ticket, grupo, base, skills, revisión obligatoria, intentos, prioridad,
  capacidades, presupuesto y timeout) en un hash canónico
  (`internal/project/app/delegate_jobs/request_hash.go:18-95`), más la clave
  de idempotencia.
- El **lineage** congela `SQLitePlanSlug` y `PDDGatePolicy` (`lineage.go:74-82`),
  el presupuesto de corrección (`:66-72`), capacidades resueltas (`:96-98`),
  rama/base/worktree de revisión (`:111-114`), la conversación (`:48`) y las
  lentes (`:416-438`).
- **No se congela la revisión de tarea ni el hash del plan.** `resolveTicket`
  (`service.go:1122-1135`) llama a `resolvePlanTicket` (`:1162-1182`), que lee
  markdown o SQLite en ese momento y descarta `fromSQLite`; los candidatos
  incluyen plan/progress/review/archive/active (`:1236-1249`). Un ticket en
  `plan` o `progress` se acepta desde SQLite (`:1178-1180`), y desde markdown se
  acepta cualquier columna (`:1227-1236`), sin consultar `tasks.revision` ni
  `refinement_approvals`.
- La **revisión** vuelve a leer el plan al reanudar (`service.go:893-899`):
  puede revisar un plan más nuevo que el aprobado. `PlanRevision.OutputHash`
  congela la salida del planner dentro del lineage (`lineage.go:192-222`), no
  el plan de la tarea.

### 1.4 Dónde se autoriza hoy

- **Política de delegación:** decisión booleana de máquina/proyecto
  (`EffectiveDelegation`, `internal/governance/domain/delegation.go:59-82`;
  `DelegationAuthorizerFS`, `delegation_policy_store_fs.go:108-128`). Se
  comprueba en el servicio de delegación (`service.go:226,465,747,1559-1566`),
  en el worker por Job (`cmd/pandorx/worker_cmd.go:600-611`), en `pdd next`
  (`cmd/pandorx/pdd_items.go:51-63`) y en native fallback.
- **Guarda de rol:** A40.2 ya existe como comprobación compartida
  `run_flow.RequireParentOrchestrator`
  (`internal/orchestration/app/run_flow/delegated_context.go:12-26`), usada por
  la CLI y los adaptadores; la política de proyecto ya no autoriza sola
  (`delegation.go:69-82`; `docs/architecture/authorization-boundaries-a40.md:148-156`).
- **Decisión de checkpoint:** `refinement.Claim` sobre el ledger
  (`internal/orchestration/app/run_flow/approval.go:14-20`;
  `service.go:798`; `internal/pdd/app/refinement/ledger.go:39-66`).
- **Lease del Job:** el CAS de `claimed_by + lease_generation + expiración`
  autoriza las escrituras (`delegate_job_repository_sqlite.go:636-683`).
- **No hay autorización por ejecución:** nada liga una decisión de política a
  `(slug, representación, revisión, configuración)` ni registra quién autorizó
  un run concreto. La autorización es del tool, no del trabajo.

### 1.5 Qué idempotencia existe

- **Job:** `idempotency_key` + `request_hash` + índice único parcial
  (`schema_workspace.go:186`;
  `delegate_job_repository_sqlite.go:215-236,276-310`), conflicto tipado
  (`:1081-1090`) y dedupe sin clave por hash+ticket (`:1055-1079`).
- **Aprobación:** `UNIQUE(idempotency_key)` y
  `UNIQUE(lineage_id, proposal_kind, proposal_revision)` más hash canónico
  (`approval_store_sqlite.go:29-90`), `MarkApplied` CAS (`:139-169`) y
  proyección reconciliable (`projection.go:30-77`).
- **Attempt:** `UNIQUE(job_id, lease_generation)` y CAS de claim.
- **Lineage:** ninguna; `Save` es upsert ciego (`lineage_store_sqlite.go:37-125`).
- **Run:** ninguna. Dos `delegate` con claves distintas pueden encolar dos Jobs
  para la misma revisión aprobada.

## 2. Brechas

| ID | Brecha | Evidencia | Impacto | Dueño |
|---|---|---|---|---|
| G1 | No hay identidad de ejecución sobre Job/Attempt/Lineage | `schema_workspace.go:139-209`; no existe tabla ni campo `run_id` | No se puede responder "qué se autorizó" ni reconciliar una ejecución completa | A36.1/A36.2 |
| G2 | La revisión de tarea no se congela al autorizar | `service.go:1122-1182` descarta representación y revisión | Editar la tarea activa cambia lo que se ejecuta | A36.2 |
| G3 | El plan se relee al ejecutar y al revisar | `service.go:893-899,1162-1182` | TOCTOU: se revisa un plan distinto del aprobado | A36.2 |
| G4 | No hay registro de autorización ligado a la revisión | `delegation.go:59-82` es booleana; no hay fila por ejecución | No se distingue aceptación de autorización confirmada | A36.3 |
| G5 | La idempotencia termina en Job y aprobación, no en el run | `delegate_job_repository_sqlite.go:215-236`; `approval_store_sqlite.go:29-90` | Un reintento con otra clave duplica el trabajo | A36.3 |
| G6 | No hay recuperación entre "aprobación aplicada" y "trabajo iniciado" | `service.go:802-817`: si la aprobación ya está aplicada se devuelve el resultado guardado sin correr las lentes | La ejecución aprobada puede quedar huérfana | A36.3 |
| G7 | `lineages.Save` no tiene CAS | `lineage_store_sqlite.go:37-125` | Dos procesos pueden perder pasos (last payload wins) | A36.3 |
| G8 | Job/Attempt/Lineage se enlazan por punteros actuales | `delegate_job.go:131-135`; `delegate_attempt.go:27-43` | Reconstruir una ejecución exige recorrer varias tablas y adivinar | A36.2 |
| G9 | Los efectos externos indeterminados no tienen registro de ejecución | `worker_cmd.go:496-545,948` ya distingue indeterminado | El run podría prometer exactly-once que el worker no puede dar | A36.3 |
| G10 | Estado de tarea y aprobación no se exigen mutuamente | `pdd move` no consulta aprobaciones; `resolvePlanTicket` acepta plan/progress | Un run puede iniciar con una tarea nunca aprobada | A36.3 |

## 3. Disposición de las unidades candidatas

**A36.1 - Confirmada; resuelta por este PR documental.** Identidad y límites se
fijan en el ADR 0040: run propio, referencias opacas a Job, Attempt, Lineage y
Step, ninguna cardinalidad asumida sin evidencia. No necesita WU de código
aparte; WU1 materializa el contrato.

**A36.2 - Confirmada; dos WUs.** WU1 (entidad, esquema v19 y repositorio con
CAS/idempotencia) y WU2 (congelar `(slug, representación, revisión, status,
plan_hash)` y la configuración resuelta, con deriva tipada). Depende de A34.2, ya
implementada (ADR 0033). La referencia a Job es un campo del run, no una columna
nueva en `delegation_jobs`: la auditoría no justifica una cardinalidad fija.

**A36.3 - Confirmada y acotada por A40.2; tres WUs.** WU3 (autorizar e
iniciar: política compartida + aprobación aplicada a la revisión congelada +
run idempotente + enqueue del Job), WU4 (concurrencia, fallo y recuperación
desde estado durable) y WU5 (visibilidad, doctor y documentación). A40.2 ya está
en la base: A36.3 la consume, no la reimplementa.

**Descartado:**

- Un "run" por intento: el Attempt ya es la identidad por claim (A13) y no
  sobrevive a la recuperación.
- Un run por llamada al proveedor: el Step ya es esa unidad.
- Un segundo ledger de propuestas o aprobaciones: A35/ADR 0039 ya lo tienen.
- Un `run_id` obligatorio en `delegation_jobs`: asumiría una cardinalidad no
  probada y tocaría a todos los consumidores del Job.
- Prometer exactamente-una-vez externo: el worker ya distingue "no invocado" de
  "indeterminado" (`worker_cmd.go:496-545,948`); el run debe conservar esa
  semántica.

## 4. Lo que A36 no debe duplicar

- **A12 (#38) / A13 (#39):** la identidad por intento y `lease_generation` como
  fencing ya existen; el run los referencia, no los redefine
  (`pdd/progress/audit-job-attempt-lineage-a12.md:62-91`;
  `persist-job-attempt-identity-a13.md:56-88`).
- **A33.2 / ADR 0033:** revisión y CAS de tarea; el run lee y congela, no crea
  otro contador (`docs/decisions/0033-task-revision-and-authority.md:135-140`).
- **A35 / ADR 0039:** el ledger de aprobaciones y su proyección; A36.3 lo
  consume, no crea un segundo sistema.
- **A40.2:** la comprobación compartida en el borde
  (`docs/architecture/authorization-boundaries-a40.md:148-156`).
- **ADR 0034 §9:** el manifiesto referencia `execution_run_id`, `attempt_id`,
  `step_id`, `parent_step_id`, `lineage_id` y `task_revision_hash` como valores
  opacos; A36 no define la composición del prompt
  (`docs/decisions/0034-context-package-manifest.md:275-285`).
- **ADR 0035/0036/0038:** el árbol derivado, el journal como único mecanismo de
  eventos y el escritor único del estado del Job. El run observa; no escribe por
  fuera del writer.

## 5. Visibilidad y gobernanza (WU5)

La ejecución no se opera a ciegas ni se corrige sola:

- **Lectura.** `pandorx run show <run-id>` y `pandorx run list [--task <slug>]`
  leen `execution_runs` en texto o `--json` con una conexión de solo lectura:
  nunca migran la base del workspace ni inician trabajo. `pandorx task show`
  imprime el run más reciente de la tarea.
- **Doctor R7.** `pandorx pdd doctor` comprueba, también en solo lectura, que la
  aprobación aplicada tenga su run, que un run despachado nombre un Job
  existente, que la revisión congelada no contradiga la viva y que un run
  terminal no deje un Job vivo. Nunca es auto-corregible.
- **Manifiesto.** El manifiesto de ADR 0034 §9 referencia `execution_run_id`
  como valor opaco; ya viaja en el payload del lineage
  (`Lineage.ExecutionRunID`) y WU5 no acopla la composición del prompt.
- **Límite de efectos.** La CLI y el doctor muestran hechos confirmados
  (`state`, `generation`, referencias); un intento perdido aparece
  `indeterminate` y nada promete exactly-once externo (ADR 0040 D8).

## Fuentes

- `internal/shared/platform/sqlite/schema_workspace.go`; `internal/project/{domain,app/delegate_jobs,adapters/sqlite}`; `internal/orchestration/{domain,app/run_flow,app/delegate,adapters/{sqlite,cli,tui}}`; `internal/pdd/{domain,app/refinement,adapters/sqlite}`; `internal/governance/{domain,adapters/fs}`; `cmd/pandorx/{delegate_cmd.go,worker_cmd.go,pdd_items.go,setup_flow.go}`
- ADR 0033, 0034, 0035, 0036, 0038, 0039; `docs/architecture/{task-identity-a33.md,task-persistence-a34.md,versioned-refinement-a35.md,authorization-boundaries-a40.md}`; `pdd/progress/{audit-job-attempt-lineage-a12.md,persist-job-attempt-identity-a13.md}`
