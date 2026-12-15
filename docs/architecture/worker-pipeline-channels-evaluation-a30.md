# Evaluación del pipeline de workers con canales (A30)

Fecha: 2026-12-15
Base: `develop` en `ee039158c22638bcc12cd15d9de774301d6254c`
Issue: #56; propuesta relacionada: #14

## Resumen

Se caracterizó el workerpool actual con una base SQLite temporal, 32 Jobs sintéticos y concurrencias de 1, 2, 4 y 8. Todas las configuraciones terminaron los 32 Jobs una sola vez y respetaron el máximo configurado de runners. En esta ejecución, el p95 de `Claim` pasó de 0,51 ms en concurrency 1 a 23,34 ms en concurrency 8. No se devolvieron errores busy/locked al caller.

Esto muestra que una mayor concurrencia puede aumentar la cola de escrituras SQLite bajo esta carga sintética. No demuestra que el pipeline de #14 reduzca esa latencia: el candidato no se implementó ni se midió, y la prueba no representa una carga de producción. El resultado no justifica sustituir el worker actual ni cerrar #14.

## Worker actual

- `workerpool.Pool` lanza un worker por slot. Cada uno adquiere admisión, hace `Claim` y ejecuta el Job; al terminar vuelve a reclamar. `Drain` y `Serve` comparten el mismo pool, con distinta duración del ciclo.
- `admissionGate` limita recursos dentro del proceso. Su estado no coordina otros procesos y su disponibilidad se sondea localmente.
- El repositorio SQLite reclama mediante actualización condicional (CAS), conserva `lease_generation` y reintenta ciertos errores busy/locked. Heartbeat y finalización escriben usando la identidad del lease.
- SQLite WAL y `busy_timeout` permiten concurrencia de lectores/escritores, pero la escritura sigue serializada por SQLite. Un límite en memoria o un canal no reemplaza CAS, lease/fencing ni la atomicidad de eventos.
- El heartbeat se ejecuta en una goroutine separada durante la ejecución; el ensayo no mide carga de providers, CPU, consumo de memoria ni eventos de producción.

Referencias: `internal/orchestration/app/workerpool/pool.go`, `cmd/pandorx/worker_admission.go`, `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` e `internal/shared/platform/sqlite/engine.go`.

## Método y resultados

`TestSQLiteWorkerContentionByConcurrency` abre una base vacía bajo `t.TempDir`, inserta 32 Jobs y ejecuta el Pool con concurrency 1/2/4/8. Los runners se sincronizan para hacer heartbeat y completion con escrituras concurrentes. Se registran los tiempos de claims exitosos, claims vacíos, errores devueltos, Jobs únicos, máximo de runners/admisiones y duración total. No hay umbrales de tiempo dependientes de la máquina.

Una ejecución local en Linux, con SQLite temporal:

| Concurrency | Jobs completados / claims únicos | Máximo runners / admisión | Claim exitoso p50 | Claim exitoso p95 | Claims vacíos | Busy/locked devueltos | Duración |
|---:|---:|---:|---:|---:|---:|---:|---:|
| 1 | 32 / 32 | 1 / 1 | 0,408 ms | 0,506 ms | 4 | 0 | 172 ms |
| 2 | 32 / 32 | 2 / 2 | 0,373 ms | 1,112 ms | 8 | 0 | 183 ms |
| 4 | 32 / 32 | 4 / 4 | 0,382 ms | 3,654 ms | 19 | 0 | 279 ms |
| 8 | 32 / 32 | 8 / 8 | 0,672 ms | 23,340 ms | 35 | 0 | 349 ms |

Los tiempos describen una ejecución y sirven como caracterización, no como benchmark estable. Los claims vacíos aumentan porque los slots vuelven a reclamar mientras otros runners siguen activos y al agotarse la cola.

## Comparación con la propuesta #14

| Pieza propuesta | Posible efecto dentro del proceso | Límite / coste |
|---|---|---|
| Reclamador único y canal acotado | Evitar que cada ejecutor compita por `Claim`; limitar Jobs reclamados en espera. | Añade cola y propiedad de shutdown; no reduce por sí solo la serialización de escrituras heartbeat/completion. |
| Ejecutores separados | Mantener trabajo de providers en paralelo después de reclamar. | El Pool ya ejecuta hasta el límite configurado; el beneficio requiere medir carga y latencias reales. |
| Escritor único para lifecycle | Ordenar escrituras que pasan por esa instancia del proceso. | No controla otros procesos ni otros writers; centralizar requiere enrutar todos los cambios y cuidar bloqueos/latencia. |
| Semáforo por canal | Aplicar límites diferenciados a recursos. | El alcance y dueño del presupuesto deben estar definidos; la admisión actual es local. |
| `errgroup` | Simplificar cancelación y propagación de errores en un grupo de goroutines. | Mejora estructural, no una reducción de contención demostrada. |

La evidencia A11 (#37) midió dos procesos con concurrency 2: máximo agregado 4, máximo local 2, ocho Jobs únicos, sin presupuesto global aprobado. Esa evidencia multiproceso no se combina con las latencias de esta prueba intraproceso.

## Decisión y seguimiento

Mantener el worker actual como implementación por defecto y dejar #14 abierta como propuesta. La subida observada de p95 en concurrency 8 justifica conservar una señal para investigar si existe un objetivo concreto de latencia o un presupuesto agregado; por sí sola no determina que canales mejoren el sistema.

Antes de un prototipo de #14, definir una carga representativa, el objetivo medible (por ejemplo p95 de claim o escrituras lifecycle), concurrencia y procesos esperados, y comparar ambos diseños bajo esa misma carga. El prototipo futuro debe conservar CAS SQLite, leases/fencing y atomicidad de eventos; un canal de proceso no es coordinación entre procesos.

## Límites

- El ensayo mide una sola base temporal, un proceso y 32 Jobs sintéticos en una máquina. No generalizar los tiempos.
- Solo se cuentan errores busy/locked devueltos por `Claim`. Los reintentos internos exitosos no se cuentan por separado; su coste puede reflejarse en latencia.
- El runner fuerza una fase sincronizada de heartbeat/completion para hacer observable la concurrencia de escrituras. No representa un provider real ni una mezcla de carga de producción.
- No se implementó ni midió el pipeline con canales. La comparación del candidato es estructural.
- A11 mostró que workers separados se coordinan mediante SQLite CAS; un canal local no crea un límite compartido entre procesos.

## Verificación

- `CGO_ENABLED=0 go test ./internal/orchestration/app/workerpool -run '^TestSQLiteWorkerContentionByConcurrency$' -count=1 -v` — pasa; resultados registrados arriba.
- `CGO_ENABLED=0 go test ./internal/orchestration/app/workerpool -count=1` — pasa.
- `go test -race ./internal/orchestration/app/workerpool -run '^TestSQLiteWorkerContentionByConcurrency$' -count=1` — pasa.
- `go vet ./internal/orchestration/app/workerpool` — pasa.
- `git diff --check` — pasa.
