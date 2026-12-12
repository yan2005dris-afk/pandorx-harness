# Plan: Auditar eventos de grupo y actividad individual (A18)

Status: review

## 1. Descripción y alcance
Auditar eventos de grupo y actividad individual (A18)

Tamaño estimado: S (~50-150 líneas).
Estrategia de entrega: Un PR documental a develop, con evidencia verificable y por debajo del límite de 600 líneas.

## 2. Dependencias previas
- A01 (#27) cerrada
- A04 (#30) cerrada
- A17 (#43) cerrada; issue desbloqueada

## 3. Specs numeradas
- **S1**: Inventariar el modelo de eventos — Trazar los tipos, productores, tablas, claves, cursores e índices de eventos de grupo y por job; identificar si logs y snapshots de estado son almacenes o señales separadas.
- **S2**: Auditar atomicidad y ciclo de vida — Seguir las transiciones de job y eventos hasta sus transacciones SQLite; determinar qué transiciones producen evento, cuándo se emite y qué garantías de atomicidad e idempotencia existen.
- **S3**: Auditar consumidores, retención y datos sensibles — Mapear CLI y consumidores del repositorio, semántica de cursores/paginación, alcance por grupo/job, retención o ausencia de ella y campos potencialmente sensibles; contrastar con pruebas existentes.
- **S4**: Recomendar evolución mínima y registrar evidencia — Documentar brechas y una decisión verificable sobre reutilizar o ampliar el mecanismo sin duplicarlo; definir qué debe abordar A19 para persistir un primer evento durable. No cambiar código de producción ni esquema en A18.

## 4. Contrato de entrada
Base develop en bea69f4 tras merge de A17; issues #27, #30 y #43 cerradas; contratos existentes de DelegateJobEvent, DelegateJobGroupEvent y SQLite.

## 5. Contrato de salida
Documento PDD de auditoría con mapa de productores/consumidores, esquema y cursores, garantías de atomicidad, retención y sensibilidad, pruebas consultadas, limitaciones y recomendación para A19; sin cambios de producción ni esquema.

## 6. Seguridad y resiliencia
Auditoría de solo lectura sobre código, esquema y pruebas. Si se requiere reproducir una observación, usar exclusivamente SQLite y datos efímeros en t.TempDir; no acceder a la base real ni a jobs de usuario.
- Destructive Testing Plan:
  No se planean pruebas destructivas. Cualquier reproducción de fallos o integridad usará una base SQLite efímera aislada, con rollback o descarte del directorio temporal.

## 7. Archivos afectados
- `pdd/tasks/audit-group-events-a18.md`
- `pdd/progress/audit-group-events-a18.md`

## 8. Evidencia verificable

### Aprobación y ejecución
- Plan preparado en `plan/a18-audit-group-events`, desde `develop` actualizado a `bea69f4`.
- Aprobación humana recibida para este plan y para ejecución mediante delegación Pandorx.
- La revisión automática no está autorizada; el resultado requerirá revisión manual después del implementer.
- Política efectiva consultada con `pandorx delegation status`: `allowed=true`, ámbito `global`.
- Perfil efectivo consultado: implementer `antigravity/gemini-3.8-flash-medium`; reviewer `antigravity/gemini-4-argon-medium`. El job real quedó asignado por `role_assignments` a Junie `junie/junie-lite`; Pandorx emitió una advertencia por la diferencia entre ambas resoluciones.
- La primera transición a progreso falló porque los documentos nuevos aún no estaban bajo control de Git; se añadieron y `pandorx pdd move` completó la transición. El ticket se importó al tablero SQLite.
- Issues verificadas en GitHub: A01 #27 cerrada, A04 #30 cerrada, A17 #43 cerrada; A18 #44 abierta y desbloqueada.

### Resultados de auditoría A18

Base revisada: `develop` en `bea69f4ac0763249f3710346c659a03536171217`. La rama de auditoría no difiere de esa base en código de producción; el diff previo contiene únicamente los dos documentos PDD permitidos.

### S1 — Tipos, productores y persistencia
- `internal/project/domain/delegate_group.go:5-30` (`GroupEventJobState`, `GroupEventPRPublished` y códigos de actor/causa) define los tipos como cadenas; `:48-76` (`DelegateJobEvent`, alias `DelegateJobGroupEvent`) define un único DTO. El cursor es el orden durable; los campos describen grupo/job/ticket, estados, lineage, actor/causa, generación de lease o metadatos de PR.
- `internal/shared/platform/sqlite/schema_workspace.go:139-234` (`delegation_jobs`, `delegation_attempts`, `delegation_job_groups`, `delegation_group_events`, `delegation_group_pr_events`) muestra snapshots, intentos, metadatos de grupo, feed y deduplicación como tablas separadas. `delegation_group_events.cursor` es `INTEGER PRIMARY KEY AUTOINCREMENT`; `group_id` y `job_id` son opcionales, no hay FK ni clave de deduplicación del feed, y hay índices `(group_id,cursor)` y `(job_id,cursor)`.
- Productores de eventos de estado: `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:214-267` (`Enqueue`) registra grupo/job y evento `created`; `:343-429` (`claimOnce`) registra el estado de claim/recuperación y el intento; los demás cambios se enumeran en S2. `internal/project/adapters/sqlite/delegate_job_events_sqlite.go:12-23` (`appendJobEventTx`) lee el estado actual y genera la fila `job_state` con `CURRENT_TIMESTAMP`.
- Productor de grupo: `internal/project/adapters/sqlite/delegate_job_group_repository_sqlite.go:146-205` (`RecordPRPublished`) escribe la clave durable `(repository, pr_number, sha)` en `delegation_group_pr_events` y, solo en la inserción nueva, el `pr_published` correspondiente en el feed. El CLI `cmd/pandorx/job_pr_published.go:36-83,103-135` valida el grupo, registra el evento y solo despacha revisión si la autorización está persistida.
- Los logs y snapshots no son ese feed: `DelegateJob` vive en `delegation_jobs` (`internal/project/domain/delegate_job.go:29-138`) y contiene estado actual, tarea, pregunta/respuesta, output y error; `delegation_attempts` conserva cada claim aceptado (`schema_workspace.go:180-187`). Los spans son otro almacén (`internal/orchestration/adapters/sqlite/span_store_sqlite.go:24-68`, tabla `agent_spans` en `schema_workspace.go:280-301`), consultado por `trace_id`, no por el cursor de eventos. Las notificaciones fsnotify de `job wait --group` son señales para volver a leer SQLite, no filas durables (`cmd/pandorx/job_group_wait.go:45-51,91-109`).
- Compatibilidad: `internal/shared/platform/sqlite/engine.go:326-335,423-490` migra la tabla antigua; aunque la rutina de migración declara triggers legacy, el orquestador los elimina en la misma transacción. `internal/shared/platform/sqlite/delegation_group_events_migration_test.go:8-50` verifica conservación del cursor y cero trigger legacy después de migrar.

### S2 — Atomicidad e idempotencia junto a transiciones
- `internal/project/adapters/sqlite/delegate_job_events_sqlite.go:26-49` (`mutateWithEvent`) ejecuta el UPDATE condicional, comprueba filas afectadas, añade el evento y hace commit en la misma transacción; si no hay transición o falla el append, no se confirma. `appendJobEventTx` lee dentro de esa transacción el estado, lineage y generación posteriores al UPDATE; `from_state` lo suministra el productor.
- Los cambios cubiertos incluyen enqueue; claim `queued/running → running` (incluye recuperación de lease); `Complete`, `Fail`, `FailProvider`, expiración queued/claimed y `Skip` (`delegate_job_repository_sqlite.go:432-543`); pausas a `needs_input`/`awaiting_review_approval`, resolución administrativa y respuesta humana (`:654-767`); respuesta de checkpoint (`internal/project/adapters/sqlite/delegate_child_decisions.go:37-45`); solicitud y confirmación de cancelación (`delegate_job_repository_sqlite.go:807-907`). Claim añade intento, estado y evento en la misma transacción (`:381-429`); enqueue incluye grupo/job/evento (`:214-267`); PR dedupe/evento también comparten transacción (`delegate_job_group_repository_sqlite.go:168-203`).
- No se emite evento por heartbeat: `delegate_job_repository_sqlite.go:770-804` solo renueva `lease_expires_at`/`heartbeat_at`. Tampoco hay una fila por texto de tarea/output, span o notificación de filesystem.
- La idempotencia no reside en una clave única del feed. En transiciones, CAS/predicados de estado, lease y generación evitan que una repetición perdedora agregue otro evento; `mutateWithEvent` no emite cuando `RowsAffected` es cero. En enqueue, la clave de job tiene índice único parcial (`schema_workspace.go:174-178`) y el reintento reconciliado no inserta otro evento (`delegate_job_repository_sqlite.go:197-267,573-584`). En PR, la PK `(repository,pr_number,sha)` y `ON CONFLICT DO NOTHING` impiden otra fila y otro evento (`schema_workspace.go:226-234`, `delegate_job_group_repository_sqlite.go:173-203`). El cursor por sí solo no deduplica eventos arbitrarios.

### S3 — Consumidores, cursores, retención, sensibilidad y pruebas
- `ListJobEvents` filtra por `job_id`, exige `cursor >= 0`, usa `cursor > afterCursor`, orden ascendente, límite por defecto 1000 y máximo 10000 (`delegate_job_events_sqlite.go:63-92`). `ListGroupEvents` exige grupo existente, filtra por `group_id` con la misma semántica y límites (`delegate_job_group_repository_sqlite.go:106-143`). Ambos comparten el cursor global de `delegation_group_events`; el cursor no se reinicia por job/grupo.
- Consumidores identificados: `pandorx job events <job_id> --after --limit` abre el DB read-only y serializa eventos (`cmd/pandorx/job_events.go:11-47`); `pandorx job wait --group ... --cursor ...` consume lotes de 1000, avanza al último cursor y devuelve eventos junto con el snapshot de jobs (`cmd/pandorx/job_group_wait.go:14,27-34,61-89`; flags en `cmd/pandorx/job_cmd.go:318-391,462-467`). No se encontraron otros consumidores de `ListJobEvents`/`ListGroupEvents` en el código revisado.
- Retención: la tabla no tiene expiración/TTL y no se encontró limpieza de filas de eventos en código de producción; la búsqueda de `DELETE/TRUNCATE` encontró solo la preparación de una tabla antigua en la prueba de migración y el drop de la tabla legacy durante migración (`engine.go:468-478`). Por tanto no se observó política de retención; la acumulación queda limitada por el ciclo de vida/gestión externa de la base, no por el feed.
- Sensibilidad: el DTO/event table no persiste `Task`, `Question`, `UserAnswer`, `Output` ni `Error`, pero expone IDs de job/grupo/ticket/lineage, actor y causa, y el feed PR expone repositorio, SHA y URL. Atención: el JSON de `job wait --group` también incluye `Jobs []DelegateJob` (`job_group_wait.go:27-34,74-80`; salida en `job_cmd.go:388-390`), y `DelegateJob` incluye los campos de contenido anteriores (`delegate_job.go:59-109`); por ello el límite de contenido probado para `job events` no se extiende automáticamente al snapshot de grupo. `agent_spans` guarda `input_text`/`output_text`; `NormalizeSpan` aplica redacción de patrones conocidos y límite de 16 KiB, no una garantía de ausencia de otros datos sensibles (`internal/orchestration/app/trace/spans.go:32-33,88-119,122-156`).
- Brecha de consumidor observada: el estado `cancelled` existe (`delegate_job.go:16-26`), pero `groupJobsComplete` solo acepta `done`, `failed`, `expired` y `skipped`, y `groupEventsNeedAttention` no incluye `cancelled` (`cmd/pandorx/job_group_wait.go:121-146`). Una cancelación completada puede dejar el wait de grupo esperando indefinidamente; esto es observación estática, no comportamiento reproducido ni cambio hecho en A18.
- Pruebas existentes revisadas: `internal/project/adapters/sqlite/delegate_job_events_test.go` (`TestJobEventsAreOrderedAndExcludeJobContent`, `TestJobEventAppendFailureRollsBackTransition`, concurrencia de claim y pruebas de cancelación/rollback); `delegate_job_group_repository_sqlite_test.go` (cursor tras reopen y dedupe PR concurrente); `delegate_child_decisions_test.go` (replay obsoleto y rollback de checkpoint); `internal/shared/platform/sqlite/delegation_group_events_migration_test.go`; `cmd/pandorx/job_events_test.go`, `job_group_wait_test.go` y `job_pr_published_test.go`. No hay una prueba de privacidad del JSON del snapshot de grupo ni de grupo completamente cancelado en los casos revisados.

### S4 — Brechas y recomendación mínima para A19
- Hecho observado: ya existe un primer evento durable por job (`created`) y eventos de transición/claim; el mecanismo no representa actividad detallada de agente. Los spans ya guardan detalle por separado y el feed existente ofrece cursor global y consultas por grupo/job. La memoria `journal-durable-de-transiciones-de-jobs` coincide con reutilizar ese feed; no sustituye la evidencia del código.
- Recomendación: A19 debe reutilizar `delegation_group_events`, su tipo/alias y cursores; no crear otro journal ni copiar payloads de spans. Primero elegir un único hito de actividad por job aún no cubierto por las transiciones (sin presuponer aquí el tipo), especificar productor, filtros y consumidor, y asociarlo a `job_id`/`group_id`/`lineage_id`/`lease_generation` cuando estén disponibles. Definir clave de replay/dedupe si el productor puede reintentar, transacción de escritura, orden/paginación y política de campos sensibles/retención; añadir pruebas de reintento, fallo de append/rollback, paginación y ausencia de contenido privado. Tratar la terminación por cancelación de `job wait --group` como brecha separada a resolver por decisión de producto.
- Alcance A18 respetado: no se modificaron producción, esquema ni pruebas; no se cerró issue, abrió PR ni ejecutó revisión automática. Solo se editó este documento permitido de progreso.

### Verificación

- **Specs:** S1-S4. **Required:** yes. **Command:** `pandorx task show 'audit-group-events-a18' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json`. **State:** passed. **Result:** exit 0; ticket `task-audit-group-events-a18`, status `progress`; `plan_markdown` contains S1-S4 and Section 7 permits only the task and progress documents. **Output link:** local terminal output; no persistent link.
- **Specs:** S4. **Required:** yes. **Command:** `pandorx memory search 'A19 first durable event individual activity reuse delegation_group_events global cursor' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory`. **State:** passed. **Result:** exit 0; returned `journal-durable-de-transiciones-de-jobs`, treated as prior decision rather than source evidence. **Output link:** local terminal output; no persistent link.
- **Specs:** S1-S3. **Required:** yes. **Command:** `go test ./internal/project/adapters/sqlite ./internal/shared/platform/sqlite ./cmd/pandorx -run '^(TestJobEventsAreOrderedAndExcludeJobContent|TestJobEventAppendFailureRollsBackTransition|TestConcurrentConnectionsAppendOnlyWinningClaim|TestCancellationTransitionsAreDurableIdempotentAndAttemptFenced|TestCancellationEventFailureRollsBackAndCompleteRaceHasOneWinner|TestGroupedJobEventsResumeAcrossStateChangesAndDatabaseReopen|TestPRPublishedEventDeduplicatesByRepositoryPullRequestAndSHA|TestResumeInputCheckpointRequeuesMatchingProposalAndAppendsEvent|TestResumeInputCheckpointRollsBackWhenEventAppendFails|TestWorkspaceV5MigratesGroupEventsWithoutLosingCursor|TestJobEventsCommandPaginatesJSONWithoutJobContent|TestJobWaitGroupReturnsAlreadyCompletedGroupWithCursorAndMetrics|TestWaitForGroupWakesOnCompletion|TestWaitForGroupReturnsWhenJobNeedsAttention|TestHandlePRPublishedRequiresExplicitGroupAuthorization|TestHandlePRPublishedUsesStableDispatchKeyAndDeduplicatesEvent|TestHandlePRPublishedFromOtherGroupKeepsOriginalReview)$'`. **State:** passed. **Result:** exit 0; `internal/project/adapters/sqlite` 0.301s, `internal/shared/platform/sqlite` 0.039s, `cmd/pandorx` 0.160s. **Output link:** local terminal output; no persistent link.
- **Specs:** S1-S4. **Required:** yes. **Command:** `git diff --check develop && git diff --numstat develop && git status --short && git diff --name-only develop`. **State:** passed. **Result:** exit 0; no diff-check diagnostics; the only changed worktree file is `pdd/progress/audit-group-events-a18.md`; base diff paths are `pdd/progress/audit-group-events-a18.md` and `pdd/tasks/audit-group-events-a18.md`, both permitted by Section 7. **Output link:** local terminal output; no persistent link.
- **Specs:** S1-S4. **Required:** yes. **Command:** `pandorx pdd pr-size --base develop --head HEAD`. **State:** passed. **Result:** exit 0; `PR diff develop...HEAD (merge base bea69f4ac0763249f3710346c659a03536171217): +75 -0, 75/600 lines`. This command measures committed `HEAD`; the final worktree-inclusive count is recorded in the next check. **Output link:** local terminal output; no persistent link.
- **Specs:** S1-S4. **Required:** yes. **Command:** `git diff --numstat develop | awk '{a+=$1; d+=$2} END {print "worktree diff: +" a " -" d " = " a+d " lines (limit 600)"}'`. **State:** passed. **Result:** exit 0; `+117 -0 = 117 lines`, below 600. The command's source output was `90 0 pdd/progress/audit-group-events-a18.md` and `27 0 pdd/tasks/audit-group-events-a18.md`. **Output link:** local terminal output; no persistent link.
- **Specs:** S1-S4. **Required:** no. **CI job:** none; no PR or CI job was opened/available for this assigned worktree. **State:** not_run. **Reason:** no CI execution was requested or supplied; the reviewer automation was explicitly prohibited. **Output link:** none.

## 9. Revisión

### Memoria del proyecto
- Búsqueda: `pandorx memory search "group events job events SQLite cursor atomic transition retention sensitive fields A18"`.
- Recuperados: `d992accefa827e4b` (A13 y `delegation_group_events_migration_test.go`), `3b01942112a4153f` (A04, comportamiento de `job wait --group` y cursores) y `d3e3b5549662ea3b` (A07, matriz de transiciones). Son antecedentes de ejecución, no decisiones de arquitectura; se usarán como referencias para localizar evidencia, no como sustituto de verificar `develop`.
- La salida de búsqueda de memoria del job citó `journal-durable-de-transiciones-de-jobs` como antecedente relacionado con el journal compartido; una búsqueda independiente no expuso un ID separado de esa decisión. No se trata como evidencia del estado actual del código.

### Veredicto manual

- Revisión manual del informe y del diff contra `develop` completada. Se corrigió la ubicación de la evidencia y verificación a las secciones PDD 8–9 antes de cerrar esta revisión. Sin hallazgos bloqueantes: el cambio incluye únicamente `pdd/tasks/audit-group-events-a18.md` y `pdd/progress/audit-group-events-a18.md`, ambos dentro de Section 7; diff final de 127 líneas después de registrar la revisión manual, por debajo de 600; `git diff --check` limpio.
- Se verificaron en el código las afirmaciones centrales sobre el cursor compartido, el append transaccional y la deduplicación PR. La limitación del wait cuando todos los jobs del grupo terminan como `cancelled` está presentada como observación estática, no como comportamiento reproducido.
- La recomendación de A19 reutiliza el feed existente y distingue evidencia de memoria de evidencia del código. No se ejecutó CI ni reviewer automático; el job Pandorx permanece en `awaiting_review_approval`.
