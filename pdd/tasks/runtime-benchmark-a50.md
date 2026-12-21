# Task: [A50] Benchmark integral del runtime: metodología y baseline

Slug: runtime-benchmark-a50
Status: progress
Date: 2026-12-20
Issue: [#84](https://github.com/yan2005dris-afk/pandorx-harness/issues/84)
Plan: `pdd/progress/runtime-benchmark-a50.md`

## Context

A50 pide metodología de benchmark y baseline del runtime. A50.1 queda en `docs/architecture/runtime-benchmark-a50.md` (entorno registrado, niveles, carga, métricas, lo no medido). A50.2 aporta `BenchmarkJobEventSubscription` como baseline reproducible del camino de suscripción.

## Specs

S1. Entorno registrado en cada informe.
S2. Niveles separados: worker, broker, suscripción, consulta.
S3. Lo no medido se declara `not measured`.
S4. Sin metas inventadas: se reporta el baseline.
S5. Bases temporales con volúmenes declarados.
S6. Comando exacto y mediana de `-count=3`.
S7. Cambio porcentual solo si excede el ruido; si no, "sin diferencia medible".

## Out of scope

- CPU/RSS de un worker real con un Job y plataformas no ejecutadas. (La latencia extremo a extremo del broker se agregó como extensión el 2026-12-21.)

## Tasks

- [x] T1 (A50.1): metodología por proceso y plataforma.
- [x] T2 (A50.2): baseline reproducible de la suscripción de eventos.

## Log

- L1 (2026-12-20): task y plan scaffolded para "runtime-benchmark-a50" desde la issue #84.
- L2 (2026-12-20): A50.1 en `docs/architecture/runtime-benchmark-a50.md` y A50.2 en `BenchmarkJobEventSubscription` (~3.82 ms por 1000 eventos en páginas de 100; linux/amd64, Ryzen 5 7535HS). CPU/RSS del worker real declarado `not measured`. Sin cambios de producción.
- L3 (2026-12-21): extensión A50.2 (#84): `BenchmarkJobUnixBrokerEventLatency` mide latencia extremo a extremo del broker Unix (p50 ≈ 50 ms, p90 ≈ 90 ms, p99 ≈ 98-100 ms por evento; el intervalo de polling de 100 ms domina). Solo benchmark y documentación; el broker no cambia.
