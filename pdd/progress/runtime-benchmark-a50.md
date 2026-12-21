# Plan: [A50] Benchmark integral del runtime: metodología y baseline

Status: plan
Fecha: 2026-12-20
Issue: [#84](https://github.com/yan2005dris-afk/pandorx-harness/issues/84)
Base: `origin/develop` `c1d4668`
Metodología y baseline: `docs/architecture/runtime-benchmark-a50.md`

## 1. Descripción y alcance

A50 pide una metodología de benchmark por proceso y plataforma (A50.1) y un baseline reproducible de worker y suscripción (A50.2). Esta entrega define la metodología, registra el entorno y mide el camino de datos de la suscripción de eventos con un benchmark de repositorio.

Alcance:

1. A50.1: metodología con entorno, carga, niveles (proceso, suscripción, consulta), métricas y qué no se informa.
2. A50.2: baseline de `BenchmarkJobEventSubscription` (1000 eventos, páginas de 100) y tabla de referencia con los benchmarks SQLite de ADR 0049.

Fuera de alcance: medir CPU/RSS de un worker real ejecutando un Job (no hay proveedor determinista en el CLI; se declara `not measured`) y plataformas no ejecutadas. Extensión 2026-12-21: la latencia extremo a extremo del broker se mide con `BenchmarkJobUnixBrokerEventLatency` (`internal/ipc`), sin cambiar el broker.

Tamaño estimado: S-M (~180 líneas).
Estrategia de entrega: Single PR a develop, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop` `c1d4668`: A11 (#37) caracterizó la admisión y A29 (#55) la observabilidad de la suscripción; existen benchmarks de knowledge search y de reapertura de workspace (`knowledge_ranking_benchmark_test.go:10`; `engine_test.go:1253`). El feed durable de eventos es `delegation_group_events` y lo lee `ListJobEvents` (`delegate_job_events_sqlite.go:134`).

## 3. Specs numeradas

- **S1 - Entorno registrado.** Hardware, SO, Go y commit en cada informe; sin ellos no hay comparación.
- **S2 - Árbol de procesos declarado.** Worker, broker y suscripción son niveles distintos; se mide uno por vez.
- **S3 - Lo no medido se declara.** `not measured`, nunca cero.
- **S4 - Sin metas inventadas.** Se reporta el baseline; las metas se acuerdan después con datos.
- **S5 - Carga temporal.** Bases en `t.TempDir()` con volúmenes declarados; nunca datos del usuario.
- **S6 - Reproducible.** Comando exacto y mediana de `-count=3`.
- **S7 - Comparación honesta.** Cambio porcentual solo si excede el ruido observado; si no, "sin diferencia medible".

## 4. Contrato de entrada

Issue #84; benchmarks existentes y el feed de eventos del Job. No se requiere credencial ni proveedor.

## 5. Contrato de salida

`docs/architecture/runtime-benchmark-a50.md` y `BenchmarkJobEventSubscription` en `internal/project/adapters/sqlite/delegate_job_benchmark_test.go`. Sin cambios de producción y sin cerrar #84.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** base SQLite efímera en `t.TempDir()`; se escribe un fixture de eventos y se lee con el repositorio real. No se tocan Jobs, procesos ni bases del usuario. El benchmark no muta estado fuera de su base temporal.

## 7. Archivos afectados

- `docs/architecture/runtime-benchmark-a50.md`
- `internal/project/adapters/sqlite/delegate_job_benchmark_test.go`
- `pdd/tasks/runtime-benchmark-a50.md`, `pdd/progress/runtime-benchmark-a50.md`
