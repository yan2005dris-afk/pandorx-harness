# Task: [SQLITE][P2] Tuning, mantenimiento y búsqueda híbrida para memorias

Slug: sqlite-tuning-hybrid-search
Status: active
Date: 2026-12-20
Issue: [#167](https://github.com/yan2005dris-afk/pandorx-harness/issues/167)
Plan: `pdd/plan/sqlite-tuning-hybrid-search.md`

## Context

El harness usa SQLite embebido (driver puro Go `modernc.org/sqlite`) con dos scopes. La issue #167 pide sacar más partido al motor sin cambiarlo: tuning de conexión medido, mantenimiento programado y una decisión documentada sobre búsqueda semántica híbrida (sqlite-vec frente a mantener FTS5/BM25). Hoy se abre con WAL, `synchronous(NORMAL)`, `foreign_keys(ON)` y busy timeout 5 s, sin `cache_size`, `mmap_size` ni `temp_store`; la búsqueda de conocimiento es FTS5 + `bm25()`; el respaldo usa `VACUUM INTO`.

## Specs

S1. Los PRAGMAs de rendimiento se aplican en todas las rutas de apertura con valores documentados y medición reproducible antes/después; `:memory:` conserva su comportamiento.
S2. El tuning es configurable con default seguro; ceros reproducen el comportamiento previo para poder medir el antes.
S3. WAL, `synchronous(NORMAL)`, `foreign_keys(ON)`, `query_only` en solo lectura y el busy timeout no cambian; las pruebas existentes siguen pasando.
S4. `Maintain` ejecuta `PRAGMA optimize` y `wal_checkpoint(TRUNCATE)`; `Close` lo intenta en bases en archivo escribibles y no falla el cierre si el mantenimiento falla. Solo lectura y `:memory:` no lo hacen.
S5. No se ejecuta `ANALYZE` completo en cada apertura; se documenta cuándo uno manual aporta.
S6. Un ADR decide entre `sqlite-vec` y mantener FTS5/BM25 con la evidencia del driver puro Go y `CGO_ENABLED=0`, y nombra la alternativa futura (embeddings en Go sobre BLOB) sin implementarla.
S7. Las pruebas usan bases temporales en `t.TempDir()` con decenas de miles de filas generadas; nunca la base del usuario.
S8. La evidencia declara qué se midió, dónde y qué no se probó, sin presentar resultados desconocidos como cero.

## Out of scope

- Cambiar de motor o driver; embeddings remotos o proveedor de embeddings.
- Migraciones de esquema o nuevas tablas.
- Verificación de integridad en restore (A48, #82).
- Cambios de UI.

## Tasks

- [ ] T1 (WU1): tuning medido de la conexión en todas las rutas de apertura.
- [ ] T2 (WU2): mantenimiento al cerrar (`optimize` + checkpoint) con pruebas.
- [ ] T3 (WU3): ADR 0049 con la decisión sobre búsqueda semántica.

## Log

- L1 (2026-12-20): task y plan scaffolded para el slug "sqlite-tuning-hybrid-search" desde la issue #167.
- L2 (2026-12-20): WU1-WU3 en `feat/sqlite-tuning-maintenance-p2`: tuning por defecto (`cache_size=-65536`, `mmap_size=256 MiB`, `temp_store=MEMORY`) en las tres rutas de apertura, configurable y con ceros para reproducir el antes; `Maintain` (`PRAGMA optimize` + `wal_checkpoint(TRUNCATE)`) invocado best-effort desde `Close` solo en bases escribibles; ADR 0049 decide mantener FTS5/BM25 y descarta `sqlite-vec`. Medición: scan de 50 MiB ~61.7 ms → ~53.3 ms, FTS sin mejora declarada. Sin DDL.
