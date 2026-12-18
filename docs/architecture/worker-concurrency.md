# Concurrencia del worker (#14)

Base observada: `origin/develop` en `90ad2c2` (2026-12-17, JOB-12 WU1 / PR #192).

Issues relacionadas: [#14](https://github.com/yan2005dris-afk/pandorx-harness/issues/14) (esta auditoría),
[#10](https://github.com/yan2005dris-afk/pandorx-harness/issues/10) (JOB-09),
[#11](https://github.com/yan2005dris-afk/pandorx-harness/issues/11) (JOB-10),
[#9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) (JOB-08),
[#12](https://github.com/yan2005dris-afk/pandorx-harness/issues/12) (JOB-11),
[#13](https://github.com/yan2005dris-afk/pandorx-harness/issues/13) (JOB-12) y
[#161](https://github.com/yan2005dris-afk/pandorx-harness/issues/161) (timeout de ejecución, en vuelo).

Precedentes: `docs/architecture/worker-pipeline-channels-evaluation-a30.md` (caracterización de
contención), `docs/architecture/runtime-supervisor-drain-contract-a31.md` (contrato de drenaje) y
`pdd/progress/evaluate-multiprocess-admission-a11.md` (dos procesos, un SQLite).
Decisiones propuestas: [ADR 0038](../decisions/0038-worker-concurrency-pipeline.md).
Plan: `pdd/progress/worker-concurrency-pipeline.md`.

## 1. Resumen

El worker ya es concurrente, pero **no tiene un pipeline con canales**: N slots (goroutines)
hacen cada uno `Claim` → `Run` → `Claim`; la única goroutine adicional por Job es el heartbeat; la
admisión es un mutex; y no hay `errgroup` en ningún punto del repositorio (grep sin resultados de
producción). El estado del Job tiene **varios escritores por proceso** (runner, heartbeat, bucle de
claim y housekeeping del claim) y otros procesos (CLI humana, resume, enqueue).

SQLite CAS + `lease_generation` + `BEGIN IMMEDIATE` ya hacen que cada transición tenga un solo
ganador entre procesos; no dan orden dentro del proceso, ni backpressure explícita, ni un cierre
ordenado de goroutines. A30 midió que el p95 de `Claim` crece con la concurrencia (0,51 ms a 1;
23,34 ms a 8) sin errores busy devueltos al caller: es una señal de contención, no una prueba de
que los canales la reduzcan.

## 2. Procesos y propietarios

| Proceso | Rol | ¿Escribe estado del Job? | Coordinación |
|---|---|---:|---|
| `pandorx worker` continuo | `Pool.ServeGracefully` (`cmd/pandorx/worker_cmd.go:233-242`; `internal/orchestration/app/workerpool/pool.go:192-223`) | Sí, N slots + heartbeats | SQLite CAS/lease; señales del SO |
| `pandorx worker --once` detached | `Pool.Drain`, lanzado por `WorkerSpawnerExec` (`internal/orchestration/adapters/process/worker_spawner.go:54-56,73-113`) | Sí | SQLite CAS/lease |
| Servidor MCP / `delegate` | Encola (`internal/orchestration/app/delegate/service.go:255-258`) | Solo `queued`/idempotencia | Escritura SQLite |
| CLI humana | `job cancel`, `--group`, `--cascade`, `--force-indeterminate`, `job children`, resume (`cmd/pandorx/job_cancel.go:63-118`) | Sí, estado administrativo | CAS por estado/lease |
| Suscriptores | `job stdio`/broker (`cmd/pandorx/job_stdio.go:144-199`; `cmd/pandorx/job_subscription_broker.go:32-120`) | No | Solo lectura por cursor |

Ningún proceso coordina a otro: cada worker es independiente y SQLite es la autoridad compartida.

## 3. Concurrencia dentro del worker

| Elemento | Dónde | Naturaleza |
|---|---|---|
| N goroutines de slot | `pool.go:107-167` (Drain), `pool.go:230-264` (Serve) | Una por `--concurrency`; cada una hace claim y ejecuta en serie |
| `admissionGate` | `cmd/pandorx/worker_admission.go:35-91` | `sync.Mutex` + contador `running` + sondeo de memoria cada 2 s |
| Heartbeat por Job | `cmd/pandorx/worker_cmd.go:845-891` | Goroutine + ticker (≤1 min) + `chan error` cap. 1 + `done` + `WaitGroup` |
| Watcher del heartbeat | `worker_cmd.go:353-358` | Goroutine sin join; lee un error y llama `cancelExec` |
| Contextos | `pool.go:197-203`; `worker_cmd.go:349-359` | `claimCtx`, `runCtx` (sin cancelación durante la gracia), `execCtx` con causa |
| `Pool.done` | `pool.go:266-274` | Canal sin buffer cerrado cuando todos los slots salen |
| `job stdio` frames | `cmd/pandorx/job_stdio.go:153-154,206-227` | Canal cap. 1: backpressure sobre stdin |
| Broker de conexiones | `job_subscription_broker.go:65,100-119` | Semáforo por canal cap. 8; rechaza en exceso (load shedding) |
| Endpoint Windows | `cmd/pandorx/job_windows_endpoint.go:25,68-73,277-317` | Canales acotados + `done` + `sync.Once` + `WaitGroup` |
| Wake de `status --watch` | `cmd/pandorx/status_cmd.go:295-335` | Canal cap. 1 con envío no bloqueante (coalescencia) |
| Flush de recall | `internal/orchestration/app/run_flow/run_delegated.go:301-328` | Goroutine por ejecución, unida en el defer |
| Gates de gobernanza | `internal/governance/app/gates/engine.go:106-140` | Goroutines + `WaitGroup` + mutex + `errCh` |

No hay canal entre reclamación y ejecución: el slot reclama y ejecuta en la misma goroutine. Los
canales existentes transfieren propiedad en piezas auxiliares (IPC, suscripción, endpoint), no en
el ciclo del worker.

## 4. Escritores del estado del Job

| Escritor | Operaciones | Guarda |
|---|---|---|
| Goroutine del runner | `StartAttempt`, pausas, `Complete`, `Skip`, `ConfirmCancellation`, y el defer terminal (`Fail`, `FailProvider`, `ScheduleRetry`, `ExpireClaimed`) — `worker_cmd.go:360,382-475,495,698,716,726` | Lease CAS (`id`, `claimed_by`, `lease_generation`, `state`, `lease_expires_at`) y CAS por estado |
| Goroutine del heartbeat | `Heartbeat` (`worker_cmd.go:899-921`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:1286-1318`) y un heartbeat-sonda en el defer de fallo (`worker_cmd.go:436-440`) | Lease CAS + intento existente |
| Bucle de claim | `Claim`/`ClaimScheduled` (CAS + intento + evento), `finalizeExpiredLeases`, `reconcileCancellingJobs`, `ExpireClaimed` (`delegate_job_repository_sqlite.go:348-450,902-974,1483-1505`) | CAS de generación; `BEGIN IMMEDIATE` para capacidad |
| Humano / CLI | `RequestCancellation`, grupo, cascada, reconciliación (`delegate_job_repository_sqlite.go:1323-1481,1512-1634`) | CAS por estado/lease; transacción propia |
| Administración / resume | `ResumeWithAnswer`, `ResolveSuspendedJob`, `Expire`, `SetProviderCooldown`, `SealChildBatch`, `Enqueue` (`:1231-1286,863-900`, cascada `:214-284`, `:170-318`) | CAS por estado; `BEGIN IMMEDIATE` en sello |

Cada transición muta la fila **y** apende su evento e intento en la misma transacción
(`internal/project/adapters/sqlite/delegate_job_events_sqlite.go:61-106`). Eso da atomicidad de
estado+evento, no un escritor único: dentro de un mismo Job, el heartbeat y la escritura terminal
pueden solaparse porque el defer terminal (`worker_cmd.go:382`) se registra después del
`defer stopHeartbeat()` (`:352`) y, por LIFO, corre **antes** de parar el heartbeat. El único
serializador intra-proceso que existe, `writeMu` de `WithTx`
(`internal/shared/platform/sqlite/engine.go:47-54,1275-1292`), lo usan los sinks de lineage y otros
repositorios, pero **no** el repositorio de Jobs, que abre `BeginTx` directamente
(`delegate_job_events_sqlite.go:62`).

## 5. Qué ya está resuelto por CAS/lease

- Reclamación única entre procesos: el UPDATE condicional lleva el predicado y `lease_generation`
  es el fencing token (`delegate_job_repository_sqlite.go:340-393,634-681`).
- Toda mutación del worker exige `claimed_by` + generación + `running`/`cancelling` + lease vigente
  (`:759-819,1286-1318,1456-1481`).
- Transición terminal single-winner con intento y evento atómicos (`delegate_job_events_sqlite.go:61-106`).
- Cancelación pedida por CAS y confirmada solo tras el retorno del ejecutor (`:1352-1452,1456-1481`);
  un Job `cancelling` nunca se marca `cancelled` sin confirmación.
- Capacidad global y por proveedor/modelo atómica bajo `BEGIN IMMEDIATE` (`:402-450,474-500`).
- Carrera sello de lote / despacho: `immediateTx` + CAS `results_json IS NULL` + chequeo en `Enqueue`
  (`delegate_job_cascade_repository_sqlite.go:214-284`; `delegate_job_repository_sqlite.go:254-269`).
- Encolado idempotente: `INSERT ... SELECT` bajo el write lock (`:270-289`).
- Lease vencido finalizado como indeterminado por CAS de generación (`:914-959`) y reconciliación de
  cancelaciones solo con evidencia (`:1483-1505,1512-1634`).
- Reintento durable con CAS de generación y `retry_count` (`:828-858`).

## 6. Huecos y riesgos

| # | Riesgo | Evidencia | Efecto |
|---|---|---|---|
| R1 | Heartbeat y escritura terminal del mismo Job se solapan | `worker_cmd.go:350-352,382-475,858-885` | El perdedor recibe `ErrLeaseLost`; la causa registrada depende del orden. La fila no se corrompe (CAS), pero no hay dueño único |
| R2 | Watcher del heartbeat sin join; `cancelExec(nil)` diferido puede enmascarar la causa | `worker_cmd.go:350,353-358` | Causa no determinista; sin fuga (el canal se cierra), sin garantía de orden |
| R3 | Contención de escritura: housekeeping de escritura en cada Claim, `BEGIN IMMEDIATE` serializado y hasta 10 conexiones compitiendo con heartbeats y sinks de lineage | `delegate_job_repository_sqlite.go:402-450`; `internal/shared/platform/sqlite/engine.go:211-218`; A30 | p95 de Claim de 23 ms a concurrencia 8; reintentos con sleep fijo de 20 ms (`:368,441`) |
| R4 | Backpressure implícita: sin cola acotada ni reclamador único; la admisión retiene el slot mientras se espera conexión o provider; saturación de capacidad hace polling 50/500 ms | `pool.go:132-150,246-254`; `worker_admission.go:67-82` | El productor no recibe una señal de presión; `--max-queued` es check-then-enqueue y no es atómico (`delegate/service.go:255-258`) |
| R5 | Ciclo de vida manual: `WaitGroup` + mutex + contadores; `Serve` y `startServe` duplican el bucle; errores de runner solo se notifican | `pool.go:100-176,180-275` | Sin propagación del primer error; `activeWorkers` es una heurística de arranque |
| R6 | Cierre y señales: la segunda señal se traga durante la gracia; `--once` no drena con señal; tras la gracia `<-done` puede bloquearse si un runner ignora el contexto | `worker_shutdown_signals_unix.go:12-14`; `worker_cmd.go:62-74`; `pool.go:187-223` | Salida no acotada y Ctrl-C repetido sin efecto hasta que el proceso termine |
| R7 | Sinks compartidos sin serialización: `EventWriter` escribe a stderr desde N Jobs; el log del Job se appendea desde runner y heartbeat | `internal/orchestration/adapters/cli/eventwriter.go:16-42`; `internal/project/app/delegate_jobs/log.go:49-69` | Líneas pueden intercalarse (una línea es un write con `O_APPEND`; la atomicidad en Windows no está garantizada); es log best-effort, no estado |
| R8 | TTL de lease 30 min por defecto y heartbeat ≤1 min | `worker_cmd.go:159-161,850-856` | Un worker caído retiene capacidad compartida hasta el TTL; la cancelación se detecta en el siguiente latido; la finalización solo ocurre cuando otro worker reclama |
| R9 | Límites por proceso | `worker_cmd.go:123-146`; `delegate/worker_concurrency.go:26-56`; A11 | `--concurrency` y memoria son locales; el global de JOB-10 solo aplica en `ClaimScheduled` |
| R10 | Suscripción comparte DB: cada conexión sondea cada 100 ms; exceso se rechaza, no espera | `job_stdio.go:155-197`; `job_subscription_broker.go:65,82-87` | Carga de lectura N×poll; backpressure por deadline de escritura (5 s) |
| R11 | Heurística native overflow lee `running + queued` fuera de transacción | `internal/orchestration/app/delegate/native_overflow.go:36-43`; JOB-10 | No es un límite duro; puede sobre/subestimar la saturación |

## 7. Relación con #161 (timeout) y JOB-09 (cancelación)

- **JOB-09** posee el contrato de cancelación: la petición humana deja el Job en `cancelling`; el
  heartbeat del worker es el detector intra-proceso (`ErrCancellationRequested`) que cancela
  `execCtx`, termina el proceso gestionado y, al volver el ejecutor, confirma la cancelación. #14
  no debe duplicar ni reinterpretar ese contrato; el escritor único debe ordenar las escrituras
  que hoy compiten (heartbeat, terminal, confirmación) sin cambiar quién tiene la autoridad.
- **#161** añade un deadline de ejecución por intento con causa tipada sobre el mismo `execCtx`.
  Su pila está en ramas `feat/job-timeout-*` (no integrada en esta base): WU1 esquema v17, WU2
  deadline/terminación, WU3 exposición y reintento pre-efecto. La precedencia entre cancelación
  humana, timeout, lease perdido y resultado normal debe ser una sola tabla; hoy vive dispersa
  entre el defer de `executeJob` (`worker_cmd.go:382-475`) y el heartbeat.
  Colisión de numeración: esa pila propone `docs/decisions/0037-job-execution-timeout.md`, el
  mismo número que este ADR; al integrar, el que llegue segundo se renumera.

## 8. Verificación y límites

Ejecutado en este worktree:

- `go test -race ./internal/orchestration/app/workerpool -count=1` — pasa.
- `go test -race ./cmd/pandorx -run 'TestWorkerRunOnceAdmissionConcurrency|TestExecuteJobHeartbeatFailureCancelsProvider|TestRunContinuouslyDrainsActiveJobBeforeShutdown|TestExecuteJobExternalCancellationStopsProviderAndCleansUp|TestRunContinuouslyDeadlineWaitsForRunnerCleanup' -count=1` — pasa.
- `go vet ./internal/orchestration/app/workerpool ./cmd/pandorx` — sin hallazgos.

Límites: no se cambió código de producción; no se repitieron las mediciones de A30 (una ejecución
local, descriptiva) ni las de A11 (dos procesos); no se ejecutó el worker en Windows; el timeout de
#161 se leyó de sus ramas, no de `develop`. Las conclusiones sobre carreras vienen de lectura de
código y de las pruebas `-race` existentes, no de una reproducción nueva de cada riesgo.

## 9. Verificación final (WU5)

Base: `origin/develop` tras WU1–WU4 (`c76f340`). Sin cambios de producción ni DDL en esta unidad:
solo pruebas y documentación.

### Carreras con dos conexiones

`internal/orchestration/app/workerpool/race_test.go` abre dos conexiones SQLite al mismo fichero
temporal: A es el mutador del `JobWriter` y B un escritor independiente (como otro proceso).

| Prueba | Interleaving forzado | Invariante |
|---|---|---|
| `TestJobWriterHeartbeatTerminalRaceAcrossConnections` | El heartbeat espera dentro del escritor mientras B completa el Job; después se envía un terminal tardío | Heartbeat y terminal tardío reciben `ErrLeaseLost`; un solo terminal `done` y un solo intento `succeeded` |
| `TestJobWriterCancellationOutranksTimeoutAcrossConnections` | B pide cancelación; el heartbeat la observa; se envía un timeout | El timeout no llega a la base; la confirmación deja `cancelled` |
| `TestJobWriterTimeoutDoesNotPublishAfterLeaseLoss` | B vence el lease y finaliza el Job como indeterminado; se envía un timeout | El timeout recibe `ErrLeaseLost`; el estado sigue `failed/lease_expired_indeterminate` con la misma generación |
| `TestJobWriterCloseRacesSubmissionsWithoutLeak` | 32 envíos concurrentes contra `Close` | Toda operación aceptada se completa y la goroutine del escritor se une |

### Fugas de goroutines

Helper `requireNoGoroutineLeak` (`runtime.NumGoroutine` con reintento acotado; no hay dependencia
`goleak`). Caminos cubiertos:

| Camino | Prueba |
|---|---|
| Drenaje normal | `TestDrainJoinsEveryGoroutine` |
| Serve con drenaje normal | `TestServeGracefullyJoinsEveryGoroutine` |
| Error estructural del claim | `TestServeJoinsEveryGoroutineOnStructuralError` |
| Segunda señal (cierre forzado) | `TestServeGracefullyJoinsEveryGoroutineOnSecondSignal` |
| Gracia vencida | `TestServeGracefullyJoinsEveryGoroutineOnGraceExpiry` |
| Cierre de cola vs envío | `TestJobWriterCloseRacesSubmissionsWithoutLeak` |

### Contención de Claim frente a A30

Se repitió `TestSQLiteWorkerContentionByConcurrency` (32 Jobs, concurrencias 1/2/4/8) sobre el
pipeline con reclamador único. Una ejecución local en Linux (no es un benchmark estable y no hay
umbral):

| Concurrency | Claim p50 | Claim p95 | Claims vacíos | Busy/locked |
|---:|---:|---:|---:|---:|
| 1 | 0,464 ms | 0,601 ms | 4 | 0 |
| 2 | 0,467 ms | 1,893 ms | 4 | 0 |
| 4 | 1,179 ms | 4,565 ms | 3 | 0 |
| 8 | 1,013 ms | 4,238 ms | 3 | 0 |

En tres repeticiones adicionales el p95 a concurrency 8 quedó en 4,37–5,05 ms. A30 midió 23,34 ms
de p95 a concurrency 8 con el pool anterior (N reclamadores). El p50 ahora es algo mayor en
concurrencias bajas (0,6–1,9 ms frente a 0,37–0,67 ms). La comparación es descriptiva: máquina y
carga sintética, una sola ejecución de A30, y el pipeline no reduce la serialización de escritura
de SQLite; el reclamador único sí elimina la contención entre claims. Cero errores busy/locked
devueltos en ambos casos.

### Límites

- La prueba de contención no mezcla heartbeats, lineage ni otros procesos; A30 tampoco.
- Las carreras se fuerzan con barreras deterministas, no con temporización aleatoria.
- No se repitió la medición multiproceso A11 ni se ejecutó el worker en Windows.
- El helper de fugas detecta goroutines que sobreviven a la prueba; no detecta canales abiertos
  que nadie usa (sus cierres se prueban por comportamiento).
