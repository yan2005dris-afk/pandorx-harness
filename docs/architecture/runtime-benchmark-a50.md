# Metodología de benchmark del runtime (A50.1) y baseline de suscripción (A50.2 parcial)

Issue: [#84](https://github.com/yan2005dris-afk/pandorx-harness/issues/84) (A50)
Base: `origin/develop` `c1d4668`

## 1. Principios

Un benchmark sin entorno, carga y métricas declaradas no es evidencia. Se registra el hardware, el sistema operativo, el commit y la carga; un resultado no medido se informa como `not measured`, nunca como cero (criterio de A50.1). No se imponen metas que nadie midió (A50.2).

## 2. Qué se mide y sobre qué proceso

| Nivel | Qué es | Cómo se mide |
|---|---|---|
| Proceso `worker` | El pool que reclama y ejecuta Jobs | `go test -bench` del camino de datos o `/usr/bin/time -v` del binario |
| Proceso `broker` | El servidor de suscripción IPC | Benchmarks del repositorio de eventos + prueba de broker con sockets temporales |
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

Bases temporales creadas por cada benchmark (`t.TempDir()`), con volúmenes declarados en su comentario (100k memorias FTS, 50 MiB de scan, 1000 eventos de un Job). Nunca se usa la base del usuario.

## 5. Métricas

- `ns/op`, `B/op`, `allocs/op` del benchmark.
- CPU y RSS pico del proceso cuando se mida el binario: `/usr/bin/time -v` (user/sys, Maximum resident set size) o `/proc/<pid>/status` (`VmHWM`).
- Consultas SQLite: se cuentan con instrumentación de test, no se estiman.
- Latencia de la suscripción: tiempo de una paginación completa con cursor.

## 6. Procedimiento reproducible

```bash
go test ./internal/project/adapters/sqlite/ -run '^$' -bench BenchmarkJobEventSubscription -benchmem -benchtime=2s -count=3
go test ./internal/shared/platform/sqlite/ -run '^$' -bench 'BenchmarkWorkspaceScan|BenchmarkMemorySearch' -benchmem -benchtime=2s -count=3
```

Se toma la mediana de `-count=3`; se descarta una corrida con la máquina cargada por otra tarea.

## 7. Baseline actual (A50.2 parcial)

| Benchmark | ns/op (mediana) | B/op | allocs/op |
|---|---:|---:|---:|
| `BenchmarkJobEventSubscription` - 1000 eventos, páginas de 100 | ~3.82 ms | 1.79 MB | 26,296 |
| `BenchmarkWorkspaceScan` - scan de 50 MiB, tuned (ADR 0049) | ~53.3 ms | 534 | 14 |
| `BenchmarkWorkspaceScan` - untuned | ~61.7 ms | 546 | 15 |
| `BenchmarkMemorySearch` - FTS5+bm25, 100k memorias, tuned | ~287 µs | 536 | 22 |
| `BenchmarkMemorySearch` - untuned | ~274 µs | 536 | 22 |

Lectura honesta: el tuning ayuda al scan (~14%) y no cambia la búsqueda FTS. La suscripción cuesta ~3.8 µs por evento leído (incluye decodificar la página y su JSON).

## 8. Lo que no se midió

- **CPU y RSS de un worker real ejecutando un Job:** el CLI no tiene un proveedor determinista de benchmark; medir el worker sin un Job real no representaría el costo del proveedor. `not measured`.
- **Latencia extremo a extremo del broker** (escritura de eventos → cliente Unix): cubierta funcionalmente por las pruebas del broker, no medida.
- **Windows y macOS:** solo linux/amd64 en esta máquina; los benchmarks corren donde el CI los ejecute y hay que anotar la plataforma.
- **Concurrencia multiproceso:** A11 caracterizó la admisión; este baseline es un proceso.

## 9. Cómo comparar

Antes y después con el mismo commit base como referencia, la misma máquina, el mismo `-benchtime` y la misma carga. Se reporta el cambio porcentual solo cuando excede el ruido observado entre corridas (hoy ~5% en estos benchmarks); si no, se declara "sin diferencia medible".
