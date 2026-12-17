# Plan: [JOB-09] Cancelación controlada de trabajos

Slug: controlled-job-cancellation-j09
Status: approved (validado por el humano el 2026-12-16)
Date: 2026-12-16
Issue: #10
Base de exploración: `origin/develop` `986d8d9`

> Nota de ubicación: en este repositorio los artefactos PDD viven en `pdd/tasks/`
> y `pdd/progress/`. Este borrador se escribe en `docs/plan/` según lo pedido y
> puede promoverse a `pdd/tasks/controlled-job-cancellation-j09.md` al aprobarse.


## 1. Descripción y alcance

La cancelación individual de Jobs ya existe y está integrada en `develop`
(A15 contrato, A16 implementación; PRs #108, #109 y #110). JOB-09 no debe rehacerla.
El trabajo pendiente es cerrar el ciclo completo:

1. Recuperar Jobs que quedan atascados en `cancelling` cuando el worker muere
   durante la parada o la limpieza.
2. Hacer que todos los consumidores reconozcan `cancelled` como terminal.
3. Registrar el motivo de la cancelación en el resultado terminal.
4. Cancelar grupos y cascadas padre→hijos sin reejecutar trabajo.
5. Cerrar las brechas de terminación de procesos hijos por plataforma.

Tamaño estimado global: L (~1.500–2.200 líneas con pruebas), entregado en PRs
apilados de ≤600 líneas contra su base inmediata. No se modifica código de
producción hasta que este plan sea aprobado.

## 2. Dependencias previas

Verificado en `HEAD 986d8d9` (`feat/job-09-controlled-cancellation`):

| Capacidad | Dónde existe hoy |
|---|---|
| Estados `cancelling` y `cancelled` | `internal/project/domain/delegate_job.go:16-27` |
| Transiciones `queued→cancelled`, `running→cancelling`, `cancelling→cancelled` | `internal/project/domain/delegate_job_transition.go:28-56` |
| Causas durables `cancellation_requested` / `cancellation_confirmed` | `internal/project/domain/delegate_group.go:36-38` |
| Puerto de cancelación (request/confirm) | `internal/project/app/delegate_jobs/job_repository.go:21-28,71-77,149-153` |
| Servicio `RequestCancellation` / `ConfirmCancellation` | `internal/project/app/delegate_jobs/service.go:196-211` |
| CAS SQLite, eventos atómicos y fencing por Attempt/lease | `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:960-1097` |
| Señal tipada `ErrCancellationRequested` desde Heartbeat | `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:985-993` |
| Propagación heartbeat → contexto → executor y confirmación tras retorno | `cmd/pandorx/worker_cmd.go:302-316,334-385,542-544` |
| Protección del checkpoint y preservación de worktree al cancelar | `cmd/pandorx/worker_cmd.go:477-501,557-584` |
| Contexto de limpieza independiente con timeout | `cmd/pandorx/worker_cmd.go:725-733` |
| Comando `pandorx job cancel <job_id>` | `cmd/pandorx/job_cancel.go:14-63` |
| Terminación del grupo de procesos en Unix | `internal/orchestration/adapters/providers/cliexec/command_unix.go` |
| Pruebas de cancelación SQLite, worker, CLI y árbol de procesos | `internal/project/adapters/sqlite/delegate_job_events_test.go:257,317`; `cmd/pandorx/worker_lease_integration_test.go:237`; `cmd/pandorx/job_cancel_test.go:15`; `internal/orchestration/adapters/providers/cliexec/process_tree_unix_test.go:24` |

Ramas locales revisadas (tips no integrados, contenido funcional ya en `develop`):

- `feat/cancellation-contract-a15`: solo conserva documentos PDD de contrato.
- `feat/cancel-job-a16-core` y `feat/cancel-job-a16-executor`: el código de
  producción y las pruebas de A16 están en `develop` vía #109/#110; los tips
  conservan documentos `pdd/progress|review/cancel-job-a16.md` no integrados.
  Ese review declara explícitamente fuera de alcance grupos, hijos y procesos
  remotos, y documenta como limitación que un Job sin confirmación queda en
  `cancelling` sin reconciliación.
- `feat/lease-cancellation-gates` y `feat/lease-cancellation-tests`: sus
  aportes de código (`VerifyLease`, guardas de checkpoint, preservación de
  worktree, reintentos de heartbeat) ya están en `develop`; los tips son
  checkpoints antiguos.

Conclusión: no hay código de producción único pendiente en esas ramas que
justifique reimplementar A15/A16. Solo se reutilizan como contexto documental.

## 3. Specs numeradas

- **S1 — Recuperación idempotente:** un Job en `cancelling` debe ser reconciliable
  sin reejecutarlo y sin fabricar evidencia. La repetición de la solicitud o de la
  reconciliación no duplica eventos ni efectos.
- **S2 — Consistencia terminal:** todos los consumidores (wait de Job, wait de
  grupo, lotes hijos, status/watch, suscripciones) tratan `cancelled` como
  terminal y `cancelling` como no terminal.
- **S3 — Motivo:** el motivo sanitizado se conserva en el Job y sobrevive a la
  confirmación, reinicio y cascada; la CLI lo acepta y lo muestra.
- **S4 — Grupo:** cancelar todos los miembros cancelables de un grupo con
  resultado por miembro, sin sobrescribir terminales y con repetición idempotente.
- **S5 — Cascada:** reconstruir el árbol con los datos existentes, cancelar el
  objetivo antes que sus descendientes, no lanzar trabajo nuevo y dejar un
  resultado parcial recuperable al repetir.
- **S6 — Pausados:** decisión explícita y auditada para cancelar Jobs sin lease
  (`needs_input`, `awaiting_review_approval`) cuando son parte de una cascada.
- **S7 — Reintentos:** una cancelación nunca reencola; la carrera con
  `ScheduleRetry` tiene un solo ganador y un estado final inequívoco.
- **S8 — Procesos y recursos:** reutilizar `cliexec`; cerrar Windows con Job
  Object si se aprueba; el slot del worker se libera cuando el runner retorna;
  los directorios temporales se limpian con el defer existente; los worktrees se
  preservan por defecto y la limpieza es una opción explícita.
- **S9 — Compatibilidad y verificación:** migración aditiva, bases SQLite
  temporales, dos conexiones para carreras, `-race` en paquetes afectados y
  ninguna prueba destructiva contra procesos o datos reales.

## 4. Contrato de entrada

 Job o grupo existente en la base del workspace; lease/Attempt
vigente cuando el Job está `running`; árbol de decisiones hijo existente; motivo
opcional sanitizado.

## 5. Contrato de salida

- Respuesta por Job: estado resultante, si hubo cambio, motivo y aviso de si el
  proceso se confirmó detenido. Nunca se reporta parada confirmada solo por
  aceptación.
- `cancelled` solo con confirmación del owner o reparación basada en evidencia;
  incertidumbre explícita en `failed/cancellation_indeterminate` solo al forzar.
- Eventos durables atómicos con cada CAS; sin texto sensible en el feed.
- Sin reejecución, sin reclaim de `cancelling`, sin sobrescribir terminales.
- Recursos: slot liberado al retornar el runner; temp dir limpiado; worktree
  preservado por defecto; lease terminal tratado según la decisión de la §12.

## 6. Seguridad y resiliencia

- Autorización actual: escritura local autorizada sobre la base del proyecto;
  la CLI individual no exige `requireParentOrchestrator`. Grupo y cascada tienen
  mayor radio de acción: decidir si conservan ese modelo o exigen un actor
  autorizado (§12).
- Nunca enviar señales por nombre ni a grupos ajenos; solo al grupo/Job Object
  creado por el adapter.
- No prometer rollback de efectos externos ya aceptados ni terminación de
  descendientes desacoplados fuera del Job Object.
- Fencing existente: el owner antiguo no puede escribir después del CAS a
  `cancelling`; el Attempt y `lease_generation` deben viajar en toda confirmación.
- Pruebas con SQLite y repositorios Git temporales, ejecutables falsos
  controlados, plazos explícitos y cleanup incluso al fallar.

## 7. Archivos afectados

Áreas previstas (a confirmar midiendo cada PR contra su base):

- `internal/project/domain/` - `delegate_job.go`, `delegate_group.go`, `delegate_job_transition.go`.
- `internal/project/app/delegate_jobs/` - `service.go`, `job_repository.go`, `group_repository.go`.
- `internal/project/adapters/sqlite/` - repositorio de jobs/grupo, migraciones del esquema workspace y sus pruebas.
- `internal/shared/platform/sqlite/` - esquema y engine.
- `cmd/pandorx/` - `job_cancel.go`, `job_children.go`, `job_group_wait.go`, `worker_cmd.go` y pruebas.
- `internal/orchestration/adapters/providers/cliexec/` - proceso y árbol de procesos (Unix/Windows).
- `internal/orchestration/adapters/process/` - spawner del worker (Unix/Windows).
- `internal/orchestration/adapters/delegation/wait_task/` y `internal/orchestration/app/run_flow/` - consumidores de estado terminal.
- `pdd/tasks/`, `pdd/progress/` - este ticket y su plan.

## 8. Brechas verificadas

- **G1 — `cancelling` sin salida tras una caída.** `Claim` solo considera
  `queued` (`delegate_job_repository_sqlite.go:367-371`); `finalizeExpiredLeases`
  solo finaliza `running` (`:576-612`); no hay comando administrativo de
  reconciliación. Un worker que muere después de aceptar la solicitud deja el Job
  no reclamable y no terminal para siempre.
- **G2 — Consumidores que no reconocen `cancelled` como terminal.**
  `wait_task` (`internal/orchestration/adapters/delegation/wait_task.go:48-56`),
  `job wait --group` (`cmd/pandorx/job_group_wait.go:121-147`) y la reanudación
  de lotes hijos (`cmd/pandorx/job_children.go:139-161`) lo omiten; pueden
  esperar indefinidamente o rechazar un lote ya terminado.
- **G3 — Sin motivo persistido.** `RequestCancellation(ctx, id)` no recibe
  motivo; no existe columna en `delegation_jobs` (`schema_workspace.go:139-176`)
  ni bandera en la CLI. El evento solo guarda un `cause_code` categórico.
- **G4 — Sin cancelación de grupo.** `GroupRepository`
  (`internal/project/app/delegate_jobs/group_repository.go`) no ofrece
  cancelación; la CLI solo acepta un Job individual.
- **G5 — Sin cascada.** No existe recorrido padre→hijos. La relación está en
  `delegation_child_decisions(batch_id, parent_job_id, parent_step_id)` y en
  `delegation_jobs.group_id = batch_id` (`delegate_child_decisions.go:13-35`,
  `job_children.go:100-116`). Los workers hijos se lanzan *detached*
  (`internal/orchestration/adapters/process/worker_spawner_unix.go:11-18`), así
  que matar el árbol del proceso padre no puede cubrirlos.
- **G6 — Jobs pausados no cancelables.** `needs_input` y
  `awaiting_review_approval` no tienen transición de cancelación humana; el test
  actual lo afirma (`cmd/pandorx/job_cancel_test.go:49-52`). Esto bloquea la
  cascada sobre un padre que espera resultados de sus hijos.
- **G7 — Terminación de descendientes en Windows.** `command_windows.go` no
  configura nada: solo se mata el hijo directo y `WaitDelay` acota los pipes. El
  test existente afirma que el descendiente sobrevive
  (`process_tree_windows_test.go:21-68`).
- **G8 — Lease residual en Jobs terminales.** `ConfirmCancellation` no limpia
  `claimed_by`/`lease_expires_at` (aunque la fila terminal no es reclamable).
  Es consistente con `Complete`/`Fail`, pero contradice la lectura literal de
  “sin leases huérfanos” y complica la reconciliación.
- **G9 — Carrera cancelación/reintento sin prueba.** El CAS de
  `ScheduleRetry` exige `running` (`delegate_job_repository_sqlite.go:548-571`),
  por lo que una solicitud aceptada debería impedir el reintento, pero no hay
  regresión que lo demuestre ni una prueba de la carrera con dos conexiones.
- **G10 — Retención de worktree no es opcional.** Al cancelar se preserva
  siempre el worktree transitorio (`worker_cmd.go:477-501`); no hay bandera para
  limpiar cuando no se necesita diagnóstico.

## 9. Unidades propuestas

### WU1 — Recuperación y consistencia de cancelación individual

- **Base:** `develop`.
- **Alcance:** S1, S2 y parte de S7.
- **Diseño propuesto:**
  - Operación de reconciliación en el puerto/servicio que, por defecto, solo
    repara con evidencia: si el Attempt del Job ya está en estado terminal
    (`cancelled`, `failed` o `lease_lost`), finaliza el Job de forma coherente
    (`cancelled` si el Attempt es `cancelled`; si no, lo reporta sin inventar).
  - Un modo explícito `--force-indeterminate` que, solo con confirmación humana,
    cierra `cancelling → failed` con `result_code=cancellation_indeterminate`
    y mensaje claro de que la parada no pudo confirmarse. Nunca convierte una
    operación incierta en `cancelled`.
  - Reconciliación segura automática (solo evidencia) al reclamar trabajo o al
    arrancar el worker; la parte ambigua queda siempre manual.
  - `result_code=cancelled` en el Job para `queued→cancelled` y
    `cancelling→cancelled`; limpiar `next_attempt_at` al cancelar un reintento
    pendiente.
  - Añadir `cancelled` a las listas terminales de G2.
  - Prueba de carrera `RequestCancellation` vs `ScheduleRetry` con dos conexiones.
- **Archivos:** `internal/project/app/delegate_jobs/{job_repository,service}.go`,
  `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` y pruebas,
  `cmd/pandorx/job_cancel.go`, `cmd/pandorx/job_group_wait.go`,
  `cmd/pandorx/job_children.go`,
  `internal/orchestration/adapters/delegation/wait_task.go`.
- **Estimación:** 350–500 líneas.

### WU2 — Motivo y resultado terminal

- **Base:** WU1.
- **Alcance:** S3.
- **Diseño propuesto:** columna aditiva `cancel_reason TEXT` en
  `delegation_jobs` (esquema fresco + migración existente), campo `CancelReason`
  en el dominio y en `delegateJobColumns`, parámetro `reason` en
  `RequestCancellation`, bandera `--reason` en la CLI. Sanitizar (sin controles,
  longitud acotada, sin secretos) y no sobrescribir el motivo en repeticiones.
  El evento durable sigue guardando solo metadata categórica, según
  `docs/architecture/job-event-activity-log-contract.md`.
- **Archivos:** `internal/shared/platform/sqlite/{engine,schema_workspace}.go`,
  `internal/project/domain/delegate_job.go`,
  `internal/project/app/delegate_jobs/{job_repository,service}.go`,
  `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`,
  `cmd/pandorx/job_cancel.go`, pruebas de esquema y CLI.
- **Estimación:** 200–300 líneas.

### WU3 — Cancelación de grupo

- **Base:** WU2.
- **Alcance:** S4.
- **Diseño propuesto:** capacidad opcional `GroupCancellationRepository` y
  servicio `RequestGroupCancellation(ctx, groupID, reason)`; implementación
  SQLite en una transacción que recorre los Jobs del grupo y aplica el mismo CAS
  por Job que la cancelación individual (queued→cancelled; running con lease y
  Attempt vigentes→cancelling), registrando evento y motivo por miembro. Los
  terminales se informan sin mutarse. CLI:
  `pandorx job cancel --group <group-id> [--reason ...]`, mutuamente exclusivo
  con el Job posicional. Resultado agregado y por miembro.
- **Archivos:** `internal/project/app/delegate_jobs/{job_repository,service}.go`,
  `internal/project/adapters/sqlite/delegate_job_group_repository_sqlite.go`
  (o el repositorio de Jobs), `cmd/pandorx/job_cancel.go` y pruebas con dos
  conexiones.
- **Estimación:** 300–450 líneas.

### WU4 — Cascada y cancelación de estados pausados

- **Base:** WU3.
- **Alcance:** S5, S6 y cierre de G6.
- **Diseño propuesto:**
  - Transición humana `needs_input→cancelled` y
    `awaiting_review_approval→cancelled` sin lease, con evento y motivo.
  - Consulta recursiva con `delegation_child_decisions` + `group_id` para
    obtener descendientes (profundidad y orden), usando `UNION` para cortar
    ciclos.
  - `RequestCascadeCancellation(ctx, rootID, reason)`: cancela el objetivo
    primero (impide aprobar/reanudar más hijos), enumera descendientes, cancela
    cada no terminal y repite la enumeración hasta punto fijo para cubrir un
    despacho concurrente. Devuelve resultado por Job; repetir es idempotente.
  - `job children --resume` acepta hijos `cancelled` como terminales.
  - CLI: `pandorx job cancel <job-id> --cascade`.
- **Archivos:** `internal/project/domain/delegate_job_transition.go` y prueba,
  `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`,
  `internal/project/app/delegate_jobs/{job_repository,service}.go`,
  `cmd/pandorx/job_cancel.go`, `cmd/pandorx/job_children.go` y pruebas de
  anidamiento/carreras.
- **Estimación:** 400–550 líneas.

### WU5 — Windows: terminación del árbol gestionado con Job Object

- **Base:** `develop` (independiente; puede ir en paralelo).
- **Alcance:** S8 y cierre de G7.
- **Diseño propuesto:** asignar el proceso del proveedor a un Job Object de
  Windows con `JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE`; en cancelación, cerrar el
  handle para terminar el árbol. Requiere un hook posterior a `Start` en el
  adaptador `cliexec` (hoy `configureCommand` corre antes). Si la asignación
  falla (jobs anidados/restricciones del host), degradar al comportamiento
  actual y registrarlo. Los workers detached usan `CREATE_BREAKAWAY_FROM_JOB` y
  quedan fuera deliberadamente.
- **Archivos:** `internal/orchestration/adapters/providers/cliexec/{cliexec.go,
  command_windows.go, command_other.go}` y
  `process_tree_windows_test.go` (cambia la expectativa actual: el descendiente
  debe terminar), `go.mod` si `golang.org/x/sys` pasa a dependencia directa.
- **Estimación:** 200–350 líneas.
- **Riesgo:** alto en CI Windows; si no es estable, dividerlo a otra issue.

### WU6 (opcional) — Política explícita de retención de worktrees

- **Base:** WU4.
- **Alcance:** S8/G10.
- **Diseño propuesto:** bandera del worker o campo persistido para elegir
  `preserve` (default actual) o `cleanup` en cancelación; documentar que la
  preservación es la opción de diagnóstico. Solo si el humano la considera
  necesaria; el comportamiento actual ya preserva.
- **Archivos:** `cmd/pandorx/worker_cmd.go`, `internal/orchestration/app/run_flow/`
  (worktree) y pruebas.
- **Estimación:** 100–200 líneas.

## 10. Orden, dependencias y entrega

```
WU1 ──▶ WU2 ──▶ WU3 ──▶ WU4 ──▶ WU6 (opcional)
WU5 (independiente, puede ir en paralelo desde develop)
```

- Estrategia: PRs apilados; cada PR ≤600 líneas contra su base inmediata y con
  pruebas propias.
- WU1 primero: sin recuperación, grupo y cascada heredan el mismo punto muerto.
- WU2 antes de WU3/WU4 para no propagar un motivo a medias ni migrar dos veces.
- WU4 cierra la parte de #10 que roza #12 (gobernanza de delegaciones anidadas);
  #12 seguirá siendo dueña de profundidad, presupuestos y trazabilidad completa.
- WU5 puede entregarse aparte; no bloquea el resto.

## 11. Riesgos

| Riesgo | Mitigación |
|---|---|
| Fabricar `cancelled` sin evidencia de parada | Default conservador: solo reparar con Attempt terminal; el cierre incierto es explícito y humano |
| Carrera cascada vs despacho de hijos | Cancelar el padre primero, reenumerar hasta punto fijo, idempotencia por Job |
| Cancelación de grupo parcialmente aplicada | CAS por Job dentro de una transacción; repetir la operación recupera el resto |
| Cambio de firma de `RequestCancellation` | Contenerlo en WU2 y actualizar mocks/llamadores en el mismo PR |
| Job Object inestable en CI Windows | Fallback al comportamiento actual + limitación documentada; mover a otra issue si falla |
| Migración de esquema | Columna aditiva nullable, esquema fresco y migrado equivalentes |
| Cambio de expectativa sobre Jobs pausados | Requiere aprobación humana explícita (hoy hay un test que afirma lo contrario) |
| Solapamiento con #12/#13 | Limitar #10 a cancelación; profundidad/gobernanza y métricas quedan para sus issues |

## 12. Decisiones resueltas (aprobación humana 2026-12-16)

1. **Recuperación de `cancelling`:** aprobado el default conservador
   (auto-reparar solo con Attempt terminal) + `--force-indeterminate` →
   `failed/cancellation_indeterminate`. No se crea un estado nuevo.
2. **Estados pausados:** `needs_input` y `awaiting_review_approval` son
   cancelables (necesario para cascada desde un padre que espera hijos).
3. **Grupo:** salta terminales, incluye pausados por coherencia con D2 y exige
   un actor autorizado; se devuelve resultado por miembro.
4. **Cascada:** hijos ya despachados primero (decisiones + grupo); propuestas
   pendientes y aplicación a grupos se cubren en WU4.
5. **Motivo:** ambos, código fijo + texto libre sanitizado con `--reason`,
   con límite y redacción de datos sensibles.
6. **Lease terminal:** se limpia `claimed_by`/`lease_expires_at` al confirmar la
   cancelación y en reconciliación.
7. **Windows:** el Job Object entra en #10 como WU5 en paralelo.
8. **Worktrees:** basta con documentar la preservación actual como opción de
   diagnóstico; WU6 de limpieza queda opcional.
9. **Autorización:** grupo y cascada exigen el mismo guard que `job children`
   (`requireParentOrchestrator`).
10. **Reintentos:** al cancelar un Job en `queued` con `next_attempt_at` se
    limpia el metadata de reintento y se registra `result_code=cancelled`.

## 13. Evidencia de exploración

| Consulta | Resultado |
|---|---|
| `gh issue view 10` | Requisitos: individual/grupo/cascada, hijos, slots/leases, temporales, worktrees opcionales, motivo, recuperación |
| `git log`/`git cherry`/`git diff origin/develop...<rama>` sobre ramas de cancelación | A15/A16 integrados por #108–#110; tips solo con documentos o checkpoints antiguos |
| `grep` de estados/transiciones/cancel en `internal/project` y `cmd/pandorx` | Inventario de la §2 y brechas G1–G10 |
| Lectura de `pdd/progress/{cancellation-contract-a15,lease-cancellation-effects}.md` y `pdd/tasks/cancel-job-a16.md` | Contrato A15 y límites declarados por A16 |
| `git worktree list` | Worktrees de cancelación ya inspeccionados; no hay otro trabajo funcional pendiente |

No se ejecutaron pruebas ni se modificó código de producción en esta exploración.
