# Plan: [A15] Diseñar contrato de cancelación y estados intermedios

Status: progress

## 1. Descripción y alcance

Auditar las rutas existentes de cancelación de Jobs y entregar un diseño versionado del contrato futuro para la solicitud, parada efectiva del proceso, resultados parciales, autorización y recuperación. Esta tarea se limita a documentación de diseño; no modifica código Go, estados persistidos, comandos, API, esquema, eventos ni tests. Tamaño estimado S (~100–250 líneas de documentación).

El diseño distinguirá al menos **solicitud aceptada** de **proceso detenido**. Propondrá nombres y semántica para estados intermedios/terminales (incluyendo si hace falta `cancelling`/`cancelled`), tratamiento de resultados parciales, autorización/idempotencia y evidencia de que procesos/recursos dejaron de ejecutarse. No asumirá que cancelar un contexto Go revierte una llamada externa, que matar el worker confirma que el hijo se detuvo, ni que un lease vencido representa una cancelación intencional.

Entrega: un PDD de progreso con inventario, tabla de transiciones candidatas, alternativas, invariantes, carreras y preguntas abiertas, todo respaldado por referencias versionadas. Sin implementar decisiones todavía.

Estrategia: Single Pull Request documental a `develop`, máximo 600 líneas.

## 2. Dependencias previas

- A07 #33 — matriz observada de transiciones y eventos; integrada.
- A12 #38 — persistencia y recuperación de Job; integrada.
- A14 #40 — política de recuperación; integrada en PR #107. La política es pura y no se conecta al worker.
- Todas las dependencias GitHub listadas en #41 están cerradas.

## 3. Specs numeradas

- **S1 — Comportamiento actual:** documentar cancelación por contexto recibido en `executeJob`, cancelación ante pérdida de lease, retorno de `workerpool.Serve`, error final persistido, estados/eventos y cleanup. Distinguir lo demostrado por código/tests de lo desconocido para señales del SO y procesos hijos.
- **S2 — Solicitud/confirmación:** proponer transiciones y respuestas que separen request accepted, cancellation in progress, process stopped y no-longer-cancellable. Comparar estados explícitos frente a evento/proyección; definir idempotencia, terminales y cancelación antes/después del claim.
- **S3 — Resultado/permisos:** proponer qué se informa cuando hay output, lineage, steps o worktree parcial; preservar evidencia y no prometer rollback de efectos externos. Definir actores/autorización, alcance individual/grupo y auditoría como contratos futuros.
- **S4 — Carrera/recuperación:** cubrir solicitud contra Complete/Fail/Heartbeat/lease reclamado, stop/timeout del proceso hijo, cleanup y reinicio. Proponer invariantes que impidan al owner cancelado escribir, evitar doble ejecución y hacer recuperables los recursos; señalar qué requiere evidencia/runtime que hoy no existe.

## 4. Contrato de entrada

Issue #41 y criterios inspeccionados. Base de diseño: `origin/develop` en `bfd279c69f744ab777997d0f9e6730e5e5e4dfdb`. Primera inspección encontró `executeJob` basado en `cmd.Context`, `context.WithCancelCause` para pérdida del lease, `Fail` para una cancelación externa que conserve el lease, estados actuales sin `cancelling/cancelled`, y `workerpool.Serve` que detiene polling y espera a los runners cuando termina el contexto.

## 5. Contrato de salida

PDD de progreso exclusivamente documental con: matriz de causas/actores; tabla de estados/transiciones candidatas; contrato de respuesta y resultados parciales; autorización/idempotencia; carreras y recuperación; evidencia existente, límites, alternativas y preguntas que requieren aprobación antes de implementación. Sin cambio de comportamiento ni tests nuevos.

## 6. Seguridad y resiliencia

- Una solicitud aceptada no se reporta como proceso detenido hasta contar con evidencia definida.
- Distinguir cancelación explícita de shutdown del worker, pérdida de lease y caída abrupta.
- Nunca afirmar rollback de efectos externos por cancelar un contexto.
- No dejar que el owner que perdió o canceló su lease escriba sobre el Job; citar el fencing existente.
- No cerrar issues relacionadas. No tocar datos reales; no se requieren pruebas destructivas ni DB.

## 7. Archivos afectados

- `pdd/tasks/cancellation-contract-a15.md` (spec del work item aprobada).
- `pdd/progress/cancellation-contract-a15.md` (documento vivo con auditoría, diseño y evidencia).

No se permiten archivos de producción, API, schema, tests ni nuevos estados en esta tarea.

## 8. Auditoría, diseño candidato y evidencia

Base auditada: `HEAD d38540158c2d65403474552599a8c4e3483123b5` (`docs(pdd): approve A15 cancellation contract`). Las referencias `archivo:líneas` y los tests citados abajo corresponden a ese commit; A07, A12, A13 y A14 son documentos de contexto ya versionados. **Hecho** describe código/test existente; **Propuesta** no está aprobada y no cambia el runtime.

### S1 — Hechos actuales y límites observados

**Hechos.** El dominio enumera `queued`, `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired` y `skipped`; no define estado ni causa de Job para cancelación (`internal/project/domain/delegate_job.go:14-25`; `internal/project/domain/delegate_group.go:9-30`). Los actores de eventos disponibles son `system`, `worker`, `human`, `child_checkpoint`, `admin` y `legacy`. La matriz integrada A07 identifica los escritores actuales, predicados de lease y eventos por transición (`pdd/review/characterize-job-transitions-a07.md:47-67`).

Las rutas que hoy cancelan un **contexto de ejecución** no son una solicitud de cancelar un Job:

- **Parada del worker / contexto padre:** `runContinuously` entrega el contexto del comando a `workerpool.Serve`, que deja de reclamar, espera `wg` de los runners y devuelve `ctx.Err()` (`cmd/pandorx/worker_cmd.go:166-175,183-206`; `internal/orchestration/app/workerpool/pool.go:166-214`). No hay timeout alrededor de `wg.Wait`; un runner que ignore el contexto puede prolongar la parada. El test `TestServePollsUntilCancellationAndReleasesAdmission` verifica el cese del polling y la liberación de admission, no una operación de cancelación de Job (`internal/orchestration/app/workerpool/pool_test.go:201-227`).
- **Pérdida/renovación fallida del lease:** `executeJob` usa `WithCancelCause`; `startHeartbeat` cancela la ejecución al fallar la renovación. Heartbeat corre aproximadamente cada tercio del TTL (máximo un minuto); `renewLease` no reintenta `ErrLeaseLost` y limita reintentos de contención SQLite a tres (`cmd/pandorx/worker_cmd.go:226-240,592-670`). `ErrLeaseLost` incluye lease vencido, otro owner o Job fuera de `running` (`internal/project/app/delegate_jobs/job_repository.go:16-19`). Un error de DB no recuperable también detiene el trabajo, aunque no sea una solicitud intencional de cancelar.
- **Resultado persistido hoy:** el `defer` de `executeJob` usa un contexto de cleanup independiente del contexto cancelado e intenta `Fail`/`FailProvider`. Si el lease sigue vigente, el Job pasa a `failed` y se emite evento de fallo; si el lease se perdió, se suprime el evento/resultado terminal del worker antiguo. Así, `TestExecuteJobExternalCancellationStopsProviderAndCleansUp` observa `context.Canceled` pero Job `failed`, no `cancelled`; `TestExecuteJobLeaseLossCancelsProviderAndPreservesNewOwner` observa que el owner antiguo no cambia los datos del nuevo owner ni emite terminal (`cmd/pandorx/worker_cmd.go:250-280`; `cmd/pandorx/worker_lease_integration_test.go:30-80,128-174`). `TestExecuteJobHeartbeatFailureCancelsProvider` observa el fallo de heartbeat y su persistencia como `failed` (`cmd/pandorx/worker_lease_integration_test.go:82-126`).
- El actor/cause durable de esos fallos es `worker/worker_failed` o `worker/provider_failed`, no la identidad de quien canceló el contexto; si hay lease perdido no se añade terminal del owner obsoleto (`internal/project/domain/delegate_group.go:9-30,43-61`; `cmd/pandorx/worker_cmd.go:262-279`). `cliexec` clasifica `KindCanceled` y `KindTimeout`, pero el Job no tiene hoy estado terminal específico para esos resultados (`internal/orchestration/adapters/providers/cliexec/cliexec.go:21-42,158-172`).
- **Claim/recovery:** Claim permite `queued` o `running` con lease vencido; el CAS establece `running`, incrementa `lease_generation` e inserta Attempt/evento dentro de la misma transacción (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:343-429`). Attempt identifica un claim aceptado, no confirma que el proveedor haya empezado; fencing sigue siendo `lease_generation` (`internal/project/domain/delegate_attempt.go:9-17`; `internal/project/app/delegate_jobs/job_repository.go:25-33,42-47`; `pdd/progress/persist-job-attempt-identity-a13.md:56-66`). Un lease vencido permite reclaim, pero por sí solo no prueba que el proceso anterior terminó.
- **Carreras ya protegidas:** Complete y Fail exigen `running`, owner, generación y lease vigente; Heartbeat exige los mismos datos, y Claim/reclaim compite mediante CAS de estado/generación (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:376-429,432-489,770-805`). A07 ya registra tests de recuperación/fencing y `TestLostLeaseCannotWrite`; A13 añade `TestTwoWorkersClaimTheSameJobOnce` y `TestClaimAttemptsPersistAcrossReclaimAndResume` (`pdd/review/characterize-job-transitions-a07.md:53-67`; `internal/project/adapters/sqlite/delegate_job_lease_test.go:43-96,98-166`). Ninguno prueba una solicitud explícita de cancelación; no hay una transición actual contra la que probarla.
- **Proceso y cleanup:** el runner CLI usa `exec.CommandContext`. En Unix el adapter envía SIGKILL al grupo privado de la orden y cubre descendientes que sigan en ese grupo; procesos desacoplados quedan fuera. En Windows termina solo al hijo directo; `WaitDelay` limita el bloqueo de pipes, no mata descendientes (`internal/orchestration/adapters/providers/cliexec/cliexec.go:98-115`; `internal/orchestration/adapters/providers/cliexec/command_unix.go:12-26`; `internal/orchestration/adapters/providers/cliexec/command_windows.go:5-9`). `TestRunCancellationStopsManagedProcessTree` prueba el árbol gestionado en Unix; `TestRunBoundsWaitForDetachedDescendant` muestra que `Run` vuelve acotadamente aunque el descendiente separado siga vivo (`internal/orchestration/adapters/providers/cliexec/process_tree_unix_test.go:24-78,80-130`). No se deduce de ello que una operación remota aceptada se revierta.
- **Resultados parciales:** los eventos/salida se anexan al log del Job; `out.LineageID` y `ResultCode` se capturan antes de procesar el error. `Fail` guarda error/finalización, mientras `FailProvider` también guarda lineage y result code; Complete guarda lineage/step/output (`cmd/pandorx/worker_cmd.go:244-280,404-439`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:432-489`). La ruta de error no convierte `out.Output` en output final; lineage/steps pueden haberse guardado en su propio store. En cancelación o pérdida de lease se preserva el worktree no transitorio; cleanup separado tiene timeout de 30 s y puede ocurrir aun con el contexto cancelado (`cmd/pandorx/worker_cmd.go:358-396,441-472,582-590`). Cuando no hay repositorio Git se usa el workspace compartido (`cmd/pandorx/worker_cmd.go:214-216`). A12 caracteriza los campos del Job como snapshot mutable, no historial de todos los intentos (`pdd/progress/audit-job-attempt-lineage-a12.md:47-69`).
- **Permisos e idempotencia actuales:** el worker revalida `DelegationAllowed` al ejecutar (`cmd/pandorx/worker_cmd.go:282-293`); el comando `job` existente declara inspección/observación (`cmd/pandorx/job_cmd.go:28-32`). La idempotencia existente es de enqueue de una delegación (`DelegateJob.IdempotencyKey`/`RequestHash`, `internal/project/domain/delegate_job.go:77-83`), no de cancelación. La búsqueda estática de `cmd/pandorx` no encontró un handler de cancelación de Job ni identidad/permiso de actor que la autorice. No se afirma que el permiso de delegar autorice también cancelar.

### S2–S3 — Propuesta de contrato (requiere aprobación)

**Alternativas.** (A) Estado explícito `cancelling` seguido de terminal `cancelled`: opción candidata porque la base puede hacer que Claim, Complete, Fail y Heartbeat respeten atómicamente el pedido. Requiere estado, escritores, respuesta y auditoría nuevos. (B) Solo evento/flag `cancel_requested` conservando `running`: menor cambio superficial, pero insuficiente salvo que cada writer y Claim consulte ese flag bajo el mismo CAS; no ofrece por sí solo un estado recuperable claro. Se recomienda discutir (A), no implementarlo dentro de A15.

| Estado/resultado candidato | Semántica propuesta; no es estado runtime actual |
|---|---|
| `queued` (o suspendido sin lease vivo) → `cancelled` | El CAS de solicitud gana antes de Claim; no hay runner activo, así que aceptación y parada local pueden confirmarse juntas. Preservar lineage/worktree/artifacts ya existentes. |
| `running` → `cancelling` | Solicitud autorizada aceptada y persistida contra el Attempt actual. Responder “accepted / cancelling”, nunca “stopped”. Impedir nueva escritura del owner y nuevos claims; despertar/notificar al runner para que cancele su contexto. |
| `cancelling` → `cancelled` | Solo después de confirmación atribuible al mismo Attempt de que el runner y el conjunto de procesos locales bajo garantía terminaron y no habrá más mutaciones de ese owner. `cancelled` no promete rollback ni revocación de efectos externos ya aceptados. |
| `cancelling` con prueba ausente/ambigua | Mantener no reclamable y exponer resultado `unknown`/pendiente de reconciliación; no inferir `cancelled` de lease vencido, timeout, salida del worker padre o `WaitDelay`. No crear un terminal falso para una operación aún activa. |
| `done`, `failed`, `expired`, `skipped` (o `cancelled`) → sin transición | Solicitud nueva es “no longer cancellable”; una repetición de la misma clave devuelve el resultado original/actual. No reescribir terminales. |

**Aceptación, actores, permisos e idempotencia candidatos.** La aceptación sería una confirmación durable de que el sistema registró el pedido, no evidencia de parada. Para `running`, asociar la solicitud al `attempt_id` actual y a su `lease_generation`; para `queued` no inventar Attempt. Definir permiso explícito para el Job objetivo, verificado en el borde de solicitud; `human`/`admin` son candidatos de actor de auditoría según autoridad autenticada, y el worker registra solo el acuse/resultado de stop. No inferir identidad de la tarea, autorización PR ni capacidad por pertenecer a un `group_id`. Primera versión: Job individual; cancelación de grupo requiere contrato separado y resultados por cada miembro.

Usar clave de idempotencia propia de la solicitud, distinta de enqueue, ligada al Job y al payload canónico (incluidos alcance/target). Misma clave y payload devuelve la misma petición/estado sin repetir efectos; misma clave con payload diferente devuelve conflicto; una clave nueva durante `cancelling` no genera otro stop concurrente. La clave/request ID, actor, razón no sensible, Attempt, marcas de tiempo, evento de aceptación y evidencia/resultado deben sobrevivir reinicio y permitir auditoría; retención/redacción siguen por decidir.

**Resultados/artifacts parciales candidatos.** No publicar un resultado incompleto como `done` ni borrar logs, lineage/steps, error del proveedor o worktree al cancelar. Exponerlos etiquetados como parciales y asociarlos al Attempt (hoy A13 persiste Attempt de claim, pero no lineage/output por Attempt); conservar la distinción entre output final del Job y artifacts de una ejecución interrumpida. Guardar qué se preservó/limpió y si el proceso se confirmó detenido. Cancelar contexto no revierte writes locales ya hechos, requests remotos aceptados ni cambios externos; no reportar rollback.

### S4 — Carreras y recuperación candidatas

| Carrera | Orden/resultado que el contrato debe garantizar |
|---|---|
| Solicitud vs Complete / Fail | Un CAS transaccional define al ganador. Si Complete/Fail llega primero, conservar terminal y rechazar cancelación. Si `running→cancelling` gana, los predicados de Complete/Fail del Attempt quedan cercados; el retorno por cancelación no puede convertirse en `failed` por el `defer` actual. Nunca sobrescribir un terminal. |
| Solicitud vs Heartbeat | Heartbeat confirmado antes puede renovar; después del commit de cancelación debe devolver una señal tipada de cancelación para el mismo Attempt (no confundirla con lease perdido/DB error). No extender actividad como si el Job siguiera `running`; aceptar solo un acuse/progreso de stop ligado al request ID. |
| Solicitud vs Claim desde `queued` | El CAS de cancelación y Claim se serializan. Si cancel gana, Claim no encuentra el Job. Si Claim gana, resolver la fila de nuevo y vincular aceptación al Attempt reclamado o devolver conflicto/reintento explícito; nunca aceptar sobre una lectura obsoleta. |
| Solicitud vs reclaim de `running` expirado | Si reclaim gana primero, el pedido debe identificar la nueva generación/Attempt y no cancelar ni autorizar escrituras del anterior. Si la cancelación gana, el Job deja de ser reclamable hasta resolución. No considerar el vencimiento como prueba de muerte del worker anterior. |
| Shutdown del worker vs cancelación explícita | Mantener causas separadas y auditables. Shutdown/contexto cancelado no equivale a solicitud humana: hoy, mientras el lease sea válido, produce `failed`. La futura ruta no debe registrar shutdown como actor/causa de cancelación ni convertir errores genéricos en un pedido aceptado. |
| Stop, timeout, crash y cleanup | El acuse debe referirse al Attempt y alcance de procesos definidos por proveedor/plataforma. Timeout sin prueba deja estado pendiente/unknown. Cleanup del worktree/temp usa recursos/contexto propios y no puede borrar artefactos de otro owner; reinicio debe reanudar reconciliación del request, no lanzar otro Attempt mientras el anterior pueda seguir activo. |

**Recuperación y límites.** `cancelling` debe permanecer no terminal y no reclamable hasta tener evidencia definida; una caída brusca, heartbeat ausente o lease vencido deja el resultado incierto. La reconciliación requiere identidad/proceso supervisado durable o una fuente de estado del proveedor, hoy no acreditada en todos los adapters. A14 clasifica lease perdido, timeout/cancelación y resultado externo incierto como no reintentable por defecto; no integrar su policy en worker aquí (`pdd/progress/minimal-recovery-policy-a14.md:9-13,58-69`). Preguntas para revisión humana: qué cuenta como confirmación por adapter/plataforma, quién reconcilia solicitudes sin acuse, qué permisos/retención son válidos, si se elige estado o proyección, y si `needs_input`/`awaiting_review_approval`/grupo son cancelables.

### Verificación

Estados: `passed` = éxito observado; `failed` = fallo de verificación observado; `not_run` = omitido expresamente; `inconclusive` = ejecución/resultado no verificable. Los outputs locales no tienen enlace persistente. Las búsquedas y lecturas son auditoría estática, no test dinámico.

| Spec IDs | Check | Requerido | Comando / consulta exacta o job | Exit code / resultado reportado | Salida observada | Enlace | Estado |
|---|---|---:|---|---|---|---|---|
| S1–S4 | Recuperar plan aprobado | Sí | `pandorx task show 'cancellation-contract-a15' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/persist-job-attempt-identity-a13-91083622/minimal-recovery-policy-a14' --db '/home/yan2005dris-afk/.pandorx/projects/minimal-recovery-policy-a14-d4bf1959/pandorx.db' --json` | 0 | Devolvió el task y `plan_markdown`; status `progress`; Section 7 limita archivos y prohíbe implementación. | Salida CLI local; sin URL | passed |
| S1–S4 | Consultar memoria del proyecto | Sí | `pandorx memory search 'job cancellation contract worker lease cancellation state recovery' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/persist-job-attempt-identity-a13-91083622/minimal-recovery-policy-a14' --db '/home/yan2005dris-afk/.pandorx/projects/minimal-recovery-policy-a14-d4bf1959/pandorx.db' --source memory` | 0 | `No matches found.`; no se usó memoria no verificada. | Salida CLI local; sin URL | passed |
| S1–S4 | Fijar versión/estado inicial del worktree | Sí | `git status --short && git rev-parse HEAD && git log -1 --format='%H %s'` | 0 | `git status --short` vacío; `d38540158c2d65403474552599a8c4e3483123b5 docs(pdd): approve A15 cancellation contract`. | Salida terminal local; sin URL | passed |
| S1–S4 | Buscar handler de cancelación en CLI | Sí | `grep_search(path="cmd/pandorx", regex="func newJobCommand|Use:\s+\"job|Use:\s+\"cancel|cancel-job|CancelJob", file_extension_list="[*.go]")` | Resultado reportado: 1 hunk | Único resultado relevante: `newJobCmd` describe “Inspect or watch background delegation jobs”; sin handler de cancelación en el resultado. | Salida de herramienta; sin URL | passed |
| S1–S4 | Buscar estados/causas de cancelación en dominio | Sí | `grep_search(path="internal/project/domain", regex="DelegateJobCancelled|cancelling|cancelled|JobEventCause.*Cancel", file_extension_list="[*.go]")` | Resultado reportado: 1 hunk | Solo coincidió el contexto `JobEventActor`; no se encontraron estado `cancelled`/`cancelling` ni causa de cancelación. | Salida de herramienta; sin URL | passed |
| S1–S4 | Revisar fuentes y referencias de tests versionadas | Sí | Lectura estática (`open`) de las referencias citadas arriba en `HEAD d38540158c2d65403474552599a8c4e3483123b5` | Contenido disponible | Se inspeccionaron rutas worker/pool, SQLite, domain, adapters, A07/A12/A13/A14 y tests citados; las referencias se usan solo como hechos/fuentes, no como salida de pruebas ejecutadas. | Workspace local; sin URL | passed |
| S1–S4 | Ejecutar tests referenciados | No; auditoría documental, sin tests nuevos ni cambio de runtime | Ningún comando de test ejecutado | No ejecutado | Se citan tests existentes de worker, pool, SQLite y cliexec; no se afirma que hayan pasado en esta sesión. | No aplica | not_run |
| S1–S4 | CI | No; no solicitado ni iniciado | Ningún job iniciado | No ejecutado | No hay job ni logs. | No disponible | not_run |
| S1–S4 | Reviewer automático | No; no autorizado/solicitado | Ningún reviewer iniciado | No ejecutado | Queda pendiente revisión humana; no se cerró issue ni se abrió PR. | No aplica | not_run |
| S1–S4 | Alcance del worktree, whitespace y tamaño del documento | Sí | `git status --short && git diff --check && git diff --numstat && wc -l pdd/progress/cancellation-contract-a15.md` | 0 | Único cambio local `M pdd/progress/cancellation-contract-a15.md`; `git diff --check` sin diagnósticos; `71 0 pdd/progress/cancellation-contract-a15.md`; `121` líneas. | Salida terminal local; sin URL | passed |
| S1–S4 | Alcance/tamaño acumulado frente a base PR | Sí | `git rev-parse --verify origin/develop && git diff --name-only origin/develop && git diff --numstat origin/develop` | 0 | Base `bfd279c69f744ab777997d0f9e6730e5e5e4dfdb`; diff: `pdd/progress/cancellation-contract-a15.md` 121 líneas y `pdd/tasks/cancellation-contract-a15.md` 30 líneas, total 151 ≤ 600. La spec es parte del commit aprobado previo y no está modificada localmente (`git status --short` solo muestra el PDD de progreso). | Salida terminal local; sin URL | passed |

El documento permanece en `progress` y pendiente de revisión humana. No se movió el work item, no se creó PR, no se cerró issue y no se inició reviewer automático.
