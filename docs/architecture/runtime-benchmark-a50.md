# Metodología de benchmark del runtime (A50.1) y baseline de suscripción y broker (A50.2)

Issue: [#84](https://github.com/yan2005dris-afk/pandorx-harness/issues/84) (A50)
Base: `origin/develop` `c1d4668`
Actualización del broker: 2026-12-21, rama `feat/a50-broker-latency-benchmark` sobre `origin/develop` `4fcf706`.

## 1. Principios

Un benchmark sin entorno, carga y métricas declaradas no es evidencia. Se registra el hardware, el sistema operativo, el commit y la carga; un resultado no medido se informa como `not measured`, nunca como cero (criterio de A50.1). No se imponen metas que nadie midió (A50.2).

## 2. Qué se mide y sobre qué proceso

| Nivel | Qué es | Cómo se mide |
|---|---|---|
| Proceso `worker` | El pool que reclama y ejecuta Jobs | `go test -bench` del camino de datos o `/usr/bin/time -v` del binario |
| Proceso `broker` | El servidor de suscripción IPC | `BenchmarkJobUnixBrokerEventLatency` (socket Unix temporal) + benchmarks del repositorio de eventos |
| Suscripción | Una conexión con cursor sobre los eventos de un Job | `BenchmarkJobEventSubscription` |
| Consulta SQLite | Una consulta concreta sobre una base temporal | `go test -bench` con `-benchmem` |

El árbol es `CLI → worker/broker → pool/DB → SQLite`; la suscripción es una conexión separada que solo lee.

## 3. Entorno registrado

- Fecha: 2026-12-20.
- Commit base: `c1d4668`.
- Go: `go1.27.5 linux/amd64`.
- CPU: AMD Ryzen 5 7535HS (12 hilos), RAM 14 GiB.
- Carga: repositorio en reposo; los benchmarks usan bases SQLite efímeras en disco.

Un número solo es comparable contra otro tomado en la misma máquina y con el mismo commit o uno que no toque el camino medido.

## 4. Carga

Bases temporales creadas por cada benchmark (`t.TempDir()`), con volúmenes declarados en su comentario (100k memorias FTS, 50 MiB de scan, 1000 eventos de un Job, un Job con transiciones reales y un cliente suscripto en el benchmark del broker). Nunca se usa la base del usuario ni su socket.

## 5. Métricas

- `ns/op`, `B/op`, `allocs/op` del benchmark.
- CPU y RSS pico del proceso cuando se mida el binario: `/usr/bin/time -v` (user/sys, Maximum resident set size) o `/proc/<pid>/status` (`VmHWM`).
- Consultas SQLite: se cuentan con instrumentación de test, no se estiman.
- Latencia de la suscripción: tiempo de una paginación completa con cursor.
- Latencia extremo a extremo del broker: desde que la mutación que publica el evento ya commiteó hasta que el cliente suscripto decodifica la notificación del socket. Se reportan p50/p90/p99 con `b.ReportMetric` (en ms) y el tamaño medio de la notificación por tipo de evento.

## 6. Procedimiento reproducible

```bash
go test ./internal/jobs -run '^$' -bench BenchmarkJobEventSubscription -benchmem -benchtime=2s -count=3
go test ./internal/sqlite -run '^$' -bench 'BenchmarkWorkspaceScan|BenchmarkMemorySearch' -benchmem -benchtime=2s -count=3
go test ./internal/ipc -run '^$' -bench BenchmarkJobUnixBrokerEventLatency -benchtime=30x -count=3
```

El benchmark del broker usa `-benchtime=30x`: cada iteración es un ciclo de tres transiciones reales (claim, pausa por pregunta, respuesta del checkpoint) y produce una muestra por tipo de evento, así que una corrida junta 30 muestras por tipo y el p99 coincide con el máximo observado.

Se toma la mediana de `-count=3`; se descarta una corrida con la máquina cargada por otra tarea.

## 7. Baseline actual (A50.2 parcial: falta CPU/RSS del worker)

| Benchmark | ns/op (mediana) | B/op | allocs/op |
|---|---:|---:|---:|
| `BenchmarkJobEventSubscription` - 1000 eventos, páginas de 100 | ~3.82 ms | 1.79 MB | 26,296 |
| `BenchmarkWorkspaceScan` - scan de 50 MiB, tuned (ADR 0049) | ~53.3 ms | 534 | 14 |
| `BenchmarkWorkspaceScan` - untuned | ~61.7 ms | 546 | 15 |
| `BenchmarkMemorySearch` - FTS5+bm25, 100k memorias, tuned | ~287 µs | 536 | 22 |
| `BenchmarkMemorySearch` - untuned | ~274 µs | 536 | 22 |

Lectura honesta: el tuning ayuda al scan (~14%) y no cambia la búsqueda FTS. La suscripción cuesta ~3.8 µs por evento leído (incluye decodificar la página y su JSON).

Latencia extremo a extremo del broker (`BenchmarkJobUnixBrokerEventLatency`, `-benchtime=30x -count=3`, mediana de 3 corridas, 30 muestras por tipo y corrida):

| Evento | bytes de la notificación | p50 (ms) | p90 (ms) | p99 (ms) |
|---|---:|---:|---:|---:|
| `claimed` | 363.6 | 49.5 | 90.9 | 100.1 |
| `needs_input` | 372.6 | 50.5 | 89.2 | 98.1 |
| `human_answer` | 692.2 | 50.6 | 89.2 | 98.5 |

El `ns/op` del ciclo completo es ~300 ms (tres eventos por ciclo, ~100 ms de reloj por evento contando la espera de fase deliberada): no es una latencia por evento; las latencias medidas son las columnas p50/p90/p99. La notificación de `human_answer` pesa ~1.9× la de `claimed` y su p50 no se separa fuera del ruido: el intervalo de polling de 100 ms domina la latencia, no el payload. El p90 y el p99 quedan pegados al intervalo de 100 ms; lo que lo excede por décimas es ruido de scheduling.

## 8. Lo que no se midió

- **CPU y RSS de un worker real ejecutando un Job:** el CLI no tiene un proveedor determinista de benchmark; medir el worker sin un Job real no representaría el costo del proveedor. `not measured`.
- **Latencia del broker con múltiples suscriptores o backpressure:** el benchmark usa un cliente suscripto, el mínimo que puede leer eventos; la concurrencia entre conexiones (`maxConnections`) no está medida.
- **Windows y macOS:** solo linux/amd64 en esta máquina; los benchmarks corren donde el CI los ejecute y hay que anotar la plataforma.
- **Concurrencia multiproceso:** A11 caracterizó la admisión; este baseline es un proceso.

## 9. Cómo comparar

Antes y después con el mismo commit base como referencia, la misma máquina, el mismo `-benchtime` y la misma carga. Se reporta el cambio porcentual solo cuando excede el ruido observado entre corridas (hoy ~5% en estos benchmarks); si no, se declara "sin diferencia medible".
