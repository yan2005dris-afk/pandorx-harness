# Task: [A35] Refinamiento versionado: propuesta, aprobación y vínculo con la revisión de tarea

Slug: versioned-refinement-a35
Status: proposed
Date: 2026-12-18
Epic: [#69](https://github.com/yan2005dris-afk/pandorx-harness/issues/69)

## Context

A35 pide que un diálogo produzca una propuesta revisable, que un comentario
ordinario no apruebe ni inicie trabajo, y que la aprobación explícita guarde una
revisión sin duplicarse en reintentos. La auditoría
(`docs/architecture/versioned-refinement-a35.md`) encontró que el checkpoint de
plan ya versiona la propuesta y exige una decisión explícita, que la revisión de
implementación se aprueba pero no se versiona, y que la revisión de tarea de A34
existe sin vínculo con la propuesta aprobada. El contrato está en el ADR 0039.
Esta unidad no implementa código de producción: audita, decide y planifica.

## Specs

S1. Auditar los flujos de propuesta y aprobación: checkpoint de plan (`PlanRevision`, `DecidePlan`, `awaitPlanApproval`), checkpoint de revisión (`awaiting_review_approval`, `review approve|reject|request-changes`), revisión de tarea de A34 (`Revision:`, `tasks.revision`, `pdd move`, import/export) y conversaciones de A37.1, con archivo:línea.
S2. Contrastar con A33.2 (ADR 0033), A34.2/A34.3 y A37.1 para no duplicar sus contratos; declarar qué se reutiliza.
S3. Documentar qué existe de propuesta, revisión, aprobación, versionado e idempotencia y qué falta.
S4. Decidir en un ADR: propuesta versionada inmutable, aprobación solo por comando, idempotencia por clave, markdown autoritativo y board espejo, y no cierre automático de issues.
S5. Resolver justificadamente A35.1 y A35.2: confirmarlas, acotarlas o descartarlas con sus dependencias.
S6. Producir un plan PDD con WUs ≤600 líneas, orden apilado, decisiones humanas y criterios mapeados a la épica.
S7. Verificar con `go run ./cmd/pandorx pdd validate plan pdd/progress/versioned-refinement-a35.md`, `git diff --check` y `pdd pr-size --base origin/develop --head HEAD`.
S8. Preservar compatibilidad y gobernanza: sin código de producción, sin cerrar issues y sin publicar PR.

## Out of scope

- Implementar el ledger, la proyección a la revisión de tarea o el vínculo de conversación: son las WUs del plan.
- Reabrir las decisiones de A33/A34 (ADR 0033) o el modelo de chat de A37.
- Crear issues individuales para las unidades: lo decide el humano al aprobar el plan.
## Acceptance criteria

- [ ] Auditoría con citas archivo:línea y brechas G1-G12.
- [ ] A35.1 y A35.2 confirmadas o descartadas con justificación y dependencias.
- [ ] ADR 0039 con decisiones, alternativas, compatibilidad y criterios de seguimiento.
- [ ] Plan con secciones 1-7 canónicas en orden, WUs ≤600 líneas y estimación total.
- [ ] Plan validado y cambio medido bajo el límite de PR.
- [ ] Sin cambios de producción, sin push, sin PR y sin cierre de issues.
## Evidence

- Auditoría: `docs/architecture/versioned-refinement-a35.md`
- ADR: `docs/decisions/0039-versioned-refinement-approvals.md`
- Plan y evidencia: `pdd/progress/versioned-refinement-a35.md`

## Tasks

- [x] T1 (WU1): ledger `refinement_approvals` (esquema v18), dominio y repositorio SQLite (S1, S3, S8).
- [x] T2 (WU2): integrar el ledger con los checkpoints de plan y revisión, replay sin re-ejecución y `--approval-key` (S1, S2, S4).
- [x] T3 (WU3): ligar la propuesta pendiente a su conversación y tarea, identidad en los mensajes del mecanismo y guarda de `REQ-XX` (S6).
- [x] T4 (WU4): proyectar la aprobación a la revisión de tarea (markdown autoritativo y espejo), escribir `lineage_id`/`review_verdict`/`chat_session_id` y recuperar el crash parcial (S5, S7).
- [x] T5 (WU5): visibilidad de la aprobación en `task show`/`pdd approvals`, R6 de `pdd doctor`, proyección del plan en producción y documentación de los tres contadores (S7, S9).

## Log

- L1 (2026-12-18): WU1 completada en `feat/a35-approval-ledger-wu1`: migración aditiva v17→v18 con `refinement_approvals` (UNIQUE por clave de idempotencia y por revisión de propuesta), dominio con hash canónico del request y clave determinista, y repositorio SQLite con `Claim` idempotente, `GetByProposal`, `List` y `MarkApplied` CAS; sin integración con checkpoints (WU2).
- L2 (2026-12-18): WU2 completada en `feat/a35-approval-integration-wu2`: puerto `refinement.Ledger` con `Claim`/`MarkApplied`; `run --plan-decision` y `review approve|reject|request-changes` escriben el ledger de forma idempotente (`--approval-key`), el checkpoint de revisión numera revisiones monotónicas y persiste feedback, un replay devuelve la aprobación guardada sin invocar proveedores ni anexar pasos, una segunda decisión distinta da `ApprovalConflictError` y la concurrencia se probó con dos conexiones SQLite.
- L3 (2026-12-18): WU3 completada en `feat/a35-proposal-binding-wu3`: el lineage guarda `chat_session_id` al crearse y `PendingCheckpoint` recupera la propuesta por conversación o tarea (error explícito si hay más de una), el adaptador de la TUI propaga `task_id`/`lineage_id` al mensaje v2, los mensajes del mecanismo muestran lineage/revisión/tarea y un `REQ-XX` no abre un segundo flujo con un plan pendiente; sin DDL nuevo.
- L4 (2026-12-18): WU4 completada en `feat/a35-task-projection-wu4`: `refinement.Projector` escribe primero el documento vivo (lock + CAS, `Revision+1`, metadato `Approval:` y sección) y después el espejo `tasks` con CAS (`lineage_id`, `review_verdict`, `chat_session_id`), y solo entonces marca la aprobación aplicada con la revisión de tarea. Un reintento tras un crash entre ambos stores no incrementa otra vez (el marcador del documento lo detecta) y la aprobación sigue `pending` hasta reconciliar; un `pending` de un proceso muerto se retoma tras `PendingLease` desde el checkpoint. `request_changes`/`reject` no proyectan revisión de tarea. Sin DDL nuevo.
- L5 (2026-12-18): WU5 completada en `feat/a35-visibility-wu5`: `task show` muestra los vínculos y la aprobación más reciente, `pandorx pdd approvals` lista el ledger en texto/JSON, `pdd doctor` gana R6 (pendiente ya decidida, espejo atrasado, aplicada sin `lineage_id`) sobre una lectura read-only de la base, y la ruta de aprobación de plan de `run_flow` (`setup_flow`/`cli_run`/TUI) usa el mismo proyector que la revisión. Documentados los tres contadores en `docs/pdd/README.md`. Sin DDL nuevo.

