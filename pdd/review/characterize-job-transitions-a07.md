# Plan: Caracterizar transiciones reales del job (A07)

Status: review

## 1. Descripción y alcance
Caracterizar transiciones reales del job (A07)

Tamaño observado: un archivo de pruebas SQLite y el PDD; el diff total debe mantenerse en 600 líneas o menos.
Estrategia de entrega: cambios documentales y de tests a `develop`. No modificar código de producción ni reimplementar cobertura ya integrada.

## 2. Dependencias previas
- Issue #27 (A01, cerrada)
- Issue #29 (A03, cerrada)
- Issue #32 (A06, cerrada)
- PR #86 (máquina de estados de jobs)
- PRs #89 y #90 (journal durable de transiciones)
- pdd/review/job-state-machine.md
- pdd/archive/job-transition-event-audit.md

## 3. Specs numeradas
- **S1**: Inventario actual contra develop — Contrastar estados, escritores, operaciones y predicados SQL de jobs con el código actual, la política pura de transiciones y los callers humanos/administrativos. Incluir enqueue, claim y recuperación, complete/fail/skip, pausas, respuesta humana, checkpoint hijo, resolución suspendida, expiración y heartbeat.
- **S2**: Matriz verificable de transiciones — Consolidar una tabla de origen/destino, operación y actor, condición de lease/autorización, carácter terminal, evento durable y pruebas existentes. Diferenciar cambio de estado, renovación de lease y resolución que conserva estado.
- **S3**: Discrepancias, límites y evidencia — Registrar discrepancias reales entre documentación, implementación y pruebas, o declarar que no se encontraron. Citar archivos/tests/comandos ya ejecutados con resultados disponibles; no volver a ejecutar pruebas destructivas sobre datos reales ni afirmar garantías fuera de la evidencia.
- **S4**: Caracterizar checkpoints hijos — Añadir pruebas SQLite dirigidas bajo `t.TempDir` para `DecideChildBatch`, `CheckChildBatchDecision` y `ResumeInputCheckpoint`: decisión ligada a la propuesta vigente; rechazo de batch/decisión inexistente o incompatible; reanudación solo del checkpoint coincidente; actualización a `queued` y evento durable atómico tras una respuesta válida; rechazo sin mutación cuando la propuesta cambió.

## 4. Contrato de entrada
Base inmediata `develop` en `f8ace68c9b31e2438040bd3eea6d6c9629be98d4`; issue #33, este ticket y los PDD integrados de `job-state-machine` y `job-transition-event-audit`.

## 5. Contrato de salida
PDD A07 en revisión con matriz actualizada de transiciones, pruebas reproducibles del checkpoint hijo y referencias verificables a código/tests. Sin cambios de comportamiento, cierre de issues ni publicación de PR.

## 6. Seguridad y resiliencia
Trabajo de caracterización documental/de tests. Mantener contratos y datos existentes; no escribir en bases del usuario, no invocar proveedores reales y no introducir migraciones ni cambios de producción/SQLite.
- Destructive Testing Plan:
  Todas las pruebas nuevas usan SQLite y filesystem efímeros bajo `t.TempDir`; no apuntan al workspace ni a la base real del usuario. No se invocan proveedores reales.

## 7. Archivos afectados
- `pdd/tasks/characterize-job-transitions-a07.md`
- `pdd/progress/characterize-job-transitions-a07.md` (etapa de implementación de este mismo documento vivo, antes del pase a revisión)
- `pdd/review/characterize-job-transitions-a07.md` (etapa de revisión de este mismo documento vivo; destino actual)
- `internal/project/adapters/sqlite/delegate_child_decisions_test.go` (solo pruebas)

## 8. Evidencia

Base inspeccionada: commit `f8ace68c9b31e2438040bd3eea6d6c9629be98d4` (`develop`), padre directo del commit inicial de A07 `c99c580827f116b87c590b3424f02bbaa82a75e6`.

### S1 — Inventario actual

El dominio define ocho estados: `queued`, `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired` y `skipped` (`internal/project/domain/delegate_job.go`). La política pura y actores están en `internal/project/domain/delegate_job_transition.go`; los writers SQLite de estado se encuentran en `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` y `delegate_child_decisions.go`. Los callers de respuesta humana/checkpoint están en `cmd/pandorx/job_answer.go` y `job_children.go`; la resolución administrativa se delega desde `internal/orchestration/app/delegate/service.go`.

### S2 — Matriz observada contra el código actual

| Origen → destino / operación | Actor y condición comprobada por SQL | Terminal | Evento durable | Tests observados |
|---|---|---|---|---|
| nuevo → `queued` / `Enqueue` | Aplicación; inserción nueva transaccional. Una repetición idempotente que recupera el registro no añade otro evento. | No | `system/created`, dentro de la transacción de inserción. | `TestDelegateJobEnqueueGetPersists`; `TestJobEventsAreOrderedAndExcludeJobContent` |
| `queued` → `running` / `Claim` | Worker; CAS por ID, estado, generación y disponibilidad de lease. Aumenta `lease_generation` y asigna owner/lease. | No | `worker/claimed`, en la transacción del CAS. | `TestDelegateJobClaimCompleteFail`; `TestTwoWorkersClaimTheSameJobOnce`; `TestConcurrentConnectionsAppendOnlyWinningClaim` |
| `running` → `running` / recuperación en `Claim` | Worker nuevo; CAS exige lease vencido, estado y generación observados. Cambia owner y aumenta la generación de fencing. | No | `worker/lease_recovered`, en la transacción del CAS. | `TestDelegateJobReclaimsExpiredLease`; `TestRecoveredRunningJobDoesNotExpireInQueue` |
| `running` → `done` / `Complete`; `failed` / `Fail` o `FailProvider`; `skipped` / `Skip`; `expired` / `ExpireClaimed` | Worker con lease; cada CAS exige `claimed_by`, `lease_generation`, estado `running` y lease vigente. | Sí | `worker/completed`, `worker/worker_failed`, `worker/provider_failed`, `worker/skipped` o `worker/claimed_expired`; append atómico con la mutación. | `TestDelegateJobClaimCompleteFail`; `TestLostLeaseCannotWrite`; `delegate_job_lease_test.go` |
| `running` → `needs_input` / `PauseNeedsInput`; `awaiting_review_approval` / `PauseAwaitingReview` | Worker con owner, generación, estado `running` y lease vigente; pausa y libera lease en la misma escritura. | No | `worker/needs_input` o `worker/awaiting_review`, atómico con el CAS. | `delegate_job_repository_sqlite_test.go`; `delegate_job_transition_sqlite_test.go` |
| `queued` → `expired` / `Expire` | Operación administrativa de expiración de cola; sin lease, CAS limitado a estado `queued`. | Sí | `system/queue_expired`, atómico con el CAS. | `TestExpireOnlyQueuedJobs`; `TestExpireRequeuedJob`; `TestExpireAndClaimRaceOnRequeuedJob` |
| `needs_input` → `queued` / `ResumeWithAnswer` | Respuesta humana; sin lease, CAS por `needs_input` y excluye preguntas con prefijo de propuesta hija. | No | `human/human_answer`, atómico con el CAS. | `TestResumedJobGetsFreshQueueTTL`; `delegate_job_transition_sqlite_test.go` |
| `needs_input` → `queued` / `ResumeInputCheckpoint` | Checkpoint hijo; sin lease, CAS por ID, `step_id`, pregunta y `needs_input`. | No | `child_checkpoint/child_checkpoint`, atómico con el CAS. | `TestResumeInputCheckpointRequeuesMatchingProposalAndAppendsEvent`; `TestResumeInputCheckpointRejectsObsoleteProposalWithoutMutation`; `TestResumeInputCheckpointRollsBackWhenEventAppendFails` |
| `needs_input` o `awaiting_review_approval` → `done` o `awaiting_review_approval` / `ResolveSuspendedJob` | Administración; exige origen suspendido y ausencia de lease vivo. El destino `awaiting_review_approval` puede conservar estado mientras actualiza resolución. | Solo `done` | `admin/suspended_job_resolved`, también cuando origen/destino son `awaiting_review_approval`. | `TestResolveSuspendedJobAppliesAllowedTransitions`; `TestResolveSuspendedJobRejectsOtherStatesWithoutMutation`; `TestResumeWithAnswerAndResolveSuspendedJobRaceHasOneWinner` |
| `running` → `running` / `Heartbeat` | Worker; renueva lease y heartbeat con owner, generación, estado y lease todavía vigente. No cambia estado. | No | Sin evento de transición. | `TestLastHeartbeatReturnsHeartbeatTime`; `TestLostLeaseCannotWrite` |
| Sin transición / `DecideChildBatch`, `CheckChildBatchDecision` | `DecideChildBatch` inserta solo si ID, step, pregunta y `needs_input` coinciden con la propuesta; `CheckChildBatchDecision` consulta batch y decisión persistidos. | No aplica | No añade evento al journal del Job; la decisión persiste en `delegation_child_decisions`. | `TestDecideChildBatchBindsCurrentProposalAndChecksDecision`; `TestDecideChildBatchRejectsObsoleteProposal` |

`delegation_group_events` comparte el cursor del feed de grupo y el journal por Job; `mutateWithEvent` y los writers de enqueue/claim guardan append y mutación en la misma transacción (`delegate_job_events_sqlite.go`, `delegate_job_repository_sqlite.go`). Los estados terminales son `done`, `failed`, `expired` y `skipped`. El servicio `delegate_jobs.Service.Claim` usa `queued_at` (fallback legacy `created_at`) para TTL y no expira una recuperación marcada `Recovered`.

### S3 — Discrepancias, límites y evidencia

- Discrepancia documental real: las filas de lifecycle 93–100 de `pdd/review/job-state-machine.md` aún describen eventos como “solo fila de Job” o solo la fila/decisión del checkpoint, aunque su nota posterior menciona el journal #87. La tabla quedó sin consolidar tras #89/#90; esta matriz A07 refleja el código y `pdd/archive/job-transition-event-audit.md` vigentes. No se modificó el PDD histórico.
- El CLI `job children` deriva el batch de la propuesta actual y coteja los IDs recibidos antes de decidir/reanudar (`cmd/pandorx/job_children.go`). `CheckChildBatchDecision` por sí solo consulta la decisión almacenada por batch; no acredita identidad del caller ni vuelve a validar el Job padre. `job answer` impide usar la ruta humana para propuestas hijas (`cmd/pandorx/job_answer.go`).
- El journal no registra heartbeats ni decisiones hijas como transiciones del Job. Los eventos legacy no aportan los campos que no existían al escribirse. No se atribuye al journal auditoría de contenido sensible ni garantías de ejecución remota.
- Las pruebas existentes cubren CAS, fencing, recuperación, TTL, transiciones suspendidas y el journal genérico; no se afirma que cada combinación de causa/evento de todos los writers tenga una aserción aislada. El alcance nuevo cubre decisiones y reanudaciones de checkpoint hijo; no ejecuta carrera multiproceso para estos métodos.

### S4 — Pruebas de checkpoint hijo añadidas

`internal/project/adapters/sqlite/delegate_child_decisions_test.go` usa una base `platsqlite.Open` bajo `t.TempDir` y una propuesta hija válida derivada por `ChildProposal()`. Comprueba decisión ligada al ID/step de la propuesta, rechazo de decisión aún no registrada, batch ausente y decisión incompatible, rechazo sin inserción al usar propuesta obsoleta, reanudación de la propuesta actual a `queued` con `user_answer` y evento `needs_input → queued`, y rechazo obsoleto sin cambios del Job ni eventos. Un trigger efímero que falla el append demuestra rollback del estado y del journal cuando falla la escritura del evento.

### Verificación

| Spec IDs | Check | Requerido | Comando / CI job | Exit code / resultado observado | Salida observada | Enlace | Estado |
|---|---|---|---|---|---|---|---|
| S4 | Pruebas SQLite dirigidas para `DecideChildBatch`, `CheckChildBatchDecision` y `ResumeInputCheckpoint` | Sí | `go test ./internal/project/adapters/sqlite -run 'Test(DecideChildBatch|CheckChildBatchDecision|ResumeInputCheckpoint)' -count=1` | Exit 0; una ejecución anterior había fallado por asignar `proposal` en vez de `batchID`, ya corregido. | `ok github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite 0.099s` | No disponible; salida local de terminal, sin enlace persistente | passed |
| S1–S4 | Consulta de memoria del proyecto | No | `pandorx memory search "A07 job transitions DecideChildBatch CheckChildBatchDecision ResumeInputCheckpoint"` | Exit 1; DB no encontrada | `Error: database not found at /home/yan2005dris-afk/.pandorx/projects/characterize-job-transitions-a07-9e8ac1fd/pandorx.db. Has the project been initialized?` (emitido dos veces) | No disponible; salida local de terminal | inconclusive |
| S1–S4 | Higiene del diff | Sí | `git diff --check` | Exit 0 | Sin salida; no se reportaron errores de whitespace | No disponible; salida local de terminal | passed |
| S4 | Whitespace del test nuevo no rastreado | Sí | `output=$(git diff --no-index --check /dev/null internal/project/adapters/sqlite/delegate_child_decisions_test.go 2>&1); result=$?; if [ "$result" -eq 1 ] && [ -z "$output" ]; then printf 'no whitespace diagnostics (no-index exit 1 indicates the new file differs from /dev/null)\n'; else printf '%s\n' "$output"; exit "$result"; fi` | Exit 0 | Sin diagnósticos de whitespace; exit 1 subyacente de `git diff --no-index` indica diferencias respecto a `/dev/null` | No disponible; salida local de terminal | passed |
| S1–S4 | Tamaño del diff contra `develop` (`f8ace68c9b31e2438040bd3eea6d6c9629be98d4`; ≤600 líneas) | Sí | `awk '{a+=$1; d+=$2; n++} END {printf "files=%d added=%d deleted=%d total=%d\n", n, a, d, a+d; if (a+d > 600) exit 1}' < <(git diff --numstat develop; git diff --no-index --numstat /dev/null internal/project/adapters/sqlite/delegate_child_decisions_test.go || test $? -eq 1)` | Exit 0; `374 ≤ 600` | `files=3 added=374 deleted=0 total=374` | No disponible; salida local de terminal, sin enlace persistente | passed |
| S1–S4 | CI externo | No | No se solicitó ejecutar CI para esta entrega local | No ejecutado | Revisión pendiente de gates del PR, si se publica | No aplica | not_run |

## 9. Revisión y memoria

El trabajo queda preparado para revisión humana y el PDD se movió a `review` con `pandorx pdd move characterize-job-transitions-a07 review`. No se ejecutó reviewer automático, no se cerró issue ni se publicó PR. La memoria del proyecto no está disponible en este worktree porque falta su DB; no se guardó una decisión sin fuente.
