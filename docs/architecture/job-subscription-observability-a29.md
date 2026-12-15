# A29 — Caracterización de observabilidad de suscripción

Fecha: 2026-12-15

Base: `develop` con PR #145, commit `cbe87fb2299d22e3177b9be81839bd7f973dc452`
Alcance: medir y documentar el comportamiento actual. No se cambió código de producción, protocolo, esquema ni configuración.

## Inventario de observabilidad existente

| Área | Evidencia actual | Qué permite observar | Qué no mide |
|---|---|---|---|
| Eventos durables | `delegation_group_events`, consultados por `ListJobEvents` con cursor exclusivo | Transiciones y eventos del Job que quedaron confirmados en SQLite | Tiempo de entrega, demora del consumidor o carga por suscriptor |
| Transporte de suscripción | `job stdio` usa un ticker de 100 ms, lote máximo de 1000, frame máximo de 1 MiB y un frame de salida encolado; hace una lectura durable en cada tick con suscripción activa | El cliente recibe eventos en orden; el cursor de sesión avanza al escribir la notificación | Polls, consultas, latencia o heap no se exponen como métricas de runtime |
| Broker local | Máximo 8 conexiones; timeout de lectura de 30 s y escritura de 5 s | Límites configurados y errores de protocolo en diagnóstico | Contadores de conexiones activas/rechazadas o duración de sesión |
| Cliente durable | Guarda el cursor después de que el callback consumidor acepta el evento | Reanudación desde el último evento aceptado y redelivery si falla antes de guardar el cursor | Contador de redeliveries, reconexiones y demora de aceptación |
| `status --watch` | Lee snapshots/status y eventos por cursor; se despierta por señal o tick | Checkpoints del Job con cursor, estado, actor y causa | Histograma de espera o métricas por consumidor |
| `job wait --group` | Devuelve contadores `database_queries` y `wait_notifications` y uso del coordinador | Consultas y notificaciones observadas por una operación de espera grupal | Carga de los suscriptores stdio ni series temporales compartidas |
| Telemetry | Agrega `step_records` por proveedor, tipo y lens | Tokens y costo reportados por los registros de ejecución | Polling, IPC, sockets, SQLite por suscriptor o latencia de entrega |

Referencias en `develop`: `cmd/pandorx/job_stdio.go`, `job_subscription_broker.go`, `job_subscription_client.go`, `job_events.go`, `job_group_wait.go`, `status_watch.go`, `internal/project/adapters/sqlite/delegate_job_events_sqlite.go`, `internal/shared/platform/sqlite/engine.go` e `internal/orchestration/app/telemetry/service.go`.

Los eventos durables, el estado actual y la telemetry de ejecución son fuentes distintas. No se deben presentar como intercambiables: el evento describe una transición confirmada; un checkpoint aporta el estado/pregunta actual; `step_records` resume uso reportado por proveedores.

## Método reproducible

Comando ejecutado en Linux x86_64:

```sh
go test ./cmd/pandorx -run 'TestJobSubscription(PollQueryCount|ObservabilityReport)$' -count=1 -v
```

Los datos y Jobs viven en `t.TempDir`. El test abre un broker TCP en loopback, crea un único Job sintético, mantiene una suscripción durante 50 transiciones `needs_input → queued`, y mide desde el retorno de `ResumeWithAnswer` (que confirma la transición) hasta que el cliente recibe su evento. Se usan offsets deterministas distribuidos en el intervalo de 0 a 99 ms antes de cada transición para cubrir distintas fases del ticker. Los percentiles usan nearest-rank (`ceil(p*n)`). La medición no establece un gate de rendimiento.

El test de consultas usa `modernc.org/sqlite.NewConnector` envuelto localmente en el test: no registra un driver global ni cambia el camino de producción. Reproduce las comprobaciones realizadas por `OpenReadOnly` y luego llama al repositorio de eventos real. Cuenta 4 llamadas SQL interceptadas: dos búsquedas de tablas en `sqlite_master`, una lectura de `schema_migrations` y el `SELECT` de eventos. Cuenta por separado un `Ping`; en la versión efectiva del driver, `Ping` ejecuta además `select 1`, por lo que son 5 sentencias SQL en total para una base workspace con el esquema actual. El test falla si cambia el conteo interceptado o desaparece el ping, lo que obliga a revisar el informe si cambia ese camino.

La memoria se obtiene con `runtime.ReadMemStats().HeapAlloc` después de dos ticks y GC, comparando 0, 1, 2, 4 y 8 conexiones suscritas contra un broker local y una base sintética. Cada punto se repite tres veces con fixtures ya preparados y se informa la mediana de los deltas con signo. El delta es heap Go retenido por el conjunto de proceso/handlers/clientes en esa muestra; no representa RSS, memoria nativa de SQLite, buffers TCP del kernel ni costo aislado de una conexión.

## Resultados observados

Entorno: `go1.27.5-X:nodwarf5`, SQLite `3.54.1`, `linux/amd64`; intervalo del ticker `100 ms`. Una ejecución del comando anterior produjo:

| Medición | Resultado |
|---|---:|
| Latencia commit → recepción, n=50, p50 | 49.65 ms |
| Latencia commit → recepción, n=50, p95 | 97.38 ms |
| Latencia commit → recepción, n=50, p99 | 100.75 ms |
| Llamadas SQL explícitas contadas por sondeo | 4 |
| Sentencia adicional del `Ping` de modernc SQLite | 1 (`select 1`) |
| Sentencias SQL por sondeo en esta ruta/esquema | 5 |
| Heap retenido delta, 0 suscriptores | 0 B (base) |
| Heap retenido delta mediano, 1 suscriptor | 9,952 B |
| Heap retenido delta mediano, 2 suscriptores | 10,976 B |
| Heap retenido delta mediano, 4 suscriptores | 28,040 B |
| Heap retenido delta mediano, 8 suscriptores | 43,040 B |

Los valores de latencia son compatibles con el polling de 100 ms y se tomaron en un solo host. Los valores de heap son medianas de tres muestras descriptivas y varían con runtime, sistema, actividad concurrente y GC. No deben usarse para prometer límites ni compararse como regresión entre máquinas.

## Coste derivado y límites

El código ejecuta un `ListJobEvents` por cada tick de un suscriptor activo. Cada lectura abre y cierra un lector SQLite; `OpenReadOnly` hace un ping y, en el esquema actual, las tres comprobaciones de tabla/versión antes del `SELECT` de eventos. Por tanto, el coste observado es 5 sentencias SQL por sondeo (4 contadas directamente y el `select 1` que emite el ping). Con el límite actual de 8 conexiones y un tick cada 100 ms, el máximo teórico sostenido si todas están suscritas sería aproximadamente 400 sentencias/s, de las cuales 80/s son los `select 1` de ping. Es una extrapolación del código y límites, no una tasa medida en carga concurrente.

El broker acota conexiones, frames, buffer de salida y tiempos de lectura/escritura, pero no expone counters de conexión, tasa de poll, retraso por cliente, reconexiones, redelivery o memoria. El test no midió RSS ni buffers del kernel. Tampoco hizo carga con ocho consumidores escribiendo eventos de forma sostenida.

## Relación con #13 y seguimiento

La issue [#13 — métricas y observabilidad del runtime](https://github.com/yan2005dris-afk/pandorx-harness/issues/13) continúa abierta para su alcance completo. A29 aporta la línea base del transporte durable de Jobs; no agrega telemetry ni cierra #13. Si se necesita operación de producción, el seguimiento candidato es medir counters de sesión/poll, reconexiones/redelivery y demora de entrega con etiquetas acotadas por transporte; debe revisarse junto a las políticas de retención/redacción de #13 antes de instrumentar.

No se crea una issue nueva: el alcance se superpone al seguimiento existente y la evidencia actual no justifica introducir una API de métricas de runtime.
