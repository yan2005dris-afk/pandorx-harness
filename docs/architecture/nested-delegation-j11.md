# Gobernanza de delegaciones anidadas (JOB-11 / #12)

Base observada: `origin/develop` en `e772652` (2026-12-17).

Issues relacionadas: [#12](https://github.com/yan2005dris-afk/pandorx-harness/issues/12) (esta auditoría),
[#43](https://github.com/yan2005dris-afk/pandorx-harness/issues/43) (A17),
[#10](https://github.com/yan2005dris-afk/pandorx-harness/issues/10) (JOB-09),
[#11](https://github.com/yan2005dris-afk/pandorx-harness/issues/11) (JOB-10),
[#9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) (JOB-08).

Decisiones propuestas: [ADR 0035](../decisions/0035-nested-delegation-governance.md).
Plan de implementación: `pdd/progress/nested-delegation-j11.md`.

## Alcance y relación con A17

A17 (#43) ya auditó las rutas de creación de trabajo y cerró su hallazgo principal: la guarda
`requireParentOrchestrator` en `native-fallback begin` antes de abrir la base, la liberación del slot
del padre al pausarse y la admisión limitada por concurrencia. Su revisión está en
`pdd/review/audit-nested-delegation-a17.md` y su tarea sigue abierta en
`pdd/tasks/audit-nested-delegation-a17.md`.

Esta auditoría **no repite ese trabajo**: cita sus conclusiones y se concentra en lo que A17 dejó
fuera por diseño (su plan pedía "no crear un scheduler, árbol de ejecución, columna de profundidad o
coordinador global nuevo"): cómo se representa la jerarquía, qué límites faltan, cómo se heredan
restricciones, cómo se evitan ciclos y bloqueos, cómo se recupera un padre interrumpido, cómo es la
cascada de cancelación y cómo se distingue una unidad nativa de un Job externo. A17 sigue siendo
dueña del límite de agentes hoja.

Hechos que A17 ya estableció y aquí se dan por ciertos:

- `Depth` del native fallback es **autodeclarado** por el JSON de entrada; no es una frontera de
  seguridad (`internal/orchestration/domain/native_fallback.go:10`;
  `internal/orchestration/app/native_fallback/service.go:33-35`;
  `pdd/review/audit-nested-delegation-a17.md:56,80`). La guarda real es el rol delegado del entorno
  (`internal/orchestration/app/run_flow/delegated_context.go:21-26`).
- `PauseNeedsInput` borra `claimed_by` y `lease_expires_at`: el padre pausado no retiene slot
  (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:1167-1178`;
  `cmd/pandorx/job_children_test.go:51-136`).

## Resumen ejecutivo

- La jerarquía **externa** (orquestador → lote → Job hijo) ya es reconstruible sin estructuras
  nuevas: `delegation_child_decisions` guarda la arista padre→lote y `delegation_jobs.group_id`
  guarda la pertenencia lote→hijo. JOB-09 lo demostró con la cascada recursiva
  (`internal/project/adapters/sqlite/delegate_job_cascade_repository_sqlite.go:92-110`) y sus pruebas
  llegan a profundidad 2 con corte de ciclos
  (`internal/project/adapters/sqlite/delegate_job_cascade_test.go:97-115,201-218`).
- No existe `parent_job_id`, `root_job_id` ni `delegation_depth` en `delegation_jobs`
  (`internal/shared/platform/sqlite/schema_workspace.go:139-179`). La profundidad solo se calcula al
  vuelo en la cascada y no se persiste.
- No hay límites de profundidad, de hijos por Job ni de descendientes totales. El único tope
  indirecto es `MaxQueued`, global y por proceso de CLI
  (`internal/orchestration/app/delegate/service.go:254-259`).
- La herencia de restricciones existe solo por defectos accidentales: el despacho hijo pasa
  únicamente rol, tarea, ticket, grupo y clave de idempotencia
  (`cmd/pandorx/job_children.go:102-115`). Capacidades requeridas, prioridad, intentos, skills y
  autorización de PR no se heredan; el presupuesto de corrección es independiente por ticket.
- Los ciclos están prevenidos de hecho por el `batch_id` content-addressed
  (`internal/project/domain/child_delegation.go:48`) y cortados en la cascada, pero no son un
  invariante validado al insertar ni una restricción de esquema.
- La recuperación del padre es **manual**: no hay coordinador que lo reanude cuando el lote termina.
  `approve`/`resume` son idempotentes y reparan despachos faltantes, pero un lote parcialmente
  despachado puede quedar bloqueado por `MaxQueued` y las reservas nativas obsoletas no se
  reconcilian.
- La cascada de JOB-09 cubre hijos externos y padres pausados; **no** cubre unidades nativas (no
  son Jobs) ni sella el registro del lote.
- El modo nativo vs externo solo vive en el texto de la pregunta (`Mode` en
  `child_delegation.go:21,37`); la decisión durable no lo guarda y los resultados nativos solo
  quedan embebidos en `user_answer`, que el siguiente resume sobrescribe.

## 1. Representación actual de la jerarquía

| Estructura | Qué representa | Evidencia | Veredicto |
|---|---|---|---|
| `delegation_child_decisions` | Arista **padre → lote**: `batch_id` (PK), `parent_job_id`, `parent_step_id`, `decision`, `decided_at`, `UNIQUE(parent_job_id,parent_step_id)` | `schema_workspace.go:209-216` | Fuente de verdad de la arista superior. Sin FK, sin modo, sin resultados. |
| `delegation_jobs.group_id` + `delegation_job_groups` | Pertenencia **lote → hijo**; el grupo es también la unidad de espera, autorización y cancelación | `schema_workspace.go:148,187,218-222`; `delegate_job_group_repository_sqlite.go:18-105` | Fuente de verdad de la arista inferior. El grupo no tiene padre ni tipo. |
| `delegation_jobs` (`id`, `seq`, `group_id`, `lineage_id`, `step_id`, `state`) | El Job hijo y su vínculo al linaje de ejecución | `schema_workspace.go:139-179` | No guarda padre, raíz ni profundidad. |
| `delegation_attempts` | Intento/lease por Job con `lineage_id`/`step_id` | `schema_workspace.go:189-207` | Evidencia de ejecución, no de jerarquía. |
| `delegation_group_events` | Journal durable por Job/grupo con `job_id`, `lineage_id`, `from_state`, `state`, `cause_code` | `schema_workspace.go:224-244`; `delegate_job_events_sqlite.go:23-39` | Trazabilidad de estados; no contiene `parent_job_id`, así que no reconstruye el árbol por sí solo. |
| `lineages` / `step_records` | Ejecución del flujo; `step_records` encadena pasos **dentro** del linaje | `schema_workspace.go:8-34`; `internal/orchestration/domain/lineage.go:317-341` | Cada Job abre su propio linaje; no hay linaje padre. No representa la jerarquía de Jobs. |
| `agent_spans` | Árbol de spans Phoenix (`trace_id`, `span_id`, `parent_span_id`, `attributes_json`) | `schema_workspace.go:310-331`; `span_store_sqlite.go:25-100` | Redundante para la jerarquía: no tiene `job_id` ni `group_id` y solo lo escribe `pandorx trace span` (`cmd/pandorx/trace_cmd.go:23-97`). `TraceEnv` existe pero ningún código de producción lo propaga (`internal/orchestration/app/trace/spans.go:70-86`; solo lo usa `spans_test.go`). |
| `native_fallback_attempts` | Reserva de fallback/overflow nativo: `unit UNIQUE`, `session`, `state`, `agent_id`, `evidence` | `schema_workspace.go:266-277`; `native_fallback.go:17-38`; `overflow.go:63-73` | Es un ledger de reservas del host, **no** de lotes hijo: no tiene padre, lote, profundidad ni marca temporal. |

Conclusión de representación: hay **dos** estructuras que juntas representan el árbol externo
(decisiones + grupo) y **tres** que no lo representan aunque suenen relacionadas (linajes, spans,
reservas nativas). No hay una estructura redundante que haya que retirar; lo que falta es tipar el
lote y registrar el modo nativo.

## 2. Reconstrucción del árbol

La consulta recursiva de la cascada es la reconstrucción canónica actual:

- `delegation_child_decisions d` une `d.batch_id = j.group_id` para bajar de un padre a sus hijos
  (`delegate_job_cascade_repository_sqlite.go:94-105`).
- `UNION` (no `UNION ALL`) y la cota `depth < (SELECT COUNT(*) FROM delegation_jobs)` evitan que un
  ciclo corrompa la consulta (`:104`).
- El resultado conserva la profundidad mínima y el orden de creación (`:106-110`).

Los índices existentes sostienen la consulta en ambos sentidos: `UNIQUE(parent_job_id,parent_step_id)`
indexa la bajada y `idx_delegation_jobs_group_seq(group_id,seq)` la pertenencia
(`schema_workspace.go:187,215`).

Lo que falta:

- No hay una consulta reutilizable de **ascendencia** (para calcular la profundidad de un Job antes
  de despachar) ni un comando que muestre el árbol. La profundidad solo existe como campo efímero
  `cascadeDescendant.Depth` (`delegate_job_cascade_repository_sqlite.go:13-17`).
- El árbol no distingue unidades nativas: una aprobación nativa no crea filas en `delegation_jobs`,
  así que la reconstrucción muestra el lote y la decisión, pero no sus unidades.
- La relación "hijo" es pertenencia a grupo, no una arista explícita: `delegate --group <id>` acepta
  cualquier grupo (`cmd/pandorx/delegate_cmd.go:140`), de modo que un Job ajeno añadido al grupo de
  un lote se contaría como descendiente. Es una hipótesis de datos que la consulta asume.

## 3. Huecos verificados

### G1. Sin profundidad durable ni límite de profundidad

- `delegation_jobs` no tiene `parent_job_id`, `root_job_id` ni `delegation_depth`
  (`schema_workspace.go:139-179`).
- La profundidad solo se calcula en la cascada y no se persiste
  (`delegate_job_cascade_repository_sqlite.go:13-17,92-110`).
- `NativeFallbackRequest.Depth` es autodeclarado y solo se compara con 0
  (`native_fallback.go:10`; `native_fallback/service.go:33-35`).
- Hoy la profundidad efectiva es 1 porque solo el orquestador puede proponer hijos
  (`child_delegation.go:29,42`) y el rol delegado no puede crear trabajo
  (`delegated_context.go:21-26`). El límite existe por rol, no por árbol: datos corruptos o un
  cambio futuro de roles no tienen tope.

### G2. Sin límite de hijos por Job ni de descendientes totales

- `ChildProposal` valida modo y unicidad de tickets, pero no cuántas unidades hay
  (`child_delegation.go:37-47`).
- El despacho recorre todas las unidades (`job_children.go:102-115`) y la inspección muestra
  `max_concurrency: len(units)` como dato informativo, no como límite (`:118`).
- `MaxQueued` es global, por proceso y opcional (`service.go:254-259`); no acota el fan-out de un
  lote ni el tamaño del subárbol.

### G3. Herencia de restricciones implícita y en parte más laxa que el padre

El despacho hijo (`job_children.go:102-115`) construye `delegate.Request` con solo:

```
Role, Task, Ticket, Background, GroupID, IdempotencyKey
```

No se pasan skills, capacidades requeridas, prioridad, `MaxAttempts` ni
`RequireReviewApproval` (`delegate/types.go:6-37`). Consecuencias verificadas:

- Capacidades requeridas: el hijo no hereda las del padre, así que puede ejecutarse en un adaptador
  que el padre no habría admitido (`service.go:288-298`). Es **más laxo**.
- Prioridad: el hijo recibe 0 aunque el padre tenga prioridad negativa; puede adelantar a su padre
  (`delegate_job.go:49-52`; `delegate_job_repository_sqlite.go:588-595`).
- Autorización de PR: el grupo del lote se crea con `authorize_pr_review=false` salvo paso
  explícito (`delegate_job_group_repository_sqlite.go:45-52`), así que no se propaga un `true` del
  padre (restrictivo), pero tampoco hay una regla declarada que lo impida.
- Skills: no se inyectan en el hijo (`delegate_job.go:90-91`).
- Revisión: el defecto del hijo es exigir aprobación (`delegate_job.go:181-184`), igual o más
  estricto que el padre; no se hereda un `false` explícito.
- Presupuesto: el de corrección sale del ticket **del hijo** en cada ejecución
  (`service.go:538-543`), sin relación con el del padre; la suma del lote no se audita contra el
  padre. Los presupuestos de tokens/coste no se aplican en ningún sitio: JOB-10 WU7 quedó diferido a #13
  (`pdd/progress/multiprovider-job-scheduling-j10.md:26`).

### G4. Ciclos: prevención estructural, no invariante

- `batch = "child-" + sha256(parent.ID + "\x00" + parent.StepID + "\x00" + raw)`
  (`child_delegation.go:48`): un lote nuevo no puede coincidir con un ancestro salvo colisión de hash.
- `DecideChildBatch` inserta sin comprobar que el lote no sea ancestro del padre
  (`delegate_child_decisions.go:14-19`).
- No hay FK de `batch_id` a `delegation_job_groups` ni de `group_id` a grupos; SQLite no las añade a
  tablas existentes sin reconstruirlas (`schema_workspace.go:209-222`).
- La cascada corta ciclos al recorrer (`delegate_job_cascade_repository_sqlite.go:104`; prueba en
  `delegate_job_cascade_test.go:201-218`), pero el árbol normal no valida el invariante.

### G5. Recuperación del padre sin coordinador

El padre pausado y la decisión son durables, y repetir comandos es seguro:

- `DecideChildBatch` usa `ON CONFLICT DO NOTHING` y verifica la decisión existente
  (`delegate_child_decisions.go:14-34`).
- El despacho usa `IdempotencyKey = batch-index` (`job_children.go:109`) y `Enqueue` recupera la
  fila existente (`delegate_job_repository_sqlite.go:211-228`).
- `ResumeInputCheckpoint` hace CAS sobre `step_id`+`question`+`state` (`delegate_child_decisions.go:38-45`).

Pero nadie reanuda al padre automáticamente: `ResumeInputCheckpoint` solo se invoca desde la CLI
(`job_children.go:64,82`; `job_answer.go:89`; `job_stdio.go:316`). Si muere el host, el padre queda
en `needs_input` hasta que un humano lo repare. Además:

- Un lote parcialmente despachado no puede reanudarse: `sealedChildResults` exige exactamente
  `len(units)` Jobs (`job_children.go:139-146`), y el reintento de `--approve` puede seguir chocando
  con `MaxQueued`.
- Las reservas de `native_fallback_attempts` no expiran ni se reconcilian: `unit` es `UNIQUE` para
  siempre y el índice parcial de sesión activa bloquea la sesión hasta que alguien cierre la fila con
  `Finish` (`schema_workspace.go:266-277`; `native_fallback/service.go:13-17,44-51,54-67`;
  `internal/orchestration/adapters/sqlite/native_fallback.go:19-43`). Si el host muere tras
  reservar, la sesión no puede volver a reservar y la unidad no se reintenta.

### G6. Deadlocks por slots: hoy no hay reserva por árbol, pero sí riesgos de bloqueo

Lo que está bien:

- El padre que espera hijos está en `needs_input`, sin lease: su slot queda libre
  (`delegate_job_repository_sqlite.go:1167-1178`; prueba `job_children_test.go:51-136`).
- `Claim` solo toma `queued` (o `running` con lease vencido) (`:543-581`; `claimOnce:672-706`).
- La capacidad la gobierna JOB-10 (`ClaimScheduled:386`; `worker_concurrency.go:51-56`), no un
  contador por árbol.
- `Overflow.Divert` reserva una fila nativa, no un slot (`overflow.go:63-73`).

Riesgos de liveness:

- Lote parcial + `MaxQueued` lleno → padre bloqueado sin salida salvo liberar cola o cancelar.
- Hijo en `needs_input`/`awaiting_review_approval` → el padre no puede reanudarse hasta que alguien
  atienda al hijo (`job_children.go:149-158`).
- No hay prueba de anidamiento con concurrencia 1 y varios lotes simultáneos; la existente cubre un
  padre y un hijo.

### G7. Cascada de cancelación: cubre hijos externos, no el lote

JOB-09 implementa `RequestCascadeCancellation`: cancela el objetivo primero, enumera descendientes,
repite hasta punto fijo y es idempotente (`delegate_job_cascade_repository_sqlite.go:19-65`). También
cancela padres pausados (`delegate_job_group_repository_sqlite.go:167-214`) y `job children
--resume` acepta hijos `cancelled` como terminales (`job_children.go:149-159`).

Queda fuera:

- Las unidades nativas no son Jobs: la cascada no las ve ni puede detenerlas. El host las posee.
- La decisión del lote no se sella al cancelar: queda `approve` con resultados nulos, indistinguible
  de un lote despachado a medias.
- El resultado de la cascada no informa qué lotes nativos quedaron abiertos.

### G8. Nativo vs externo sin campo tipado ni trazabilidad unificada

- `ChildDelegationProposal.Mode` (`"pandorx"`/`"native"`) solo vive en el texto de la pregunta
  (`child_delegation.go:21,37`). `delegation_child_decisions` guarda `decision` pero no el modo
  (`delegate_child_decisions.go:14-19`).
- Los resultados nativos se validan de forma laxa (ticket presente, ID no vacío, estado conocido) y se
  devuelven al padre como texto (`job_children.go:163-186,82-84`). No hay fila durable por unidad.
- `native_fallback_attempts` es otro camino nativo (overflow/fallback) sin relación con lotes
  (`overflow.go:63-73`).
- `agent_spans` podría representar la ejecución nativa, pero no se une a Jobs ni grupos y `TraceEnv`
  no se propaga (`spans.go:70-86`; `trace_cmd.go:60-72`).

### G9. Solapamiento con A17 (no duplicar)

A17 ya posee: el mapa de rutas, el límite de agentes hoja, la confianza en `Depth` y la
caracterización de pausa/admisión (`pdd/review/audit-nested-delegation-a17.md:55-58,78-80`). JOB-11 no
debe reimplementar esas guardas; solo puede consumirlas como invariantes del árbol.

## 4. Interacción con JOB-08, JOB-09 y JOB-10

| Trabajo | Lo que aporta | Efecto en JOB-11 |
|---|---|---|
| JOB-08 (#9, PRs #157-#159) | Reintentos durables, `ScheduleRetry`, `next_attempt_at`, `retry_count`, `max_attempts`, clasificación tipada (`delegate_recovery_policy.go`) | Un hijo recuperable reintenta solo; el padre sigue esperando. La herencia de `MaxAttempts` debe acotarse al padre. |
| JOB-09 (#10) | `cancelling`/`cancelled`, motivo, cascada, grupo, reconciliación, Job Object Windows | La cascada y el cierre de pausados se reutilizan; JOB-11 solo sella el lote y reporta nativos. |
| JOB-10 (#11) | Prioridad, capacidad global/por proveedor, aging, Retry-After, fallback explícito, capacidades requeridas | La capacidad y los proveedores son compartidos por padre e hijos; la herencia de prioridad/capacidades debe respetar la política del claim. Los presupuestos de tokens siguen en #13. |

## 5. Recuperación tras interrupción: matriz de puntos de fallo

| Punto de interrupción | Estado durable | Recuperación hoy |
|---|---|---|
| Worker muere ejecutando al padre | Job `running` con lease | `Claim` recupera tras vencer el lease (`claimOnce:672-706`); el linaje del checkpoint se recarga en `worker_cmd.go:516-537` |
| Tras `PauseNeedsInput`, antes de decidir | Padre `needs_input`, propuesta en `question` | Humano/host decide; `job children` es idempotente |
| Tras `--approve`, antes de despachar | Decisión `approve`, sin hijos | Repetir `--approve` despacha los que falten (claves idempotentes) |
| Despacho parcial por `MaxQueued` | Decisión `approve`, menos hijos de los esperados | Repetir `--approve`; `--resume` falla hasta completar (`job_children.go:144-146`) |
| Hijos terminales, antes de `--resume` | Grupo completo | `--resume` sella y reanuda (`:69-86`) |
| Tras `--resume`, antes del claim | Padre `queued` | Worker normal; `queued_at` correcto (JOB-03) |
| Padre reanudado muere | Job `running` | Igual que la primera fila |
| Host muere y nadie retoma | Padre `needs_input` | **Manual**: no hay watcher ni coordinador |
| Lote nativo aprobado, host muere | Decisión `approve`, sin resultados | `--resume --native-results` manual; sin fila por unidad |
| Reserva nativa y el host muere | `native_fallback_attempts` en `reserved` | **Ninguna**: sin expiración ni reconciliación |

## 6. Cancelación en cascada: contrato actual y lo que falta

Contrato actual (JOB-09):

- Objetivo primero, luego descendientes; si el objetivo no se puede cancelar, la cascada para.
- Cada miembro en su propia transacción; un fallo deja resultado parcial recuperable.
- Repetir es idempotente y no sobrescribe terminales ni motivos.

Lo que falta para que sea "consistente" en el sentido de #12:

- Sellar los lotes abiertos del padre cancelado: decisión con resultado (`cancelled` para externos,
  `host_owned` para nativos) para que el lote no quede eternamente abierto.
- Reportar las unidades nativas como responsabilidad del host, sin afirmar que se detuvieron.
- Probar la cascada sobre un lote nativo y sobre profundidad ≥2 con el ledger sellado.

## 7. Nativo vs externo: qué existe y qué falta

Hoy una unidad nativa es indistinguible de una decisión de lote sin despachar. Lo único que la
identifica es el JSON de la pregunta original, que se conserva hasta el siguiente `PauseNeedsInput`,
y el archivo de resultados que pasa el host. Los resultados acaban en `user_answer`
(`delegate_child_decisions.go:43`; `worker_cmd.go:619-620`), que el siguiente resume sobrescribe.

Falta un registro tipado por lote con: modo, resultados validados y cierre. Es la pieza que permite
"reconstruir el árbol" incluyendo hojas nativas y "distinguir ejecuciones nativas y externas".

## 8. Fuera de alcance

- No se reabre el límite de agentes hoja ni la confianza en `Depth` (A17).
- No se rediseña la capacidad del worker ni el scheduler (JOB-10) ni los reintentos (JOB-08).
- No se implementan presupuestos de tokens/coste (JOB-10 WU7 → #13).
- No se crea un coordinador o daemon nuevo: la recuperación es idempotencia + estado visible.
- No se toca el protocolo IPC/STDIO.

## 9. Recomendación

1. Mantener la jerarquía derivada de `delegation_child_decisions` + grupo (no añadir
   `parent_job_id`/`root_job_id`/`delegation_depth`): lo existente ya reconstruye el árbol y añadir
   columnas duplicaría la misma arista con riesgo de deriva.
2. Tipar el lote en la fila de decisión con `mode` y resultados sellados (externos y nativos).
3. Añadir límites configurables con defaults conservadores y aplicarlos antes de mutar.
4. Heredar de forma restrictiva permisos y presupuesto de corrección; diferir presupuestos de tokens.
5. Declarar la aciclicidad como invariante del repositorio y conservar el corte de la cascada.
6. No reservar slots por árbol; sellar la invariante "quien espera descendientes no tiene lease" y
   dar una salida al lote irrecuperable.
7. Reutilizar JOB-09 para la cascada y sellar el ledger nativo/externo.
