# Plan: [JOB-11] Gobernanza de delegaciones anidadas

Slug: nested-delegation-j11
Status: progress
Fecha: 2026-12-17
Issue: [#12](https://github.com/yan2005dris-afk/pandorx-harness/issues/12)
Base: `origin/develop` `e772652` · Worktree:
`.pandorx/worktrees/job-11-nested-delegation-audit` (`feat/job-11-nested-delegation-audit`)
Auditoría: `docs/architecture/nested-delegation-j11.md`
ADR: `docs/decisions/0035-nested-delegation-governance.md`

## 1. Descripción y alcance

Cerrar la gobernanza del árbol de delegaciones sin duplicar lo que ya existe. La auditoría
JOB-11 confirmó que la jerarquía externa ya es reconstruible desde `delegation_child_decisions` +
`delegation_jobs.group_id`, que JOB-09 ya cancela en cascada con profundidad calculada y corte de
ciclos, y que el padre pausado libera su slot. Lo que falta es: límites explícitos, herencia
restrictiva, registro tipado del modo nativo, un invariante de aciclicidad, recuperación del padre
tras una interrupción y sellado del lote en la cascada.

Alcance:

1. Límites compartidos: profundidad máxima, hijos por Job y descendientes totales.
2. Ledger del lote: modo (`pandorx`/`native`) y resultados sellados; presupuesto efectivo del Job.
3. Vista del árbol (`job tree`) derivada de datos existentes, con profundidad y modo.
4. Aplicación de límites antes de mutar y preflight de admisión.
5. Herencia restrictiva de permisos y presupuesto de corrección.
6. Aciclicidad como invariante del repositorio.
7. Reparación, abandono y reconciliación de reservas nativas.
8. Sellado del ledger en la cascada existente y verificación final.

Fuera de alcance: el límite de agentes hoja y la confianza en `Depth` (A17, #43); capacidad y
scheduler (JOB-10, #11); reintentos (JOB-08, #9); presupuestos de tokens/coste (#13); un coordinador
o daemon nuevo; el protocolo IPC/STDIO; rediseñar la cascada de JOB-09.

Tamaño estimado: XL (~2.500–3.200 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU7), cada PR ≤600 líneas contra su base
inmediata y con sus propias pruebas.

## 2. Dependencias previas

Verificado en `origin/develop` `e772652`:

| Capacidad | Dónde existe hoy |
|---|---|
| Arista padre→lote | `delegation_child_decisions` (`internal/shared/platform/sqlite/schema_workspace.go:209-216`) |
| Pertenencia lote→hijo | `delegation_jobs.group_id` + `delegation_job_groups` (`schema_workspace.go:148,187,218-222`) |
| Reconstrucción del árbol con profundidad y corte de ciclos | `internal/project/adapters/sqlite/delegate_job_cascade_repository_sqlite.go:92-110`; pruebas `delegate_job_cascade_test.go:83-223` |
| Cascada de cancelación y cierre de pausados | `delegate_job_cascade_repository_sqlite.go:25-65`; `delegate_job_group_repository_sqlite.go:167-214` |
| Pausa que libera el slot | `delegate_job_repository_sqlite.go:1149-1182`; prueba `cmd/pandorx/job_children_test.go:51-136` |
| Reanudación idempotente del checkpoint | `internal/project/adapters/sqlite/delegate_child_decisions.go:14-55` |
| Guarda de rol delegado | `internal/orchestration/app/run_flow/delegated_context.go:21-26` (A17) |
| Reintentos durables (JOB-08) | `internal/project/domain/delegate_recovery_policy.go`; `ScheduleRetry` en el repositorio |
| Capacidad multiproveedor (JOB-10) | `internal/project/domain/scheduling_policy.go`; `ClaimScheduled` (`delegate_job_repository_sqlite.go:386`) |
| Configuración compartida con capas | `internal/governance/domain/scheduling.go:204-222`; `manage_config.GetSchedulingConfig` |

Dependencias de issue: #12 quedó desbloqueada por #10 (JOB-09) y #11 (JOB-10). #43 (A17) sigue
abierta y solapada: se cita, no se duplica.

## 3. Specs numeradas

- **S1 — Límites configurables.** Sección `delegation` compartida (workspace > máquina > defecto)
  con `max_depth`, `max_children_per_job` y `max_descendants_total`; defaults conservadores 1/8/16;
  `0`/ausente = default, positivo = tope, negativo inválido; sin "ilimitado". Validada y registrada
  con fingerprint.
- **S2 — Árbol reconstruible sin duplicarlo.** La jerarquía se deriva de `delegation_child_decisions`
  + grupo, con profundidad calculada. No se añaden `parent_job_id`, `root_job_id` ni
  `delegation_depth` a `delegation_jobs`. `job tree` muestra lote, profundidad, modo, estado y
  unidades nativas. `agent_spans` no es el árbol.
- **S3 — Aplicación antes de mutar.** Profundidad, hijos por Job y descendientes totales se
  comprueban antes de insertar la decisión o encolar unidades; un exceso se rechaza sin mutación y
  el padre puede reanudarse con un mensaje de rechazo.
- **S4 — Herencia restrictiva.** Skills ⊆ padre; capacidades requeridas ⊇ padre; prioridad e
  intentos ≤ padre; revisión al menos tan estricta; autorización de PR nunca heredada (false
  explícito); presupuesto de corrección `min(padre, ticket hijo)` persistido en el Job.
- **S5 — Aciclicidad como invariante.** El repositorio rechaza una decisión cuyo lote sea ancestro
  del padre; el árbol reporta ciclos existentes; la cascada conserva `UNION` + cota de profundidad.
- **S6 — Recuperación sin coordinador nuevo.** El estado del lote es visible; `approve`/`resume`
  reparan despachos faltantes; un lote irrecuperable se abandona y el padre se reanuda solo cuando
  todos los hijos son terminales; las reservas nativas obsoletas se reconcilian explícitamente con
  evidencia.
- **S7 — Distinción nativa/externa tipada.** `delegation_child_decisions.mode` guarda
  `pandorx`/`native` y `results_json` guarda un objeto versionado, acotado y saneado con el
  resultado sellado de ambos modos; el modo no se pierde al reanudar.
- **S8 — Cascada consistente.** Se reutiliza JOB-09; al cancelar un padre se sellan sus lotes
  abiertos (`cancelled` externos, `host_owned` nativos) sin afirmar que se detuvo un agente nativo;
  es idempotente y recuperable.
- **S9 — Sin deadlocks por slots.** El padre que espera descendientes no retiene lease; no hay
  reservas por árbol; el despacho parcial no deja al padre irrecuperable; se prueba concurrencia 1
  con varios lotes y la carrera de sellado.

## 4. Contrato de entrada

- Base de workspace SQLite existente (esquema v15) con Jobs, grupos y decisiones.
- Padre en `needs_input` con una propuesta `PANDORX_CHILD_DELEGATION` válida y `step_id` vigente.
- Configuración compartida de límites (opcional; defaults si falta).
- Decisión humana de aprobar/rechazar, o resultados nativos aportados por el host.
- Lease vigente solo para operaciones del worker; las operaciones de lote son administrativas con
  CAS sobre estado/pregunta/paso.

## 5. Contrato de salida

- Un lote aprobado queda con una fila de decisión con `mode`, y al sellarse con `results_json`
  versionado (`pandorx.child_batch_results/v1`) y un `outcome` explícito.
- `job tree` devuelve texto o JSON con nodos de Job (profundidad, lote, estado) y nodos nativos
  (ticket, estado reportado, `agent_id` si existe).
- Un exceso de límites devuelve un error tipado y no crea decisiones, Jobs, eventos ni grupos.
- Un hijo despachado nunca tiene más skills, capacidades, prioridad, intentos, autorización de PR
  o presupuesto que su padre.
- La cascada devuelve por miembro lo ya definido por JOB-09 y el lote sellado se informa aparte.
- No se reporta un agente nativo como detenido: se reporta `host_owned`.

## 6. Seguridad y resiliencia

- La frontera real sigue siendo la cuenta del SO (ADR 0032); la guarda de rol delegado es un
  guardarraíl de coherencia (A17). No se presenta `Depth` ni el modo del lote como autenticación.
- La decisión de lote exige el mismo `requireParentOrchestrator` que `job children`
  (`cmd/pandorx/job_children.go:24`); el sellado y el abandono también.
- Todo CAS conserva estado, `step_id` y pregunta vigentes; una propuesta obsoleta no muta nada
  (`delegate_child_decisions.go:14-34`).
- Ningún límite nuevo reserva slots ni altera la capacidad de JOB-10; el despacho parcial se repara
  repitiendo una operación idempotente.
- Los resultados nativos se validan contra la propuesta (tickets exactos, sin repetidos, ID no
  vacío, estado permitido), se acotan y sanean antes de persistirse.
- Migraciones aditivas, idempotentes y tolerantes a que otro proceso migre primero; sin backfill
  inventado.
- Destructive Testing Plan: pruebas solo con SQLite temporal (`t.TempDir`), Jobs sintéticos,
  proveedores y host falsos, reloj inyectado y dos conexiones independientes para carreras. Se
  verifica migración v15→v16 y equivalencia de esquema fresco/migrado sobre copias efímeras; se
  ejercita concurrencia 1 y varios lotes; ninguna prueba toca bases, Jobs, worktrees ni procesos
  reales del usuario, y cada recurso se limpia incluso al fallar.

## 7. Archivos afectados

- `internal/governance/domain/` - nuevo `delegation_limits.go`; `config.go`.
- `internal/governance/app/manage_config/service.go` - resolución de la sección.
- `internal/shared/platform/sqlite/` - `schema_workspace.go`, `engine.go` (migración v16) y pruebas.
- `internal/project/domain/` - `delegate_job.go` (`BudgetLines`), `child_delegation.go` si el
  límite de unidades se valida en el dominio.
- `internal/project/app/delegate_jobs/` - puertos de ledger y árbol (`job_repository.go`,
  `group_repository.go`), tipos de resultado.
- `internal/project/adapters/sqlite/` - `delegate_child_decisions.go`,
  `delegate_job_repository_sqlite.go`, `delegate_job_cascade_repository_sqlite.go`, nuevo
  repositorio de árbol y pruebas.
- `internal/orchestration/app/delegate/` - `types.go`, `service.go` (presupuesto),
  nuevo `child_batch.go` (política pura de herencia y límites).
- `cmd/pandorx/` - `job_children.go`, `job_tree.go` (nuevo), `native_fallback_cmd.go`, `main.go`
  y pruebas.
- `pdd/tasks/`, `pdd/progress/`, `docs/architecture/`, `docs/decisions/` - este ticket, el plan, la
  auditoría y el ADR.

## 8. Estado actual verificado

**Ya existe y se reutiliza**

- Jerarquía externa: decisiones + grupo (`schema_workspace.go:209-222`), reconstruida y cancelada
  por JOB-09 (`delegate_job_cascade_repository_sqlite.go:92-110`).
- Profundidad calculada en la cascada y corte de ciclos con `UNION` y cota
  (`:94-105`; test `delegate_job_cascade_test.go:201-218`).
- Pausa sin slot (`delegate_job_repository_sqlite.go:1167-1178`).
- Claim solo de `queued` y capacidad de JOB-10 (`:543-581`; `ClaimScheduled:386`).
- Reanudación idempotente por CAS (`delegate_child_decisions.go:38-45`).
- Idempotencia de despacho por `batch-index` (`job_children.go:109`;
  `delegate_job_repository_sqlite.go:211-228`).
- Cascada de grupo y pausados (JOB-09).
- Guarda de rol delegado (A17, `delegated_context.go:21-26`).

**Brechas que este plan cierra** (detalle y citas en `docs/architecture/nested-delegation-j11.md` §3)

- G1 sin profundidad durable ni límite; G2 sin límite de hijos/descendientes.
- G3 herencia implícita y en parte más laxa (capacidades, prioridad, presupuesto).
- G4 aciclicidad no validada al insertar; G5 recuperación manual y reservas nativas sin reconciliar.
- G6 riesgos de bloqueo por lote parcial o hijo pausado.
- G7 cascada sin sellar el lote; G8 modo nativo no tipado ni trazable; G9 solape con A17.

## 9. Unidades propuestas

### WU1 - Límites de delegación en la configuración compartida

- **Base:** `develop`.
- **Alcance:** S1.
- **Diseño:**
  - `DelegationLimitsConfig{MaxDepth, MaxChildrenPerJob, MaxDescendantsTotal int}` con
    `DefaultDelegationLimitsConfig()` = 1/8/16, `IsZero`, `Merge`, `Validate` (negativos inválidos;
    `0` = no configurado), `JSON`, `Fingerprint` y `ResolveDelegationLimitsConfig(machine, workspace)`.
  - `governance.Config.Delegation *DelegationLimitsConfig` y
    `manage_config.Service.GetDelegationLimitsConfig`.
  - Los límites no se leen de flags por proceso.
- **Archivos:** `internal/governance/domain/{delegation_limits.go,config.go}`,
  `internal/governance/app/manage_config/service.go` y pruebas.
- **Estimación:** 250-350 líneas.

### WU2 - Ledger del lote y presupuesto efectivo (esquema v16)

- **Base:** WU1.
- **Alcance:** S7 y parte de S4.
- **Diseño:**
  - Migración aditiva v16: `delegation_child_decisions.mode TEXT NOT NULL DEFAULT 'pandorx'
    CHECK (mode IN ('pandorx','native'))`, `delegation_child_decisions.results_json TEXT`;
    `delegation_jobs.budget_lines INTEGER NOT NULL DEFAULT 0`. Esquema fresco y migración por
    `PRAGMA table_info` idempotentes.
  - Tipos de dominio: `ChildBatchMode`, `ChildBatchOutcome`, `ChildBatchResults` (JSON versionado
    `pandorx.child_batch_results/v1`) con `Validate`, `Marshal`, `Unmarshal` acotado.
  - Puerto y repositorio: `DecideChildBatch` guarda el modo ya validado; `SealChildBatch` escribe
    resultados con CAS (solo si la decisión existe y no está sellada; repetir devuelve el sello
    existente si coincide); `GetChildBatch` lee modo/decisión/resultados.
  - `ResumeInputCheckpoint` (o su llamador) sella el lote con los resultados externos sellados del
    grupo o con el informe nativo validado.
  - `budget_lines` se resuelve al encolar y entra en el request hash (versión siguiente).
- **Archivos:** `schema_workspace.go`, `engine.go`, `delegate_child_decisions.go`,
  `delegate_job.go`, `delegate_job_repository_sqlite.go`, `request_hash.go`,
  `job_children.go`, puertos en `delegate_jobs/`, pruebas.
- **Estimación:** 450-550 líneas.

### WU3 - Vista del árbol de ejecución y estado por unidad

- **Base:** WU2.
- **Alcance:** S2.
- **Diseño:**
  - Puerto `DelegationTreeRepository` con `Ancestors(ctx, jobID)`, `Descendants(ctx, jobID)` y
    `Depth(ctx, jobID)` implementados con CTE recursiva reutilizando decisiones + grupo; `UNION` y
    cota como la cascada. Reporta ciclos truncados.
  - `pandorx job tree <job-id> [--json]`: nodos de Job con profundidad, lote, estado, rol y ticket;
    nodos nativos del ledger con modo y estado reportado; marca `sealed`/`open`.
  - `pandorx job children <parent>` (inspección) añade por unidad `dispatched|missing` y el modo.
- **Archivos:** `internal/project/app/delegate_jobs/group_repository.go` (o nuevo
  `tree_repository.go`), `internal/project/adapters/sqlite/delegate_job_tree_repository_sqlite.go`,
  `cmd/pandorx/job_tree.go`, `cmd/pandorx/main.go`, `cmd/pandorx/job_children.go` y pruebas.
- **Estimación:** 400-500 líneas.

### WU4 - Aplicación de límites y preflight de admisión

- **Base:** WU3.
- **Alcance:** S3 y parte de S9.
- **Diseño:**
  - `child_batch.Validate(parent, proposal, limits, tree)`: profundidad del padre + 1 ≤
    `max_depth`; `len(units)` ≤ `max_children_per_job`; descendientes existentes + unidades ≤
    `max_descendants_total`.
  - Se ejecuta en `job children` (aprobar e inspeccionar) antes de `DecideChildBatch` y antes de
    encolar la primera unidad.
  - Preflight: si `MaxQueued > 0`, rechazar el lote completo cuando
    `CountQueued + len(units) > MaxQueued`; error tipado con las unidades que faltan.
  - Un exceso no crea decisión, grupo, Jobs ni eventos; el mensaje indica `--reject` para
    reanudar al padre con la explicación.
- **Archivos:** `internal/orchestration/app/delegate/child_batch.go`, `cmd/pandorx/job_children.go`,
  `cmd/pandorx/delegate_cmd.go` (composición de la config) y pruebas.
- **Estimación:** 300-400 líneas.

### WU5 - Herencia restrictiva de permisos y presupuesto

- **Base:** WU4.
- **Alcance:** S4.
- **Diseño:**
  - Función pura `InheritChildRequest(parent *DelegateJob, unit ChildDelegationUnit, parentBudget int) delegate.Request`
    con las reglas de la §3-S4.
  - `job_children.go` la usa en el bucle de despacho en lugar de construir el request a mano.
  - `Request.BudgetLines` (0 = sin tope adicional) se aplica en `execute` como
    `min(ticket, BudgetLines)` y se persiste en `delegation_jobs.budget_lines`.
  - `AuthorizePRReview` se pasa explícito `false` para que un grupo preexistente con `true` falle
    cerrado (`delegate_job_group_repository_sqlite.go:59-61`).
- **Archivos:** `internal/orchestration/app/delegate/child_batch.go`, `types.go`, `service.go`,
  `cmd/pandorx/job_children.go`, `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`
  y pruebas.
- **Estimación:** 350-450 líneas.

### WU6 - Recuperación: reparación, abandono y reservas nativas

- **Base:** WU5.
- **Alcance:** S6.
- **Diseño:**
  - `job children <parent> --abandon <batch>`: solicita la cancelación del grupo del lote (JOB-09)
    y, solo si todos los hijos son terminales, sella el lote con `outcome: abandoned` y reanuda al
    padre con un mensaje explícito; si quedan no terminales, informa los miembros y se repite.
  - `job children --status <batch>`: unidades despachadas/faltantes, modo, sello.
  - `native-fallback status` lista reservas activas; `native-fallback reconcile --id <id>
    --state indeterminate --evidence <texto>` cierra una reserva obsoleta sin exigir la sesión
    original, con actor administrativo y evidencia obligatoria.
  - Documentar la matriz de recuperación (padre manual, lote reparable, nativo reconciliable).
- **Archivos:** `cmd/pandorx/job_children.go`, `cmd/pandorx/native_fallback_cmd.go`,
  `internal/orchestration/adapters/sqlite/native_fallback.go`,
  `internal/orchestration/app/native_fallback/service.go`,
  `internal/project/adapters/sqlite/delegate_child_decisions.go` y pruebas.
- **Estimación:** 400-500 líneas.

### WU7 - Sellado en cascada y verificación final

- **Base:** WU6.
- **Alcance:** S8, S9 y verificación.
- **Diseño:**
  - Tras una cascada completa desde un objetivo, sellar los lotes abiertos de los miembros cancelados:
    externos con las unidades y estados finales; nativos con `outcome: host_owned` y sin estados
    inventados. Repetir es idempotente y un fallo parcial deja el lote abierto.
  - `job tree` y `job children` muestran el sello por cascada.
  - Pruebas: cascada sobre un lote nativo y otro externo; profundidad 2; repetición; concurrencia 1
    con dos lotes de dos padres distintos; carrera entre sellado y despacho tardío.
  - Verificación: `go test ./...`, `go test -race` en paquetes tocados, `pandorx pdd validate plan
    pdd/progress/nested-delegation-j11.md --strict` y revisión de tamaño por PR.
- **Archivos:** `delegate_job_cascade_repository_sqlite.go`, `delegate_child_decisions.go`,
  pruebas de cascada y del árbol, `pdd/`.
- **Estimación:** 350-450 líneas.

## 10. Orden, dependencias y entrega

```
WU1 ──▶ WU2 ──▶ WU3 ──▶ WU4 ──▶ WU5 ──▶ WU6 ──▶ WU7
```

- PRs apilados; cada uno ≤600 líneas contra su base inmediata, con pruebas propias y sin tocar
  código de producción fuera de su alcance.
- WU1 primero porque los límites son consumidos por WU4.
- WU2 antes de WU3/WU5/WU7 porque el ledger y `budget_lines` son su contrato.
- WU3 antes de WU4 porque la profundidad y el conteo de descendientes salen del árbol.
- WU5 y WU6 pueden intercambiarse; WU7 cierra el ciclo con la cascada.
- Ningún PR cierra #12 ni #43; la verificación final deja la evidencia para la revisión humana.

## 11. Riesgos

| Riesgo | Mitigación |
|---|---|
| Consultas recursivas costosas en bases grandes | Cota de descendientes por defecto, índices existentes, `LIMIT`/cota en la CTE y pruebas con árbol sintético grande |
| Migración v16 sobre bases reales | Aditiva, idempotente, con snapshot/backup del mecanismo existente y prueba de equivalencia v15→v16 |
| Cambio de comportamiento por defaults (1/8/16) | Defaults conservadores; documentar cómo subirlos; un exceso solo rechaza el lote, no cancela al padre |
| Herencia rompe casos legítimos | Las restricciones se acotan al padre; el padre puede declarar más capacidades o mayor prioridad si lo necesita |
| Presupuesto heredado cambia el request hash | Bump de versión del fingerprint en el mismo PR con prueba de migración de deduplicación |
| Sellado de ledger en carrera con despacho | CAS por lote y repetición; el lote abierto se prefiere a un sello inventado |
| Abandono deja hijos huérfanos | Solo sella/reanuda cuando todos son terminales; si no, informa y se repite |
| Reconciliación nativa borra evidencia | Estado `indeterminate`, no `failed`; evidencia obligatoria; no sobrescribe terminales |
| Solape con A17/#43 | JOB-11 solo consume la guarda hoja y no reimplementa su límite; se cita en auditoría y ADR |

## 12. Decisiones propuestas para aprobación humana

Los defaults del ADR 0035 se aplican salvo evidencia mejor; estas son las que el humano debe
confirmar:

1. **Sin columnas de jerarquía en `delegation_jobs`:** se deriva de decisiones + grupo (evidencia:
   JOB-09 ya lo hace y lo prueba a profundidad 2).
2. **Ledger en `delegation_child_decisions`:** `mode` + `results_json` versionado, en lugar de una
   tabla por unidad.
3. **`delegation_jobs.budget_lines`:** presupuesto efectivo durable, en lugar de recalcularlo del
   ticket al ejecutar.
4. **Defaults 1/8/16** para profundidad, hijos por Job y descendientes totales; `0` = default, sin
   "ilimitado".
5. **Herencia restrictiva:** capacidades en superconjunto, skills en subconjunto, prioridad e
   intentos acotados, PR review nunca heredada.
6. **Presupuesto de tokens/coste diferido a #13**, no se hereda ni se impone aquí.
7. **Sin reservas de slots por árbol:** se mantiene la invariante de liberar el lease al esperar.
8. **Cascada reutilizada de JOB-09** y sellado del ledger después del punto fijo.
9. **Sin coordinador nuevo:** recuperación por comandos idempotentes y estado visible.

## 13. Evidencia de exploración

| Consulta | Resultado |
|---|---|
| `gh issue view 12` | Requisitos JOB-11: árbol, profundidad, herencia, ciclos, recuperación, deadlocks, cascada, nativo vs externo |
| `gh issue view 43` y `pdd/review/audit-nested-delegation-a17.md` | A17 abierta: rutas, guarda hoja, slot y `Depth` autodeclarado ya cubiertos; no duplicar |
| Lectura de `child_delegation.go`, `job_children.go`, `delegate_child_decisions.go`, `delegate_job_cascade_repository_sqlite.go`, `delegate_job_group_repository_sqlite.go`, `delegate_job_repository_sqlite.go`, `native_fallback/*`, `overflow.go`, `worker_concurrency.go` | Inventario y brechas G1-G9 de la auditoría |
| `schema_workspace.go` | Estructuras: jobs, attempts, decisiones, grupos, eventos, reservas nativas, spans; sin parent/root/depth |
| `pdd/progress/{controlled-job-cancellation-j09,multiprovider-job-scheduling-j10,delegation-hardening-p0}.md` | Base integrada y fronteras entre #10/#11/#12; presupuestos de tokens diferidos a #13 |
| `pandorx memory search 'JOB-11 gobernanza delegaciones anidadas ...'` | 5 coincidencias; la propuesta JOB-11 confirma alcance, sin decisiones adicionales |
| `git log origin/develop` | JOB-09 y JOB-10 integrados (#165-#179); A34.4 en `e772652` |

No se ejecutaron pruebas ni se modificó código de producción en esta exploración.

## 14. Estado final y verificación (WU7)

WU1-WU7 implementadas en la pila de PRs; el plan queda pendiente de review humana.

### Sellado en cascada y política fail closed

- `RequestCascadeCancellation` sella, tras el punto fijo, los lotes aprobados abiertos de los
  miembros cancelados: externos `cancelled` con una instantánea de sus Jobs terminales; nativos
  `host_owned` sin unidades inventadas.
- Un hijo en `cancelling` no es terminal: el lote queda abierto con `pending` y se sella al repetir
  la cascada tras confirmar la parada; nunca se escribe un sello parcial.
- La carrera sello/despacho es fail closed: el sello se escribe bajo `BEGIN IMMEDIATE` con CAS
  `results_json IS NULL`, y `Enqueue` rechaza cualquier Job nuevo en un lote sellado dentro de su
  propia transacción. Un despacho tardío no crea huérfanos ni reabre el lote; un sello concurrente
  existente gana y se informa, nunca se sobrescribe.

### Mapa criterio de aceptación (#12) → prueba

| Criterio | Prueba |
|---|---|
| Árbol reconstruible | `TestDelegationTreeReportsHierarchyLedgerAndPerUnitState`, `TestCascadeCancellationTargetFirstCoversTreeAndRecoversOnRepeat` |
| Profundidad máxima | `TestJobChildrenAppliesTreeLimits`, `TestCascadeSealsExternalAndNativeBatches` (sello a dos niveles) |
| Herencia de restricciones | `TestJobChildrenDispatchInheritsRestrictively`, `TestJobChildrenNeverInheritsPRReviewAuthorization` |
| Sin ciclos | `TestDelegationTreeCutsCyclesAndReadsLegacyDecisions`, `TestJobChildrenRejectsCyclicTree`, `TestCascadeCancellationCutsCycles` |
| Recuperación del padre | `TestJobChildrenAbandonsDecisionLeftByFailedDispatch`, `TestJobChildrenResumesParentFromExistingAbandonSeal`, `TestJobChildrenNativeReportSealsOrRefuses` |
| Sin deadlocks por slots | `TestCascadeSealsEachParentBatchWithSingleWorkerSlot` (dos padres pausados con un solo slot) |
| Cascada consistente | `TestCascadeSealsExternalAndNativeBatches`, `TestCascadeKeepsBatchOpenUntilChildrenAreTerminal`, `TestJobCancelCascadeSealsExternalBatch`, `TestJobCancelCascadeSealsNativeBatchHostOwned` |
| Nativo vs externo distinguible | `TestCascadeSealsExternalAndNativeBatches`, `TestJobChildrenAbandonsNativeBatchWithoutInventingStop`, `TestDelegationTreeReportsHierarchyLedgerAndPerUnitState` |

### Verificación ejecutada

- `go build ./...`, `go vet ./...` y `go test ./...`: OK.
- `go test -race ./internal/project/... ./cmd/pandorx/`: OK.
- `pandorx pdd validate plan pdd/progress/nested-delegation-j11.md`: OK;
  `pandorx pdd pr-size --base f2e25d3 --head HEAD` queda en el PR de WU7.

### Pendientes conocidos

- Los presupuestos de tokens/coste siguen diferidos a #13; la profundidad efectiva sigue limitada
  por la regla de rol hoja de A17 (#43), no por el árbol.
- El padre lo reanuda el host o una persona (no hay coordinador, ADR 0035 §8) y los agentes nativos
  siguen siendo del host: se informan `host_owned` y Pandorx no puede detenerlos ni confirmarlos.
