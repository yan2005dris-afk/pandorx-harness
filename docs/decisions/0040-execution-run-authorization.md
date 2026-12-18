# ADR 0040: ExecutionRun es la ejecución autorizada de una revisión de tarea congelada

- **Status:** Proposed (para aprobación humana; sin implementación)
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `execution-run-a36` (A36.1-A36.3, épica #70)
- **Related:** ADR 0033 (revisión y autoridad de tarea), ADR 0034 §9 (manifiesto de contexto), ADR 0035 (árbol de delegaciones), ADR 0036 (journal por intento), ADR 0038 (escritor único del Job), ADR 0039 (aprobaciones de refinamiento); A12 (#38), A13 (#39), A35 (#69), A40 (#74)
- **Extiende:** ADR 0033 con la identidad de la ejecución que consume una revisión de tarea, sin cambiar su regla de autoridad.

## Contexto

La auditoría A36.1 ([`docs/architecture/execution-run-a36.md`](../architecture/execution-run-a36.md))
encontró cinco identidades de ejecución -Job, Attempt, Lineage, Step y grupo/lote-
y una revisión de tarea con su ledger de aprobaciones, pero ninguna entidad que
las combine:

- El Job congela la solicitud efectiva y su hash (`request_hash.go:18-95`), y el
  Attempt identifica cada claim aceptado (ADR 0036; `delegate_attempt.go:27-43`).
- El lineage guarda `SQLitePlanSlug` y `PDDGatePolicy`, pero no la revisión de
  tarea ni el hash del plan (`lineage.go:74-82`); `resolveTicket` relee el ticket
  y descarta representación y revisión (`service.go:1122-1182`).
- La aprobación de A35 se aplica como máximo una vez y proyecta a la revisión de
  tarea (`approval_store_sqlite.go:29-90`; `projection.go:30-77`), pero no
  registra qué ejecución habilitó ni tiene `job_id`/`run_id`.
- La autorización de delegación es booleana y del tool, no del trabajo
  (`delegation.go:59-82`); A40.2 ya centralizó la guarda de rol
  (`delegated_context.go:12-26`).
- `lineages.Save` es un upsert ciego (`lineage_store_sqlite.go:37-125`) y no hay
  clave de idempotencia por ejecución: dos `delegate` con claves distintas
  pueden encolar dos Jobs para la misma revisión aprobada.

Este ADR fija las decisiones irreversibles. No implementa nada; las unidades de
trabajo están en [`pdd/progress/execution-run-a36.md`](../../pdd/progress/execution-run-a36.md).

## Decisión

### D1. ExecutionRun tiene identidad propia y no absorbe las existentes

`ExecutionRun` es una entidad durable con `run_id` opaco (`run_<hex>`) por
encima de Job, Attempt, Lineage y Step. Registra referencias opcionales
(`job_id`, `attempt_id`, `lineage_id`, `step_id`) y su propio ciclo de vida; no
copia el ciclo de las otras. No se añade `run_id` a `delegation_jobs` ni una FK
que fije una cardinalidad.

Razones: Job -> Attempt ya es `1:N` (A13); Job -> Lineage no tiene máximo
demostrado (A12) y Lineage -> Step es `1:N`. Un run que se identifique con
cualquiera de ellas no sobrevive a la recuperación de lease, a una reanudación
humana o a un reintento. La única cardinalidad operativa que el contrato afirma
es que un run despacha como máximo un Job vivo a la vez; el resto se
reconstruye por consulta.

### D2. La revisión de tarea y su contenido se congelan al autorizar

Al autorizar, el run guarda `task_slug`, `task_representation`
(`markdown|sqlite`), `task_revision`, `task_status`, `plan_hash` (SHA-256 del
contenido leído) y `approval_id`. El despacho nunca vuelve a resolver la tarea
desde almacenamiento mutable. Si la tarea cambió, se compara la actual con la
congelada y se devuelve un error tipado de deriva; no se sigue en silencio la
revisión más nueva. `SQLitePlanSlug` sigue siendo un puntero de espejo, no
identidad (ADR 0033).

Razones: ADR 0033 D3 admite dos contadores (markdown y SQLite) y una regla de
autoridad; el registro congelado debe nombrar cuál leyó y qué revisión. El
criterio de A36.2 -"editar una tarea activa no cambia la revisión o
configuración del run"- solo se cumple si el run guarda el valor, no si lo
relee.

### D3. La autorización es explícita y está atada a la revisión aprobada

Cada run registra su base de autorización:

- `approval`: una fila `refinement_approvals` en estado `applied` cuyo
  `task_revision` coincide con la revisión congelada y cuya propuesta autorizó
  el checkpoint.
- `legacy_task_status`: ventana de compatibilidad para una tarea en `progress`
  sin historial de refinamiento, registrada con motivo. No hay run sin una base
  registrada.

En ambas se exige la decisión de política de delegación y se registran `scope`,
`source` y `reason` de `DelegationDecision` (`delegation.go:51-64`). La
comprobación compartida de A40.2 se ejecuta en el borde del caso de uso. No se
crea un segundo sistema de aprobación: se consume el ledger de A35.

Razones: "solo una revisión aprobada y autorizada inicia ejecución" no puede
significar dos decisiones distintas de "autorizado". La ventana legacy es
explícita porque las tareas anteriores a A35 no tienen fila de aprobación y
exigirla de golpe rompería ejecuciones válidas; su retirada se aprueba como
decisión humana.

### D4. Idempotencia por clave y hash del request

El run tiene `idempotency_key` (del llamante o derivada de
`task_slug + revisión congelada + approval_id + rol`) y `request_hash` canónico
de la solicitud congelada. `UNIQUE(idempotency_key)`: la misma clave y hash
devuelve el run guardado; la misma clave con otro hash es un conflicto tipado.
`UNIQUE(approval_id)` cuando no es NULL: una aprobación autoriza como máximo un
run. Un reintento nunca encola un segundo Job: la clave de idempotencia del Job
se deriva del `run_id`.

Razones: es el patrón ya probado en `delegation_jobs`
(`schema_workspace.go:186`; `delegate_job_repository_sqlite.go:215-236`) y en
`refinement_approvals`, reutilizado sin compartir tabla.

### D5. La concurrencia se resuelve por CAS sobre la fila del run

La creación es `INSERT ... ON CONFLICT DO NOTHING` seguida de relectura, y cada
transición es un CAS `WHERE id = ? AND state = ? AND generation = ?` que
incrementa `generation` como fencing token. Un perdedor observa el estado del
ganador; no escribe.

Razones: `lineages.Save` no tiene CAS y dos procesos pueden perder pasos por
last-payload-wins (`lineage_store_sqlite.go:37-125`). El run no puede apoyar su
exclusión mutua en un almacén que no la ofrece.

### D6. Aceptación y transición confirmada son estados distintos

Crear la fila del run es la aceptación. Encolar el Job y el claim del worker con
su Attempt son las transiciones confirmadas. El run registra cada una con hora y
causa. Un crash entre aceptación y confirmación se reconcilia con un comando
explícito que lee las filas durables; nada se re-despacha automáticamente.

Razones: el lease del Job ya distingue aceptación de posesión confirmada; el run
debe usar la misma semántica en vez de declarar "iniciado" al insertar.

### D7. La recuperación parte del estado durable

Estados del run: `authorized`, `dispatched`, `running`, `paused`, `succeeded`,
`failed`, `cancelled`, `expired`, `indeterminate`. La reconciliación cierra runs
terminales, enlaza Jobs/Attempts/Lineages ya existentes y solo re-despacha si no
hay Job ni lease vivo y la política de reintento lo permite. Un intento perdido
es `indeterminate`; nunca se presume `failed` ni se repite el trabajo del
proveedor por el hecho de que falte el resultado.

### D8. Efectos externos: como máximo una vez por despacho, nunca exactamente una vez

El run garantiza una sola autorización aceptada y fencing por intento. No puede
garantizar que una llamada al proveedor o un efecto lateral ocurra exactamente
una vez. Registra hechos confirmados y marca como `indeterminate` lo que no sabe;
la CLI y la documentación no prometen exactly-once. Se reutiliza el vocabulario
del worker: solo se reintenta antes de un efecto demostrado, y una invocación
incierta es terminal e indeterminada (`worker_cmd.go:496-545,948`).

### D9. Fronteras

No se crea un segundo almacén de propuestas, ni un modelo de intento nuevo, ni
otro contador de revisión de tarea. Ningún código cierra issues de GitHub y no
se añade superficie MCP. El manifiesto de contexto de ADR 0034 §9 consume
`execution_run_id` como valor opaco y no deriva cardinalidades de él.

## Compatibilidad y migración

Migración aditiva del workspace v18 -> v19 (tabla `execution_runs` e índices),
idempotente, con el backup existente. Los binarios antiguos ignoran la tabla. No
se inventan runs para Jobs históricos: la ausencia de run es un estado legible.
La CLI/JSON gana campos aditivos. La ventana `legacy_task_status` se retira por
decisión humana, no por un borrado automático.

## Consecuencias

- Una ejecución deja de ser solo un Job o un lineage: tiene una identidad que
  sobrevive a intentos, leases y reanudaciones.
- La revisión que se ejecuta es la que se autorizó; la deriva se reporta.
- La aprobación de A35 gana un consumidor explícito sin cambiar su ledger.
- El run añade una fila y una migración; no cambia el worker ni el estado del Job.
- La ventana legacy es deuda visible que un humano debe cerrar.

## Alternativas consideradas

1. **Usar el lineage como run.** Rechazada: es mutable, no tiene CAS y no guarda revisión ni autorización.
2. **Usar el Job como run.** Rechazada: es la solicitud de despacho, sus campos se sobrescriben en pausas y reintentos, y no congela una revisión de tarea.
3. **Un run por Attempt o por Step.** Rechazada: A13 ya es la identidad por claim y el Step ya es la invocación de proveedor; el run debe sobrevivir al intento.
4. **`run_id` en `delegation_jobs`.** Rechazada: fija una cardinalidad no probada y toca a todos los consumidores del Job.
5. **Exigir aprobación a todo run desde el primer día.** Diferida: las tareas previas a A35 no tienen aprobación; la ventana legacy se registra y se retira después.
6. **Prometer exactly-once externo.** Rechazada: el worker ya modela lo indeterminado; prometerlo sería falso.

## Criterios para las unidades siguientes

- **WU1:** entidad, esquema v19 y repositorio con CAS, idempotencia y conflicto tipado; migración de ida y vuelta sobre base temporal.
- **WU2:** congelar `(slug, representación, revisión, status, plan_hash)` y la configuración resuelta; deriva detectada y probada; ningún cambio de `delegation_jobs`.
- **WU3:** solo una revisión aprobada y autorizada inicia; misma clave no duplica run ni Job; dos conexiones producen un ganador; la política de A40.2 se consume.
- **WU4:** fallo, concurrencia y recuperación con puntos de crash inyectados; nada se re-ejecuta automáticamente; el resultado incierto es `indeterminate`.
- **WU5:** visibilidad de solo lectura, `pdd doctor` y documentación; sin cerrar issues.

## Fuentes

- `docs/architecture/execution-run-a36.md`; auditorías A33, A34, A35 y A40.
- `internal/{shared/platform/sqlite,project/{domain,app/delegate_jobs,adapters/sqlite},orchestration/{domain,app/run_flow,app/delegate},pdd/{domain,app/refinement,adapters/sqlite},governance/{domain,adapters/fs}}`; `cmd/pandorx/{delegate_cmd.go,worker_cmd.go,pdd_items.go}`.
- ADR 0033, ADR 0034, ADR 0035, ADR 0036, ADR 0038, ADR 0039.
