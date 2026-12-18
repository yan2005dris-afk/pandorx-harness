# Plan: [JOB-08-R1] Timeout de ejecución por trabajo

Slug: job-execution-timeout
Status: proposed (pendiente de aprobación humana)
Fecha: 2026-12-17
Issue: [#161](https://github.com/yan2005dris-afk/pandorx-harness/issues/161)
Base: `origin/develop` `e7807ad` · Worktree:
`.pandorx/worktrees/job-timeout-audit` (`feat/job-timeout-audit`)
Auditoría: `docs/architecture/job-execution-timeout.md`
ADR: `docs/decisions/0037-job-execution-timeout.md`
Ticket: `pdd/tasks/job-execution-timeout.md`

## 1. Descripción y alcance

Acotar el tiempo de ejecución de un intento de delegación sin romper la semántica segura de
reintentos, lease y cancelación ya establecida. La auditoría confirmó que hoy nada acota un
proveedor colgado mientras el worker sigue vivo: el heartbeat renueva el lease indefinidamente
(`cmd/pandorx/worker_cmd.go:345-358,842-891`;
`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:1267-1302`), y la expiración
administrativa solo aplica a Jobs en cola (`:959-977`).

Alcance:

1. Campo durable `execution_timeout` por Job, con default conservador, validación y desactivación.
2. Deadline por intento derivado del claim, con causa tipada.
3. Terminación del árbol de proceso y detención del heartbeat al vencer.
4. Clasificación fail-closed: reintento solo si se prueba pre-efecto; indeterminado en el resto.
5. Precedencia frente a lease vencido y cancelación humana.
6. Observabilidad acotada (evento, detalle, `status`/`wait`).

Fuera de alcance: rediseñar la máquina de estados de cancelación (JOB-09), la expiración
administrativa de cola (`job-expire-governance`), contabilidad completa de tokens/coste por intento
(#13), presupuesto agregado del Job a través de todos los intentos, y timeouts por invocación de
proveedor (ya existen como campos opcionales del adaptador).

Tamaño estimado: L (~1.300–1.500 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU3), ≤600 líneas de diff por PR contra su
base inmediata y con sus propias pruebas.

## 2. Dependencias previas

Verificado en `origin/develop` `e7807ad`:

| Capacidad | Dónde existe hoy |
|---|---|
| Identidad durable por claim e intento | `delegation_attempts` (`internal/shared/platform/sqlite/schema_workspace.go:190-208`); `claimSelectedJob` (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:617-664`) |
| Lease con fencing por generación | `Heartbeat` (`delegate_job_repository_sqlite.go:1267-1302`); CAS de escritura terminal (`:742-803`) |
| Finalización de lease vencido como indeterminado | `finalizeExpiredLease` (`delegate_job_repository_sqlite.go:897-942`) |
| Cancelación controlada y reconciliación | `requestCancellationTx` (`:1335-1436`); `ConfirmCancellation` (`:1438-1464`); `ReconcileCancellation` (`:1490-1559`) |
| Terminación del árbol de proceso | `cliexec.Run` (`internal/orchestration/adapters/providers/cliexec/cliexec.go:101-117`); `command_unix.go:12-27`; Job Object en Windows |
| Clasificación de recuperación | `internal/project/domain/delegate_recovery_policy.go:59-120`; uso en `worker_cmd.go:249-259,418-430` |
| Patrón reciente de campo por Job | `max_attempts` (`cmd/pandorx/delegate_cmd.go:68-73,137,207`); `budget_lines` (`internal/project/domain/delegate_job.go:54-56`) |
| Migración aditiva idempotente | `workspaceSchemaVersion = 16` y bloques `hasX` (`internal/shared/platform/sqlite/engine.go:22-25,964-1023`) |

Dependencias de issue: #161 depende de JOB-08 (#9) ya integrado. `job-expire-governance` es un
ticket vecino, no un bloqueo: su ámbito es la expiración administrativa de cola.

## 3. Specs numeradas

- **S1 - Campo durable por Job.** `delegation_jobs.execution_timeout_ms INTEGER NOT NULL DEFAULT 0`
  (0 desactiva) en el esquema fresco y en la migración v17 idempotente; columna en
  `delegateJobColumns` y en el INSERT de `Enqueue`. Los Jobs existentes quedan en 0. El valor debe
  ser `>= 0` y `<= 7 días`; la CLI y el repositorio rechazan lo mismo. `--execution-timeout` exige
  `--background`, como `--max-attempts` y `--priority`.
- **S2 - Huella y herencia.** El timeout efectivo entra en la huella canónica (`requestFingerprintVersion`
  pasa a v6). Un Job hijo nunca supera el timeout efectivo de su padre y lo hereda cuando no pide
  uno; el despacho hijo lo fija explícitamente. Un padre con 0 (desactivado) no impone cota al hijo.
- **S3 - Deadline del intento.** Con timeout > 0 el worker usa
  `context.WithDeadlineCause(ctx, job.StartedAt.Add(timeout), delegate_jobs.ErrExecutionTimeout)`.
  `started_at` se fija en cada claim (`delegate_job_repository_sqlite.go:624-631`), así que cada
  intento tiene presupuesto propio y la espera en cola, el backoff y las pausas humanas no lo
  consumen. Con 0 no se crea deadline.
- **S4 - Al vencer.** Se cancela el contexto del intento, se detiene el heartbeat (está ligado al
  contexto) y `cliexec` termina el árbol del proceso gestionado. La persistencia usa
  `cleanupContext` (background acotado, `worker_cmd.go:832-840`) y el lease CAS. Si el lease se
  perdió primero, gana el lease y no se publica evento de timeout. Después del deadline no se
  escriben pausas, checkpoint ni `done`.
- **S5 - Clasificación fail-closed.** Se marca la invocación del proveedor antes de llamarlo. Si al
  vencer la marca no existe, se prueba pre-efecto y aplica la política de reintento existente con
  causa tipada de timeout pre-efecto y resultado `execution_timeout`. Si existe o no puede
  probarse, el Job queda `failed/execution_timeout_indeterminate`, sin reintento automático. Nunca
  `done`; nunca `cancelled` sin confirmación del proceso.
- **S6 - Precedencia.** Heartbeat vivo no extiende el deadline. Lease vencido conserva
  `lease_expired_indeterminate`. Una cancelación humana pendiente conserva su precedencia: si el
  Job está `cancelling`, el camino es confirmar o reconciliar la cancelación, no fallar por timeout.
- **S7 - Observabilidad.** Evento con causa de timeout y detalle acotado (≤512 bytes) con timeout
  configurado, duración real, número de intento, proveedor/modelo y consumo disponible o
  `unknown`. `status` y `job wait` exponen el timeout y el deadline; `wait_task` añade los mismos
  campos. Los timeouts de espera de cliente no cambian de significado.
- **S8 - Verificación.** Pruebas con proveedor falso colgado, deadlines cortos, SQLite temporal en
  `t.TempDir`, dos conexiones para carreras (timeout vs cancelación vs lease perdido), `-race` en
  los paquetes afectados y ninguna invocación real a proveedores.

## 4. Contrato de entrada

- Job creado con `execution_timeout` opcional: ausente usa el default (60 min), `0` lo desactiva y
  un positivo lo fija; se valida antes de encolar y se persiste en milisegundos.
- El worker reclama el Job y recibe `started_at`, `execution_timeout_ms`, lease y `attempt_id`.
- El deadline se calcula en el worker; no se acepta un deadline del cliente.
- La finalización del timeout usa el lease vigente; una cancelación humana o un lease perdido
  pueden ganar la carrera.

## 5. Contrato de salida

- Job con timeout pre-efecto probado: intento `failed` con `result_code=execution_timeout`; el Job
  puede volver a `queued` con `retry_count+1` y `next_attempt_at`.
- Job con timeout post-efecto o no probado: `failed` con
  `result_code=execution_timeout_indeterminate`; sin reintento ni reclaim; lease y propietario
  liberados por la finalización.
- Job con lease perdido: se conserva `failed/lease_expired_indeterminate` y no se emite evento de
  timeout.
- Job cancelado por una persona: se conserva `cancelled` o `failed/cancellation_indeterminate`
  según la evidencia de JOB-09; el timeout no lo reescribe.
- Evento de timeout con detalle acotado; nunca incluye prompt, salida del proveedor ni secretos.
- Ningún camino marca `done` después del deadline.

## 6. Seguridad y resiliencia

- El lease y su generación siguen siendo la única autoridad de escritura; el timeout no relaja
  ningún CAS ni publica resultados de un worker que perdió el Job.
- Un heartbeat vivo no es prueba de progreso; un heartbeat muerto tampoco prueba que el proceso
  murió. El timeout y el lease se informan como causas distintas.
- La terminación del proceso se apoya en `cliexec` (grupo de proceso en Unix, Job Object en
  Windows). Un adaptador que ignore el contexto sigue ocupando su slot hasta retornar; el lease,
  ya sin heartbeat, lo finaliza como indeterminado tras el TTL. Se documenta como límite conocido.
- La clasificación es pesimista: ante duda, indeterminado. No se reintenta un timeout ambiguo.
- Destructive Testing Plan: pruebas en sandbox solo con SQLite temporal (`t.TempDir`), Jobs
  sintéticos, proveedores falsos, relojes/deadlines inyectados y dos conexiones independientes para
  concurrencia. Se verifican rollback de transacciones, migración v16→v17 y esquema fresco
  equivalente sobre copias efímeras, con `-race`. Las pruebas son read-only respecto de bases,
  worktrees y procesos reales del usuario; cada recurso se limpia incluso al fallar.

## 7. Archivos afectados

- `internal/shared/platform/sqlite/schema_workspace.go` - columna `execution_timeout_ms`.
- `internal/shared/platform/sqlite/engine.go` - `workspaceSchemaVersion` 17 y migración idempotente.
- `internal/project/domain/delegate_job.go` - campo durable, helper de duración y validación.
- `internal/project/domain/delegate_recovery_policy.go` - causa de timeout pre-efecto.
- `internal/project/domain/delegate_group.go` - causa de evento de timeout.
- `internal/project/app/delegate_jobs/job_repository.go` - `ErrExecutionTimeout` y método de finalización.
- `internal/project/app/delegate_jobs/service.go` - reenvío y validación del campo.
- `internal/project/app/delegate_jobs/request_hash.go` - huella v6.
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` - INSERT, columnas y finalización tipada.
- `internal/project/adapters/sqlite/delegate_job_execution_timeout_test.go` - pruebas del campo y la finalización.
- `internal/orchestration/app/delegate/types.go` - opción en `Request`.
- `internal/orchestration/app/delegate/service.go` - resolución y validación.
- `internal/orchestration/app/delegate/child_batch.go` - herencia restrictiva.
- `internal/orchestration/adapters/delegation/wait_task.go` - campos de salida.
- `cmd/pandorx/delegate_cmd.go` - flag `--execution-timeout`.
- `cmd/pandorx/worker_cmd.go` - deadline, marcador de invocación, clasificación y gates.
- `cmd/pandorx/worker_execution_timeout_test.go` - pruebas de integración del worker.
- `cmd/pandorx/job_cmd.go` - salida de `job wait`.
- `pdd/tasks/job-execution-timeout.md`, `pdd/progress/job-execution-timeout.md`,
  `docs/architecture/job-execution-timeout.md`, `docs/decisions/0037-job-execution-timeout.md` -
  este trabajo documental.

## 8. Estado actual verificado

**Ya existe y se reutiliza**

- Deadline de contexto por intento: no existe hoy, pero `context` ya soporta la causa tipada y el
  worker ya deriva `execCtx` con `WithCancelCause` (`worker_cmd.go:349-359`).
- Terminación del árbol de proceso y reconciliación de cancelación (JOB-09).
- Clasificación de recuperación pura (A14) y reintento durable (`ScheduleRetryWithDetail`).
- Lease CAS, intento durable y finalización de lease vencido.
- Patrón de migración aditiva y de campo por Job (`max_attempts`, `budget_lines`).

**Brechas que este plan cierra**

- G1: sin deadline por Job/intento; proveedor colgado con worker vivo queda `running` para siempre.
- G2: el timeout no tiene clasificación ni causa de evento propia.
- G3: el marcador de efecto actual es posterior al retorno y no sirve para un cuelgue.
- G4: las pausas y `Complete` no están gateadas por la causa después de `Execute`.
- G5: la finalización de timeout no libera el lease ni deja un evento tipado.
- G6: no hay pruebas de precedencia timeout/lease/cancelación.

## 9. Unidades propuestas (WUs)

### WU1 - Opción durable por Job (S1, S2)

- **Base:** `develop`.
- **Alcance:** campo, migración, validación, huella, CLI y herencia.
- **Diseño:**
  - Columna `execution_timeout_ms INTEGER NOT NULL DEFAULT 0` en el esquema fresco y en el bloque
    de migración (`hasExecutionTimeout`, con relectura de `pragma_table_info` si otro proceso migró
    primero). `workspaceSchemaVersion = 17` con el comentario de la versión.
  - `DelegateJob.ExecutionTimeoutMS int64` con `db:"execution_timeout_ms"` y
    `json:"execution_timeout_ms,omitempty"`, más `ExecutionTimeout() time.Duration`.
    `ValidateExecutionTimeout(ms)` exige `0 <= ms <= 7 días`.
  - `delegate.Request.ExecutionTimeout *time.Duration` (nil = default, 0 = desactivado): la CLI
    usa `cmd.Flags().Changed` para distinguir omitido de 0.
  - Default `DefaultExecutionTimeout = 60 * time.Minute` en dominio; `effectiveExecutionTimeout`
    en el servicio.
  - `requestFingerprintVersion = "pandorx.delegation.request/v6"` y el campo en
    `requestFingerprint`.
  - Herencia en `InheritChildRequest`: si el padre tiene timeout, el hijo recibe
    `min(padre, pedido)`; si el hijo no pide, el del padre.
  - Flag `--execution-timeout` en `delegate_cmd.go` (solo con `--background`), validado y pasado en
    `delegate.Request`.
- **Archivos:** `schema_workspace.go`, `engine.go`, `delegate_job.go`, `job_repository.go`,
  `service.go`, `request_hash.go`, `delegate_job_repository_sqlite.go`, `delegate/types.go`,
  `delegate/service.go`, `delegate/child_batch.go`, `delegate_cmd.go` y sus pruebas.
- **Estimación:** 450-550 líneas.

### WU2 - Deadline, terminación y clasificación terminal (S3, S4, S5)

- **Base:** WU1.
- **Alcance:** deadline del intento, causa tipada, terminación, finalización indeterminada y gates.
- **Diseño:**
  - `ErrExecutionTimeout` en `delegate_jobs` junto a `ErrCancellationRequested`; causa de evento
    `execution_timeout`.
  - En `executeJobWithRetryJitter`: `execCtx` con `WithDeadlineCause` sobre
    `job.StartedAt.Add(timeout)` (solo si timeout > 0), antes de arrancar el heartbeat.
  - `providerEffectTracker` gana un `invoked atomic.Bool` que `effectTrackingProvider.Complete`
    marca **antes** de llamar al proveedor subyacente. El `started` existente se conserva para la
    política de reintentos de errores retornados.
  - En el defer: primero la precedencia de cancelación existente; si la causa es de timeout, se
    clasifica con `invoked`: terminal → `FailTimeout` (nuevo método de repositorio con evento
    `execution_timeout`, detalle acotado, intento `failed`, `claimed_by`/`lease_expires_at` a
    NULL); si el lease se perdió, se conserva el camino actual sin publicar timeout.
  - Gates: antes de `PauseAwaitingReview`, `PauseNeedsInput`, checkpoint y `Complete`, retornar si
    la causa es `ErrExecutionTimeout` (y mantener la comprobación de cancelación existente).
  - Mensaje y código: `execution_timeout_indeterminate` para el caso no probado.
- **Archivos:** `worker_cmd.go`, `delegate_group.go`, `delegate_job_repository_sqlite.go`,
  `job_repository.go`, `service.go`, pruebas del worker y del repositorio.
- **Estimación:** 500-600 líneas. Si el diff real supera 600, se parte en WU2a (deadline y
  terminación) y WU2b (finalización tipada y gates).

### WU3 - Reintento pre-efecto, precedencia y observabilidad (S6, S7)

- **Base:** WU2.
- **Alcance:** retry tipado pre-efecto, detalle del evento, exposición en `status`/`wait` y carreras.
- **Diseño:**
  - `DelegateRecoveryCauseTimeoutBeforeEffect` clasificada como
    `DelegateRecoveryClassRetryableBeforeEffect`; el worker la usa solo si `invoked == false`.
  - Reutilizar `ScheduleRetryWithDetail` con `errorCode=execution_timeout` y detalle JSON acotado
    (`timeout_ms`, `elapsed_ms`, `attempt`, `provider`, `model`, consumo si existe; si no,
    `usage=unknown`).
  - Exponer `execution_timeout_ms` y el deadline calculado en `TaskStatusOutput`, `WaitTaskOutput`
    y la salida de `job wait`/`status`; sin cambiar el significado de sus timeouts.
  - Pruebas de precedencia: timeout vs cancelación (`cancelling`), timeout vs lease perdido,
    timeout post-efecto sin reintento y timeout pre-efecto con reintento.
- **Archivos:** `delegate_recovery_policy.go`, `worker_cmd.go`, `wait_task.go`, `job_cmd.go`,
  `task_status.go` si aplica, pruebas.
- **Estimación:** 350-450 líneas.

## 10. Criterios de aceptación

- [ ] `execution_timeout` es configurable por Job, desactivable con 0 y validado al crear el Job.
- [ ] La huella distingue solicitudes que solo difieren en el timeout; los Jobs existentes quedan en 0.
- [ ] Un proveedor colgado con worker vivo termina por deadline: proceso terminado, heartbeat
  detenido y Job en estado terminal tipado en un plazo acotado.
- [ ] Un timeout post-efecto o no probado queda `failed/execution_timeout_indeterminate` y no se
  reintenta; uno pre-efecto probado puede reintentarse.
- [ ] Ningún camino marca `done` después del deadline.
- [ ] Un lease vencido conserva `lease_expired_indeterminate`; una cancelación humana conserva su
  precedencia y reconciliación.
- [ ] El evento registra timeout, duración real y consumo disponible o `unknown`.
- [ ] `go build ./...`, `go vet ./...` y `go test -race` de los paquetes afectados en verde;
  `pandorx pdd pr-size` ≤600 por PR.

## 11. Estado de ejecución

- WU1 (S1, S2): implementada en `feat/job-timeout-field-wu1` (commit `5b7941b`), esquema v17.
- WU2 (S3, S4, S5): implementada en `feat/job-timeout-enforce-wu2` (commit `bf107d4`), deadline por
  intento, marcador `invoked`, finalización tipada y gates.
- WU3 (S6, S7): implementada en `feat/job-timeout-exposure-wu3`, apilada sobre WU2. Incluye la
  causa `DelegateRecoveryCauseTimeoutBeforeEffect` (solo con `invoked == false`), el detalle del
  timeout con consumo medido o `usage=unknown`, la exposición de `execution_timeout_ms` y
  `execution_deadline` en `task_status`, `wait_task`, `status` y `job wait`, y las pruebas de
  precedencia timeout/cancelación/lease vencido a nivel repositorio. Sin DDL nuevo.
- Gates de WU3: `go build ./...`, `go vet` de los paquetes tocados y `go test -race` de
  `cmd/pandorx`, `internal/project/adapters/sqlite`, `internal/project/domain` e
  `internal/orchestration/adapters/delegation` en verde; `pdd pr-size` de WU3 contra `bf107d4`
  dentro del límite de 600 líneas.
