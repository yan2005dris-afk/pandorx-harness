# Task: Hardening P0 del sistema de delegación

Slug: delegation-hardening-p0
Status: active
Date: 2026-12-10

## Context

La auditoría técnica del sistema de delegación (2026-12-10, rama `develop`, commit `37b3848`) confirmó cinco defectos P0 de correctitud y concurrencia sobre la cola persistente SQLite y los workers:

- **JOB-01** — las escrituras del worker (`Complete`, `Fail`, `FailProvider`, `Heartbeat`, pausas) no verifican propietario, generación de lease, vigencia del lease ni estado actual.
- **JOB-02** — el error del heartbeat se descarta en `cmd/pandorx/worker_cmd.go`.
- **JOB-03** — el TTL de cola se calcula desde `created_at`; un Job reanudado tras una respuesta humana puede expirar de inmediato.
- **JOB-04** — la deduplicación implícita no distingue proveedor, modelo, skills, fase ni configuración efectiva.
- **JOB-05** — la idempotencia se apoya en una inserción condicional, pero el índice de SQLite no es `UNIQUE`.

Este work item corrige exclusivamente esos cinco defectos, su migración de esquema y sus pruebas de regresión. No rediseña el motor de delegación. Issues: #2, #3, #4, #5, #6.

## Specs

**S1. Fencing tokens.** Cada claim MUST incrementar una generación monotónica de lease y toda escritura operativa del worker MUST exigir coincidencia de propietario, generación, estado en ejecución y lease vigente.
- S1.1 `delegation_jobs.lease_generation INTEGER NOT NULL DEFAULT 0`; el claim ejecuta `lease_generation = lease_generation + 1` y entrega la generación al worker.
- S1.2 `Complete`, `Fail`, `FailProvider`, `Heartbeat`, `PauseNeedsInput` y `PauseAwaitingReview` incluyen `claimed_by = :worker`, `lease_generation = :generation`, un predicado de estado válido y `lease_expires_at > :now`.
- S1.3 Si el predicado no afecta filas, la operación devuelve `ErrLeaseLost` sin mutar estado.
- S1.4 `Expire`, `Skip` y `ResumeWithAnswer` son operaciones administrativas o humanas: no exigen lease, pero MUST rechazar estados terminales y conservar sus predicados actuales.
- S1.5 Prueba con dos conexiones SQLite independientes: A reclama, su lease expira, B reclama; A intenta `Complete`, `Heartbeat` y `Fail` y recibe `ErrLeaseLost` sin alterar el estado del Job de B.

**S2. Heartbeat consciente de errores.** El worker MUST NOT descartar errores de heartbeat y MUST cancelar la ejecución cuando el lease se pierda.
- S2.1 `startHeartbeat` propaga el resultado por un canal de error consumido por el ejecutor, que cancela con `context.WithCancelCause`.
- S2.2 Los errores transitorios de SQLite (`locked`/`busy`) se reintentan con presupuesto acotado mientras el lease siga vigente.
- S2.3 `ErrLeaseLost` cancela el contexto de ejecución y termina el proceso del agente.
- S2.4 El motivo de cancelación se registra en el log o evento del Job.
- S2.5 Ningún resultado se publica después de perder el lease.
- S2.6 El goroutine de heartbeat termina sin fugas ni panic al invocar `stopHeartbeat`.

**S3. Tiempos del ciclo de vida.** El Job MUST distinguir creación, última entrada a la cola, inicio de ejecución y último heartbeat.
- S3.1 Columnas `queued_at`, `started_at` y `heartbeat_at` (TIMESTAMP nullable), conservando `created_at`.
- S3.2 Toda transición a `queued` actualiza `queued_at = now`: `Enqueue`, `ResumeWithAnswer`, reanudación por decisión de hijo (`delegate_child_decisions.go`) y cualquier otra ruta de reanudación.
- S3.3 El claim fija `started_at = now` (último inicio) y `heartbeat_at = now`.
- S3.4 `Heartbeat` actualiza `heartbeat_at = now` junto con `lease_expires_at`.
- S3.5 El TTL de cola se calcula desde `queued_at`, con fallback a `created_at` solo para filas legacy sin `queued_at`.
- S3.6 `LastHeartbeat` devuelve `heartbeat_at` (cero si es NULL), no `lease_expires_at`.
- S3.7 La migración inicializa `queued_at = created_at` en filas existentes; `started_at` y `heartbeat_at` quedan NULL cuando no se conocen.
- S3.8 El TTL de cola es independiente del timeout de ejecución; la recuperación de un lease expirado no expira por TTL de cola.

**S4. Huella canónica de solicitud.** La deduplicación MUST comparar la configuración efectiva completa mediante una huella canónica.
- S4.1 `request_hash TEXT`: SHA-256 hexadecimal sobre una serialización canónica versionada (`pandorx.delegation.request/v1`), determinista e inequívoca (campos ordenados y delimitados o JSON canónico), nunca concatenación ambigua.
- S4.2 Incluye `role`, `provider`, `model`, `task`, `phase`, `ticket_id`, `group_id`, `base_branch`, `resume`, `skills` (normalización documentada), `require_review_approval` y la configuración efectiva de ejecución.
- S4.3 `findExistingQueued` compara `request_hash` en lugar de la lista parcial actual.
- S4.4 Solicitudes equivalentes recuperan el Job existente.
- S4.5 Distinto proveedor, modelo o skills produce huellas distintas.
- S4.6 Una solicitud con `idempotency_key` no usa la deduplicación implícita (comportamiento actual preservado) y puede forzar una ejecución nueva.

**S5. Idempotencia garantizada por SQLite.** SQLite MUST garantizar la unicidad de las claves de idempotencia no vacías.
- S5.1 Antes de crear el índice, detectar duplicados (`GROUP BY idempotency_key HAVING COUNT(*) > 1`) y reportarlos; no eliminarlos en silencio.
- S5.2 Índice `UNIQUE` parcial sobre `idempotency_key` no nula y no vacía; el ámbito de la clave (global) queda documentado. Si cambia el ámbito, el índice lo incorpora.
- S5.3 Misma clave + mismo `request_hash` → recuperar el Job original.
- S5.4 Misma clave + `request_hash` distinto → `ErrIdempotencyConflict`.
- S5.5 Clave vacía conserva el comportamiento actual.
- S5.6 Dos procesos concurrentes con la misma clave crean exactamente una fila.

**S6. Migración compatible.** La evolución del esquema MUST ser compatible, transaccional e idempotente.
- S6.1 Usa el mecanismo existente (`schema_migrations`, bump de `workspaceSchemaVersion` y/o `migrateDelegationJobsSchema` por `PRAGMA table_info`).
- S6.2 Una instalación nueva y una base migrada producen el mismo esquema efectivo (columnas e índices).
- S6.3 No se pierde ninguna fila; hay backup previo cuando exista un paso destructivo.
- S6.4 Un fallo a mitad de migración hace rollback y no avanza la versión de esquema.
- S6.5 El modo read-only conserva el aviso actual y no migra.
- S6.6 Ejecutar la migración dos veces es seguro.
- S6.7 La resolución de duplicados de idempotencia queda documentada y es reproducible.

**S7. Pruebas de regresión y concurrencia.** Los cinco defectos MUST tener pruebas que fallen sin el cambio y pasen con él.
- S7.1 Dos workers reclaman el mismo Job: exactamente uno gana.
- S7.2 Un worker antiguo no puede completar, renovar ni fallar tras perder el lease.
- S7.3 Un worker antiguo no modifica un estado terminal.
- S7.4 La pérdida de lease cancela el contexto de ejecución (ejecutor falso).
- S7.5 Un Job reanudado tras respuesta humana no expira por el TTL original.
- S7.6 La deduplicación distingue proveedor, modelo y skills.
- S7.7 Dos enqueues concurrentes con la misma clave producen una sola fila.
- S7.8 La misma clave con `request_hash` distinto produce conflicto.
- S7.9 Un fixture de base v3/v4 migra sin pérdida y con esquema equivalente.
- S7.10 `go test -race` en verde para los paquetes afectados.

## Tasks

- [x] T1 (PR1): S1+S2 — fencing tokens, `ErrLeaseLost` y heartbeat que cancela la ejecución.
- [x] T2 (PR2): S3 — `queued_at`, `started_at`, `heartbeat_at`, TTL corregido y `LastHeartbeat` real.
- [x] T3 (PR3): S4+S5 — `request_hash` canónico, conflicto de idempotencia e índice único parcial.
- [x] T4 (PR4): S6+S7 — migración compatible, equivalencia de esquemas y suite concurrente de regresión.

## Log

- L1: Task scaffolded for slug "delegation-hardening-p0": Hardening P0 del sistema de delegación.
- L2: SDD completado con specs S1..S7 derivadas de la auditoría y verificadas contra `develop@37b3848`. Pendiente de aprobación humana del plan.
- L3: Implementación completada (S1..S7) con evidencia TDD en `pdd/progress/delegation-hardening-p0.md` § 8. `go test ./...` y `-race` en verde. Pendiente de revisión.
