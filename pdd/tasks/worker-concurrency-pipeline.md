# Task: Pipeline de concurrencia del worker (WORKER-CONCURRENCY)

Slug: worker-concurrency-pipeline
Status: review
Date: 2026-12-17

## Context

Issue #14: consolidar el pipeline del worker con canales, escritor único del estado del Job,
backpressure explícita, `errgroup` y cierre ordenado. Desbloqueada por JOB-02 (#7), JOB-08 (#9) y
JOB-10 (#11); convive con JOB-09 (#10), JOB-11 (#12), JOB-12 (#13) y el timeout de ejecución (#161,
en vuelo). No sustituye la cola SQLite, no coordina entre procesos y no reemplaza el lease CAS.

Auditoría en `docs/architecture/worker-concurrency.md`; decisiones irreversibles en
`docs/decisions/0038-worker-concurrency-pipeline.md`; plan en
`pdd/progress/worker-concurrency-pipeline.md`. Precedente de caracterización:
`docs/architecture/worker-pipeline-channels-evaluation-a30.md`.

## Specs

S1. Escritor único por proceso worker: toda mutación del estado del Job originada por el worker
pasa por una goroutine serializada con cola acotada y canal de resultado; el predicado CAS de
lease sigue siendo la autoridad y no se relaja.

S2. Precedencia única y fail-closed: cancelación humana (`cancelling`) > timeout de ejecución >
lease perdido > resultado normal; tras el cierre terminal no se escriben heartbeats ni otro
terminal, y nunca se marca `cancelled` sin confirmación.

S3. Pipeline acotado: un reclamador alimenta un canal de capacidad `concurrency` consumido por N
ejecutores; el token de admisión se adquiere antes del claim y se transfiere con el Job; un Job
reclamado nunca se descarta por cola llena.

S4. `errgroup.WithContext` para el ciclo de vida: errores fatales cancelan el grupo; errores de
runner se registran y no cancelan hermanos (`ErrJobsFailed` en `--once`).

S5. Cierre ordenado en señales: parar claim, drenar, gracia, cancelar runs, unir ejecutores,
heartbeats y escritor, resultado tipado y después cerrar la base; se conserva el contrato A31.2.

S6. Señales explícitas: primera señal drena; la segunda cancela runs sin `os.Exit`; `--once`
mantiene su semántica documentada.

S7. Sin cambio de scheduler, lease, estados, eventos, reintentos ni cancelación: `ClaimScheduled`,
`lease_generation`, JOB-08/09/10/11 conservan su semántica.

S8. Verificación `-race`, con dos conexiones para carreras heartbeat/terminal/cancelación/timeout,
sin fugas de goroutines ni canales sin cerrar, y comparación de contención de Claim con A30.

## Tasks

- [x] T1: Auditar el worker, sus goroutines, canales, locks y escritores; documentar en
  `docs/architecture/worker-concurrency.md` y proponer el ADR 0038.
- [x] T2 (WU1): escritor único del estado del Job y tabla de precedencia.
- [x] T3 (WU2): pipeline reclamador único → cola acotada → N ejecutores con token de admisión.
- [x] T4 (WU3): ciclo de vida con `errgroup.WithContext` conservando la semántica de Drain.
- [x] T5 (WU4): cierre ordenado, señales y serialización de sinks compartidos.
- [x] T6 (WU5): verificación de carreras, fugas y contención; actualizar la documentación.

## Log

- L1 (2026-12-17): Task creado desde la auditoría de #14 sobre `origin/develop` `90ad2c2`.
  T1 completado con auditoría, ADR 0038 y plan de WUs; sin cambios de código de producción.
  A30 sigue siendo la única medición de contención y no se repitió.
- L2 (2026-12-18): WU1 completado: `JobWriter` único por proceso (cola `4×concurrency`),
  precedencia cancelación > timeout > lease perdido > resultado, latch terminal y fin del
  solape LIFO con `stopHeartbeat`; sin DDL.
- L3 (2026-12-18): WU2 completado: un reclamador único alimenta una cola acotada de capacidad
  `concurrency` consumida por N ejecutores; el token de admisión (slot + gate de memoria) se
  adquiere antes del claim y lo libera el ejecutor; backpressure explícita, housekeeping del
  claim serializado en el reclamador y cierre ordenado que ejecuta el claim en vuelo; sin DDL.
- L4 (2026-12-18): WU3 completado: reclamador y ejecutores forman un solo `errgroup.WithContext`;
  un error estructural (claim) cancela el grupo, un error de runner se acumula sin cancelar
  hermanos (`ErrJobsFailed` en Drain); el escritor se cierra tras unir ejecutores y heartbeats y
  la DB queda última; `Drain`/`Serve`/`ServeGracefully` conservan su semántica; sin DDL.
- L5 (2026-12-18): WU4 completado: fuente de señales inyectable con política de dos etapas
  (primera SIGINT/SIGTERM drena, la segunda cancela los runs en vuelo sin `os.Exit`, con unión,
  cleanup y resultado tipado `ErrShutdownForced`); `--once` documenta que no instala la política
  (ADR 0038); `EventWriter` y el append del log del Job quedan serializados, con pruebas de
  intercalado concurrente bajo `-race`; sin DDL.
- L6 (2026-12-18): WU5 completado: carreras con dos conexiones SQLite para
  heartbeat/terminal, cancelación/timeout y timeout/lease perdido sobre el escritor único; fugas
  de goroutines verificadas en drenaje, error estructural, segunda señal y gracia vencida;
  contención de Claim repetida frente a A30 (p95 a concurrency 8: 4,24 ms frente a 23,34 ms, sin
  errores busy). Mapa criterio → prueba en el plan §13; `go build`, `go vet` y `go test -race` de
  workerpool, `cmd/pandorx` y `internal/project/...` en verde; sin DDL.
