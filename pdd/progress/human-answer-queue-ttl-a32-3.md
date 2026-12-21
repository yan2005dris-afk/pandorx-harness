# Plan: [A32.3] Proteger la respuesta humana del TTL de cola

Slug: human-answer-queue-ttl-a32-3
Status: progress
Revision: 1
Fecha: 2026-12-21
Issue: [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66) (épica A32)
Auditoría: [`docs/architecture/recovery-a32.md`](../../docs/architecture/recovery-a32.md) (riesgo R3 §5, unidad A32.3 §7)
Base: `origin/develop`
Decisión de producto: exención total, aprobada por el humano.
Decisiones aprobadas: D1 backfill conservador, D2 marcador interno, D3 incluye R7, D4 no cerrar #66.

## 1. Descripción y alcance

Tras una respuesta humana, `AnswerInputCheckpoint` devuelve el Job de `needs_input` a
`queued` con `queued_at` fresco (S7.5) y la respuesta aplicada (`user_answer`,
`answer_command_id`, `answered_by`, `answered_at`). Pero `Service.Claim` mide el TTL de
cola contra `queued_at` y, si ningún worker lo reclama en 30 minutos por defecto
(`--queue-ttl`, `internal/jobs/service.go`), el primer claim que lo tome lo pasa a
`expired` con `ExpireClaimed`: la respuesta ya aplicada se descarta como trabajo
pendiente. Los escenarios reales son autostart deshabilitado
(`PANDORX_NO_AUTOSTART=1`), fallo del spawn que lanza `job answer`
(`internal/cli/job_answer.go`), workers saturados o ausentes. La auditoría A32.1 lo
registra como **R3** y propone A32.3 en §7.

Hoy un Job en `needs_input` espera indefinidamente porque no está en la cola, pero la
respuesta que resuelve la pausa puede caducar en 30 minutos: la garantía de espera se
pierde justo al responder.

Objetivo: una respuesta humana aplicada es trabajo durable y **nunca** se descarta por
el TTL automático de cola. Se conserva hasta que un worker la reclame; descartarla exige
cancelar el Job explícitamente. El TTL sigue protegiendo la cola de Jobs nunca
respondidos.

Alcance:

1. Un marcador durable y explícito en la fila del Job (no una heurística de fechas).
2. Escritura del marcador en la única ruta de respuesta humana, compartida por todas
   las superficies.
3. Consumo atómico del marcador en el mismo claim transaccional que pasa
   `queued → running`.
4. Exención total del TTL de cola en `Service.Claim` mientras la respuesta esté
   pendiente de consumo.
5. Migración aditiva y backfill conservador de filas existentes.
6. Pruebas unitarias, de migración y de integración con recursos temporales.
7. Retiro del flag muerto `DelegateJob.Recovered` y corrección del comentario de
   `Claim` (R7 de la auditoría).

Fuera de alcance (qué NO entra):

- Nuevos flags, comandos o campos de superficie: `--queue-ttl` conserva su contrato.
- El TTL de reanudaciones por lote de hijos (`ResumeChildCheckpoint`, decisión de
  máquina) o de revisiones suspendidas: cada camino mantiene su comportamiento.
- Recuperar respuestas de Jobs ya expirados: la exención aplica hacia adelante; las
  filas terminales no se reabren.
- Expiración administrativa explícita (`Service.Expire`, sin superficie CLI) y
  `job prune`: no son la ruta automática que este plan protege.
- Reescribir la auditoría A32.1 ni cerrar la épica #66.

Tamaño estimado: M (~450-550 líneas con pruebas; el techo puede acercarse a 600 con la integración).
Estrategia de entrega: Single Pull Request a develop; fallback explícito a 2 Work Units (WU1: A32.3 + retiro de R7 con unitarias y migración; WU2: integración worker) si `pandorx pdd pr-size` supera 600.

## 2. Dependencias previas

| Capacidad | Dónde existe hoy |
|---|---|
| Identidad e idempotencia de la respuesta humana | `internal/jobs/checkpoint_answer.go`; `delegate_checkpoint_answer.go`; ADR 0042; A38 |
| Atribución de la respuesta | `answered_by`, `answered_at`, `answer_command_id` en `delegation_jobs` (migración v21) |
| Ventana fresca de cola tras responder | S7.5: `queued_at = now` en `AnswerInputCheckpoint`; `TestResumedJobGetsFreshQueueTTL` |
| Claim con fencing y attempt | `claimSelectedJob` / `selectClaimCandidate` en `internal/jobs/delegate_job_repository_sqlite.go`; `Claim` y `ClaimScheduled` |
| TTL de cola | `DefaultQueuedTTL` y el chequeo en `Service.Claim` (`internal/jobs/service.go`) |
| Expiración con lease | `ExpireClaimed` (transición `running → expired`, attempt `expired`) |
| Cancelación | `requestCancellationTx` (`queued → cancelled` directo, sin lease) |
| Flag muerto `Recovered` | `delegate_job.go`; `claimSelectedJob` lo fija a false; `Service.Claim` lo consulta (R7) |
| Migraciones del workspace | `internal/sqlite/engine.go` (`workspaceSchemaVersion`), `schema_workspace.go`; v21 checkpoint, v22 budget |
| Auditoría del hueco | `docs/architecture/recovery-a32.md` R3 y §7 |

Dependencias de issue: A32.1 (auditoría, entregada en #309), A38 (checkpoint humano) y
S7.5 (ventana fresca) ya existen. No se requiere proveedor, credencial ni servicio
externo para este cambio.

## 3. Specs numeradas

- **S1 - Marcador durable explícito.** `delegation_jobs.human_answer_pending INTEGER NOT NULL DEFAULT 0`.
  Vale 1 solo mientras un Job en `queued` lleva una respuesta humana aplicada que ningún
  claim consumió. Nunca se deriva de `user_answer`, `answered_at` ni de comparar
  timestamps.
- **S2 - Único escritor.** `AnswerInputCheckpoint` pone el marcador a 1 en la misma
  sentencia que aplica la respuesta. Todas las superficies (CLI, watch, IPC/broker,
  tool/delegate y el puerto legado `ResumeWithAnswer`) convergen ahí; ningún otro
  camino lo activa.
- **S3 - Consumo atómico en el claim.** El CAS que pasa `queued → running`
  (`claimSelectedJob`, compartido por `Claim` y `ClaimScheduled`) pone el marcador a 0
  en la misma sentencia que incrementa `lease_generation` e inserta el attempt. El
  valor previo se expone en un campo transitorio no persistido (`ResumedFromAnswer`,
  `db:"-"`) leído de la fila seleccionada antes del CAS. Si el CAS pierde, no cambia nada.
- **S4 - Exención total.** `Service.Claim` no expira un Job reclamado desde una respuesta
  pendiente, sin importar la antigüedad de `queued_at`. No hay variante de TTL acotado.
- **S5 - TTL intacto para nunca respondidos.** Con marcador 0 se conserva exactamente el
  comportamiento actual: el Job reclamado pasa a `expired`, el attempt a `expired` con
  `queue_expired`, se anexa el evento `claimed_expired` y el motivo
  `job expired in queue`.
- **S6 - Sin herencia.** `PauseNeedsInput` y `ScheduleRetry` ponen el marcador a 0: una
  pausa nueva reemplaza la respuesta y un retry es una entrada de cola nueva, acotada por
  TTL. Un Job reencolado por retry tras consumir la respuesta sí caduca.
- **S7 - Cancelar es el descarte.** La cancelación de un Job `queued` no consulta el
  marcador: transiciona a `cancelled` y lo limpia (la respuesta no se consumirá), pero
  conserva `user_answer`, `answer_command_id`, `answered_by` y `answered_at` como
  evidencia. La expiración administrativa también limpia el marcador al salir de `queued`.
- **S8 - Evidencia intacta.** Claim, TTL y cancelación no borran los campos de la
  respuesta. `answer_command_id` sobrevive al consumo para que un replay del mismo
  comando tras el claim siga devolviendo `ErrAlreadyAnswered`.
- **S9 - Migración aditiva v23.** Se agrega la columna con default 0; se backfillea de
  forma conservadora a 1 solo cuando la fila está `queued`, tiene `answer_command_id`
  no nulo y `next_attempt_at` nulo (respuesta aplicada y no reencolada por retry). La
  segunda apertura es no-op y existe copia previa restaurable.
- **S10 - Invariante de estado.** `human_answer_pending = 1` implica `state = 'queued'`:
  toda transición que saca al Job de `queued` (claim, cancelación, expiración) limpia el
  marcador.
- **S11 - Sin superficie nueva.** No hay flag, estado de la máquina de estados, tabla
  nueva ni campo JSON nuevo: el marcador es interno (`json:"-"`). El contrato de
  `--queue-ttl 0` (sin expiración) no cambia.
- **S12 - Pruebas con recursos temporales.** SQLite y workspaces efímeros en
  `t.TempDir()`, Jobs sintéticos; nunca la base, los Jobs ni los procesos del usuario.
- **S13 - Referencias.** El plan y el PR citan #66, R3, R7 y la unidad A32.3 de la auditoría.
- **S14 - Retiro de `Recovered` (R7).** Se elimina el campo `DelegateJob.Recovered`, su
  asignación en el claim y el término `!job.Recovered` del TTL. El comentario de `Claim`
  describe solo el CAS sobre `queued`: un `running` con lease vencida lo finaliza
  `finalizeExpiredLeases` antes del claim, no el claim. Sin cambio de comportamiento.

## 4. Contrato de entrada

Issue #66 (A32) y la auditoría `recovery-a32.md` (R3). El workspace es un repositorio
con su base SQLite de workspace (`delegation_jobs`), Jobs en cualquier estado y, si
existe, el marcador de una respuesta humana pendiente. La decisión de producto ya está
tomada: exención total. No se necesita proveedor, credencial, red ni datos del usuario.

## 5. Contrato de salida

- Un Job `queued` cuya última entrada a la cola fue una respuesta humana aplicada no se
  expira por TTL; el siguiente claim lo ejecuta y consume el marcador.
- Un Job `queued` nunca respondido se expira exactamente como hoy al superar
  `--queue-ttl`.
- Un Job cancelado conserva la respuesta como evidencia y no vuelve a la cola.
- Esquema v23 con la columna nueva, migración idempotente y copia previa.
- El flag muerto `Recovered` ya no existe; el TTL no consulta estado en memoria del claim.
- Sin cambios de CLI, JSON, estados ni cierre automático de issues.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** pruebas en sandbox con bases SQLite efímeras en
  `t.TempDir()` y Jobs sintéticos. Se cubre la migración v22 → v23 con verificación de
  copia y rollback (restaurar el backup y comprobar la forma previa), la equivalencia
  entre base fresca y migrada, el backfill de cada caso, la concurrencia (dos workers
  reclamando el mismo Job y respuesta vs claim en paralelo) y el replay idempotente.
  Una base en modo read-only verifica que las consultas de estado no escriben. Nunca se
  tocan la base, los Jobs, los worktrees ni los procesos reales del usuario; cada
  recurso vive bajo el directorio temporal del test.
- El CAS con `lease_generation` y el attempt existente se mantienen: el marcador no
  introduce un segundo propietario. Dos claims concurrentes siguen produciendo un solo
  ganador.
- Si el proceso cae entre la respuesta y el claim, el marcador ya está confirmado en la
  misma transacción que la respuesta; al reabrir la base sigue valiendo 1.
- Si la migración falla, no se aplica: la transacción y la copia previa son el punto de
  rollback.
- La exención no crea trabajo nuevo ni ejecuta nada: solo impide que el TTL descarte una
  respuesta ya persistida. Un Job exento sin workers espera, que es el comportamiento
  pedido.

## 7. Archivos afectados

- `internal/jobs/delegate_job.go` (campos del marcador y snapshot previo al claim)
- `internal/jobs/delegate_job_repository_sqlite.go` (columnas, scan, CAS de claim,
  pausa, retry y expiración administrativa)
- `internal/jobs/delegate_checkpoint_answer.go` (escritura del marcador al responder)
- `internal/jobs/service.go` (exención del TTL y comentario del contrato)
- `internal/sqlite/schema_workspace.go` (columna en el esquema base)
- `internal/sqlite/engine.go` (versión v23 y migración con backfill)
- `internal/jobs/delegate_job_answer_ttl_test.go` (nuevo; unitarias)
- `internal/sqlite/human_answer_pending_migration_test.go` (nuevo; migración)
- `internal/cli/worker_queue_ttl_test.go` (nuevo; integración worker)
- `pdd/plan/human-answer-queue-ttl-a32-3.md` (este plan)

## 8. Diseño propuesto: marcador durable y consumo atómico

```sql
-- Responder (AnswerInputCheckpoint, única ruta de todas las superficies)
UPDATE delegation_jobs
SET state = 'queued', user_answer = ?, queued_at = ?,
    checkpoint_id = ?, answer_command_id = ?, answered_by = ?, answered_at = ?,
    human_answer_pending = 1, claimed_by = NULL, lease_expires_at = NULL
WHERE id = ? AND state = 'needs_input' AND ...;

-- Reclamar (claimSelectedJob: mismo CAS de hoy, mismo fencing)
UPDATE delegation_jobs
SET state = 'running', ..., lease_generation = lease_generation + 1,
    human_answer_pending = 0
WHERE id = ? AND state = 'queued' AND lease_generation = ? AND ...
RETURNING <delegateJobColumns>;
```

En Go, tras el CAS: `claimed.ResumedFromAnswer = selected.HumanAnswerPending`. El
chequeo del TTL queda:

```go
if !job.ResumedFromAnswer && s.queueTTL > 0 && !queuedAt.IsZero() && now.Sub(queuedAt) > s.queueTTL {
    // ExpireClaimed(...) y continuar, como hoy
}
```

Por qué esta forma:

- La decisión de eximir se toma del **valor durable leído en la misma transacción**
  que consume el marcador, no de una segunda lectura ni de una fecha. No hay ventana
  entre decidir y consumir: o el CAS gana y ambos efectos son atómicos, o pierde y no
  cambió nada.
- El marcador es un booleano ortogonal: no altera la máquina de estados, ni las
  consultas `state = 'queued'`, ni la selección por prioridad/aging.
- `ResumedFromAnswer` es transitorio (`db:"-"`): no se persiste ni se serializa.

## 9. Diseño propuesto: expiración, cancelación y casos límite

- **Dónde se salta la expiración:** solo en `Service.Claim`, tras el claim exitoso: el
  chequeo ocurre después porque `ExpireClaimed` exige un lease, y la exención solo decide
  si ese Job reclamado se expira o se entrega. `ExpireClaimed` sigue siendo la transición
  de los Jobs no respondidos. No se toca la selección de candidatos.
- **Retiro de `Recovered` (R7):** se elimina el campo, la asignación
  `claimed.Recovered = false` y el término `!job.Recovered` del TTL. El comentario de
  `Claim` deja de prometer que reclama un `running` con lease vencida: solo selecciona
  `queued`, y el lease vencido lo finaliza `finalizeExpiredLeases` antes del claim. No hay
  cambio de comportamiento, solo se retira código muerto y una promesa falsa.
- **Backfill de la migración:** `state='queued' AND answer_command_id IS NOT NULL AND
  next_attempt_at IS NULL`. Una respuesta aplicada siempre deja `next_attempt_at` nulo
  (el claim previo lo limpió) y un retry posterior lo fija. El predicado puede
  sobreproteger una fila reanudada por lote de hijos que arrastre un `answer_command_id`
  viejo; ese falso positivo solo retrasa el TTL hasta el próximo claim, jamás descarta
  una respuesta.
- **Cancelación:** el UPDATE `queued → cancelled` no cambia su CAS; agrega
  `human_answer_pending = 0`. El Job conserva `user_answer` y la atribución.
- **Expiración administrativa:** agrega `human_answer_pending = 0` para cumplir S10;
  sigue siendo explícita y sin superficie CLI.
- **Replay tras el claim:** `answer_command_id` y `checkpoint_id` no se limpian, así que
  `classifyCheckpointAnswer` sigue distinguiendo replay (`ErrAlreadyAnswered`) de
  checkpoint obsoleto.
- **Pausa nueva:** `PauseNeedsInput` limpia el marcador junto con los campos de
  respuesta que ya limpia.
- **Retry:** `ScheduleRetry` limpia el marcador; el Job reencolado vuelve a estar sujeto
  al TTL.
- **Legacy:** filas sin `queued_at` siguen cayendo a `created_at`; el marcador se evalúa
  antes de esa caída y no depende de ella.

## 10. Alternativas consideradas y descartadas

1. **Heurística sobre campos existentes** (`user_answer != ''`, o
   `answered_at > started_at`). Descartada: `user_answer` nunca se limpia (el worker la
   necesita tras el claim), así que eximiría para siempre; comparar fechas depende del
   reloj y de que un retry resetea `started_at`.
2. **Reutilizar `answer_command_id` como marcador y limpiarlo en el claim.** Descartada:
   rompe la clasificación de replay post-claim (`ErrAlreadyAnswered` pasaría a
   `ErrCheckpointObsolete`) y pierde atribución durable.
3. **Un estado nuevo** (`queued_answered`). Descartada: obliga a tocar la máquina de
   estados, selección, cancelación, status y todas sus pruebas para expresar un hecho
   ortogonal.
4. **Tabla separada de respuestas pendientes.** Descartada: duplica la fuente de verdad;
   ADR 0042 ya eligió la fila del Job más el journal.
5. **Limpiar el marcador en `StartAttempt` en vez del CAS de claim.** Descartada: deja
   filas `running` con el marcador y exige limpiarlo también en expiración de lease y
   retry; el CAS de claim da una invariante más fuerte con menos puntos.
6. **`queue_expires_at` calculado al encolar.** Descartada: el TTL es política de
   `Service`, no la conocen las rutas del repositorio que encolan (respuesta, retry,
   hijos), y cada una tendría que recalcularlo.
7. **No expirar nunca la cola.** Descartada: viola el requisito de que el TTL siga
   aplicando a Jobs nunca respondidos.
8. **Mantener `Recovered` como deuda documentada.** Descartada por D3: es código muerto,
   su comentario induce a error y el TTL no debe depender de un flag que nunca se activa.

## 11. Invariantes

- **I1:** `human_answer_pending = 1` ⇒ `state = 'queued'`.
- **I2:** un claim exitoso nunca deja el marcador en 1 en la base; la exención se decide
  con el snapshot previo del mismo CAS.
- **I3:** una respuesta aplicada no se pierde por TTL: el Job queda `queued` hasta que un
  worker lo reclame.
- **I4:** un Job nunca respondido se expira igual que hoy.
- **I5:** un retry posterior al consumo no hereda la exención.
- **I6:** cancelar siempre es posible desde `queued` y conserva la evidencia.
- **I7:** no hay doble propietario: `lease_generation`, el attempt y el CAS no cambian.
- **I8:** la migración es idempotente y reversible con la copia previa.
- **I9:** no queda estado en memoria del claim que el TTL consulte: `Recovered` no existe
  y la única excepción es `ResumedFromAnswer`, derivado del marcador durable.

## 12. Pruebas

Unitarias (`internal/jobs/delegate_job_answer_ttl_test.go`, reutilizando
`openTwoConnections`, `enqueueJob`, `leaseOf`):

- `TestAnsweredJobIsNotExpiredByQueueTTL`: claim, pausa, `jobs.AnswerCheckpoint`,
  `queued_at` envejecido una hora y segundo claim devuelve el mismo Job `running` con
  `UserAnswer` intacta; el marcador durable quedó en 0.
- `TestConsumedAnswerDoesNotExemptRetryFromQueueTTL`: responder, reclamar (consumo),
  `ScheduleRetry`, envejecer y reclamar → `ErrNoQueuedJob` y fila `expired` con
  `job expired in queue`.
- `TestPendingAnswerMarkerSurvivesReopen`: responder, cerrar y reabrir la base, claim →
  no expira.
- `TestCancelQueuedJobWithPendingAnswerKeepsEvidence`: responder y cancelar → `cancelled`,
  marcador 0 y campos de respuesta intactos.
- `TestClaimConsumesPendingAnswerMarkerOnce`: tras el claim la base tiene 0 y el Job
  devuelto expone `ResumedFromAnswer`; un Job posterior no lo hereda.
- `TestAnswerReplayAfterClaimStillReturnsAlreadyAnswered`: replay del mismo comando tras
  el claim → `ErrAlreadyAnswered`.
- `TestExpireClearsPendingAnswerMarker`: expiración administrativa → `expired`,
  marcador 0, `user_answer` conservada.
- Regresiones existentes: `TestDelegateJobExpireStaleQueuedJobs`,
  `TestResumedJobGetsFreshQueueTTL`, `TestExpireRequeuedJob`,
  `TestAnswerInputCheckpoint*` y `TestExpireAndClaimRaceOnRequeuedJob`.
- R7: `go test ./internal/jobs/ -run 'Lease|Claim|Expire'`
  (`TestExpiredLeaseIsTerminalAndAttemptIsNotReclaimed`,
  `TestDelegateJobDoesNotReclaimExpiredLease`, `TestTwoWorkersClaimTheSameJobOnce`,
  `TestExpireAndClaimRaceOnRequeuedJob`): el retiro del flag no cambia la finalización
  del lease vencido. El paquete compila sin `DelegateJob.Recovered`.

Migración (`internal/sqlite/human_answer_pending_migration_test.go`, molde de
`checkpoint_answer_migration_test.go`):

- `TestWorkspaceV22MigratesHumanAnswerPending`: forma fresca vs migrada; siembra de filas
  (respuesta pendiente, retry con `next_attempt_at`, nunca respondida, respuesta
  terminal); `ALTER TABLE ... DROP COLUMN` + versión 22; reapertura; solo la pendiente
  queda en 1; copia con versión 22 sin la columna; segunda apertura no-op.

Integración (`internal/cli/worker_queue_ttl_test.go`, con el arnés de
`worker_cmd_test.go`, proveedor mock y SQLite temporal):

- `TestWorkerRunsAnsweredJobAfterQueueTTL`: respuesta aplicada, `queued_at` vencido,
  worker `--once` → el Job termina `done`, no `expired`, y la respuesta llegó al
  ejecutor.
- `TestWorkerExpiresUnansweredJobAfterQueueTTL`: Job sin responder con `queued_at`
  vencido → `expired`, sin invocar al proveedor.
- `TestAnswerAndClaimRaceHasOneOwner`: dos conexiones, respuesta y claim en paralelo;
  o gana el claim y la respuesta queda obsoleta, o gana la respuesta y el claim la
  ejecuta; nunca dos propietarios ni una fila `queued` con marcador y lease viva.

## 13. Criterios de aceptación

| Criterio | Verificación |
|---|---|
| Una respuesta pendiente no se expira por TTL | `TestAnsweredJobIsNotExpiredByQueueTTL` + integración |
| El TTL sigue expirando Jobs nunca respondidos | `TestDelegateJobExpireStaleQueuedJobs` + integración |
| Un retry tras consumir la respuesta sí caduca | `TestConsumedAnswerDoesNotExemptRetryFromQueueTTL` |
| El marcador se consume en el mismo CAS del claim | `TestClaimConsumesPendingAnswerMarkerOnce`; I2 |
| Cancelar funciona y conserva evidencia | `TestCancelQueuedJobWithPendingAnswerKeepsEvidence` |
| El replay post-claim sigue siendo idempotente | `TestAnswerReplayAfterClaimStillReturnsAlreadyAnswered` |
| Sin doble propietario | `TestTwoWorkersClaimTheSameJobOnce`, `TestAnswerAndClaimRaceHasOneOwner` |
| Migración aditiva, idempotente y restaurable | `TestWorkspaceV22MigratesHumanAnswerPending` |
| R7 retirado sin cambiar la recuperación de leases | sin `DelegateJob.Recovered` ni `!job.Recovered`; `go test ./internal/jobs/ -run 'Lease\|Claim'` |
| Sin cambios de superficie | revisión del diff: sin flags, estados, tablas ni JSON |
| Tamaño por PR ≤600 | `pandorx pdd pr-size --base origin/develop --head HEAD` |

## 14. Unidades de entrega y estimación

- **WU1 - Marcador, claim, TTL y retiro de R7 (~350-450 líneas).** Columna y migración
  v23 con backfill, campo en `DelegateJob`, scan/columnas, escritura al responder,
  consumo en el CAS, exención en `Service.Claim`, limpiezas de
  pausa/retry/cancelación/expiración, retiro de `Recovered` y corrección del comentario
  de `Claim`, más unitarias de `internal/jobs` y migración de `internal/sqlite`.
- **WU2 - Integración worker (~100-150 líneas).** `internal/cli/worker_queue_ttl_test.go`
  con worker `--once`, proveedor mock y base temporal; se entrega en el mismo PR si cabe
  o como PR apilado si WU1 lo agota.

Total estimado: ~450-600 líneas. Con R7 el rango se acerca al límite: el fallback a 2
Work Units (WU1 y WU2) es explícito y cada PR se mide contra su base inmediata.

## 15. Riesgos

- **R1 - Migración sobre una tabla grande.** El `ALTER TABLE ... ADD COLUMN` con default
  es aditivo y el backfill usa el índice de estado existente; se prueba en base temporal
  y la copia previa cubre el rollback.
- **R2 - Falso positivo del backfill.** Una fila reanudada por lote de hijos con
  `answer_command_id` viejo puede quedar exenta una vez. Nunca descarta trabajo; se
  documenta como límite.
- **R3 - Respuestas previas a la actualización no cubiertas por el backfill.** Si una
  fila no cumple el predicado, conserva el comportamiento anterior para su ventana
  actual (acotada por el TTL); el texto de la respuesta sigue en la fila. Se documenta.
- **R4 - Fuga futura del marcador.** Una nueva ruta de encolado podría olvidar limpiarlo.
  Mitigación: I1/I2 en pruebas y limpieza defensiva en pausa, retry, cancelación y
  expiración.
- **R5 - Job exento esperando sin workers.** Es el comportamiento pedido, pero un
  operador debe poder verlo: `job status` muestra `queued` con la respuesta. Un aviso
  explícito queda como mejora futura.
- **R6 - Alcance.** Se incluye el retiro de R7 por D3, pero no las reanudaciones de
  hijos; si aparece un hueco equivalente allí, es otra unidad.

## 16. Decisiones aprobadas

- **D1 (aprobada):** backfill conservador en la migración. Puede sobreproteger una fila
  reanudada por lote de hijos, pero nunca descarta una respuesta.
- **D2 (aprobada):** marcador interno, sin campo JSON ni cambio de `job status`.
- **D3 (aprobada):** incluir R7 en este trabajo: retirar `DelegateJob.Recovered`, su
  asignación en el claim y el término del TTL, y corregir el comentario de `Claim`.
- **D4 (aprobada):** no cerrar #66 ni issues relacionados automáticamente.

## 17. Verificación

| Check | Requerido | Comando | Estado |
|---|---|---|---|
| Validación del plan | Sí | `pandorx pdd validate plan pdd/progress/human-answer-queue-ttl-a32-3.md --strict` | passed |
| Unitarias de jobs | Sí | `go test ./internal/jobs/ -run 'QueueTTL|Answer|Expire'` | pending |
| Migración | Sí | `go test ./internal/sqlite/ -run 'Migration|Migrates'` | pending |
| Integración worker | Sí | `go test ./internal/cli/ -run 'Worker.*QueueTTL'` | pending |
| Regresión de leases tras retirar `Recovered` | Sí | `go test ./internal/jobs/ -run 'Lease|Claim'` | pending |
| Regresión del paquete | Sí | `go test ./internal/jobs/ ./internal/sqlite/ ./internal/cli/` | pending |
| Tamaño por PR | Sí | `pandorx pdd pr-size --base origin/develop --head HEAD` | pending |

## 18. Referencias

- Épica [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66) (A32).
- Auditoría A32.1: `docs/architecture/recovery-a32.md`, riesgo R3 (§5), riesgo R7 (§5),
  fila de la tabla §4 "Respuesta aplicada, worker no arrancó" y unidad A32.3 (§7).
- ADR 0042: `docs/decisions/0042-human-checkpoint-answers.md`.
- Código: `internal/jobs/service.go`, `delegate_checkpoint_answer.go`,
  `delegate_job.go`, `delegate_job_repository_sqlite.go`; `internal/sqlite/engine.go`,
  `schema_workspace.go`; `internal/cli/job_answer.go`, `worker_cmd.go`.
- S7.5: `TestResumedJobGetsFreshQueueTTL` (`internal/jobs/delegate_job_lifecycle_test.go`).

## 19. Registro de implementación

### WU1 - Marcador, claim, TTL y retiro de R7

- Fecha: 2026-12-21 · Rama: `feat/a32-3-wu1-answer-ttl`.
- El diff medido de la unidad completa superaba 600 líneas (~616), así que se aplicó
  el fallback del plan: WU1 (A32.3 + R7 + unitarias/migración) y WU2 (integración
  worker).
- Implementado: migración v23 aditiva con backfill conservador; marcador escrito en
  `AnswerInputCheckpoint`; consumo en el CAS de `claimSelectedJob` con
  `ResumedFromAnswer`; exención en `Service.Claim`; limpieza en pausa, retry,
  cancelación y expiración; retiro de `DelegateJob.Recovered` (R7) y corrección del
  comentario de `Claim`.
- Pruebas: `internal/jobs/delegate_job_answer_ttl_test.go` (8 unitarias) y
  `internal/sqlite/human_answer_pending_migration_test.go` (migración, backfill,
  copia previa e idempotencia).
- Verificación: `go test ./...` en verde; `gofmt` y `go vet` limpios.

### WU2 - Integración worker

- Fecha: 2026-12-21 · Rama: `feat/a32-3-wu2-worker-integration` (base WU1).
- `internal/cli/worker_queue_ttl_test.go`: un Job respondido con `queued_at` vencido
  se reclama y ejecuta (`done`, proveedor invocado); un Job nunca respondido con la
  misma antigüedad se expira sin invocar al proveedor.
