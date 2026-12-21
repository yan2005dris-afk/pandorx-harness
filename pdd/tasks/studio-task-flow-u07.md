# Task: [U07] Flujo real de tarea, ejecución y revisión en Studio

Slug: studio-task-flow-u07
Status: active
Date: 2026-12-20
Issue: [#63](https://github.com/yan2005dris-afk/pandorx-harness/issues/63)
Plan: `pdd/plan/studio-task-flow-u07.md`

## Context

Studio debe ejecutar el flujo real de una tarea (crear, autorizar, ejecutar, responder, revisar) sin bypass de gobernanza. U06 dejó el cliente IPC, la sesión acotada y la respuesta a checkpoint; A46 dejó los DTO. Esta unidad caracteriza primero los casos de uso existentes y luego los expone en Studio.

## Specs

S1. Caracterizar los casos de uso existentes antes de escribir.
S2. Lecturas Task/Run/conversación con los DTO de A46.
S3. Autorización por las guardas existentes; el frontend no declara actor.
S4. Run solo para tarea aprobada con autorización durable.
S5. Checkpoint respondido por el broker IPC.
S6. Revisión por un único camino gobernado, decidido en WU1.
S7. Aceptación distinta de confirmación.
S8. Sin acceso directo de la UI a SQLite para eventos.
S9. Pruebas con recursos temporales y límites declarados.

## Out of scope

- PTY/artefactos (U08), reglas nuevas de gobernanza, repo separado de Studio, proveedores reales en pruebas.

## Tasks

- [ ] T1 (WU1): caracterizar casos de uso de task/run/checkpoint/review y decidir el camino de revisión.
- [ ] T2 (WU2): lecturas A46 en Studio.
- [ ] T3 (WU3): autorizar y ejecutar.
- [ ] T4 (WU4): revisión y cierre del flujo.
- [ ] T5 (WU5): composición del frontend.

## Log

- L1 (2026-12-20): task y plan scaffolded para "studio-task-flow-u07" desde la issue #63, con WU1 de caracterización primero.
- L2 (2026-12-20): WU1 entregada en `docs/architecture/studio-task-flow-u07.md`: mapa de los cinco pasos con guarda y superficie, restricción de módulos de Studio y decisión S6 (revisión por método aditivo del broker IPC `jobs/review`, descartando subproceso y extracción in-process por ahora).
- L3 (2026-12-20): WU2a en `feat/studio-task-flow-u07-wu2a`: el broker sirve `tasks/list` y `tasks/show` proyectando los DTO A46 (`task_list/v1`, `task_summary/v1`, `task/v1`) desde el tablero SQLite en solo lectura, sin exponer campos internos; `pkg/ipc` añade `Session.Tasks`/`Session.Task`; una tarea inexistente es `task_not_found`. Run y conversación quedan para WU2b.
- L4 (2026-12-20): WU2b en `feat/studio-task-flow-u07-wu2b`: el broker sirve `runs/show` (proyección A46 sin idempotency key ni request hash, `run_not_found` tipado) y `conversation/show` (conversación acotada a los 500 mensajes más recientes, sin `workspace_dir`, `conversation_not_found`); `pkg/ipc` añade `Session.ReadRun`/`ReadConversation`. Con eso WU2 queda completa.
- L5 (2026-12-20): WU3 en `feat/studio-task-flow-u07-wu3`: el broker sirve `runs/authorize` componiendo la delegación del workspace y ejecutando el caso de uso existente (`Execute` -> `AuthorizeRun` sobre la revisión congelada y la aprobación durable), y responde el run A46 `pandorx.studio.run/v1`; `pkg/ipc` añade `RunAuthorizationRequest`, `Session.AuthorizeRun` y `RPCFailure.AppCode`. Errores: `invalid_params`, `task_not_found`, `invalid_state`, `unauthorized`, `run_not_found` e `internal_error`. Decisión pendiente: el pedido nombra el rol de ejecución porque no hay regla de servidor que lo derive de la tarea.
- L6 (2026-12-20): seguimiento de WU3 en `feat/studio-task-flow-u07-role-by-phase`: el rol se deriva server-side del estado del tablero con una tabla de datos extensible (open/closed) `plan`→`orchestrator`, `progress`→`implementer`, `review`→`reviewer`, `done`→stop humano (`human_approval_required`); una columna desconocida falla cerrada (`phase_not_mapped`). `RunAuthorizationRequest` ya no lleva `role`; pruebas por fase, `done`, columna no mapeada y extensión de la tabla sin tocar la lógica.
- L7 (2026-12-20): WU4 en `feat/studio-task-flow-u07-wu4`: el broker sirve `jobs/review` sobre la suscripción viva del Job: deriva el lineage del Job, rechaza una revisión esperada obsoleta (`stale_version`), ejecuta el mismo caso de uso que `review approve|reject|request-changes` (`decideReview` → `delegate.Service.Execute`) y responde `pandorx.studio.review_decision_result/v1` con `accepted` y `transition.confirmed` separados; `pkg/ipc` añade `ReviewDecisionRequest`/`Session.ReviewJob` y el frontend un adaptador de revisión mínimo. Errores: `invalid_params`, `subscription_not_found`, `stale_version`, `duplicate_command`, `unauthorized`, `invalid_state`, `lineage_not_found` e `internal_error`.
- L8 (2026-12-20): WU5 en `feat/studio-task-flow-u07-wu5`: `SessionService` expone por Wails las lecturas A46 (Task/Run/conversación), `runs/authorize` y `jobs/review` sobre la sesión IPC; `App.tsx` compone esos adaptadores con selección de Job/tarea y conserva los mocks cuando no hay binding Wails. `review/review-decision.ts` devuelve una unión donde `confirmed` solo existe si el broker observó la transición (S7). Verificado con `npm run build` y la prueba Go del binding; la ventana Wails no se ejecuta aquí (falta webkitgtk-6.0).
- L5 (2026-12-20): WU4 se rebasó sobre el layout por capacidad (ADR 0051): el broker vive en `internal/ipc` (`studio_review.go`), el caso de uso compartido `DecideReview` en `internal/delegation` y la prueba de integración en `internal/cli`. El adaptador de frontend de la decisión pasa a WU5 para mantener la PR bajo el límite de tamaño.
