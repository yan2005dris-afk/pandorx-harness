# Plan: Hardening P0 del sistema de delegación

Status: progress

## 1. Descripción y alcance

El sistema de delegación persiste Jobs en SQLite (`delegation_jobs`) y los ejecuta con workers independientes que reclaman mediante compare-and-set, renuevan un lease con heartbeat y escriben el resultado al terminar. La auditoría del 2026-12-10 sobre `develop@37b3848` (issues #2–#6) confirmó cinco defectos P0: escrituras sin verificación de propiedad, errores de heartbeat descartados, TTL calculado desde la creación original, deduplicación incompleta y unicidad de idempotencia no garantizada por el esquema.

Este work item corrige esos cinco defectos, añade la migración de esquema correspondiente y las pruebas de regresión concurrentes. La arquitectura existente (SQLite como cola persistente, claim compare-and-set, workers independientes, leases, grupos, linajes) se conserva.

**Objetivo:** que un worker solo pueda escribir mientras posea el lease vigente; que la pérdida de lease detenga la ejecución; que el TTL de cola mida la espera real; que la deduplicación y la idempotencia distingan la configuración efectiva de cada solicitud.

**Fuera de alcance (P1/P2, issues #7–#13):**
- Centralización de la máquina de estados y nuevos estados `retry_wait`, `cancelling`, `cancelled` (JOB-06).
- Separación Job/Attempt y tabla `delegation_attempts` (JOB-07).
- Políticas de reintento con backoff/jitter (JOB-08).
- Flujo completo de cancelación (JOB-09).
- Scheduling multiproveedor, prioridades y fallback configurable (JOB-10).
- Gobernanza de delegaciones anidadas (JOB-11).
- Observabilidad y métricas por intento (JOB-12).
- Cambios de proveedores, modelos, UI/TUI o formato de los comandos de delegación.

Tamaño estimado: L (~500-800 líneas).

Estrategia de entrega: Stacked PRs sobre `develop`.

| PR | Base inmediata | Objetivo | Dependencia | Estimación |
|---|---|---|---|---|
| PR1 | `develop` | S1+S2: fencing tokens, `ErrLeaseLost`, heartbeat que cancela | Ninguna | ~250 líneas |
| PR2 | PR1 | S3: `queued_at`, `started_at`, `heartbeat_at`, TTL y `LastHeartbeat` | PR1 (usa el lease reforzado) | ~180 líneas |
| PR3 | PR2 | S4+S5: `request_hash`, conflicto de idempotencia, índice UNIQUE parcial | PR2 (migración acumulada) | ~220 líneas |
| PR4 | PR3 | S6+S7: migración definitiva, equivalencia de esquemas y suite concurrente | PR3 | ~250 líneas |

Cada PR se revisa e integra en orden; la base del siguiente se actualiza tras integrar el anterior.

## 2. Dependencias previas

### Auditoría de realidad previa (Pre-flight Reality Audit)

Verificada contra el working tree real el 2026-12-10 (`develop@37b3848`, árbol limpio), no contra memoria de sesiones anteriores:

| Elemento asumido | Estado real |
|---|---|
| `internal/shared/platform/sqlite/engine.go` | Existe. `workspaceSchemaVersion = 4`. Tabla `schema_migrations(scope, version)`. Migración por versión + `migrateDelegationJobsSchema` por `PRAGMA table_info`. WAL, busy timeout, FK y backup antes de migración de memoria. |
| `internal/shared/platform/sqlite/schema_workspace.go` | Existe. `delegation_jobs` tiene `id, seq, role, provider, model, task, phase, ticket_id, group_id, base_branch, resume, skills, idempotency_key, state, question, user_answer, require_review_approval, result_code, question_details, lineage_id, step_id, output, error, created_at, claimed_by, lease_expires_at, finished_at`. |
| Índices de `delegation_jobs` | `idx_delegation_jobs_state_seq(state, seq)`, `idx_delegation_jobs_idempotency(idempotency_key)` **parcial no único**, `idx_delegation_jobs_group_seq(group_id, seq)`. Triggers de eventos de grupo sobre INSERT/UPDATE OF state. |
| Claim compare-and-set | Existe: `Claim`/`claimOnce` seleccionan fila reclamable y hacen `UPDATE ... WHERE id = ? AND (estado reclamable)`. |
| Escrituras del worker | `Complete`, `Fail`, `Expire`, `Skip` actualizan solo por `id`. `FailProvider` y `Heartbeat` añaden `state = 'running'`. `PauseNeedsInput` admite `running/queued`. `PauseAwaitingReview` no comprueba estado. |
| Heartbeat del worker | Existe en `cmd/pandorx/worker_cmd.go` y descarta el error (`_ =`). Intervalo `leaseTTL/3` con tope de 1 minuto. |
| TTL de cola | `delegate_jobs.Service.Claim` compara `now.Sub(job.CreatedAt) > s.queueTTL` (`DefaultQueuedTTL = 30m`). `LastHeartbeat` devuelve `lease_expires_at`. |
| Deduplicación implícita | `findExistingQueued` compara rol, tarea, ticket, grupo, rama, resume y revisión. |
| Idempotencia | `Enqueue` transaccional con `INSERT ... SELECT ... WHERE ? = '' OR NOT EXISTS (SELECT 1 ... idempotency_key = ?)`. Sin índice único. |
| Puertos e implementaciones | `delegate_jobs.JobRepository`; `orchestration/app/delegate/ports.go` y `orchestration/adapters/delegation/config.go` declaran `ResumeWithAnswer`; hay mocks en pruebas de `orchestration/adapters/delegation`. |
| Pruebas existentes | `internal/project/adapters/sqlite/delegate_job_repository_sqlite_test.go`, `cmd/pandorx/worker_cmd_test.go`, `internal/shared/platform/sqlite/engine_test.go`, además de pruebas de grupos y worktrees. |

**No existe hoy y es trabajo explícito de este plan:** `lease_generation`, `queued_at`, `started_at`, `heartbeat_at`, `request_hash`, `ErrLeaseLost`, `ErrIdempotencyConflict`, índice UNIQUE de idempotencia y pruebas concurrentes con conexiones SQLite independientes.

Dependencias externas: issues #2–#6. No se añaden librerías: se usan `crypto/sha256`, `encoding/hex`, `encoding/json` y `database/sql` de la biblioteca estándar.

## 3. Specs numeradas

Las specs canónicas están en `pdd/tasks/delegation-hardening-p0.md` § Specs. Resumen verificable:

- **S1 (fencing tokens):** `lease_generation` se incrementa en cada claim; las seis operaciones operativas exigen propietario + generación + estado + lease vigente; 0 filas ⇒ `ErrLeaseLost`. Comprobación: prueba concurrente con dos conexiones y prueba de estado terminal.
- **S2 (heartbeat):** el error se propaga; transitorios con reintento acotado; `ErrLeaseLost` se propaga por canal y cancela el contexto con `context.WithCancelCause`. Comprobación: prueba unitaria con ejecutor falso y verificación de cancelación.
- **S3 (tiempos):** `queued_at` en cada entrada a cola, `started_at`/`heartbeat_at` en claim y heartbeat; TTL desde `queued_at`; `LastHeartbeat` real. Comprobación: tabla de transiciones y prueba de reanudación tras respuesta humana.
- **S4 (huella):** SHA-256 de serialización canónica versionada; incluye proveedor, modelo, skills, fase y configuración efectiva; `findExistingQueued` usa la huella. Comprobación: tabla de pares equivalentes/distintos.
- **S5 (idempotencia):** índice UNIQUE parcial; misma clave+misma huella recupera; misma clave+huella distinta ⇒ `ErrIdempotencyConflict`. Comprobación: dos procesos/conexiones concurrentes.
- **S6 (migración):** mecanismo existente, equivalencia esquema nuevo/migrado, sin pérdida, rollback, read-only e idempotencia. Comprobación: fixture v3/v4 y doble ejecución.
- **S7 (regresión):** S7.1–S7.10 de la task spec. Comprobación: `go test -race`.

Matriz de riesgo de pruebas:

| Riesgo | Evidencia exigida |
|---|---|
| Propiedad del lease / estado compartido | Prueba de concurrencia con conexiones SQLite independientes |
| Contrato del repositorio y de la CLI del worker | Prueba de contrato de las firmas y errores |
| Migración de esquema | Prueba de rollback, doble migración y equivalencia nuevo/migrado |
| Pérdida de lease durante ejecución | Prueba de cancelación con ejecutor falso |
| Hashing de solicitudes | Prueba de tabla (equivalencia, diferencia por campo, determinismo) |
| Rendimiento de la deduplicación | Se apoya en el índice existente; sin benchmark por no ser ruta caliente medida |

## 4. Contrato de entrada

**Enqueue.** `delegate_jobs.Service.Enqueue(ctx, *project.DelegateJob)`:
- Campos usados para la huella: `Role`, `Provider`, `Model`, `Task`, `Phase`, `TicketID`, `GroupID`, `BaseBranch`, `Resume`, `Skills`, `RequireReviewApproval` y la configuración efectiva de ejecución que ya transporta el Job.
- `IdempotencyKey` opcional; vacía mantiene el comportamiento actual.
- `State` vacío ⇒ `queued`. `CreatedAt` vacío ⇒ `now`. `queued_at` ⇒ `now`.
- Validaciones: `Role` y `Task` no vacíos (las actuales); skills serializadas de forma determinista.

**Claim.** `Claim(ctx, claimedBy string, leaseTTL time.Duration)`:
- `claimedBy` vacío ⇒ `worker-<unix>` (comportamiento actual). `leaseTTL <= 0` ⇒ 30 min.
- Devuelve el Job con `ClaimedBy` y `LeaseGeneration` de la generación reclamada.

**Lease (nuevo value object).** `delegate_jobs.Lease{JobID, WorkerID string; Generation int64}` construido por el worker a partir del Job reclamado y pasado a:
```go
Complete(ctx, lease, lineageID, stepID, output, finishedAt)
Fail(ctx, lease, errorMessage, finishedAt)
FailProvider(ctx, lease, lineageID, code, message, finishedAt)
Heartbeat(ctx, lease, leaseExpiresAt)
PauseNeedsInput(ctx, lease, question, lineageID, stepID)
PauseAwaitingReview(ctx, lease, lineageID, stepID, output)
```

**Operaciones administrativas/humanas.** Sin cambios de firma: `ResumeWithAnswer(ctx, id, answer)`, `Expire(ctx, id, reason, finishedAt)`, `Skip(ctx, id, reason, finishedAt)`.

**Heartbeat del worker.** Intervalo `leaseTTL/3` con tope de 1 minuto (actual). Entrada: contexto de ejecución, lease vigente y reloj. Salida: canal de error consumido por el ejecutor.

**Migración.** Entrada: ruta de la base (`$PANDORX_DB` o `.pandorx/pandorx.db`), versión de esquema actual y modo read-only opcional. Sin parámetros nuevos en la CLI.

## 5. Contrato de salida

Matriz de errores de las operaciones afectadas:

| Operación | Condición | Resultado |
|---|---|---|
| Escritura operativa del worker | Lease vigente, propietario y generación correctos | `nil`; mutación aplicada |
| Escritura operativa del worker | Generación/Propietario obsoletos, lease expirado o estado no ejecutable | `ErrLeaseLost`; **sin mutación** |
| Escritura operativa del worker | Job inexistente | `ErrLeaseLost` (no se filtra existencia) |
| `Heartbeat` | Job ya no está en `running` o el lease venció | `ErrLeaseLost` |
| `Enqueue` | Misma clave + misma huella | Job existente, `nil` |
| `Enqueue` | Misma clave + huella distinta | `ErrIdempotencyConflict` |
| `Enqueue` | Sin clave, huella ya en cola | Job existente (dedup implícita), `nil` |
| `Enqueue` | Sin clave, huella nueva | Inserción, `nil` |
| `ResumeWithAnswer` | Job en `needs_input` | Transición a `queued`, `queued_at = now` |
| `ResumeWithAnswer` | Otro estado | `ErrNotFound` (comportamiento actual) |
| `Expire`/`Skip` | Estado terminal | Error de transición; estado intacto |
| Migración | Éxito | Versión de esquema actualizada, filas conservadas, índices presentes |
| Migración | Duplicados de idempotency_key | Aborta con reporte; no borra filas |
| Migración | Fallo | Rollback; versión y datos sin cambios |

No se añaden estados nuevos al Job en esta fase: `queued`, `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired`, `skipped` se mantienen. El linaje conserva su ciclo de vida separado.

## 6. Seguridad y resiliencia

- **Hashing:** SHA-256 sobre serialización canónica con prefijo de versión (`pandorx.delegation.request/v1`). Se almacena el hex; nunca la solicitud cruda. La normalización de skills y de campos vacíos se documenta y se fija con pruebas de determinismo.
- **Autorización:** la propiedad del lease se verifica en el predicado SQL (defensa en profundidad), no solo en Go. Un worker sin lease no puede completar, fallar, pausar ni renovar.
- **Inyección:** todas las consultas siguen siendo parametrizadas; `request_hash` y los IDs nunca se interpolan en SQL.
- **Timeouts:** TTL de lease (30 min por defecto), intervalo de heartbeat (`leaseTTL/3`, tope 1 min), propagación de cancelación al proceso del agente y al contexto de ejecución.
- **Rollback:** migración transaccional; backup previo cuando haya pasos destructivos; reporte de duplicados antes del índice UNIQUE; ninguna fila se elimina en silencio.
- **Contención SQLite:** se conserva WAL, busy timeout y reintento de `locked`/`busy` en el claim; las nuevas escrituras no introducen transacciones largas.

### Plan de pruebas destructivas (Destructive Testing Plan)

La Sección 7 toca `sqlite`, `schema`, `migration` y estado/lease, por lo que la verificación es destructiva y en sandbox efímero:

- **Sandbox efímero:** cada prueba usa una base SQLite nueva en `t.TempDir()` (o `file:<name>?mode=memory&cache=shared` cuando se necesite compartir), nunca `~/.pandorx` ni datos reales.
- **Rollback:** inyectar un fallo a mitad de migración y verificar que la versión de esquema y los datos quedan intactos; repetir la migración después.
- **Read-only:** abrir la base en modo solo lectura y verificar que el motor avisa y no migra; las escrituras del worker fallan de forma limpia.
- **Contención de locks:** dos conexiones independientes compitiendo por claim/enqueue con busy timeout; verificar que no hay doble claim ni doble clave.
- **Stress/concurrencia:** N goroutines con conexiones separadas reclamando y completando Jobs; `go test -race` obligatorio. Simulación de caída cancelando el contexto a mitad de escritura y reabriendo la base para verificar invariantes.
- **Equivalencia de esquemas:** fixture de base v3/v4 migrado vs. base nueva; comparar columnas e índices con `PRAGMA table_info` e `PRAGMA index_list`/`index_info`.

## 7. Archivos afectados

**Modificar:**
- `internal/shared/platform/sqlite/engine.go` — bump de `workspaceSchemaVersion` y migración de columnas/índice.
- `internal/shared/platform/sqlite/schema_workspace.go` — columnas nuevas en `delegation_jobs` e índice UNIQUE parcial.
- `internal/shared/platform/sqlite/engine_test.go` — equivalencia nuevo/migrado, rollback y read-only.
- `internal/project/domain/delegate_job.go` — campos `QueuedAt`, `StartedAt`, `HeartbeatAt`, `LeaseGeneration`, `RequestHash`.
- `internal/project/app/delegate_jobs/job_repository.go` — `Lease`, `ErrLeaseLost`, `ErrIdempotencyConflict` y firmas operativas.
- `internal/project/app/delegate_jobs/service.go` — TTL desde `queued_at`, paso del lease y huella.
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` — claim con generación, predicados de propiedad, huella, conflicto de idempotencia.
- `internal/project/adapters/sqlite/delegate_child_decisions.go` — `queued_at` al reanudar un hijo.
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite_test.go` — adaptar firmas y cubrir S7.5–S7.8.
- `cmd/pandorx/worker_cmd.go` — heartbeat que propaga errores y cancela la ejecución.
- `cmd/pandorx/worker_cmd_test.go` — S7.4 y limpieza del heartbeat.
- `internal/orchestration/app/delegate/ports.go`, `internal/orchestration/app/delegate/service.go` y `internal/orchestration/adapters/delegation/config.go` — propagar las firmas nuevas.

**Crear:**
- `internal/project/app/delegate_jobs/request_hash.go` — serialización canónica y huella.
- `internal/project/app/delegate_jobs/request_hash_test.go` — determinismo y diferencias por campo.
- `internal/project/adapters/sqlite/delegate_job_lease_test.go` — S1.5, S7.1–S7.3 con conexiones independientes.
- `internal/project/adapters/sqlite/delegate_job_migration_test.go` — S6 y S7.9.

**No se tocan:** proveedores, UI/TUI, esquema de conocimiento, comandos de delegación existentes ni el modelo de grupos/linajes.

## 8. Evidencia (TDD)

Fecha: 2026-12-10. Rama `develop`, working tree sin commit.

| Spec | Prueba de regresión | Paquete |
|---|---|---|
| S1 | `TestLostLeaseCannotWrite`, `TestTerminalJobIsNotRewritten` | `internal/project/adapters/sqlite` |
| S2 | `TestHeartbeatReportsLostLease` | `cmd/pandorx` |
| S3 | `TestResumedJobGetsFreshQueueTTL`, `TestLastHeartbeatReturnsHeartbeatTime`, `TestLifecycleColumnsMigrate` | `internal/project/adapters/sqlite` |
| S4 | `TestRequestHashIsDeterministicAndDiscriminating`, `TestRequestHashNormalizesSkills`; `TestDeduplicationDistinguishesProviderAndModel` | `internal/project/app/delegate_jobs`, `internal/project/adapters/sqlite` |
| S5 | `TestIdempotencyKeyIsUniqueInSQLite`, `TestDuplicateIdempotencyKeysAbortMigration`, `TestDelegateJobIdempotencyAndPauseResume` | `internal/project/adapters/sqlite` |
| S6 | `TestMigratedSchemaMatchesFreshSchema`, `TestLifecycleColumnsMigrate`, `TestDuplicateIdempotencyKeysAbortMigration`; pruebas read-only existentes de `internal/shared/platform/sqlite` | `internal/project/adapters/sqlite`, `internal/shared/platform/sqlite` |
| S7 | `TestTwoWorkersClaimTheSameJobOnce` + las anteriores bajo `-race` | varios |

Comandos y salida real:

```text
$ pandorx plan validate pdd/plan/delegation-hardening-p0.md --strict
Plan pdd/plan/delegation-hardening-p0.md satisfies canonical PDD structure (7 sections present and ordered).

$ CGO_ENABLED=0 go test ./...
exit 0; todos los paquetes ok.

$ go test -race ./internal/project/adapters/sqlite/ ./internal/project/app/delegate_jobs/ ./internal/shared/platform/sqlite/ ./internal/orchestration/adapters/delegation/ ./internal/orchestration/app/delegate/
ok  	github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite	24.454s
ok  	github.com/yan2005dris-afk/pandorx/internal/project/app/delegate_jobs	1.171s
ok  	github.com/yan2005dris-afk/pandorx/internal/shared/platform/sqlite	6.809s
ok  	github.com/yan2005dris-afk/pandorx/internal/orchestration/adapters/delegation	3.040s
ok  	github.com/yan2005dris-afk/pandorx/internal/orchestration/app/delegate	1.037s

$ go test -race ./cmd/pandorx/ -run 'TestHeartbeatReportsLostLease|TestWorkerEnqueueClaimCycle|TestWorkerExecuteJobUnauthorizedFails|TestJobWatch|TestJobChildren|TestJobGroupWait'
ok  	github.com/yan2005dris-afk/pandorx/cmd/pandorx	3.330s
```

Desviaciones registradas respecto al plan:

- `Skip` se protegió con lease (el worker es su único llamador), más estricto que S1.4. `Expire` y `ResumeWithAnswer` siguen siendo administrativas con predicado de estado.
- La reanudación de un Job suspendido durante la revisión usa `ResolveSuspendedJob` (transición administrativa con CAS de estado, sin lease) en lugar de reutilizar `Complete`/`PauseAwaitingReview`, que ahora exigen lease vigente.
- La deduplicación implícita conserva el ámbito por ticket: solicitudes idénticas sin ticket no se fusionan.
- La migración de columnas usa el mecanismo legacy `migrateDelegationJobsSchema`; no se incrementó `workspaceSchemaVersion` porque no hay backfill transaccional nuevo (el de `queued_at` es idempotente y ocurre al añadir la columna).

### Correcciones tras revisión del PR

- El claim obtiene la generación y el propietario mediante `UPDATE ... RETURNING`; la expiración de un job reclamado comprueba el lease.
- El TTL de cola no se aplica a un job `running` recuperado. Las claves antiguas sin huella se rechazan al no poder verificar la equivalencia de la solicitud.
- El heartbeat comunica errores persistentes de SQLite y agota su intento dentro de un plazo acotado para cancelar la ejecución.
- Regresiones: `TestRecoveredRunningJobDoesNotExpireInQueue` y `TestLegacyIdempotencyKeyRejectsDifferentRequest` fallaron antes de la corrección y pasan después; `TestHeartbeatReportsDatabaseFailure` y la expiración con lease perdido también pasan.
- Verificación: `CGO_ENABLED=0 go test -count=1` en los paquetes afectados de SQLite, jobs y orquestación; pruebas seleccionadas de `cmd/pandorx`; y `go test -race` en los casos de lease, TTL, idempotencia y heartbeat: todos pasan.
