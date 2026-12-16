# Plan: [#8] Separar identidad persistente de Job y Attempt

Status: progress

## 1. Descripción y alcance
Completar el issue #8 (JOB-07) más allá de la identidad mínima incorporada por A13/PR #106. A13 ya crea un Attempt durable por cada claim aceptado y mantiene `lease_generation` como fencing token independiente. El trabajo pendiente es que Attempt conserve los metadatos estructurados de cada ciclo de ejecución, mientras Job mantiene la solicitud estable y su snapshot/resultado terminal actual.

La propuesta usa tres Work Units apiladas: (1) contrato y persistencia/migración; (2) lifecycle, escrituras y fencing de Attempts; (3) compatibilidad de lecturas, verificación integrada y documentación. Cada Work Unit debe quedar en ≤600 líneas contra su base inmediata; medir antes de avanzar. Si un corte no cabe, detenerse y proponer subdivisión sin reducir criterios.

Cada claim aceptado, incluidos reclaim por lease vencido y claim tras reanudación humana/de revisión, crea un Attempt nuevo. La reanudación puede conservar el mismo lineage, pero no reutiliza ni sobrescribe el Attempt anterior. Job conserva el estado actual y el resultado terminal compatible. Attempt guarda metadatos, nunca copia contenido sensible de la ejecución.

Fuera de alcance: cambiar protocolo A24/A25, añadir reintentos/backoff, fallback de proveedor, cambiar la máquina de estados Job, rediseñar cancelación, almacenar prompts/outputs/logs/error bruto, backfill inferido, cerrar issue #8 o retirar el broker/STDIO.

Tamaño estimado: XL en conjunto; cada Work Unit debe ser ≤600 líneas.
Estrategia de entrega: Work Units apiladas sobre `develop`; WU1 contrato/schema, WU2 writers y lifecycle, WU3 compatibilidad y verificación integrada. No abrir/publicar PR ni ejecutar reviewer automático sin instrucción posterior.

## 2. Dependencias previas
- Issue #7 (centralizar estados del Job) está cerrada; PR #86 (`ecf3732`) está integrado.
- A12 auditó el modelo previo; A13/PR #106 ya agregó `delegation_attempts`, `AttemptID` y claim atómico en schema v7.
- Conservar fencing `lease_generation`, predicados de propiedad del lease y journal durable existente.
- No existe un plan aprobado encontrado para completar el alcance restante de #8; este documento es propuesta para revisión humana.

## 3. Specs numeradas
- **S1 — Contrato Job/Attempt:** Job es la solicitud estable y conserva snapshot/resultado terminal actual. Attempt representa un ciclo de claim aceptado con identidad inmutable, número/generación, worker, proveedor/modelo efectivos y referencias al lineage/step. Los IDs de Attempt son únicos por Job y Attempt number; preservar `lease_generation` como fencing independiente.
- **S2 — Lifecycle y datos por Attempt:** registrar estado propio y tiempos de claim/inicio/finalización. Guardar código de resultado/error sanitizado y referencias de lineage/step cuando existan; no guardar task/prompt, pregunta/respuesta, output, logs o texto bruto de error. Definir transiciones de Attempt sin ampliar estados de Job.
- **S3 — Creación/actualización atómica:** crear Attempt dentro del claim ganador; no crear fila para claim perdedor. Transiciones de Job, Attempt y evento durable aplicable se confirman juntas. Cada writer operativo verifica Job ID, Attempt ID, worker, generación y lease vigente; Attempt antiguo no puede modificar snapshot actual.
- **S4 — Semántica de recuperación/reanudación:** cada claim exitoso inicia Attempt nuevo, incluidos reclaim y reanudación humana/de revisión. Un resume puede conservar lineage, pero apunta al Attempt nuevo. No fabricar Attempts para Jobs legacy; no sobrescribir ni borrar los previos.
- **S5 — Migración/compatibilidad:** migrar workspace v7→v8 conservando la tabla/filas A13; filas legacy sin Attempt permanecen así. No cambiar JSON-RPC/STDIO/IPC ni contratos externos del Job; preservar lecturas actuales y actualizar consumidores solo dentro de los archivos aprobados en Section 7.
- **S6 — Verificación:** esquema fresh/migrated equivalente, migración sin backfill, claim/reclaim/resume, escrituras terminales, errores de lease perdido, rollback transaccional y concurrencia con conexiones SQLite independientes; race en rutas concurrentes y suites afectadas.

## 4. Contrato de entrada
Entrada: Job existente, comando Claim/lease y datos de ejecución disponibles en los callers actuales. El repositorio SQLite es dueño de la creación/transición atómica de Attempt. La inspección confirmó que `worker_cmd.go` forma la petición de ejecución con Job Provider/Model, mientras el resultado de delegación expone Provider/Model determinados. Por ello el claim deja estos campos NULL y WU2 los guarda desde el resultado; nunca se etiqueta la configuración solicitada como efectiva sin evidencia. `claimed_at` no equivale a inicio del proveedor; `started_at` se registra solo cuando el caller puede confirmar inicio real. Si un error ocurre antes, esos valores permanecen NULL.

## 5. Contrato de salida
Job y APIs existentes conservan identidad y snapshot actual compatibles. Cada claim ganador expone Attempt ID y conserva una fila histórica independiente con estado, tiempos, worker, proveedor/modelo efectivos, resultado sanitizado y referencias disponibles. Fencing y eventos durables existentes se preservan. Migración idempotente y segura v7→v8 sin inventar historial. Cada WU ≤600 líneas; límite estricto.

## 6. Seguridad y resiliencia
- No persistir task/prompt, pregunta/respuesta, output, logs, secretos ni error bruto en Attempt; usar códigos y referencias existentes.
- Las escrituras del Attempt se protegen con los mismos predicados CAS y el fencing de Job. Lease perdido falla cerrado y no altera estado actual ni historial.
- La migración conserva datos, no deduce claims pasados desde eventos incompletos y tolera Jobs legacy sin Attempts.
- Pruebas solo con SQLite temporal, Jobs sintéticos y dos conexiones independientes.

## 7. Archivos afectados
- `internal/project/domain/delegate_attempt.go`
- `internal/project/domain/delegate_job.go`
- `internal/project/app/delegate_jobs/job_repository.go`
- `internal/project/app/delegate_jobs/service.go`
- `internal/project/adapters/sqlite/delegate_job_events_sqlite.go`
- `internal/project/adapters/sqlite/delegate_job_events_test.go`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`
- `internal/project/adapters/sqlite/delegate_job_lease_test.go`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite_test.go`
- `internal/project/adapters/sqlite/delegate_job_schema_equivalence_test.go`
- `internal/shared/platform/sqlite/schema_workspace.go`
- `internal/shared/platform/sqlite/engine.go`
- `internal/shared/platform/sqlite/engine_test.go`
- `internal/shared/platform/sqlite/delegation_group_events_migration_test.go`
- `internal/shared/platform/sqlite/legacy_memory_migration_test.go`
- `internal/shared/platform/sqlite/project_memory_migration_test.go`
- `internal/shared/platform/sqlite/project_memory_ranking_migration_test.go`
- `internal/shared/platform/sqlite/workspace_memory_readonly_test.go`
- `cmd/pandorx/worker_cmd.go` (solo si se necesita capturar proveedor/modelo efectivos; confirmar en WU1 y detenerse si requiere ampliar alcance)
- `cmd/pandorx/worker_cmd_test.go` (adaptador de repositorio usado por pruebas de concurrencia del worker)
- `cmd/pandorx/worker_worktree_test.go` (adaptador que inyecta fallo de persistencia en pruebas de checkpoint)
- `cmd/pandorx/worker_lease_integration_test.go` (adaptador que inyecta fallo de heartbeat para probar cancelación del proveedor)
- `pdd/progress/separate-job-attempt-a08.md`
- Este PDD padre y `pdd/tasks/separate-job-attempt-a08.md`

Las rutas se ampliaron tras detectar cinco pruebas compartidas que fijaban el número de schema v7, y ahora tres adapters de pruebas del worker deben reenviar la nueva capacidad opcional `AttemptLifecycleRepository`. Si aparece cualquier ruta adicional, detenerse antes de editarla y ajustar Section 7.

## 8. Verificación y evidencia
- WU1: confirmar writers/callers y registrar contrato efectivo, revisar esquema v7, opciones y límites; sin producción hasta aprobación del PDD.
- WU2: pruebas focalizadas de claim, reclaim, resume, terminales y fencing; migración/equivalencia; race y SQLite multiproceso según los criterios afectados.
- WU3: paquetes afectados, `go vet`, formato, `git diff --check`; CI de PR según gates vigentes.
- Medir cada unidad con `pandorx pdd pr-size` contra la base inmediata real. Máximo 600 líneas, incluidos archivos nuevos y PDD. No iniciar la siguiente WU si se excede.
- Actualizar PDD con comandos, resultados, enlaces CI, límites y decision log. No afirmar gates no ejecutados.

### WU1 — Contrato persistido y migración v7→v8

- La inspección estática confirmó que `worker_cmd.go` compone la petición con Job Provider/Model y que `delegate.Result` expone Provider/Model resueltos. Por eso los nuevos Attempts comienzan con esos campos NULL; WU2 los rellenará desde el resultado de ejecución y no etiquetará la solicitud como configuración efectiva.
- Se amplió `DelegateAttempt` con número, estado, proveedor/modelo, tiempos de ejecución/finalización, códigos sanitizados y referencias de lineage/step. El claim registra el número de Attempt igual a su generación de lease actual (ambos avanzan una vez por claim aceptado); las escrituras de lifecycle quedan para WU2.
- La migración preserva ID, Job, worker, generación y fecha de claim de v7; asigna `attempt_number = lease_generation`, marca metadatos históricos no recuperables como `legacy_unknown`/NULL y no infiere proveedor, modelo ni resultado. Fallo de migración revierte schema version y cambios juntos.
- Se actualizaron cinco pruebas compartidas que esperaban schema v7 a v8 y se añadió cobertura explícita de migración v7 preservando un Attempt sin fabricar metadatos.

| Spec IDs | Check | Resultado observado | Estado |
|---|---|---|---|
| S1-S5 | `go test ./internal/shared/platform/sqlite -run '^(TestWorkspaceV6MigratesAttemptTableWithoutBackfill|TestWorkspaceV7MigratesAttemptMetadataWithoutInferringHistory|TestMigratedSchemaMatchesFreshSchema)$' -count=1` | Exit 0; paquete `ok` (0.038s). | passed |
| S1-S5 | `go test ./internal/project/adapters/sqlite -run '^TestClaimAttemptsPersistAcrossReclaimAndResume$' -count=1` | Exit 0; paquete `ok` (0.020s). | passed |
| S1-S5 | `go test ./internal/shared/platform/sqlite -count=1` | Exit 0; paquete `ok` (0.376s). | passed |
| S1-S5 | `go test ./internal/project/adapters/sqlite -count=1` | Exit 0; paquete `ok` (1.775s). | passed |
| S1-S5 | `gofmt -w` sobre los 11 archivos Go del corte | Exit 0; sin error. | passed |
| S1-S5 | `git diff --cached --check` | Exit 0; sin diagnósticos. | passed |
| S1-S5 | Tamaño WU1 contra `develop`, snapshot stageado (`git diff --cached --numstat develop`) | 13 archivos, 341 adiciones + 21 eliminaciones = 362/600 líneas. | passed |
| S1-S5 | `pandorx pdd pr-size --base develop --head HEAD` tras commit local `2f7e70a` | merge-base `62b1791a`; 341 adiciones + 21 eliminaciones = 362/600 líneas. | passed |
| S1-S6 | `go test ./internal/project/adapters/sqlite ./internal/project/app/delegate_jobs -count=1` | Exit 0; ambos paquetes `ok`. | passed |
| S2-S4 | Pruebas dirigidas de lifecycle, persistencia de metadatos efectivos, sanitización, rollback y pausa/reclaim | Exit 0; assertions verifican que Attempt no almacena task/prompt/output/error bruto. | passed |
| S3-S6 | `go test -race ./internal/project/adapters/sqlite -run '^(TestTwoWorkersClaimTheSameJobOnce|TestClaimAttemptsPersistAcrossReclaimAndResume|TestAttemptLifecycleStoresEffectiveMetadataWithoutExecutionContent|TestAttemptFailureStoresSanitizedCodeOnly)$' -count=1` | Exit 0; paquete `ok` (1.757s), con conexiones SQLite independientes. | passed |
| S3-S6 | `go test -race ./cmd/pandorx -run '^TestExecuteJobHeartbeatFailureCancelsProvider$' -count=1` | Exit 0; paquete `ok` (2.377s). | passed |
| S2-S6 | `go test ./cmd/pandorx -count=1` | Exit 0; paquete `ok` (119.438s). | passed |
| S1-S6 | `git diff --check HEAD` | Exit 0; sin diagnósticos. | passed |
| S1-S6 | Tamaño WU2 contra commit inmediato `2f7e70a` (`pandorx pdd pr-size --base 2f7e70a --head HEAD`) | merge-base `2f7e70a`; +285 -23 = 308/600 líneas. Commit local `cb85252`. | passed |
| S1-S6 | WU2 lifecycle writers y fencing | Implementado; el worker inicia Attempt y los cambios finales/pausas cierran su ciclo en la misma transacción que Job/evento. Los campos provider/model solo se guardan cuando `Execute` devuelve esos valores efectivos; crashes previos no los infieren. | passed |
| S1-S5 | `go test ./internal/project/adapters/sqlite ./internal/project/app/delegate_jobs -count=1` | Exit 0; ambos paquetes `ok`. | passed |
| S2-S5 | `go test -race ./internal/project/adapters/sqlite -run '^(TestClaimAttemptsPersistAcrossReclaimAndResume|TestAttemptLifecycleStoresEffectiveMetadataWithoutExecutionContent|TestAttemptFailureStoresSanitizedCodeOnly|TestListAttemptsReturnsOrderedHistoryAndRejectsUnknownJob)$' -count=1` | Exit 0; paquete `ok` (2.170s). | passed |
| S1-S6 | `go vet ./internal/project/... ./cmd/pandorx` | Exit 0; sin diagnósticos. | passed |
| S1-S6 | `go test ./internal/project/... ./cmd/pandorx -count=1` con permisos de red local | Exit 0; todos los paquetes `internal/project` y `cmd/pandorx` `ok`; CLI 120.042s. | passed |
| S1-S5 | `go test ./internal/project/adapters/sqlite -run '^TestListAttemptsReturnsOrderedHistoryAndRejectsUnknownJob$' -count=1` | Exit 0; `ok` (0.015s). Comprueba historia vacía antes del primer claim, orden de reanudación y ErrNotFound para Job inexistente. | passed |
| S1-S6 | `gofmt` y `git diff --check HEAD` | Exit 0; sin diferencias de formato ni whitespace. | passed |
| S1-S6 | Tamaño WU3 contra commit inmediato `cb85252` (numstat del corte completo) | 5 archivos, +107 -2 = 109/600 líneas. | passed |
| S1-S6 | Lectura de compatibilidad | Añadido `ListAttempts` opcional al puerto de aplicación y adapter SQLite. Jobs existentes sin Attempts devuelven historial vacío; Jobs inexistentes mantienen ErrNotFound. Las lecturas actuales de Job no cambian. | passed |

WU3 no altera la superficie externa de JSON-RPC/STDIO/IPC ni copia contenido de ejecución al historial. La suite amplia pasó fuera del sandbox porque dos paquetes usan listeners HTTP locales.

## 9. Revisión y autorización
Este plan está propuesto y requiere aprobación humana antes de código de producción. Tras aprobar PDD, acordar uno de los modos de ejecución requeridos por AGENTS.md. No abrir/publicar PR, no cerrar #8 ni ejecutar reviewer automático sin autorización posterior.
