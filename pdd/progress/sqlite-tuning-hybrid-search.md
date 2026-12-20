# Plan: [SQLITE][P2] Tuning, mantenimiento y búsqueda híbrida para memorias

Status: progress
Fecha: 2026-12-20
Issue: [#167](https://github.com/yan2005dris-afk/pandorx-harness/issues/167)
Base: `origin/develop` `e3e1c4f`

## 1. Descripción y alcance

El harness usa SQLite embebido (driver puro Go `modernc.org/sqlite`) con dos scopes: workspace y knowledge. La issue pide sacar más partido al motor sin cambiarlo: tuning de conexión medido, mantenimiento programado y una decisión documentada sobre búsqueda semántica híbrida. SQLite sigue siendo la elección correcta para un único usuario; no se cambia de motor ni se añade CGO.

Alcance:

1. Aplicar PRAGMAs de rendimiento en todas las rutas de apertura con medición antes/después.
2. Mantenimiento: `optimize`, checkpoint de WAL y política de `ANALYZE`, probado.
3. Decidir y documentar si se implementa `sqlite-vec` o se descarta justificadamente; si se descarta, mantener FTS5/BM25 como recuperación léxica.

Fuera de alcance: cambiar de motor o driver; embeddings remotos o un proveedor de embeddings; migraciones de esquema o nuevas tablas; verificación de integridad en restore (se cruza con A48, #82, y ahí se confirma); cambios de UI.

Tamaño estimado: M (~250-400 líneas con pruebas, más el ADR).
Estrategia de entrega: Single PR a develop, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop` `e3e1c4f`:

| Capacidad | Dónde existe hoy |
|---|---|
| PRAGMAs de conexión | `internal/shared/platform/sqlite/engine.go:211` (WAL, `synchronous(NORMAL)`, `foreign_keys(ON)`, busy timeout 5 s); sin `cache_size`, `mmap_size` ni `temp_store` |
| Pool de conexiones | `engine.go:217-219` (`MaxOpenConns(10)`, `MaxIdleConns(5)`) |
| Búsqueda de conocimiento | `internal/project/adapters/sqlite/knowledge_store_sqlite.go:194-219` (FTS5 `MATCH` + `bm25()`); los embeddings vectoriales se retiraron |
| Respaldo de workspace | `internal/shared/platform/sqlite/workspace_memory_backup.go:15-29` (`VACUUM INTO`) |
| Cierre de la base | `engine.go:1387` (`(*DB).Close`) |
| Driver | `go.mod` `modernc.org/sqlite v1.61.1` (puro Go; el proyecto compila con `CGO_ENABLED=0`) |

A48 (#82) comparte el terreno de backup/restore: la verificación de integridad al restaurar se decide allí y aquí solo se cita.

## 3. Specs numeradas

- **S1 - Tuning medido.**: `cache_size`, `mmap_size` y `temp_store` se aplican en `OpenWithConfig`, `OpenReadOnly` y `OpenReadWrite` para bases en archivo, con valores documentados y una medición reproducible antes/después. Una base `:memory:` conserva su comportamiento.
- **S2 - Configurable con default seguro.**: El tuning es un campo opcional de `Config` con valor por defecto (tuned); un `Config` que no lo pide conserva los valores previos para poder medir el antes.
- **S3 - Comportamiento por defecto intacto.**: WAL, `synchronous(NORMAL)`, `foreign_keys(ON)`, `query_only` en solo lectura y el busy timeout no cambian; las pruebas existentes de `engine_test.go` siguen pasando.
- **S4 - Mantenimiento al cerrar.**: `(*DB).Maintain(ctx)` ejecuta `PRAGMA optimize` y `PRAGMA wal_checkpoint(TRUNCATE)`; `Close` lo intenta en bases en archivo con escritura y no falla el cierre si el mantenimiento falla (se reporta). Solo lectura y `:memory:` no lo hacen.
- **S5 - Sin ANALYZE a ciegas.**: No se ejecuta `ANALYZE` completo en cada apertura (escanea tablas); `PRAGMA optimize` decide con las estadísticas de consulta. Se documenta cuándo un `ANALYZE` manual aporta.
- **S6 - Decisión semántica documentada.**: Un ADR decide entre `sqlite-vec` y mantener FTS5/BM25 con la evidencia del driver puro Go y `CGO_ENABLED=0`, y nombra la alternativa futura (embeddings calculados en Go sobre BLOB) sin implementarla.
- **S7 - Pruebas con volúmenes representativos.**: Las pruebas usan bases temporales en `t.TempDir()` con decenas de miles de filas generadas; nunca la base del usuario.
- **S8 - Reporte honesto.**: La evidencia declara qué se midió, en qué máquina y qué no se probó (p. ej. plataformas no ejecutadas), sin presentar resultados desconocidos como cero.

## 4. Contrato de entrada

Issue #167 leída completa; `engine.go`, `knowledge_store_sqlite.go`, `workspace_memory_backup.go` y sus pruebas; `go.mod` y la configuración de CI (`CGO_ENABLED=0`). No se requiere credencial, proveedor ni servicio externo. No se abren bases del usuario.

## 5. Contrato de salida

Un PR con los PRAGMAs aplicados en todas las rutas de apertura, pruebas que fijan los valores y el comportamiento por defecto, un benchmark reproducible con resultados antes/después registrados en la sección 12, `Maintain`/`Close` probados, y el ADR de la decisión semántica. Sin cambios de esquema, sin nuevas tablas y sin cerrar #167 ni #82 automáticamente.

## 6. Seguridad y resiliencia

Los PRAGMAs son por conexión y no mutan datos; `mmap_size` es un mapeo de solo lectura y no cambia el contenido. `wal_checkpoint(TRUNCATE)` puede devolver "busy" con otra conexión activa: no es error y se reporta. El mantenimiento nunca corre sobre bases abiertas en solo lectura.

- **Destructive Testing Plan:** bases SQLite efímeras en `t.TempDir()` con datos generados; verificar con hash del archivo que el dry de solo lectura no escribe; nunca la base, Jobs, memorias ni procesos reales del usuario. Probar: tuning aplicado en cada ruta de apertura; `:memory:` sin mmap; solo lectura no ejecuta mantenimiento; doble `Maintain` es idempotente; cierre sin excepción si el WAL está ocupado; búsqueda FTS5 sigue devolviendo el mismo orden.
- Sin secretos nuevos: no se guardan prompts ni salidas.

## 7. Archivos afectados

- `internal/shared/platform/sqlite/engine.go`
- `internal/shared/platform/sqlite/engine_test.go` (valores de PRAGMA y mantenimiento)
- `internal/shared/platform/sqlite/engine_bench_test.go` (medición reproducible)
- `docs/decisions/0049-sqlite-tuning-and-recall.md` (nuevo ADR)
- `pdd/tasks/sqlite-tuning-hybrid-search.md`, `pdd/progress/sqlite-tuning-hybrid-search.md`

## 8. Unidades propuestas

### WU1 - Tuning medido de la conexión (S1, S2, S3, S7)
- **Alcance:** `Config` gana `Tuning *SQLiteTuning` (`CacheSizeKB`, `MMapSizeBytes`, `TempStore`); nil aplica el default tuned (`-65536` KiB, 256 MiB, `MEMORY`). Se aplica en el DSN de `OpenWithConfig` y en las URIs de `OpenReadOnly`/`OpenReadWrite`; `:memory:` omite `mmap_size`.
- **Pruebas:** cada ruta de apertura reporta los valores esperados con `PRAGMA`; `:memory:` no fija mmap; un `Tuning` explícito de ceros reproduce el antes.
- **Medición:** benchmark con una base temporal de 50k memorias y una búsqueda FTS5 representativa, comparando tuning tuned contra legacy; los ns/op se registran en la sección 12.

### WU2 - Mantenimiento al cerrar (S4, S5, S7)
- **Alcance:** `(*DB).Maintain(ctx)` con `PRAGMA optimize` y `wal_checkpoint(TRUNCATE)`; `Close` lo invoca best-effort en bases en archivo escribibles (nuevo campo `readOnly`). Documentar `ANALYZE` manual.
- **Pruebas:** tras escribir y cerrar no queda `-wal`; solo lectura y `:memory:` se cierran sin mantenimiento; doble `Maintain` no falla; el mantenimiento no cambia el contenido lógico (hash de filas, no del archivo).

### WU3 - Decisión semántica (S6)
- **Alcance:** ADR 0049: se descarta `sqlite-vec` (extensión C pre-v1; el build es puro Go con CGO deshabilitado y el driver no carga extensiones), se mantiene FTS5/BM25 y se deja como alternativa futura el cálculo de embeddings en Go sobre BLOB si aparece un proveedor local. Sin cambio de código.
- **Pruebas:** no aplica; la evidencia es el ADR y la referencia al código actual.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3 en un solo PR (el ADR es documental). Cada sección se mide con `pdd pr-size` contra `develop` y no supera 600 líneas. La medición de WU1 se publica en la sección 12 antes de pedir merge.

## 10. Riesgos

- **R1 - Tuning que no mejora nada.** Se mide antes/después y si no hay mejora medible se documenta y se mantiene solo lo justificado.
- **R2 - mmap en plataformas raras.** `mmap_size` es una petición, no una obligación: SQLite lo ignora si no puede. Sin cambio de comportamiento.
- **R3 - Checkpoint bloqueado.** Con otra conexión activa el checkpoint retorna busy: se reporta, no se falla el cierre.
- **R4 - Optimize costoso.** `PRAGMA optimize` es acotado por diseño; no se ejecuta `ANALYZE` completo automático.
- **R5 - Decidir semántica sin evidencia.** La decisión cita driver, build y código real; no promete búsqueda vectorial.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el tuning por defecto (`cache_size=-65536`, `mmap_size=256 MiB`, `temp_store=MEMORY`) configurable con ceros para reproducir el antes.
- **D2:** Aprobar el mantenimiento en `Close` (optimize + checkpoint truncate) solo en bases escribibles y en archivo.
- **D3:** Aprobar descartar `sqlite-vec` en ADR 0049 y mantener FTS5/BM25, dejando embeddings en Go como alternativa futura.
- **D4:** No cerrar #167 ni #82 automáticamente.

## 12. Estado final y verificación

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/sqlite-tuning-hybrid-search.md` | passed |
| Valores de PRAGMA | Sí | `go test ./internal/shared/platform/sqlite/ -run 'TestOpenAppliesDefaultTuning\|TestOpenWithoutTuning\|TestOpenInMemorySkipsMMap\|TestOpenRejectsInvalidTuning'` | passed |
| Mantenimiento | Sí | `go test ./internal/shared/platform/sqlite/ -run 'TestMaintain'` | passed |
| Medición | Sí | `go test ./internal/shared/platform/sqlite/ -bench 'BenchmarkWorkspaceScan\|BenchmarkMemorySearch' -benchmem -count=3` | passed: scan ~61.7 ms → ~53.3 ms; FTS ~274 µs → ~287 µs (sin mejora, declarada) |
| Tamaño del PR | Sí | `pandorx pdd pr-size --base origin/develop --head HEAD` | pending (commit) |

## 13. Mapa criterio de aceptación de la issue -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| PRAGMAs aplicados y documentados con medición antes/después | `TestOpenAppliesTuning`, benchmark + sección 12 | WU1 |
| Decisión documentada sobre búsqueda semántica | ADR 0049 | WU3 |
| Mantenimiento programado y probado | `TestMaintain*` + cierre sin `-wal` | WU2 |
| Pruebas con bases temporales y volúmenes representativos | fixtures de 50k filas en `t.TempDir()` | WU1, WU2 |
| Comportamiento por defecto intacto | `engine_test.go` existente + `TestOpenReadOnly*` | WU1, WU2 |
