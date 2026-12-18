# Plan: [WORKER-CONCURRENCY] Pipeline de concurrencia del worker

Slug: worker-concurrency-pipeline
Status: progress
Fecha: 2026-12-17
Issue: [#14](https://github.com/yan2005dris-afk/pandorx-harness/issues/14)
Base: `origin/develop` `90ad2c2` · Worktree:
`.pandorx/worktrees/worker-concurrency-audit` (`feat/worker-concurrency-audit`)
Auditoría: `docs/architecture/worker-concurrency.md`
ADR: `docs/decisions/0038-worker-concurrency-pipeline.md`
Ticket: `pdd/tasks/worker-concurrency-pipeline.md`

## 1. Descripción y alcance

Consolidar el pipeline del worker de #14 sin reescribir lo que ya es correcto. La auditoría
confirmó: N slots reclaman y ejecutan en la misma goroutine; un heartbeat por Job escribe el lease
en paralelo al runner; el claim hace housekeeping de escritura; la admisión es un mutex; y no hay
`errgroup`. SQLite CAS, `lease_generation` y `BEGIN IMMEDIATE` ya garantizan un solo ganador por
transición entre procesos, y se conservan.

Alcance:

1. Escritor único del estado del Job por proceso worker, con precedencia fail-closed.
2. Reclamador único y cola acotada hacia N ejecutores, con token de admisión transferido.
3. Ciclo de vida con `errgroup.WithContext` conservando la semántica de Drain.
4. Cierre ordenado en señales y serialización de sinks compartidos donde se pruebe necesario.
5. Verificación `-race`, de fugas y de contención frente a A30.

Fuera de alcance: coordinación entre procesos, sustituir la cola SQLite, reducir memoria de
payloads, cambiar `ClaimScheduled`/capacidad/orden, alterar estados, eventos, reintentos o
cancelación de JOB-08/09/10/11/12, y la ejecución de proveedores en sí.

Tamaño estimado: XL (~1.750–2.250 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU5), ≤600 líneas de diff por PR contra su
base inmediata y con sus propias pruebas.

## 2. Dependencias previas

Verificado en `origin/develop` `90ad2c2`:

| Capacidad | Dónde existe hoy |
|---|---|
| Pool con contrato de runner y modos Drain/Serve/Graceful | `internal/orchestration/app/workerpool/pool.go`; `pdd/progress/extract-worker-pool-runner-a10.md` |
| Admisión por slots y memoria local | `cmd/pandorx/worker_admission.go:35-91`; `worker_cmd.go:123-148` |
| Claim CAS, fencing y capacidad | `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:340-450,634-681` |
| Cancelación controlada y cascada (JOB-09) | `:1323-1481,1483-1634`; `pdd/progress/controlled-job-cancellation-j09.md` |
| Scheduler multiproveedor (JOB-10) | `:402-450`; `internal/project/domain/scheduling_policy.go` |
| Delegación anidada (JOB-11) | `docs/architecture/nested-delegation-j11.md`; `internal/orchestration/app/delegate/child_batch.go` |
| Observabilidad por intento (JOB-12) | `internal/project/adapters/sqlite/delegate_job_events_sqlite.go`; `docs/architecture/job-observability-j12.md` |
| Contrato de drenaje A31.2 y drenaje mínimo A31.3 | `docs/architecture/runtime-supervisor-drain-contract-a31.md`; `pdd/tasks/implement-minimal-worker-drain-a31-3.md` |
| Caracterización de contención A30 | `docs/architecture/worker-pipeline-channels-evaluation-a30.md` |
| `golang.org/x/sync` ya presente | `go.mod:52` (indirecto; `errgroup` no requiere módulo nuevo) |

Dependencias de issue: #14 fue desbloqueada por #7 (JOB-02), #9 (JOB-08) y #11 (JOB-10). #161
(timeout) está en vuelo en ramas `feat/job-timeout-*`: la precedencia se diseña para recibirlo, no
se implementa aquí.

## 3. Specs numeradas

- **S1 — Escritor único por proceso.** Toda mutación del estado del Job originada por el worker
  (heartbeat, inicio de intento, terminal, retry, pausa, skip, confirmación de cancelación,
  expiración del reclamado) pasa por una goroutine `JobWriter` con cola acotada y canal de
  resultado por operación. El predicado CAS de lease + intento sigue siendo la autoridad; el
  escritor solo ordena dentro del proceso y nunca escribe sin él.
- **S2 — Precedencia fail-closed.** Orden: cancelación humana (`cancelling` → confirmar o
  reconciliar) > timeout de ejecución (#161) > lease perdido (no publicar terminal) > resultado
  normal. Tras el cierre terminal no se procesan heartbeats ni otro terminal. Nunca `cancelled`
  sin confirmación del proceso.
- **S3 — Pipeline acotado.** Un reclamador alimenta `chan` de capacidad `concurrency` consumido
  por N ejecutores. El token de admisión (slot + memoria) se adquiere antes del claim y se
  transfiere con el Job; un Job reclamado nunca se descarta por cola llena. La cola del escritor se
  acota a `4 × concurrency`.
- **S4 — errgroup con semántica conservada.** `errgroup.WithContext` agrupa reclamador,
  ejecutores, escritor y supervisor de heartbeats. Error fatal cancela el grupo; error de runner se
  registra y no cancela hermanos (`ErrJobsFailed` en `--once`).
- **S5 — Cierre ordenado.** Parar claim → contabilizar claim en vuelo → cerrar cola → gracia →
  cancelar runs → unir ejecutores, heartbeats y escritor → resultado tipado → cerrar DB. Se
  conservan `drained`/`deadline_exceeded` del contrato A31.2 y nunca se informa drenaje limpio con
  una goroutine propia viva.
- **S6 — Señales.** Primera SIGINT/SIGTERM drena; la segunda cancela runs sin `os.Exit` (el
  cleanup corre). `--once` conserva su semántica y se documenta que no drena por señal.
- **S7 — Sin cambio de semántica.** `ClaimScheduled`, capacidad, `lease_generation`, estados,
  eventos, retry y cancelación quedan intactos. No hay daemon ni escritor global.
- **S8 — Verificación.** Pruebas `-race`, dos conexiones SQLite para carreras
  heartbeat/terminal/cancelación/timeout, detección de fugas y canales sin cerrar, y comparación de
  contención de Claim con A30 sin imponer umbrales.

## 4. Contrato de entrada

- Base de workspace SQLite existente (v16 en esta base; #161 propone v17 y se renumera al integrar).
- `workerpool.Pool` con `Claimer`, `Admission`, `Runner` y `Observer` inyectados; `executeJob`
  compuesto en `cmd/pandorx/worker_cmd.go` con lease, heartbeat, worktree y sinks.
- Contextos de claim, ejecución y gracia ya separados (`pool.go:197-203`).
- Configuración compartida vigente del scheduler; ningún flag nuevo eleva límites compartidos.

## 5. Contrato de salida

- Un `JobWriter` con cola acotada, precedencia documentada y cierre idempotente; cada operación
  devuelve su error (incluidos `ErrLeaseLost` y `ErrCancellationRequested`).
- Un pipeline con reclamador único, cola acotada y N ejecutores que conserva el comportamiento
  observable del worker: mismos estados, eventos, reintentos y pausas.
- Un ciclo de vida con `errgroup` que devuelve el mismo resultado que hoy para `Drain`, `Serve` y
  `ServeGracefully`, más un outcome tipado para el cierre.
- Ninguna goroutine ni canal queda abierto al retornar; la DB se cierra después del pool.
- Pruebas existentes del worker en verde y nuevas pruebas de carrera y fuga.

## 6. Seguridad y resiliencia

- El lease y su generación siguen siendo la única autoridad de escritura; el escritor no relaja
  ningún CAS y no publica resultados de un worker que perdió el Job.
- El escritor no ejecuta trabajo de proveedor ni retiene la cola durante I/O de red: solo
  mutaciones cortas de estado con `busy_timeout` existente. Un heartbeat tiene prioridad sobre un
  terminal en espera para no perder el lease durante la cola.
- Un error fatal del escritor cancela el grupo; los Jobs en vuelo se cierran por el camino de
  cleanup con contexto propio, no se abandonan.
- La cola acotada es la válvula de backpressure: bloquear al productor es preferible a reclamar un
  Job que nadie va a ejecutar.
- Destructive Testing Plan: pruebas en sandbox con SQLite temporal (`t.TempDir`), Jobs sintéticos,
  repositorio real o fake controlable, proveedores falsos y dos conexiones independientes para
  forzar carreras y bloqueos. Se verifica concurrency 1 y N, saturación, cancelación durante claim,
  gracia vencida, cierre de canales y conteo de goroutines antes/después; `-race` en todos los
  paquetes tocados. Ninguna prueba toca bases, Jobs, worktrees ni procesos reales del usuario, y
  cada recurso se limpia incluso al fallar.

## 7. Archivos afectados

- `internal/orchestration/app/workerpool/writer.go` - nuevo escritor único y precedencia.
- `internal/orchestration/app/workerpool/pipeline.go` - reclamador, cola acotada y ejecutores.
- `internal/orchestration/app/workerpool/pool.go` - ciclo de vida con `errgroup` y cierre.
- `internal/orchestration/app/workerpool/*_test.go` - escritor, pipeline, carrera, fuga y gracia.
- `internal/orchestration/app/workerpool/contention_characterization_test.go` - comparación A30.
- `cmd/pandorx/worker_cmd.go` - cableado del escritor, heartbeat, señales y cierre.
- `cmd/pandorx/worker_cmd_test.go`, `worker_lease_integration_test.go` - integración y carreras.
- `cmd/pandorx/worker_admission.go` - semáforo por canal si la prueba justifica el cambio.
- `internal/orchestration/adapters/cli/eventwriter.go` - serialización del sink si se demuestra.
- `go.mod` - promover `golang.org/x/sync` a dependencia directa (sin módulo nuevo).
- `docs/architecture/worker-concurrency.md`, `docs/decisions/0038-worker-concurrency-pipeline.md`,
  `pdd/tasks/worker-concurrency-pipeline.md`, `pdd/progress/worker-concurrency-pipeline.md` -
  este trabajo documental.

## 8. Estado actual verificado

**Ya existe y se reutiliza**

- Pool con modos Drain/Serve/ServeGracefully y contrato de runner único.
- CAS de claim, fencing por generación, capacidad bajo `BEGIN IMMEDIATE` y evento+intento atómicos.
- Cancelación JOB-09, cascada y reconciliación; scheduler JOB-10; retry JOB-08; árbol JOB-11.
- Separación claim/run context del drenaje A31.3 y su verificación A31.6.
- Pruebas `-race` del pool y del worker que pasan en esta base.

**Brechas que este plan cierra**

- B1: varios escritores del estado del Job por proceso (runner, heartbeat, claim, housekeeping).
- B2: heartbeat y terminal se solapan; causa no determinista.
- B3: backpressure implícita, sin reclamador único ni cola acotada.
- B4: ciclo de vida manual (WaitGroup + mutex + contadores), sin `errgroup`.
- B5: watcher del heartbeat sin join y segunda señal sin efecto.
- B6: sinks compartidos sin serialización y sin prueba de intercalado.
- B7: sin pruebas de carrera entre heartbeat/terminal/cancelación/timeout del pipeline nuevo.

## 9. Unidades propuestas (WUs)

### WU1 - Escritor único del estado del Job (S1, S2)

- **Base:** `develop`.
- **Alcance:** `JobWriter`, precedencia y adaptación del runner y del heartbeat.
- **Diseño:**
  - Puerto `JobStateMutator` con las operaciones que el worker ya usa (`StartAttempt`,
    `Heartbeat`, `Complete`, `Fail`, `FailProvider`, `ScheduleRetry`, `PauseNeedsInput`,
    `PauseAwaitingReview`, `Skip`, `ConfirmCancellation`, `ExpireClaimed`) implementado por
    `delegate_jobs.Service`.
  - `JobWriter` con `chan writeOp` acotado (`4×concurrency`), `writeOp{jobID, generation, kind,
    run func(JobStateMutator) error, result chan error}`, mapa de propietario/terminal por
    `(jobID, generation)`, `Submit(ctx, op) error` y `Close(ctx) error` idempotente.
  - Precedencia en el escritor: si el Job ya tiene terminal, rechaza heartbeat y segundo terminal;
    si `Heartbeat` devuelve `ErrCancellationRequested`, marca cancelación y invoca el callback que
    cancela `execCtx`; `ErrLeaseLost` no publica terminal.
  - `worker_cmd.go` usa el escritor para el heartbeat y el defer terminal; la sonda de
    cancelación del defer se convierte en una consulta del escritor.
- **Archivos:** `workerpool/writer.go` (+ prueba), `worker_cmd.go` y pruebas de integración.
- **Estimación:** 450-550 líneas.

### WU2 - Reclamador único, cola acotada y ejecutores (S3)

- **Base:** WU1.
- **Alcance:** pipeline de reclamación y admisión transferida.
- **Diseño:**
  - `admittedJob{job *project.DelegateJob, release func()}`; el reclamador hace
    `Acquire(ctx)` → `Claim` → envía a `chan admittedJob` (cap. `concurrency`); el ejecutor corre y
    llama `release`.
  - Un solo reclamador por pool; los N ejecutores comparten el canal. Al cerrar, el claim en vuelo
    que gane se envía y se ejecuta/limpia; no se abandona.
  - `Drain` y `Serve` comparten el constructor del pipeline; `ErrCapacitySaturated` se reintenta con
    espera cancelable (sin busy loop).
- **Archivos:** `workerpool/pipeline.go` (+ prueba), `pool.go`.
- **Estimación:** 400-500 líneas.

### WU3 - Ciclo de vida con errgroup (S4, S5)

- **Base:** WU2.
- **Alcance:** grupo de goroutines, propagación de errores y contexto de drenaje.
- **Diseño:**
  - `errgroup.WithContext` para reclamador, ejecutores, escritor y supervisor de heartbeats;
    `runCtx` separado para la gracia (equivalente a `WithoutCancel` actual).
  - Errores fatales (claim, escritor, listener) cancelan; errores de runner se acumulan y se
    reportan al final; `Drain` conserva `ErrJobsFailed`, `ServeGracefully` conserva
    `ErrDrainDeadlineExceeded`.
  - `go.mod` promueve `golang.org/x/sync` a directo.
- **Archivos:** `workerpool/pool.go`, `go.mod` y pruebas.
- **Estimación:** 350-450 líneas.

### WU4 - Señales, cierre y sinks (S5, S6)

- **Base:** WU3.
- **Alcance:** política de señales y orden de cierre.
- **Diseño:**
  - Inyectar la fuente de señal para probar: primera = drain; segunda = cancelar runs (nunca
    `os.Exit`); documentar `--once`.
  - Orden explícito: claimer → cola → ejecutores → heartbeats → escritor → outcome → DB; pruebas
    que registren el orden.
  - Serializar `EventWriter` y el append del log del Job solo si la prueba de concurrencia muestra
    intercalado; si no, dejar constancia medida y no añadir un lock.
- **Archivos:** `worker_cmd.go`, `worker_shutdown_signals_*`, `eventwriter.go`, pruebas.
- **Estimación:** 300-400 líneas.

### WU5 - Verificación de carreras, fugas y contención (S8)

- **Base:** WU4.
- **Estado:** completado; la evidencia por criterio está en §13.
- **Alcance:** evidencia final.
- **Diseño:**
  - Carreras con dos conexiones: heartbeat vs terminal, cancelación vs terminal, timeout (cuando
    #161 esté) vs confirmación, cierre de cola vs envío.
  - Helper de fugas por `runtime.NumGoroutine` con reintento acotado (sin dependencia nueva) o
    `goleak` solo si el owner lo aprueba.
  - Repetir `TestSQLiteWorkerContentionByConcurrency` de A30 antes/después y registrar, sin gate.
  - Actualizar la auditoría con los resultados.
- **Archivos:** pruebas de `workerpool` y `cmd/pandorx`, `docs/architecture/worker-concurrency.md`.
- **Estimación:** 250-350 líneas.

## 10. Orden, dependencias y entrega

```
WU1 ──▶ WU2 ──▶ WU3 ──▶ WU4 ──▶ WU5
```

- WU1 primero: el escritor es el contrato que WU2/WU3 consumen.
- WU3 depende del pipeline de WU2 para agrupar goroutines reales.
- WU4 cierra la política de señales sobre el grupo de WU3.
- WU5 mide lo construido; no abre alcance nuevo.
- Cada PR ≤600 líneas contra su base inmediata, con pruebas propias. Ningún PR cierra #14; el
  dictamen final es humano.

## 11. Riesgos

| Riesgo | Mitigación |
|---|---|
| Deadlock por cola del escritor llena o cierre mal ordenado | Capacidad `4×concurrency`; pruebas de cierre; nunca esperar al escritor dentro del proveedor |
| El escritor bloquea por `busy_timeout` y frena a todos | Operaciones cortas, prioridad de heartbeat, contexto con deadline, medir p95 |
| Cambiar la semántica de Drain sin querer | Conservar tests existentes; errores de runner no cancelan hermanos |
| Perder un Job reclamado al apagar | Claim en vuelo se registra y se ejecuta/limpia; prueba dedicada |
| Falsa sensación de límite global | El ADR acota el alcance; los límites compartidos siguen en JOB-10 |
| Doble numeración de ADR con #161 | Nota explícita en el ADR; renumerar al integrar |
| Más complejidad que beneficio | Cada WU mide; A30 sigue siendo la referencia y se repite en WU5 |

## 12. Decisiones y criterios de aceptación

Decisiones para aprobación humana (ADR 0038): alcance del escritor único a un proceso worker;
tabla de precedencia; cola de admisión transferida; `errgroup` sin cancelar hermanos por error de
runner; segunda señal cancela runs sin matar el proceso.

Criterios (#14):

- [x] Diseño del pipeline documentado (reclamador, ejecutores, escritor, cierre ordenado) - cumplido
  por esta auditoría, el ADR y este plan.
- [x] Sin fugas de goroutines ni canales sin cerrar en las pruebas.
- [x] La contienda `SQLITE_BUSY` intra-proceso se reduce o se justifica que no cambia.
- [x] El comportamiento observable del worker se conserva (pruebas existentes en verde).
- [x] `go test -race ./cmd/pandorx/... ./internal/project/...` en verde.
- [x] El hardening P0 no se mezcla en este trabajo (ya está integrado como dependencia).

Evidencia por criterio en §13; el dictamen final de #14 sigue siendo humano.

## 13. Verificación final (WU5): criterio → prueba

| Criterio (#14 / §12) | Prueba o evidencia |
|---|---|
| Diseño del pipeline documentado | `docs/architecture/worker-concurrency.md` §1–§9, ADR 0037 y este plan |
| Sin fugas de goroutines ni canales sin cerrar | `TestDrainJoinsEveryGoroutine`, `TestServeGracefullyJoinsEveryGoroutine`, `TestServeJoinsEveryGoroutineOnStructuralError`, `TestServeGracefullyJoinsEveryGoroutineOnSecondSignal`, `TestServeGracefullyJoinsEveryGoroutineOnGraceExpiry` y `TestJobWriterCloseRacesSubmissionsWithoutLeak` |
| Contención `SQLITE_BUSY` reducida o justificada | `TestSQLiteWorkerContentionByConcurrency` repetido (auditoría §9): p95 a concurrency 8 de 4,24 ms frente a 23,34 ms de A30, sin errores busy devueltos; el reclamador único serializa el housekeeping, la escritura sigue serializada por SQLite |
| Comportamiento observable conservado | `go test -race ./cmd/pandorx ./internal/project/...` en verde; pruebas del pool existentes intactas |
| `go test -race ./cmd/pandorx/... ./internal/project/...` | Mismo comando ejecutado en WU5: pasa |
| Hardening P0 fuera de este trabajo | Sin código de producción ni DDL en el diff de WU5; P0 ya integrado como dependencia |
| Carreras heartbeat/terminal, cancelación/timeout y timeout/lease perdido | `TestJobWriterHeartbeatTerminalRaceAcrossConnections`, `TestJobWriterCancellationOutranksTimeoutAcrossConnections` y `TestJobWriterTimeoutDoesNotPublishAfterLeaseLoss`, con dos conexiones SQLite |

Sin cambios de producción ni DDL en WU5. No hay guía de usuario nueva que actualizar: la política
de señales ya se documentó en WU4 (`pandorx worker --help`, ADR 0037).
