# Plan: [A35] Refinamiento versionado: propuesta, aprobación y vínculo con la revisión de tarea

Slug: versioned-refinement-a35
Status: progress
Fecha: 2026-12-18
Issue: [#69](https://github.com/yan2005dris-afk/pandorx-harness/issues/69)
Base: `origin/develop` `ae1d6ab` · Worktree: `.pandorx/worktrees/a35-refinement-audit` (`feat/a35-refinement-audit`)
Auditoría: `docs/architecture/versioned-refinement-a35.md`
ADR: `docs/decisions/0039-versioned-refinement-approvals.md`

## 1. Descripción y alcance

Auditar el refinamiento versionado existente y planificar su implementación sin
duplicar los checkpoints, la revisión de tarea de A34 ni las conversaciones de
A37. Un diálogo debe producir una propuesta revisable; un comentario ordinario
no la aprueba ni inicia trabajo; una aprobación explícita guarda una revisión y
un reintento no crea dos aprobaciones.

Alcance: inventario de propuesta/revisión/aprobación/versionado/idempotencia,
contraste con A33.2, A34.2/A34.3 y A37.1, disposición de A35.1/A35.2, ADR y plan
de WUs. Fuera de alcance: implementar las WUs, reabrir ADR 0033 o el modelo de
chat, crear issues, cerrar #69 y publicar un PR.

Tamaño estimado: L (~2,000–2,450 líneas con pruebas para las WUs; este PR documental es S-M).
Estrategia de entrega: este PR documental a `develop`; las WUs se entregan como Stacked PRs por Work Unit, cada una ≤600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop` `ae1d6ab`:

| Capacidad | Dónde existe hoy |
|---|---|
| Checkpoint de plan versionado y decisión explícita | `Lineage.PlanRevisions`, `RecordPlanRevision`, `DecidePlan` (`internal/orchestration/domain/lineage.go:181-247`); `awaitPlanApproval`/`resumePlanDecision` (`internal/orchestration/app/run_flow/service.go:1469-1525`) |
| Checkpoint de revisión de implementación | `awaiting_review_approval` (`run_flow/run_delegated.go:446-461`); `pandorx review approve|reject|request-changes` (`cmd/pandorx/review_approval_cmd.go:18-130`) |
| Revisión de tarea con CAS markdown y espejo | `internal/pdd/domain/revision.go:17-37`; `internal/pdd/app/pdd_doctor/adapters/git/revision_file.go:15-86`; `internal/pdd/adapters/sqlite/board_store_sqlite.go:68-126` |
| Columnas de vínculo tarea-lineage | `tasks.chat_session_id`, `lineage_id`, `review_verdict` (`internal/shared/platform/sqlite/schema_workspace.go:337-353`), sin escritor de producción |
| Identidad de mensaje de chat v2 | `ChatMessage.TaskID`/`LineageID` (`internal/chat/domain/chat.go:54-79`), descartada por el adaptador de la TUI (`cmd/pandorx/setup_chat.go:176-195`) |
| Patrón de idempotencia | `delegation_jobs.idempotency_key` + hash de request + índice único (`schema_workspace.go:153,186`; `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:206-231`) |
| Aprobación con CAS sobre propuesta | `delegation_child_decisions` (`internal/project/adapters/sqlite/delegate_child_decisions.go:18-44`, `:123-131`) |

A34.2/A34.3/A34.4 están implementadas (`pdd/progress/task-persistence-a34.md:128-149`).
A37.1 y parte de A37.2 están en `develop`; la unificación del camino conversacional
de la TUI sigue pendiente (`docs/architecture/chat-sessions-a37.md:217-235`).

## 3. Specs numeradas

- **S1 — Propuesta versionada e inmutable.** Identificada por `(lineage_id, kind, revision)` y por su paso sellado (`step_id`+`output_hash`). Se reutilizan `PlanRevisions` y el checkpoint de revisión; una revisión nueva sucede a la anterior y una registrada no se edita.
- **S2 — Aprobación solo por comando.** `/planner approve|changes|reject`, `pandorx review approve|reject|request-changes` y `pandorx run --plan-decision` son las únicas superficies. Un mensaje, comentario, respuesta de job o frase natural no decide.
- **S3 — Ledger idempotente.** Una fila durable por aprobación con `idempotency_key` única y una decisión por revisión de propuesta; misma clave y request devuelve la fila, misma clave con otro request es conflicto tipado.
- **S4 — Aplicación como máximo una vez.** Solo el primer escritor ejecuta el trabajo; un replay devuelve el resultado guardado sin invocar proveedores ni anexar pasos. Una aprobación pendiente se reconcilia desde el lineage persistido.
- **S5 — Proyección a la revisión de tarea.** Una aprobación aplicada produce exactamente un incremento de `Revision:`/`tasks.revision`, actualiza el veredicto y escribe `lineage_id`/`review_verdict`/`chat_session_id` bajo CAS. Un reintento no incrementa de nuevo; el desajuste markdown/espejo se repara con `import-pdd`.
- **S6 — Propuesta ligada a su conversación.** Lleva `task_slug` y `chat_session_id`; la TUI consulta el pendiente de la conversación actual, no el último lineage del workspace, y el adaptador de chat escribe `TaskID`/`LineageID`.
- **S7 — Fronteras y gobernanza.** `pdd/tasks/<slug>.md` sigue siendo spec humana no versionada por este contrato; `review_verdict` conserva el dictamen; ningún código cierra issues; no se añade superficie MCP.
- **S8 — Compatibilidad y migración.** Migración aditiva v17→v18 con la tabla del ledger y sus índices; linajes existentes legibles sin aprobaciones; JSON/CLI aditivos y `pandorx.chat/v2` sin cambio.
- **S9 — Evidencia y visibilidad.** `task show`/`pdd` muestran la aprobación vigente y las dos revisiones; `pdd doctor` reporta aprobaciones pendientes ya decididas y espejos atrasados.
- **S10 — Entrega documental (este PR).** Auditoría, ADR, ticket y plan validados; sin código de producción, sin push, sin PR y sin cerrar issues.

## 4. Contrato de entrada

Épica #69 y unidades A35.1/A35.2; dependencias A33.2, A34.2 y A37.1. Base
`origin/develop` `ae1d6ab`, worktree `feat/a35-refinement-audit`. Contratos
vigentes: ADR 0033 (revisión y autoridad), ADR 0030 (columnas PDD), ADR 0016
(PDD) y ADR 0013 (sesión del orquestador). Aprobación humana del plan PDD antes
de implementar.

## 5. Contrato de salida

Auditoría, ADR, ticket y este plan con evidencia. Para las WUs: ledger migrado,
checkpoints idempotentes, propuesta ligada a la conversación, proyección a la
revisión de tarea y visibilidad/doctor, con pruebas de replay y concurrencia.

## 6. Seguridad y resiliencia

Trabajo documental en este PR: solo lectura de código y documentos. Las WUs tocan
una base SQLite del workspace y un lock de documento, por eso el plan exige
pruebas destructivas explícitas.

- Destructive Testing Plan:
  Solo bases SQLite temporales (`t.TempDir`), workspaces sintéticos, documentos y
  lineages de fixture, providers falsos y reloj inyectado. Verificar la migración
  v17→v18 y la equivalencia de esquema fresco/migrado sobre copias efímeras, con
  rollback a la forma anterior (lectores antiguos con columnas explícitas).
  Ejecutar concurrencia con dos conexiones independientes: dos aprobaciones
  simultáneas de la misma revisión, replay de la misma clave y colisión de clave
  con otro request. Probar el crash entre markdown y espejo y su reparación por
  import. Ninguna prueba abre la base, los jobs, los worktrees ni los procesos
  reales del usuario, y cada recurso se limpia incluso al fallar. Nunca se
  ejecuta `task show --db` sobre una base ajena ni se migra un archivo del usuario.
- El ledger no es una frontera de seguridad: la autorización sigue siendo
  `requireParentOrchestrator` y la política de delegación (A40). La aprobación no
  amplía permisos; registra una decisión humana que ya tenía que existir.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/versioned-refinement-a35.md`
- `docs/decisions/0039-versioned-refinement-approvals.md`
- `pdd/tasks/versioned-refinement-a35.md`
- `pdd/progress/versioned-refinement-a35.md`

WUs futuras (por contexto, sin tocar en este PR): `internal/shared/platform/sqlite/`
(`schema_workspace.go`, `engine.go`, migración v18), `internal/pdd/`
(`domain/approval.go`, `app/refinement/`, `adapters/sqlite/approval_store_sqlite.go`,
`app/board/board.go`, `app/pdd_doctor/`, `docs/pdd/README.md`),
`internal/orchestration/` (`domain/lineage.go`, `app/run_flow/`,
`adapters/cli/cli_run.go`, `adapters/tui/`), `internal/chat/` (identidad, sin
cambio de esquema) y `cmd/pandorx/` (`review_approval_cmd.go`, `setup_flow.go`,
`setup_chat.go`, `task_cmd.go`, `pdd_cmd.go`) con sus pruebas.

## 8. Estado actual verificado

Detalle en `docs/architecture/versioned-refinement-a35.md`:

- **Plan:** `PlanRevision` guarda revisión, paso, hash, decisión y feedback; `DecidePlan` rechaza una segunda decisión; la revalidación exige estado y revisión vigentes; el replay aprobado falla sin re-ejecutar.
- **Revisión de implementación:** existen estado y comandos, pero no revisión, registro de decisión, feedback persistido ni prueba de replay.
- **Tarea:** A34 implementó `Revision:` con lock y CAS, `tasks.revision` transaccional, `pdd move --expected-revision`, import atómico, export con autoridad markdown y R5.
- **Vínculo:** `lineage_id`, `review_verdict` y `chat_session_id` existen pero ningún escritor de producción los llena; la aprobación del plan no toca la tarea.
- **Conversación e idempotencia:** `pandorx.chat/v2` admite `task_id`/`lineage_id` pero la TUI no los escribe; el pendiente se recupera escaneando todos los lineages. El patrón clave+hash+UNIQUE existe para jobs y el CAS de lote hijo para propuestas, no para aprobaciones de plan/revisión.

## 9. Unidades propuestas

### WU1 - Ledger de aprobaciones: esquema v18, dominio y repositorio
- **Base:** `develop`. **Alcance:** S1, S3, S8.
- **Diseño:**
  - Migración aditiva v18: `refinement_approvals(id, lineage_id, proposal_kind CHECK ('plan','review'), proposal_revision, task_slug, decision CHECK ('approve','reject','request_changes'), feedback, idempotency_key, request_hash, state CHECK ('pending','applied'), task_revision, created_at, applied_at, UNIQUE(idempotency_key), UNIQUE(lineage_id, proposal_kind, proposal_revision))` e índice por `task_slug`; idempotente por `sqlite_master`/`PRAGMA table_info` con el backup existente.
  - Dominio `ProposalRef`, `ApprovalDecision`, `ApprovalRequest`, `Approval`, `ApprovalConflictError`; feedback obligatorio en `request_changes`; hash canónico versionado del request.
  - `Claim` con `INSERT ... ON CONFLICT DO NOTHING` + relectura: misma clave y hash devuelve la fila; clave con otro hash o revisión ya decidida, conflicto tipado. `MarkApplied(id, taskRevision)` con CAS `WHERE state='pending'`.
- **Archivos y estimación:** `internal/shared/platform/sqlite/{schema_workspace.go,engine.go}`, `internal/pdd/domain/approval.go`, `internal/pdd/adapters/sqlite/approval_store_sqlite.go` y pruebas; 450-550 líneas.

### WU2 - Integración con los checkpoints de plan y revisión
- **Base:** WU1. **Alcance:** S1, S2, S4.
- **Diseño:**
  - `resumePlanDecision` y `resumeReviewCheckpoint` reclaman la aprobación antes de ejecutar; un replay devuelve la guardada y no invoca proveedores ni anexa pasos.
  - `PlanRevision.Decision` se escribe como proyección tras el claim y se conserva para el gate `PlanningOnly` de `Transition` (`lineage.go:463-468`).
  - El checkpoint de revisión gana una revisión monotónica y persiste `feedback`; `request_changes` lo exige.
  - `--approval-key` en `pandorx run` y `pandorx review approve|reject|request-changes`; clave por defecto determinista sobre `(lineage_id, kind, revision, decision)`.
- **Archivos y estimación:** `internal/orchestration/domain/lineage.go`, `internal/orchestration/app/run_flow/{service.go,run_delegated.go,types.go}`, `internal/orchestration/adapters/cli/cli_run.go`, `cmd/pandorx/review_approval_cmd.go` y pruebas; 450-550 líneas.

### WU3 - Propuesta pendiente ligada a la conversación
- **Base:** WU2. **Alcance:** S6.
- **Diseño:**
  - `PendingCheckpoint` filtra por `chat_session_id`/`task_slug` de la conversación actual; con más de una propuesta pendiente devuelve error explícito en vez de elegir la última.
  - `setupConversations.SaveMessage` propaga `TaskID`/`LineageID` al `ChatMessage` v2; la propuesta guarda `chat_session_id` al crearse.
  - Un mensaje ordinario no decide; `REQ-XX` con un plan pendiente se rechaza o exige decidir primero (hoy inicia otro flujo, `chat_update.go:112-129`).
- **Archivos y estimación:** `cmd/pandorx/{setup_flow.go,setup_chat.go}`, `internal/orchestration/adapters/tui/{chat*.go,model.go}`, `internal/chat/...` y pruebas; 300-400 líneas.

### WU4 - Proyección de la aprobación a la revisión de tarea
- **Base:** WU3. **Alcance:** S5, S7.
- **Diseño:**
  - `refinement.ApplyApproval`: si está aplicada devuelve el resultado; si está pendiente, valida la propuesta contra el lineage sellado y aplica una vez.
  - Markdown primero con `UpdateRevisionFile` (lock + CAS, `Revision+1`): sección de plan/veredicto aprobada y metadato `Approval: <id>`. Después el espejo `tasks` con CAS (`revision`, `lineage_id`, `review_verdict`, `chat_session_id`).
  - Si el espejo falla tras el markdown, la aprobación queda `pending` con la revisión esperada y `import-pdd` reconcilia; nunca se incrementa dos veces.
  - `request_changes` no aplica revisión de tarea: el planner produce la propuesta n+1.
- **Archivos y estimación:** `internal/pdd/app/refinement/service.go`, `internal/pdd/adapters/sqlite/approval_store_sqlite.go`, `internal/pdd/app/board/board.go`, `internal/orchestration/app/{delegate,run_flow}` y pruebas; 450-550 líneas.

### WU5 - Visibilidad, doctor y documentación
- **Base:** WU4. **Alcance:** S7, S9.
- **Diseño:**
  - `pandorx task show` y `pandorx pdd` muestran la aprobación vigente: id, clave, decisión, revisión de propuesta y de tarea.
  - `pdd doctor` gana R6: aprobación pendiente cuya propuesta ya está decidida; espejo atrasado respecto al documento; aprobación aplicada sin `lineage_id`.
  - Documentar el contrato en `docs/pdd/README.md` y el glosario de los tres contadores; registrar en el ADR cualquier decisión nueva.
  - Pruebas de integración: dos aprobaciones concurrentes, replay, crash entre markdown y espejo, import de reconciliación.- **Archivos y estimación:** `cmd/pandorx/{task_cmd.go,pdd_cmd.go}`, `internal/pdd/app/pdd_doctor/*`, `docs/pdd/README.md` y pruebas; 300-400 líneas.

## 10. Orden, dependencias y entrega

```
WU1 ──▶ WU2 ──▶ WU3 ──▶ WU4 ──▶ WU5
```

WU1 fija el contrato del ledger; WU2 lo consume; WU3 y WU4 siguen en orden porque comparten las pruebas de identidad y proyección; WU5 cierra visibilidad y
reconciliación. PRs apilados: cada uno ≤600 líneas contra su base inmediata, con
pruebas propias. Este PR documental no cierra #69 ni crea issues de las unidades:
la decisión es humana. Mapeo: A35.1 = WU1-WU3; A35.2 = WU4-WU5.

## 11. Riesgos

| Riesgo | Mitigación |
|---|---|
| Migración v18 sobre bases reales | Aditiva e idempotente, backup existente, pruebas solo en SQLite temporal con upgrade y rollback |
| Doble escritura (ledger y payload del lineage) | El ledger es autoritativo; la decisión del checkpoint es proyección; prueba de crash entre ambas |
| Markdown y espejo sin transacción común | Markdown primero, reconciliación por `import-pdd`, aprobación `pending` visible; prueba de fallo parcial |
| Reintento interpretado como nueva aprobación | Clave determinista por defecto + `request_hash` + UNIQUE; el mismo reintento devuelve lo guardado |
| Dos aprobaciones concurrentes | UNIQUE por revisión de propuesta y clave; dos conexiones SQLite independientes en la prueba |
| Duplicar A34/A37 | Se reutilizan `Revision:`/CAS y `pandorx.chat/v2`; no se crean stores paralelos |

## 12. Decisiones propuestas para aprobación humana

Los defaults del ADR 0039 se aplican salvo evidencia mejor; el humano debe confirmar:

1. **Reutilizar los checkpoints existentes** como fuente de propuesta, sin un árbol nuevo.
2. **Ledger en SQLite del workspace** (`refinement_approvals`) y no solo en el payload del lineage.
3. **Clave de idempotencia** derivada por defecto de la identidad de la propuesta y la decisión; `--approval-key` opcional.
4. **Una decisión por revisión de propuesta**; `request_changes` crea una revisión n+1 que debe aprobarse.
5. **Markdown autoritativo y board como espejo** para la revisión de tarea (ADR 0033); `review_verdict` conserva el dictamen.
6. **`pdd/tasks/<slug>.md` no se versiona** por este contrato: es spec humana y el artefacto versionado es el documento vivo.
7. **No cerrar issues automáticamente** al aprobar o aplicar una revisión.

Preguntas abiertas: ¿la propuesta aprobada se proyecta sobre el documento vivo
(`pdd/<columna>/<slug>.md`) o también sobre `pdd/tasks`? ¿`review_verdict` guarda
la decisión de aprobación o solo el dictamen de la revisión (el plan propone lo
segundo)? ¿El CAS del almacén de lineages entra en WU2 o se difiere?

## 13. Evidencia de exploración

Lectura directa del árbol en `ae1d6ab`: `lineage.go`, `run_flow/service.go`,
`run_delegated.go`, `lineage_store_sqlite.go`, `schema_workspace.go`,
`pdd_cmd.go`, `task_cmd.go`, `board.go`, `board_store_sqlite.go`,
`revision_file.go`, `chat*.go`, `setup_chat.go`, `setup_flow.go`,
`delegate_job_repository_sqlite.go`, `request_hash.go` y
`delegate_child_decisions.go`. `gh issue view 69` dio el alcance y las
dependencias. `pandorx pdd search tasks "refinamiento versionado"` no encontró
trabajo previo. `pandorx memory search` no se ejecutó: el workspace no está
inicializado y no se crea una base en una auditoría read-only. No se ejecutaron
pruebas de Go ni se modificó código de producción.

## 14. Límites y estado

- Auditoría sobre `origin/develop` `ae1d6ab`; no se abrieron bases del usuario ni se lanzaron jobs o proveedores.
- Las WUs son propuestas: requieren aprobación humana y PDD aprobado antes de tocar producción; los números A35.1/A35.2 son de planificación, no de issue.
- El Plan Maestro no está en el worktree; el contraste fue con el cuerpo de #69 y el código real. Este PR es documental y no cierra #69.

## 15. Estado final de la serie y mapa criterio de aceptación → prueba

A35 completa (WU1-WU5) en la pila `feat/a35-*`; sigue en `progress` hasta integrar los PRs.

| Criterio de la épica #69 | Prueba / evidencia |
|---|---|
| Un diálogo produce una propuesta revisable | `PlanRevision` sellada y checkpoint de revisión: `TestPlanApprovalReplaysWithoutRerunning`, `TestReviewApprovalReplaysWithoutRerunning` |
| Un comentario ordinario no aprueba ni inicia trabajo | Solo los comandos deciden (ADR 0039 D2); `refinement.NewRequest` rechaza decisiones libres |
| Aprobación explícita guarda una revisión; el reintento no duplica | `TestConcurrentApprovalsApplyExactlyOnce`, `TestApplyProjectsExactlyOneTaskRevision`, `approval_store_sqlite_test.go` |
| La aprobación aprobada se proyecta a la tarea | `TestPlanApprovalProjectsToTaskRevision`, `projection_test.go` (crash, import y retry) |
| Visibilidad y reconciliación | `TestPddDoctorReportsApprovalFindings`, `TestPddApprovalsAndTaskShowExposeTheApproval` |
| Auditoría y decisiones documentadas | `docs/architecture/versioned-refinement-a35.md`, ADR 0039 |
| Compatibilidad y gobernanza | Migración aditiva v18; ningún código cierra issues ni abre PR |

Verificación por PR: `go build ./...`, `go vet ./...`, `go test -race` de los
paquetes de A35 (incluido `cmd/pandorx`), `pdd validate plan` y `pdd pr-size`
contra la base inmediata (≤600).
