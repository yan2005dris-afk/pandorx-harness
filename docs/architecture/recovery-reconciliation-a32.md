# Auditoría A32.1: recuperación de leases, checkpoints y worktrees

Issue: [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66) (A32)
Base: `origin/develop` `25cd687`
Dependencias: A01 (#27), A12 (#38), A13 (#39) resueltas en su alcance.

## 1. Alcance y método

Solo lectura: se inspeccionan el repositorio de Jobs, el worker, los checkpoints humanos, la gestión de worktrees y la reconciliación de runs. No se ejecutó ningún worker ni proveedor contra datos reales. Cada fila cita el código y la prueba que la sostiene; lo no probado se declara.

## 2. Mapa de recuperación tras una caída

| Camino | Estado durable tras la caída | Quién lo recupera y cuándo | Efecto indeterminado | Evidencia |
|---|---|---|---|---|
| Job `running` con lease vencida (proceso muerto) | `running` con `claimed_by` y `lease_expires_at` | El siguiente `Claim`/`ClaimScheduled` de cualquier worker, al vencer el lease: `finalizeExpiredLeases` | Sí: se marca `failed` + `result_code=lease_expired_indeterminate`, el attempt pasa a `lease_lost` y **no se reintenta automáticamente** | `delegate_job_repository_sqlite.go:708-711,948-1005`; `delegate_job_lease_test.go:229`; `delegate_job_lifecycle_test.go:15`; `delegate_job_repository_sqlite_test.go:171` |
| Job `running` con lease vigente y proceso muerto | `running` | Nadie hasta que el lease vence (TTL por defecto 30 min); nunca hay takeover antes: el CAS de claim exige `queued` | Ventana sin progreso, no doble dueño | `delegate_job_repository_sqlite.go:656-664`; `TestExpiredLeaseIsTerminalAndAttemptIsNotReclaimed` (dos conexiones) |
| Job `cancelling` | `cancelling` | `reconcileCancellingJobs` en cada claim, desde la evidencia del attempt | La cancelación no se da por hecha hasta confirmarse | `delegate_job_repository_sqlite.go:422,1544-1572`; `ReconcileCancellation:1573`; `delegate_job_cancellation_recovery_test.go` |
| Checkpoint `needs_input` | `needs_input` sin `claimed_by`/`lease_expires_at` (el padre libera su slot) | La respuesta humana: `ResumeWithAnswer` y `AnswerInputCheckpoint` (idempotente por command id) | No hay reintento automático; una respuesta repetida no muta dos veces | `delegate_job_repository_sqlite.go:1212-1266,1331`; `delegate_checkpoint_answer.go:25`; `TestAnswerInputCheckpointSurvivesReopen` |
| Checkpoint `awaiting_review_approval` | Pausado con output | `ResolveSuspendedJob` al decidir el humano | La aceptación no se confunde con transición confirmada | `delegate_job_repository_sqlite.go:1294` |
| Worktree de un Job | Directorio bajo `WorktreeBaseDir()` | Conservado por defecto para diagnóstico; GC de huérfanos al arrancar el worker; `pandorx worktree gc` manual | Puede acumular disco: solo se barren los huérfanos (repositorio ausente) | `worker_cmd.go:162-166`; `worktree_cmd.go:36-48`; `run_flow.CollectOrphanWorktrees` |
| Directorios temporales de Job | `~/.pandorx/tmp` | Barrido por antigüedad al arrancar el worker | Ninguno | `worker_cmd.go:157-161` |
| ExecutionRun | Estado proyectado del intento | `Reconcile` al terminar el intento del Job (también tras retry o fallo) | Un run sin intento vivo se reconcilia desde sus referencias | `worker_cmd.go:429-446`; `execution_run_lifecycle.go:61`; `app/delegate/reconcile.go:29` |
| Reserva native fallback | `reserved` | `pandorx native-fallback reconcile` administrativo con evidencia | No se libera sola | `native_fallback.go:89`; `native_fallback/service.go:81` |
| Sesión del proveedor huérfana | Handle en chat/lineage | `pandorx session reconcile` (A45 WU4): cierra con tombstone | No se reutiliza | `cmd/pandorx/session_cmd.go`; ADR 0048 |

## 3. Lo que ya está probado

- Un lease vencido es terminal e indeterminado, con un único attempt original: `TestExpiredLeaseIsTerminalAndAttemptIsNotReclaimed` (dos conexiones, sin segundo dueño, historial intacto).
- Un Job vencido no se re-encola ni lo expira el TTL de cola: `TestExpiredLeaseIsNotRequeuedOrExpiredByQueueTTL`.
- Una transición interrumpida no deja estado ni evento a medias: `TestJobTransitionCrashRecovery` (matar el proceso antes y después del commit).
- El checkpoint de respuesta sobrevive a reabrir la base: `TestAnswerInputCheckpointSurvivesReopen`.
- La cascada de cancelación es idempotente y reparable: `TestCascadeCancellationTargetFirstCoversTreeAndRecoversOnRepeat`.

## 4. Huecos y riesgos

- **G1 - Sin prueba de reinicio para el lease vencido.** El caso existente usa dos conexiones vivas; no se cierra y reabre la base para simular el reinicio del worker. A32.2 lo cubre.
- **G2 - Ventana de indisponibilidad.** Hasta que el lease vence no hay takeover; es intencional (evita doble dueño) y debe quedar escrito, no como bug.
- **G3 - Worktrees preservados.** La retención por defecto puede llenar disco; el GC solo barre huérfanos, no worktrees de jobs terminados. Es decisión de operación (`--worktree-retention cleanup`), no de recovery.
- **G4 - Efecto remoto incierto.** Un Job con efecto externo posiblemente aplicado queda `failed` indeterminado; ningún camino lo reintenta solo. Correcto y verificado.
- **G5 - Native fallback.** Solo se reconcilia a mano con evidencia; no hay barrido automático. Documentado en su comando.

## 5. Unidad propuesta: A32.2

Un test de reinicio real en `internal/project/adapters/sqlite`:

1. Enqueue y claim de un Job, luego `Heartbeat` con fecha pasada (lease vencido) y cierre de la base (reinicio simulado).
2. Reabrir la base y reclamar desde otro worker: no se obtiene el Job, no hay segunda generación ni segundo intento.
3. El Job quedó `failed`/`lease_expired_indeterminate`, el attempt `lease_lost` y el evento `lease_expired_indeterminate` existe una sola vez; una segunda reclamación no lo duplica.
4. El checkpoint `needs_input` tras reinicio ya lo cubre `TestAnswerInputCheckpointSurvivesReopen` (§3): no se duplica.

Criterio: sin doble propietario, sin pérdida de evidencia y sin reintento automático de un efecto remoto incierto.
