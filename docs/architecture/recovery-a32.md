# Auditoría A32.1: inventario de recuperación tras caída y reinicio

Issue: [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66) (A32)
Base: `origin/develop` `57c4f32`
Dependencias: A01 (#27), A12 (#38), A13 (#39), A31 (arranque y drenaje), A38 (checkpoints humanos), A45 (sesiones).

Este documento actualiza la auditoría previa `docs/architecture/recovery-reconciliation-a32.md`
(base `25cd687`): el hueco G1 que allí se propuso como A32.2 ya está cerrado por
`internal/jobs/delegate_job_restart_recovery_test.go`, y aquí se contrasta el estado
actual del código con las rutas de checkpoint, worktree y arranque del broker/worker.
No se edita código de producción.

## 1. Alcance y método

Solo lectura: se inspeccionan `internal/jobs`, `internal/pdd`, `internal/ipc`,
`internal/worktree`, `internal/runner`, `internal/delegation`, `internal/cli` y las
pruebas que demuestran cada afirmación. No se ejecutó ningún worker ni proveedor
contra datos reales. Cada fila de la tabla cita el código que la sostiene; lo que no
está probado se declara como límite en la sección 8.

"No reinicio" significa reapertura de la base SQLite desde un proceso nuevo (lo que
hacen las pruebas con `sqlite.Open` sobre el mismo archivo) o la vuelta del worker
tras morir. La caída de la máquina es un límite distinto y se trata en la sección 2.

## 2. Modelo de durabilidad

- La base de workspace abre en WAL con `busy_timeout(5000)`, `foreign_keys(ON)` y
  `synchronous(NORMAL)` (`internal/sqlite/engine.go:286-289`). Un proceso que cae
  conserva toda transacción confirmada; una pérdida de energía puede perder las
  últimas confirmaciones porque NORMAL no hace fsync en cada commit.
- El estado del Job vive en SQLite (`delegation_jobs`), su historial de ejecución en
  `delegation_attempts` y el journal en `delegation_group_events`
  (`internal/jobs/delegate_job.go:40-202`).
- Los worktrees y los directorios temporales viven en disco, fuera de la base: su
  referencia durable es el nombre del Job y, cuando hay checkpoint, las columnas
  `InputBranch`/`InputBaseSHA`/`ReviewWorktree` del lineage (`internal/runner/ports.go:113-115`).
- El estado en memoria del proceso (llamada al proveedor en curso, suscripciones IPC,
  temporizadores de heartbeat) no sobrevive. La recuperación se apoya solo en lo
  durable.

## 3. Inventario por camino

### 3.1 Leases de jobs (`internal/jobs`)

| Pieza | Comportamiento | Evidencia |
|---|---|---|
| Claim | CAS `UPDATE ... WHERE state='queued' AND lease_generation=? AND (lease_expires_at IS NULL OR lease_expires_at < ?)`; incrementa la generación, fija dueño y vencimiento, e inserta el attempt en la misma transacción | `delegate_job_repository_sqlite.go:647-689,702-736` |
| Selección | Solo selecciona `state='queued'` con `next_attempt_at` vencido y sin lease viva; nunca toma un `running` | `delegate_job_repository_sqlite.go:573-611` |
| Housekeeping antes de cada claim | `reconcileCancellingJobs` y `finalizeExpiredLeases` | `delegate_job_repository_sqlite.go:419-424,702-710`; `internal/jobs/pipeline.go:31-37` |
| Expiración | Un `running` con lease vencida pasa a `failed`/`lease_expired_indeterminate`, se limpian dueño y lease, el attempt pasa a `lease_lost` y se anexa un único evento | `delegate_job_repository_sqlite.go:945-1002` |
| Reclaim | No existe: el lease vencido se finaliza, no se re-entrega; la generación no avanza y no se crea otro attempt | `delegate_job_repository_sqlite_test.go:169`; `delegate_job_lease_test.go:227-263` |
| Heartbeat | Renueva solo con dueño, generación, attempt y lease vigente; si no, `ErrLeaseLost` o `ErrCancellationRequested` | `delegate_job_repository_sqlite.go:1344-1377` |
| Verificación sin renovar | Comprueba propiedad y vigencia antes del checkpoint de Git | `delegate_job_repository_sqlite.go:1694-1708`; `internal/cli/worker_cmd.go:845-848` |
| Heartbeat del worker | Cada `TTL/3`, con reintentos solo por contención SQLite; al fallar cancela la ejecución | `internal/cli/worker_cmd.go:452-455,1109-1196` |
| Serialización de escrituras | Un writer por proceso ordena heartbeat y terminal: cancelación humana > timeout > lease perdido > resultado normal; el CAS SQL sigue decidiendo | `internal/jobs/writer.go:26-42,180-231` |
| Política de reintento | Solo reintenta causas tipadas "antes de efecto"; indeterminadas, permanentes y desconocidas no se reintentan | `delegate_recovery_policy.go:62-123` |

Observación: `DelegateJob.Recovered` se documenta como "Claim recuperó un Job running con lease vencida" (`delegate_job.go:43-44`), pero el claim solo selecciona `queued` y siempre fija `Recovered=false`
(`delegate_job_repository_sqlite.go:668`). El flag y el chequeo `!job.Recovered` del TTL de cola
(`service.go:116`) son hoy código muerto; ver R7.

### 3.2 Checkpoints y aprobaciones durables (`internal/jobs`, `internal/pdd`, `internal/ipc`)

| Checkpoint | Estado durable | Reanudación | Evidencia |
|---|---|---|---|
| `needs_input` | Job pausado con pregunta tipada, `checkpoint_id`, attempt `paused`; sin dueño ni lease | La respuesta humana aplica un CAS sobre estado, step, pregunta, detalles y checkpoint; luego vuelve a `queued` | `delegate_job_repository_sqlite.go:1209-1260`; `delegate_checkpoint_answer.go:22-52` |
| Respuesta idempotente | `answer_command_id`, `answered_by`, `answered_at` y evento con digest (nunca el texto) | Reintento del mismo comando devuelve `ErrAlreadyAnswered` sin mutar; comando distinto o pausa reemplazada devuelve `ErrCheckpointObsolete`/`ErrAnswerCommandConflict` | `delegate_checkpoint_answer.go:56-71`; `checkpoint_answer.go:58-97` |
| `awaiting_review_approval` | Job pausado con output y lineage, sin lease | La decisión pasa por el ledger de aprobaciones y `ResolveSuspendedJob` | `delegate_job_repository_sqlite.go:1264-1285,1291-1323` |
| Ledger PDD | Fila con id derivado de la clave de idempotencia, `request_hash`, estado `pending`/`applied` y revisión de tarea | `Claim` deduplica; una aprobación pendiente tiene lease de 10 min; si el checkpoint ya decidió, se reconcilia la proyección | `internal/pdd/approval_store_sqlite.go:29-88,138-168`; `internal/pdd/ledger.go:28-62` |
| Proyección | La decisión se aplica a la tarea y se marca `applied`; si el proceso muere entre ambas, el reintento reconcilia | | `internal/delegation/delegate_service.go:845-884`; `internal/delegation/projection.go:13-25` |
| IPC | La sesión de suscripción es en memoria; la respuesta se aplica por la misma ruta del CLI | El broker no guarda suscripciones: el cliente reconecta con `after_cursor` y los eventos se releen de la base | `internal/ipc/stdio_server.go:53-68,218-237`; `internal/ipc/answer.go:24-41`; `internal/ipc/studio_review.go:24-104` |

El checkpoint de respuesta sobrevive a reabrir la base (`TestAnswerInputCheckpointSurvivesReopen`,
`delegate_checkpoint_answer_test.go:145`), y dos comandos concurrentes tienen un solo ganador
(`:231`). La reanudación completa del Job tras responder está probada en
`TestWorkerResumesPartialEditsAfterRestart` (`internal/cli/worker_worktree_test.go:1103`).

### 3.3 Worktrees (`internal/worktree`, `internal/runner`)

| Momento | Comportamiento | Evidencia |
|---|---|---|
| Creación | Worktree aislado por Job sobre una rama nueva desde `HEAD` o `origin/<base>`; si la rama existe y no hay `--resume`, se usa un sufijo nuevo; un directorio transitorio previo se fuerza y uno de ticket sin `--resume` es error | `internal/worktree/worktree.go:122-233` |
| Reapertura | `ReopenInput` exige que el path siga registrado para la rama del checkpoint | `internal/worktree/worktree.go:284-301`; `internal/cli/worker_cmd.go:681-701` |
| Checkpoint de Git | Antes de la revisión se confirma el trabajo en la rama; se verifica el lease antes | `internal/cli/worker_cmd.go:835-866`; `internal/worktree/worktree.go:515-544` |
| Cierre | `HandlePostJob` decide entre limpiar y preservar según estrategia y error; preservar escribe patch y nombre de rama | `internal/worktree/worktree.go:362-508`; `internal/worktree/worktree_retention.go:8-38` |
| Huérfanos | `CollectOrphanWorktrees` solo borra un worktree cuyo `.git` apunta a un gitdir inexistente (repositorio origen desaparecido); nunca toca uno de un repositorio vivo | `internal/worktree/worktree_gc.go:19-50` |
| Barrido al arrancar | Worker: temp dirs de más de 24 h y worktrees huérfanos; manual: `pandorx worktree gc [--dry-run]` | `internal/cli/worker_cmd.go:152-161`; `internal/cli/worker_tmpdir.go:16-42`; `internal/cli/worktree_cmd.go:13-47` |

Un crash a mitad de Job deja el directorio y la rama: no hay barrido automático de worktrees de jobs terminados cuyo repositorio sigue vivo. Es retención deliberada (R5).

### 3.4 Arranque de broker y worker

- **Broker** (`pandorx job broker`): no tiene estado durable. Al escuchar, elimina el socket Unix de un broker caído solo si comprueba que es un socket del mismo UID y que ya no acepta conexiones
  (`internal/ipc/unix_endpoint.go:78-130`). Cada conexión atiende una sesión en memoria con su cursor
  (`internal/ipc/stdio_server.go:53-68`); tras reiniciar, el cliente debe reconectar y re-suscribirse con
  `after_cursor`. No reconcilia jobs.
- **Worker** (`pandorx worker`): al arrancar barre temporales y worktrees huérfanos
  (`internal/cli/worker_cmd.go:152-161`) y luego entra al bucle de claim. No hay una pasada global de
  reconciliación: la expiración de leases y la reparación de cancelaciones ocurren dentro de cada
  claim (`internal/jobs/pipeline.go:31-37`). Por eso un sistema sin worker (solo broker, o nadie)
  no finaliza un lease vencido hasta el siguiente claim.
- **Arranque del runner en segundo plano**: `EnsureRunner` lanza un worker detached `--once` al
  encolar o responder (`internal/delegation/worker_spawner.go:53-115`; `internal/cli/job_answer.go:36-41`).
  Si el spawn falla, el Job queda `queued` y lo recoge el próximo worker.
- **ExecutionRun**: se reconcilia al confirmar el attempt y al terminar (también tras retry o fallo),
  proyectando el estado del Job y del attempt (`internal/cli/worker_cmd.go:427-441,463-465`;
  `internal/jobs/execution_run_lifecycle.go:61-139`).

## 4. Tabla de estados tras caída y reinicio

Leyenda: **D** = queda durable; **P** = se pierde; **I** = queda indeterminado y requiere decisión humana.

| Escenario | Qué queda durable | Qué se pierde | Resultado al reiniciar | Indeterminación | Evidencia |
|---|---|---|---|---|---|
| Job `queued` | Fila, request, prioridad, `queued_at` | Nada | El próximo claim lo ejecuta; si supera el TTL de cola, se expira | No | `delegate_job_repository_sqlite.go:573-611`; `service.go:98-125` |
| `running` con lease vigente y proceso muerto | Fila `running`, dueño, vencimiento, attempt | Proceso, provider en curso, temporizadores | Nadie lo toma hasta vencer el lease (TTL por defecto 30 min); luego se finaliza | Ventana sin progreso; efecto remoto posible | `delegate_job_repository_sqlite.go:647-661`; `worker_cmd.go:162-164` |
| `running` con lease vencida | Fila, generación, attempt | Proceso | El siguiente claim lo pasa a `failed`/`lease_expired_indeterminate`, attempt `lease_lost`, evento único; sin retry | Sí: el proveedor pudo ejecutar | `delegate_job_repository_sqlite.go:945-1002`; `delegate_job_restart_recovery_test.go:18-90` |
| `running`, heartbeat pierde lease (proceso vivo) | Fila y evidencia | Resultado en vuelo | El worker cancela la ejecución; no publica terminal si perdió el lease | Sí si el proveedor ya fue invocado | `worker_cmd.go:418-455`; `writer.go:180-231`; `worker_lease_integration_test.go:139` |
| `running` con timeout de ejecución | Deadline del attempt | Trabajo en curso | `FailExecutionTimeout` conserva el CAS; cede ante cancelación; el attempt cierra | Sí si el proveedor fue invocado | `delegate_job_repository_sqlite.go:879-904`; `delegate_job_execution_timeout_sqlite_test.go:19-96` |
| `cancelling` | Fila `cancelling`, attempt, motivo saneado | Proceso que debía confirmar | El próximo claim repara solo con evidencia de attempt `cancelled`; `--force-indeterminate` cierra como failed | Sí con fuerza: nunca se reporta cancelado | `delegate_job_repository_sqlite.go:1541-1691`; `delegate_job_cancellation_recovery_test.go:55-114` |
| `needs_input` | Pregunta, opciones, checkpoint, attempt pausado | Slot del worker | Un humano responde por CLI/broker/tool; la respuesta es idempotente y vuelve a `queued` | No | `delegate_job_repository_sqlite.go:1209-1260`; `delegate_checkpoint_answer.go:22-71` |
| Respuesta aplicada, worker no arrancó | `user_answer`, `queued_at`, `answer_command_id` | Nada del answer | Queda `queued`; `job answer` intenta lanzar worker y, si falla, otro worker lo recoge | Riesgo de TTL de cola (R3) | `job_answer.go:36-41`; `service.go:108-121` |
| `awaiting_review_approval` | Output, lineage, pausa sin lease | Slot | La decisión humana usa el ledger; un reintento reconcilia si se cayó entre ledger y proyección | No | `delegate_job_repository_sqlite.go:1264-1323`; `pdd/ledger.go:28-62` |
| Aprobación PDD `pending` de un proceso muerto | Fila del ledger con lease lógico de 10 min | Dueño en memoria | Tras el lease, un reintento explícito toma el trabajo; si el checkpoint ya decidió, reconcilia | No | `pdd/ledger.go:28-62`; `pdd/approval_store_sqlite.go:29-88` |
| `done`/`failed`/`cancelled`/`expired`/`skipped` | Fila terminal y eventos | Nada | Ninguna escritura tardía la cambia: un lease viejo recibe `ErrLeaseLost` | No | `delegate_job_lease_test.go:448-473`; `delegate_job_transition.go:29-67` |
| Retry programado (`next_attempt_at`) | Fila `queued`, contador de retry, presupuesto | Nada | Espera hasta `next_attempt_at`; el claim respeta la fecha | No | `delegate_job_retry_test.go:13-67` |
| Worktree transitorio a mitad de Job | Directorio y rama en disco | Referencia en memoria | El reintento del mismo Job id lo fuerza y recrea; si el worker muere, queda hasta el GC o la próxima creación | Trabajo parcial preservado | `worktree.go:196-216`; `worker_cmd.go:728-770` |
| Worktree de ticket | Directorio y rama durables | Nada | Se conserva tras el Job; sin `--resume` un directorio existente es error | No | `worktree.go:165-176,196-216,235-271` |
| Temp dir del Job | Directorio bajo el storage root | Nada | Barrido a las 24 h en el arranque del worker | No | `worker_tmpdir.go:16-42`; `worker_cmd.go:152-156` |
| Suscripción IPC | Eventos en la base | Suscripción y cursor en memoria | El cliente reconecta con `after_cursor`; el broker no recuerda nada | No | `stdio_server.go:218-237` |
| ExecutionRun | Fila del run ligada al Job | Estado en memoria | Se reconcilia al iniciar y al cerrar el attempt; un Job desaparecido queda `indeterminate` | Sí si el Job desapareció | `execution_run_lifecycle.go:61-139` |
| Reserva native fallback | Fila `reserved`/`indeterminate` | Nada | Solo se reconcilia a mano con evidencia (`pandorx native-fallback reconcile`) | Sí: no se libera sola | `internal/delegation/native_fallback.go:58-88` |

## 5. Riesgos de efectos indeterminados

- **R1 - Efecto remoto incierto tras el vencimiento del lease (aceptado).** Un Job cuyo proveedor pudo ejecutar se cierra como `failed`/`lease_expired_indeterminate`; ningún camino lo reintenta automáticamente porque el efecto pudo haberse aplicado (`delegate_recovery_policy.go:86-123`). Es correcto y está probado; la decisión de reintentar es humana y explícita.
- **R2 - Doble propietario (mitigado).** El CAS con `lease_generation` y el `EXISTS` sobre el attempt impiden que un worker viejo escriba tras un reclaim (`delegate_job_repository_sqlite.go:647-661,1344-1377`). Dos claims concurrentes producen un solo ganador y un solo attempt (`delegate_job_lease_test.go:174-225`). Lo que no se puede impedir es que un proceso aislado de la base siga ejecutando al proveedor: no podrá escribir, pero el efecto externo puede ocurrir. Eso es R1, no doble escritura.
- **R3 - Respuesta humana consumible por el TTL de cola (abierto, requiere decisión).** Tras responder, el Job vuelve a `queued` con `queued_at` fresco, pero el TTL por defecto es 30 min (`service.go:10-11`). Si ningún worker lo reclama a tiempo (autostart deshabilitado, spawn fallido, saturación), el siguiente claim lo expira y pierde la respuesta como trabajo pendiente. `TestResumedJobGetsFreshQueueTTL` solo prueba la ventana fresca, no una exención (`delegate_job_lifecycle_test.go:59-95`). Se propone A32.3.
- **R4 - Aprobación reclamada y proceso muerto (mitigado).** La aprobación pendiente bloquea 10 min; después un reintento explícito la toma, y si el checkpoint ya decidió solo reconcilia la proyección (`pdd/ledger.go:28-62`; `delegate_service.go:845-884`). No hay doble decisión: el `request_hash` y el id derivado de la clave lo impiden (`approval_store_sqlite.go:65-82`).
- **R5 - Worktrees preservados acumulan disco (abierto, operativo).** El GC solo borra huérfanos cuyo repositorio desapareció (`worktree_gc.go:19-50`); un worktree preservado de un Job terminal con repositorio vivo queda para siempre. La retención `cleanup` solo aplica a cancelados (`worktree_retention.go:8-38`). Se propone A32.4.
- **R6 - Reconciliación perezosa (aceptado).** Sin worker no se finaliza un lease vencido ni se repara una cancelación: ocurre en el siguiente claim (`pipeline.go:31-37`). Mientras tanto el estado se muestra con heartbeat no vivo (`delegation/task_status_job_test.go:13-49`). Es una ventana de observación, no de corrección.
- **R7 - `Recovered` es un flag muerto (deuda menor).** El comentario de `Claim` dice que toma un `running` con lease vencida (`delegate_job_repository_sqlite.go:353-354`) y el campo `Recovered` sugiere esa recuperación (`delegate_job.go:43-44`), pero la selección solo lee `queued`, el lease vencido se finaliza antes y el claim fija `Recovered=false` (`:573-611,668,702-710`). Por eso el chequeo `!job.Recovered` del TTL es siempre verdadero (`service.go:116`). Conviene eliminar el flag y corregir el comentario o documentar su retiro; no justifica una unidad propia.
- **R8 - Suscripciones del broker se pierden (aceptado).** No hay estado durable de suscripción; el cliente reconecta con cursor y los eventos están en la base (`stdio_server.go:218-237`). No se pierde evidencia, solo la conexión.
- **R9 - Corte de energía (límite, no bug).** `synchronous(NORMAL)` puede perder las últimas transacciones confirmadas; la recuperación posterior es la de SQLite/WAL (`engine.go:286-289`). La auditoría no cubre corrupción de disco.

## 6. Evidencia de pruebas existentes

| Comportamiento | Prueba |
|---|---|
| Un lease vencido no se reclama y queda terminal indeterminado | `TestExpiredLeaseIsTerminalAndAttemptIsNotReclaimed` (`delegate_job_lease_test.go:227`) |
| El reinicio real (cerrar y reabrir la base) reconcilia una sola vez | `TestExpiredLeaseIsReconciledOnceAfterRestart` (`delegate_job_restart_recovery_test.go:18`) |
| Dos workers concurrentes: un solo ganador y un solo attempt | `TestTwoWorkersClaimTheSameJobOnce` (`delegate_job_lease_test.go:174`) |
| Un lease viejo no puede escribir ni renovar | `TestLostLeaseCannotWrite` (`delegate_job_lease_test.go:340`) |
| Verificar no renueva el lease | `TestVerifyLeaseChecksOwnershipWithoutRenewing` (`delegate_job_lease_test.go:392`) |
| Un Job terminal no se reescribe | `TestTerminalJobIsNotRewritten` (`delegate_job_lease_test.go:448`) |
| Un lease vencido no se reencola ni lo expira el TTL de cola | `TestExpiredLeaseIsNotRequeuedOrExpiredByQueueTTL` (`delegate_job_lifecycle_test.go:13`) |
| El claim no toma un lease vencido | `TestDelegateJobDoesNotReclaimExpiredLease` (`delegate_job_repository_sqlite_test.go:169`) |
| La respuesta sobrevive a reabrir la base | `TestAnswerInputCheckpointSurvivesReopen` (`delegate_checkpoint_answer_test.go:145`) |
| Dos comandos de respuesta concurrentes: uno gana | `TestAnswerInputCheckpointConcurrentCommandsHaveOneWinner` (`:231`) |
| Reintento del mismo comando no muta dos veces | `TestAnswerInputCheckpointReplaysAppliedCommand` (`:184`) |
| Una pausa reemplazada rechaza el comando viejo | `TestAnswerInputCheckpointRejectsOldCommandAfterNewPause` (`:214`) |
| Resolver una revisión suspendida respeta transiciones y carrera | `TestResolveSuspendedJobAppliesAllowedTransitions` (`delegate_job_transition_sqlite_test.go:12`), `...RejectsOtherStates...` (`:49`), `...RaceHasOneWinner` (`:103`) |
| El ledger de aprobación reconcilia una aprobación pendiente | `TestApprovalPendingLeaseAndReconcile` (`approval_store_sqlite_test.go:84`) |
| Una transición interrumpida no deja estado a medias | `TestJobTransitionCrashRecovery` (`delegate_job_events_test.go:373`) |
| La cascada de cancelación se repara al repetir | `TestCascadeCancellationTargetFirstCoversTreeAndRecoversOnRepeat` (`delegate_job_cascade_test.go:81`) |
| El worker reanuda ediciones parciales tras reinicio | `TestWorkerResumesPartialEditsAfterRestart` (`internal/cli/worker_worktree_test.go:1103`) |
| El worker reanuda revisión tras fallo de cuota | `TestWorkerCanResumeReviewAfterQuotaFailure` (`worker_worktree_test.go:788`) |
| El GC de worktrees respeta los vivos | `TestCollectOrphanWorktreesKeepsLiveOnes` (`worktree_gc_test.go:23`) |
| El heartbeat perdido cancela al proveedor | `TestExecuteJobHeartbeatFailureCancelsProvider` (`worker_lease_integration_test.go:139`) |
| No se hace checkpoint tras vencer el lease | `TestExecuteJobDoesNotCheckpointAfterLeaseExpires` (`worker_lease_integration_test.go:360`) |

## 7. Unidades propuestas

- **A32.2 - Test de reinicio del lease vencido: ya entregada.** Es
  `internal/jobs/delegate_job_restart_recovery_test.go:18-90`: cierra y reabre la base, el claim no toma el
  Job, la generación no cambia, no hay segundo attempt y el evento indeterminado aparece exactamente una vez.
  Criterio cumplido: sin doble propietario, sin pérdida de evidencia y sin reintento automático de un efecto remoto incierto.
- **A32.3 - Proteger la respuesta humana del TTL de cola.** Criterio: un Job que volvió a `queued`
  por una respuesta humana aplicada no se expira por TTL mientras la respuesta esté pendiente de
  consumo (o se le aplica un TTL explícito y visible); el TTL sigue aplicando a Jobs nunca
  respondidos; cancelar sigue siendo posible. Dependencias: A38 (checkpoint), S7.5 (ventana fresca)
  y la decisión de producto sobre si la exención es total o acotada. La evidencia del hueco es R3.
- **A32.4 - GC de worktrees preservados de Jobs terminales.** Criterio: un comando `pandorx worktree gc`
  ampliado (`--terminal`, `--older-than`, `--dry-run`) solo borra worktrees cuyo Job esté terminal y
  supere la antigüedad, persistando antes patch y rama con trabajo no leído; nunca toca Jobs vivos ni
  worktrees sin evidencia de estado. Dependencias: `internal/worktree`, `internal/jobs` (lectura del estado)
  y la política de retención de A31. La evidencia del hueco es R5.

No se propone una reconciliación de arranque separada del claim: el bucle de claim ya ejecuta
`finalizeExpiredLeases` y `reconcileCancellingJobs` antes de cada intento, y solo un sistema sin worker
queda sin reconciliar (R6), lo que se considera aceptado.

## 8. Límites de la auditoría

- No se probó con proveedores reales ni con caídas de máquina; las pruebas citadas usan SQLite en disco y conexiones independientes.
- No se revisó la recuperación de backups/corrupción de SQLite (A48) ni la reconciliación de sesiones del proveedor (A45): quedan referenciadas, no auditadas.
- La numeración de líneas corresponde a la base `57c4f32` y puede moverse.
- Los riesgos R3 y R5 son propuestas de producto/operación, no defects confirmados contra un requisito escrito.
