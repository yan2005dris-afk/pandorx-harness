# ADR 0049: Búsqueda de memorias léxica (FTS5) y tuning medido de SQLite

- **Status:** Proposed (para aprobación humana)
- **Date:** 2026-12-20
- **Deciders:** Pandorx project owner
- **Work item:** `sqlite-tuning-hybrid-search` (#167)
- **Related:** ADR 0032 (frontera del sistema operativo), ADR 0041 (identidad de conversación), A48 (#82, migraciones, respaldo y recuperación SQLite)

## Contexto

El harness guarda memorias de proyecto y conocimiento técnico en SQLite embebido con dos scopes. La búsqueda de conocimiento usa FTS5 `MATCH` + `bm25()` (`internal/project/adapters/sqlite/knowledge_store_sqlite.go:194-219`); los embeddings vectoriales se retiraron del código. La issue #167 pide evaluar `sqlite-vec` para búsqueda híbrida (BM25 + vector + recencia/importancia) o descartarlo justificadamente, junto con tuning de conexión y mantenimiento.

El driver es `modernc.org/sqlite` v1.61.1: SQLite compilado a Go puro, sin CGO. El proyecto compila con `CGO_ENABLED=0` (`Dockerfile`, `.goreleaser.yaml` y la plantilla de PR). La conexión se abre con WAL, `synchronous(NORMAL)`, `foreign_keys(ON)` y busy timeout de 5 s, sin `cache_size`, `mmap_size` ni `temp_store`.

## Decisión

### D1. Se mantiene FTS5/BM25; `sqlite-vec` se descarta

`sqlite-vec` es una extensión C cargable, pre-v1. Cargarla requiere una build de SQLite con extensiones y CGO, que contradice la elección puro-Go del proyecto; además una búsqueda híbrida necesita un proveedor de embeddings (servicio externo, coste y dependencia de red) para un corpus que hoy cabe de largo en FTS5. La recuperación léxica se queda como la única implementada.

### D2. La alternativa futura queda registrada, no implementada

Si aparece un embedder local, la vía compatible es guardar los vectores como BLOB en la misma base y puntuar en Go, sin extensión C. No se implementa ahora: no hay proveedor local ni evidencia de necesidad.

### D3. Tuning por defecto, medido y configurable

Se aplican por conexión `cache_size=-65536` (64 MiB), `mmap_size=268435456` (256 MiB, solo bases en archivo) y `temp_store=MEMORY`. Medición reproducible con `go test ./internal/shared/platform/sqlite/ -bench 'BenchmarkWorkspaceScan|BenchmarkMemorySearch' -benchmem` (Linux amd64, AMD Ryzen 5 7535HS, 3 corridas de 2 s):

| Workload | Untuned | Tuned | Efecto |
|---|---:|---:|---|
| Scan de 50 MiB del workspace (patrón de listar lineages/jobs) | ~61.7 ms/op | ~53.3 ms/op | ~14% menos tiempo |
| Búsqueda FTS5 + bm25 sobre 100k memorias | ~274 µs/op | ~287 µs/op | Sin mejora (diferencia dentro del ~5%, se declara como no concluyente) |

El tuning se justifica por el scan, que es el patrón de lectura del workspace; en FTS no hay mejora medible y no se presenta como tal. `Config.Tuning` con ceros reproduce el comportamiento previo para volver a medir.

### D4. Mantenimiento al cerrar, best-effort

`(*DB).Maintain` ejecuta `PRAGMA optimize` y `wal_checkpoint(TRUNCATE)`; `Close` lo intenta en bases en archivo escribibles. No se ejecuta `ANALYZE` completo automáticamente (escanea tablas): `optimize` decide con las estadísticas de consulta reales. Un checkpoint bloqueado por otra conexión se reporta y no falla el cierre.

## Consecuencias

- Sin CGO, sin extensión C y sin proveedor de embeddings: la búsqueda sigue siendo léxica y offline.
- El workspace lee más rápido en scans; el beneficio en FTS es nulo y así se documenta.
- La verificación de integridad al restaurar un respaldo sigue siendo de A48 (#82); este ADR no la decide.
- Los PRAGMAs son por conexión y reversibles; el ADR fija la decisión de recall, no el valor exacto del tuning.

## Alternativas consideradas

1. **`sqlite-vec` con embeddings remotos.** Rechazada: extensión C pre-v1, CGO, dependencia de red y de un servicio externo para un corpus pequeño.
2. **Vectores como BLOB con scoring en Go.** Aceptada como futuro (D2), no ahora: no hay embedder local.
3. **Solo tuning sin decidir la semántica.** Rechazada: la issue pide una decisión explícita y el silencio deja la duda abierta.
4. **`ANALYZE` en cada apertura.** Rechazada: escanea tablas y penaliza el arranque; `optimize` es suficiente.
