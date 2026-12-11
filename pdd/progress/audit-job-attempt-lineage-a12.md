# Plan: [A12] Auditar modelo actual de job, intento y linaje

Status: progress

## 1. Descripción y alcance

Auditar en la base `develop` actualizada la persistencia/writers de `DelegateJob`, recuperación de lease, reanudaciones humanas y de revisión, y relación con `lineage`/`step`. Distinguir datos estables por Job de los valores sobrescritos o renovados. Proponer identidad durable por intento e invariantes para decisión humana antes de A13 o una migración. No implementar modelo ni cambiar esquema o comportamiento.

Base auditada: `9d1d8b30cd91c540e89f0cc347bbad58f18709f1` (A11, PR #104).

## 2. Dependencias previas

- A07 #33: matriz versionada en `pdd/review/characterize-job-transitions-a07.md`.
- A11 #37: evidencia multiproceso en `pdd/progress/evaluate-multiprocess-admission-a11.md`.
- JOB-07 sigue siendo `proposal` (memoria `job-07-p1-separar-job-de-attempt`); no es una decisión aprobada.

## 3. Specs numeradas

- **S1**: Inventariar campos persistidos de `DelegateJob` y sus writers/SQL para enqueue, claim/recovery, pausa, respuesta humana, revisión suspendida, complete y fail; identificar qué permanece estable y qué se sobrescribe/renueva. Citar código y tests versionados, sin incluir contenido de prompts, outputs, errores ni secretos.
- **S2**: Mapear cardinalidades observadas entre Job ID, `lease_generation`, `claimed_by`, `lineage_id`, `step_id`, steps/correcciones de Lineage y sesiones/reanudaciones; no afirmar cardinalidades que no prueben el código o tests.
- **S3**: Comparar opciones de identidad durable por intento, proponer invariantes/compatibilidad y preguntas a resolver antes de A13 #39 o una migración. Separar hechos de propuestas; no promover JOB-07 a decisión.

## 4. Contrato de entrada

`develop` tras PR #104; issue #38; evidencias integradas de A07 #33 y A11 #37; board SQLite con `plan_markdown` consultado mediante Pandorx.

## 5. Contrato de salida

Este PDD de progreso contiene el mapa verificable de persistencia/sobrescrituras, cardinalidades y límites observados, y opciones revisables de identidad por intento. Sin cambios de Go, SQLite, APIs, contratos, migraciones o tests.

## 6. Seguridad y resiliencia

Auditoría estática/read-only. No se abrió ni consultó una DB de runtime; solo se usaron los comandos Pandorx solicitados para el board y la memoria del proyecto. No se ejecutaron pruebas ni proveedores, y no se copiaron valores de prompts, outputs, errores o secretos.

## 7. Archivos afectados

- `pdd/progress/audit-job-attempt-lineage-a12.md` (único archivo modificado).

## 8. Evidencia

### S1 — Campos persistidos, writers y retención

El inventario corresponde al DDL `internal/shared/platform/sqlite/schema_workspace.go:139-172`, a `delegateJobColumns`/`scanDelegateJob` en `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:31-98` y a `domain.DelegateJob` en `internal/project/domain/delegate_job.go:29-134`. La tabla tiene 32 columnas persistidas. `Recovered`, `AuthorizePRReview` y `HasInputCheckpoint` no son columnas; `HasInputCheckpoint` se deriva de `question_details`. `Options` y `MultiSelect` se serializan dentro de `question_details`. La autorización PR del grupo se persiste en `delegation_job_groups`, no en `DelegateJob`.

| Campos de `delegation_jobs` | Creación / writer | Cambios durante el ciclo; estabilidad observada |
|---|---|---|
| `id`, `seq` | `Service.Enqueue` asigna secuencia (`internal/project/app/delegate_jobs/service.go:44-60`); `Enqueue` inserta y calcula `seq` con `COALESCE(NULLIF(?, 0), MAX(seq)+1)` (`delegate_job_repository_sqlite.go:224-240`). `id` es PK (`schema_workspace.go:139-142`). | No tienen `UPDATE` en los writers de ciclo: identidad/orden estables por fila. En repetición idempotente se devuelve la fila existente, no se crea otra (`delegate_job_repository_sqlite.go:179-211, 248-260`). |
| `role`, `provider`, `model`, `task`, `phase`, `ticket_id`, `group_id`, `base_branch`, `resume`, `skills`, `idempotency_key`, `request_hash`, `require_review_approval` | Valores efectivos escritos por el `INSERT` de `Enqueue` (`delegate_job_repository_sqlite.go:224-240`); hash generado si falta en `:170-178`. | Ningún writer de ciclo los actualiza. Estables por fila; `request_hash` sirve para reconciliar trabajos en cola, no es identidad única. `idempotency_key` tiene índice único parcial (`schema_workspace.go:175-177`). |
| `created_at`, `queued_at` | `Service.Enqueue` inicializa ambos (`service.go:44-60`); el `INSERT` escribe sus valores (`delegate_job_repository_sqlite.go:224-240`). | `created_at` no se renueva. `queued_at` se renueva al responder (`ResumeWithAnswer`, `:734-751`) o reanudar checkpoint hijo (`delegate_child_decisions.go:37-45`); claim/recovery no lo cambia. TTL usa `queued_at` y fallback legacy a `created_at` (`service.go:76-90`). |
| `state` | `Enqueue` usa `queued` por defecto (`delegate_job_repository_sqlite.go:164-168`, `:224-240`). | Claim y recovery fijan `running` (`:386-394`); `PauseNeedsInput`/`PauseAwaitingReview` fijan estados suspendidos (`:656-689`); reanudación humana/checkpoint fija `queued` (`:739-746`; `delegate_child_decisions.go:42-44`); resolución suspendida fija `done` o `awaiting_review_approval` (`:700-723`); `Complete`, `Fail`, `FailProvider`, expiración y skip fijan su estado terminal (`:424-480`, `:498-522`). A07 resume transiciones y eventos atómicos en `pdd/review/characterize-job-transitions-a07.md:53-67`. |
| `question`, `question_details`, `user_answer` | Insert inicial; `question_details` no está en la lista del INSERT y comienza NULL (`delegate_job_repository_sqlite.go:224-240`). | `PauseNeedsInput` reemplaza `question_details`/`question` y pone `user_answer=NULL` (`:643-665`). Respuesta humana guarda `user_answer` (`:739-746`; `delegate_child_decisions.go:42-44`). Claim/recovery y reanudación no limpian la pregunta ni la respuesta. `question_details` contiene opciones y `multi_select`; `scanDelegateJob` marca `HasInputCheckpoint` solo si ese valor es no-NULL (`:57-64`). |
| `lineage_id`, `step_id` | Insert inicial (normalmente NULL); Complete los escribe directamente (`delegate_job_repository_sqlite.go:224-240, 424-430`). | PauseNeedsInput, PauseAwaitingReview y ResolveSuspendedJob hacen `coalesce(nullif(?, ''), valor_actual)` (`:656-665`, `:679-689`, `:714-723`). `FailProvider` reemplaza `lineage_id`; `Fail` no lo escribe (`:446-467`). Reclaim/answer no los toca. Son punteros escalares actuales, no historial de todos los intentos. |
| `output` | Insert inicial (normalmente NULL). | Complete reemplaza el valor (`delegate_job_repository_sqlite.go:424-430`); PauseAwaitingReview y ResolveSuspendedJob lo actualizan solo si se entrega uno no vacío (`:679-689`, `:714-723`). PauseNeedsInput, claim, answer y Fail/FailProvider no lo escriben. No se limpia automáticamente al reanudar. |
| `error`, `result_code` | Insert no incluye `result_code`; queda NULL por defecto. | `Fail` actualiza `error`/`finished_at` (`delegate_job_repository_sqlite.go:439-455`); `FailProvider` además reemplaza `lineage_id` y `result_code` (`:458-471`). Expire/ExpireClaimed/Skip también escriben `error` (`:474-526`). Ningún claim, pausa, answer ni Complete limpia estos valores; no hay borrado automático del fallo anterior. |
| `finished_at` | Insert inicial (normalmente NULL). | Complete/Fail/FailProvider y writers de expire/skip guardan finalización (`delegate_job_repository_sqlite.go:421-430, 443-467, 474-522`). ResolveSuspendedJob pone la hora para `done` y NULL para `awaiting_review_approval` (`:700-723`). Claim, pausa y respuesta humana no lo limpian. |
| `claimed_by`, `lease_expires_at` | Insert inicial (normalmente NULL). | Cada Claim/recovery reemplaza owner/expiry (`delegate_job_repository_sqlite.go:386-394`); heartbeat renueva expiración (`:753-772`). Pausas, reanudación humana/checkpoint y resolución suspendida los ponen NULL (`:656-665, :679-689, :714-723, :739-746`; `delegate_child_decisions.go:42-44`). Complete/Fail/FailProvider/Skip/ExpireClaimed no los limpian: la protección terminal depende también de `state` y del predicado de lease. |
| `lease_generation` | No está en el INSERT; DDL default `0` (`schema_workspace.go:167`). | El CAS de cada Claim incrementa `lease_generation = lease_generation + 1`; no se reinicia al responder/reencolar (`delegate_job_repository_sqlite.go:376-394`). Es fencing token del claim, no evidencia suficiente de que el proveedor haya empezado. |
| `started_at`, `heartbeat_at` | INSERT admite valores iniciales, normalmente NULL (`delegate_job_repository_sqlite.go:224-240`). | Claim/recovery sobrescribe ambos con hora actual (`:386-394`); Heartbeat sobrescribe `heartbeat_at` (`:753-772`). Representan inicio/heartbeat del lease actual, no historial. |

`Complete`/`Fail` y las pausas transaccionales añaden evento al journal mediante `mutateWithEvent`; claim/enqueue añaden el evento en su transacción (`pdd/review/characterize-job-transitions-a07.md:55-67`, `delegate_job_repository_sqlite.go:214-275, 381-412`). El journal de `delegation_group_events` conserva `lease_generation` y `lineage_id`, no los campos mutables `step_id`, `output` o `error` (`schema_workspace.go:195-214`): no reconstruye por sí solo todos los datos previos por intento.

### S2 — Identidades, cardinalidades y límites

- **Job / claim:** `id` identifica una fila Job; idempotency puede devolver el mismo Job. Un Job puede ser reclamado de nuevo: `claimOnce` admite `queued` o `running` con lease vencido, CAS incrementa generación y reemplaza `claimed_by` (`delegate_job_repository_sqlite.go:343-412`). `Recovered` es solo un indicador en memoria (`:401-405`). A07 prueba reclaims/fencing; `TestDelegateJobReclaimsExpiredLease`, `TestTwoWorkersClaimTheSameJobOnce` y `TestLostLeaseCannotWrite` (`internal/project/adapters/sqlite/delegate_job_repository_sqlite_test.go:171-198`; `delegate_job_lease_test.go:43-109`). A11 `TestMultiprocessAdmissionAcrossProcesses` observó 8 claims únicos y máximo agregado 4 (local 2 por proceso); no midió intentos ni establece identidad global (`pdd/progress/evaluate-multiprocess-admission-a11.md:36-45`). Por tanto `lease_generation` identifica una generación de lease/fencing, `claimed_by` un owner actual; ninguno es por sí solo un ID durable de ejecución.
- **Job / lineage:** una fila Job contiene como máximo un valor actual para cada `lineage_id` y `step_id`, sin FK ni historial en DDL (`schema_workspace.go:139-172`). La ruta worker pasa `ReviewJobID=job.ID`; para un input checkpoint estructurado ya respondido carga `job.LineageID` y reusa ese lineage (`cmd/pandorx/worker_cmd.go:311-340`). Una ejecución fresca sin `ResumeLineage`/`ResumeLineageID` crea un `NewLineageID()` (`internal/orchestration/app/run_flow/run_delegated.go:323-398`), que no deriva del Job ID; los resumes de input/review cargan el lineage existente. La cardinalidad histórica Job→Lineage no está restringida ni cuantificada por un test; no se afirma un máximo observado.
- **Reanudación de revisión / input:** `RunDelegated` carga el lineage solicitado por ID y selecciona la sesión del último step de worker/correction compatible (`run_delegated.go:221-239, 924-940`). Para input, el worker valida que el lineage guardado corresponda al mismo `ReviewJobID` y a estado `needs_input` (`worker_cmd.go:321-340`; `run_delegated.go:362-381`). `TestWorkerAsksAndContinuesInSameLineage` y `TestRunDelegatedResumeContinuesLatestWorkerSessionInSameLineage` prueban la ruta y la reutilización del último `ProviderSessionID` (`run_delegated_test.go:304-324`; `run_delegated_resume_test.go:12-79`). Límite: `HasInputCheckpoint` se deriva de `question_details`; filas legacy sin ese dato no activan la rama de reuso (`delegate_job_repository_sqlite.go:57-64`, `input_question.go:22-41`, `worker_cmd.go:321-340`).
- **Lineage / steps / correcciones:** cada lineage contiene una secuencia de cero o más `StepRecord`; `AppendStep` valida `LineageID`, padre y secuencia consecutiva (`internal/orchestration/domain/lineage.go:313-359`). SQLite da PK a `step_records.step_id` y FK desde su `lineage_id` a `lineages.id` (`schema_workspace.go:8-34`); `LineageStoreSQLite.Save` conserva el snapshot y rows relacionales (`internal/orchestration/adapters/sqlite/lineage_store_sqlite.go:36-121`). `StepRecord` es una invocación sellada e incluye `ProviderSessionID` (`internal/orchestration/domain/receipt.go:82-120`); `BuildStepRecord` copia la sesión recibida (`internal/orchestration/app/run_flow/step_record.go:17-55`). `CorrectionAttempts` es contador dentro del lineage, incrementado al anexar `StepKindCorrection`, no identidad de intento/lease (`lineage.go:561-567`); pruebas de presupuesto existentes: `TestTheProbeTheBudgetOfTheEngineIsCountedInChangedLines` y `...NotCountedInRounds` (`correction_budget_unit_probe_test.go:147-179`).
- **Job.step_id / sesiones:** el resultado de delegación persiste `WorkStepID` como `DelegateOutput.StepID` (`internal/orchestration/app/delegate/service.go:609-628`), mientras lineage puede contener múltiples steps. El Job no tiene columna de sesión; `ProviderSessionID` vive en steps del lineage y en un resume se elige la sesión del último worker/correction, validando provider/model (`run_delegated.go:924-940`). `StepRecord.Identity` es sello hash del step (`receipt.go:123-178`), no un ID de Job o Attempt.
- **Checkpoint hijo:** decisión aparte de la ejecución: `delegation_child_decisions` enlaza `parent_job_id`/`parent_step_id`, y `ResumeInputCheckpoint` valida Job, step, question y estado antes de reencolar (`delegate_child_decisions.go:13-54`; `schema_workspace.go:180-187`). A07 incluye pruebas de propuesta vigente/obsoleta; no equivale a una corrección de lineage ni a un attempt ID.

### S3 — Propuesta, invariantes y decisiones pendientes

**Hechos:** JOB-07 está clasificado como propuesta, no como decisión. El Job conserva un estado y campos actuales; claim renueva fencing/owner/tiempos, y los writers de terminación/pause pueden sobrescribir algunos datos mientras otros quedan retenidos. Lineage ya conserva la secuencia de steps, correcciones y sesiones; una reanudación puede seguir en el mismo lineage. A07 y A11 no aprueban un modelo Job/Attempt ni una migración.

**Opciones para decidir (ninguna aprobada en A12):**

1. **Sin entidad Attempt:** mantener Job como única identidad y tratar campos superiores como snapshot actual. Cambio menor y compatible; no retiene ejecuciones fallidas o recuperadas anteriores.
2. **Claim identificado por `(job_id, lease_generation)`:** conserva correlación con fencing y puede enlazarse a eventos existentes. No distingue una claim que nunca empieza ejecución y confunde seguridad del lease con semántica de attempt; tampoco restaura payloads previos.
3. **Attempt durable separado (candidata para discusión):** ID opaco e inmutable, fila(s) relacionadas con Job y lineage/step, y `lease_generation` separado como token de fencing. Permite conservar historia sin redefinir el Job; hay que acordar si nace al claim exitoso o al comenzar `executeJob`, y cómo modelar recuperaciones y resumes.

**Invariantes mínimas propuestas:** Job ID estable para una solicitud/idempotency; relación Job→0..N Attempts y Attempt→1 Job; ID de intento inmutable y no derivado de `claimed_by`; generación de lease monotónica e independiente del ID de intento; claims antiguas no pueden escribir sobre el estado actual (fencing A07); los datos históricos de intentos son append-only o versionados y no se deducen de los campos snapshot; los resumes humanos/de review declaran si continúan un intento lógico o inician uno nuevo sin perder la relación al lineage; mantener `lineage_id`/`step_id` y APIs actuales como compatibilidad de lectura hasta acordar migración.

**Preguntas antes de A13 #39 o migración:**

- ¿“Attempt” significa claim aceptado, invocación de `executeJob`, ejecución de provider o ciclo de corrección? ¿Un claim recuperado crea attempt nuevo aunque el worker previo no llegara al proveedor?
- ¿Una respuesta humana/review continúa el mismo attempt o abre otro enlazado al mismo lineage? ¿Cómo se cuentan errores de proveedor/failover?
- ¿Job conserva snapshot actual y Attempt guarda resultados históricos? ¿Qué política de retención/redacción se aplica a `task`, `question`, `user_answer`, `output` y `error`?
- ¿Qué compatibilidad CLI/API requieren `lineage_id`, `step_id`, `result_code` y estado actuales? ¿Cómo representar filas legacy y eventos sin historial completo, sin inventar intentos previos?
- ¿El backfill será solo “legacy sin attempt atribuible”, o se permite derivar claims de eventos? El journal no contiene suficiente detalle para reconstruir step/output/error por ejecución.

No se diseñó SQL/migración ni se eligió una opción. Estos puntos quedan para aprobación humana en A13.

### Verificación

Cada fila registra una sola etiqueta de estado: `passed`, `failed`, `not_run` o `inconclusive`. Los tests existentes se citaron como evidencia versionada; no se ejecutaron porque la auditoría es estática y no requiere validación dinámica.

| Spec IDs | Check | Requerido | Comando exacto / CI job | Exit code / resultado | Salida observada | Enlace de salida | Estado |
|---|---|---:|---|---|---|---|---|
| S1-S3 | Recuperar requisitos del board | Sí | `pandorx task show 'audit-job-attempt-lineage-a12' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` | 0 | Devolvió task y `plan_markdown`; el estado observado es `progress` y el plan incluye la ruta exacta `pdd/progress/audit-job-attempt-lineage-a12.md`. | Sin enlace persistente; salida de CLI. | passed |
| S1-S3 | Consultar memoria/propuesta JOB-07 | Sí | `pandorx memory search 'A12 job attempt lineage audit PDD progress verification evidence diff-check' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory` | 0 | 5 coincidencias; JOB-07 aparece como `proposal`, no decisión. | Sin enlace persistente; salida de CLI. | passed |
| S1-S2 | Outline estático de repositorio, dominio y flujo delegado | Sí | `pandorx code outline internal/project/adapters/sqlite/delegate_job_repository_sqlite.go --max-bytes 14000 --max-results 100 --workspace . && pandorx code outline internal/project/domain/delegate_job.go --max-bytes 8000 --max-results 100 --workspace . && pandorx code outline internal/orchestration/app/run_flow/run_delegated.go --max-bytes 22000 --max-results 100 --workspace .` | 0 | Tres outlines sin errores ni truncamiento; listaron 29, 12 y 23 símbolos respectivamente. | Sin enlace persistente; salida de CLI. | passed |
| S1-S3 | Base de auditoría coincide con `develop` | Sí | `git rev-parse HEAD && git rev-parse develop` | 0 | Ambos resolvieron a `9d1d8b30cd91c540e89f0cc347bbad58f18709f1`. | Sin enlace persistente; salida de terminal. | passed |
| S1-S3 | Ejecutar tests existentes citados | No; auditoría estática sin cambio de código/tests | `go test ./internal/project/adapters/sqlite ./cmd/pandorx ./internal/orchestration/app/run_flow` | No ejecutado | No se ejecutaron tests; solo se citaron tests ya versionados como evidencia. | No disponible. | not_run |
| S1-S3 | Diff-check de whitespace del documento | Sí | `output=$(git diff --no-index --check /dev/null pdd/progress/audit-job-attempt-lineage-a12.md 2>&1); rc=$?; if [ "$rc" -eq 1 ] && [ -z "$output" ]; then printf 'no whitespace diagnostics\n'; else printf '%s\n' "$output"; test "$rc" -eq 0; fi` | 0 | `no whitespace diagnostics` | Sin enlace persistente; salida de terminal. | passed |
| S1-S3 | Tamaño del diff total contra `develop` (≤600 líneas) | Sí | `awk '{a+=$1; d+=$2; n++} END {total=a+d; printf "files=%d added=%d deleted=%d total=%d limit=600\n", n, a, d, total; if (total > 600) exit 1}' < <(git diff --numstat develop --; git diff --no-index --numstat /dev/null pdd/progress/audit-job-attempt-lineage-a12.md || test $? -eq 1)` | 0 | `files=1 added=112 deleted=0 total=112 limit=600` | Sin enlace persistente; salida de terminal. | passed |
| S1-S3 | Alcance del worktree | Sí | `git status --short --branch` | 0 | Rama `feat/audit-job-attempt-lineage-a12`; único cambio `?? pdd/progress/audit-job-attempt-lineage-a12.md`. | Sin enlace persistente; salida de terminal. | passed |
| S1-S3 | CI | No; no se solicitó ni inició CI | Ninguno; no se inició job | No ejecutado | No hay job ni logs. | No disponible. | not_run |
| S1-S3 | Reviewer automático | No; prohibido por instrucción | Ninguno; no se inició reviewer | No ejecutado | Sin reviewer automático. | No disponible. | not_run |

## 9. Revisión y memoria

Revisión manual del Orquestador: no se encontraron hallazgos que bloqueen la revisión del PDD. No se ejecutaron pruebas, por ser una auditoría estática, ni reviewer automático. Se abrió el PR #105 para revisión humana; la issue #38 permanece abierta hasta aceptar la evidencia. La consulta del board devolvió `status=progress`; no se registró memoria nueva ni se tomó decisión de arquitectura.
