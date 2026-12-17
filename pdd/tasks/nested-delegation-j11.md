# Task: Gobernanza de delegaciones anidadas (JOB-11)

Slug: nested-delegation-j11
Status: proposed
Date: 2026-12-17

## Context

Gobernanza de delegaciones anidadas (JOB-11, #12). Auditoría en
`docs/architecture/nested-delegation-j11.md`; decisiones irreversibles en
`docs/decisions/0035-nested-delegation-governance.md`; plan en
`pdd/progress/nested-delegation-j11.md`.

Construye sobre JOB-08 (#9, reintentos durables), JOB-09 (#10, cancelación controlada y cascada) y
JOB-10 (#11, scheduling multiproveedor y capacidad), ya integrados. No repite A17 (#43): A17 posee
el límite de agentes hoja, la guarda de rol delegado y la confianza en `Depth`.

## Specs

S1. Límites configurables: una sección `delegation` compartida (workspace > máquina > defecto) con
`max_depth`, `max_children_per_job` y `max_descendants_total`; defaults conservadores 1/8/16;
validados, registrados con fingerprint y sin valores "ilimitados".

S2. Árbol reconstruible sin duplicarlo: la jerarquía se deriva de `delegation_child_decisions` +
grupo; no se añaden `parent_job_id`/`root_job_id`/`delegation_depth` a `delegation_jobs`; una vista
`job tree` muestra profundidad, lote, modo, estado y unidades nativas.

S3. Aplicación antes de mutar: un lote que excede profundidad, hijos por Job o descendientes
totales se rechaza sin crear decisión ni Jobs; el padre puede reanudarse con un mensaje de rechazo.

S4. Herencia restrictiva: skills ⊆ padre, capacidades requeridas ⊇ padre, prioridad e intentos
≤ padre, revisión al menos tan estricta, autorización de PR nunca heredada y presupuesto de
corrección `min(padre, ticket hijo)` persistido en el Job.

S5. Aciclicidad como invariante: el repositorio rechaza una decisión cuyo lote sea ancestro del
padre; la cascada conserva su corte de ciclos y el árbol reporta cualquier ciclo existente.

S6. Recuperación sin coordinador nuevo: el estado del lote es visible; `approve`/`resume` reparan
despachos faltantes; un lote irrecuperable puede abandonarse reanudando al padre solo con los hijos
terminales; las reservas nativas obsoletas se reconcilian de forma explícita y auditada.

S7. Distinción nativa/externa tipada: `delegation_child_decisions` guarda `mode`
(`pandorx`/`native`) y un `results_json` versionado y acotado con el resultado sellado de ambos
modos; el modo no se pierde al reanudar.

S8. Cascada consistente reutilizando JOB-09: al cancelar un padre se sellan sus lotes abiertos
(`cancelled` para externos, `host_owned` para nativos) sin afirmar que se detuvo un agente nativo;
la operación es idempotente y recuperable.

S9. Sin deadlocks por slots: el padre que espera descendientes no retiene lease; no hay reservas por
árbol; el despacho parcial no deja al padre irrecuperable; se prueba concurrencia 1 con varios
lotes y la carrera de sellado.

## Tasks

- [x] T1: WU1 - sección `delegation` de límites y validación pura.
- [x] T2: WU2 - ledger del lote (`mode`, `results_json`) y `budget_lines` del Job (esquema v16).
- [x] T3: WU3 - consulta del árbol y comando `job tree`; inspección por unidad.
- [x] T4: WU4 - aplicación de límites en el despacho y preflight de admisión.
- [x] T5: WU5 - herencia restrictiva de permisos y presupuesto.
- [x] T6: WU6 - reparación, abandono y reconciliación de reservas nativas.
- [x] T7: WU7 - sellado del ledger en cascada y verificación final.
- [x] T8: Verificar con `go test ./...`, `-race`, bases SQLite temporales y el plan validado.

## Log

- L1: Task creado desde la auditoría JOB-11. Pendiente de aprobación humana del plan antes de
  tocar código de producción.
- L2 (2026-12-17): T1 completado. `DelegationLimitsConfig` (max_depth/max_children_per_job/
  max_descendants_total) con defaults 1/8/16, `IsZero`, `Merge` por capas (0 = no configurado,
  nunca resetea), `Validate` (negativos inválidos, sin "ilimitado"), `JSON`, `Fingerprint` y
  `ResolveDelegationLimitsConfig`; campo `Config.Delegation` y
  `manage_config.GetDelegationLimitsConfig`. Sin DDL: la migración v16 es de WU2. Diff: 375 líneas
  añadidas (376 con eliminaciones); `go build ./...`, `go vet` y `go test -race` de los paquetes
  tocados en verde.
- L3 (2026-12-17): T2 completado. Ledger del lote (`mode`, `results_json` v1, CAS idempotente), `budget_lines` durable en el fingerprint v5 y migración v15→v16. Pruebas en verde.
- L4 (2026-12-17): T3 completado. `DelegationTreeRepository` (Ancestors/Descendants/Depth) sobre la CTE recursiva de decisiones + grupo con cota y corte de ciclos; `job tree <id> [--json]` con lote, modo, sello y estado por unidad; inspección de `job children` con `dispatched|missing`. Sin DDL (v16 ya existe). Pruebas SQLite temporales de profundidad 3, lote mixto, ciclo y decisión legada.
- L5 (2026-12-17): T4 completado. `ValidateChildBatch` puro (profundidad padre+1, unidades, descendientes existentes+pendientes, cola) con `ChildBatchRejectedError` tipado y defaults 1/8/16 cuando el límite es 0; `job children` resuelve los límites compartidos (máquina+workspace), mide el árbol WU3 (Depth/Descendants/Ancestors) antes de decidir, rechaza el lote completo sin mutar y mantiene al padre en `needs_input`, y la inspección reporta el veredicto. Sin DDL. Pruebas SQLite temporales de profundidad, hijos, descendientes, ciclo, capas de config y preflight de cola.
- L6 (2026-12-17): T5 completado. `InheritChildRequest` deriva el request hijo del padre (skills
  subconjunto, capacidades superconjunto, prioridad e intentos acotados, revisión no rebajada, PR
  review nunca heredada) y `Request.BudgetLines` aplica `min(ticket, padre)` en `execute`,
  persistido en `delegation_jobs.budget_lines`. Sin DDL. Diff: 214 líneas; `go build ./...`,
  `go vet` y `go test -race` de `internal/orchestration/app/delegate` y `cmd/pandorx` en verde.
- L7 (2026-12-17): T6 completado. Recuperación por comandos idempotentes
  (`job children --abandon|--status`, `native-fallback status|reconcile`) con
  sellos `abandoned`/`host_owned` y evidencia; sin DDL. Diff: 593 líneas contadas (580 añadidas, 13 eliminadas); pruebas en verde.
- L8 (2026-12-17): T7 y T8 completados. Sellado en cascada tras el punto fijo: lotes externos
  `cancelled` con los Jobs terminales, nativos `host_owned` sin unidades inventadas, lote abierto con
  `pending` si un hijo sigue `cancelling`, CAS bajo `BEGIN IMMEDIATE` y `Enqueue` fail closed en un
  lote sellado (sin huérfanos ni sobrescritura). Pruebas de cascada externa+nativa a dos niveles,
  repetición, concurrencia 1 con dos padres y carrera de despacho tardío; CLI de
  `job cancel --cascade`, `job tree` y `job children --status`. Sin DDL. Diff: 594 líneas contadas
  (574 añadidas, 20 eliminadas); `go build ./...`, `go vet ./...`, `go test ./...` y
  `go test -race ./internal/project/... ./cmd/pandorx/` en verde; plan validado.
