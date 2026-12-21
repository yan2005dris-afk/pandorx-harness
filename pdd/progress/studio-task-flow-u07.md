# Plan: [U07] Flujo real de tarea, ejecución y revisión en Studio

Status: progress
Fecha: 2026-12-20
Issue: [#63](https://github.com/yan2005dris-afk/pandorx-harness/issues/63)
Base: `origin/develop`
Contratos: [`studio-contracts-a46.md`](../architecture/studio-contracts-a46.md); ADR 0050

## 1. Descripción y alcance

Studio ejecuta el flujo real de una tarea: crearla, autorizarla, iniciar su ExecutionRun, seguir la conversación y el checkpoint, responderlo y decidir la revisión, sin saltarse la gobernanza. U06 dejó el cliente IPC, la sesión acotada y la respuesta a checkpoint; esta unidad conecta el resto.

Alcance:

1. Caracterizar los casos de uso existentes de tarea, run, checkpoint y revisión (antes de diseñar).
2. Exponer en el backend de Studio las lecturas de Task/Run/conversación según A46.
3. Iniciar un run autorizado de una tarea aprobada.
4. Cerrar el flujo: checkpoint respondido y revisión decidida por el camino gobernado.
5. Componer el frontend sobre esos servicios.

Fuera de alcance: terminal PTY y artefactos (U08), nuevas reglas de gobernanza, un repo separado de Studio, proveedores reales en las pruebas.

Tamaño estimado: L (~1,500-2,000 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit, cada PR <=600 líneas contra su base inmediata.

## 2. Dependencias previas

| Capacidad | Dónde existe hoy |
|---|---|
| Tablero de tareas SQLite | `internal/pdd/app/board/board.go` (Task con CAS por revisión) |
| Refinamiento y aprobaciones | `internal/pdd/app/refinement`; `internal/pdd/domain/approval.go` |
| ExecutionRun | `internal/project/domain/execution_run.go`; reconciliación en el worker |
| Checkpoints humanos | `internal/project/domain/delegate_checkpoint.go`; broker IPC |
| Contratos de Studio | `docs/architecture/studio-contracts-a46.md` (#278) |
| Cliente IPC de Studio | `pkg/ipc` (#288, #290, #292); `studio/session_service.go` |
| UI del PoC | `studio/frontend/src/{tasks,events}` con puertos y mocks |

Dependencias de issue: U04 (#60) cerrada y U06 (#62) entregada en su alcance de contratos.

## 3. Specs numeradas

- **S1 - Caracterización primero.** El primer entregable es el mapa de casos de uso existentes (tarea, run, checkpoint, revisión) con citas; no se inventa uno nuevo si ya existe.
- **S2 - Lecturas A46.** Task, Run y conversación se exponen con los DTO y errores de A46; el frontend no recibe structs internos.
- **S3 - Autorización.** Crear, aprobar, ejecutar, responder y revisar usan las guardas existentes (orquestador raíz, roles delegados rechazados); el frontend nunca declara actor ni rol.
- **S4 - Run autorizado.** Un run solo se inicia para una tarea aprobada y con la autorización durable que ya define A40/A36.
- **S5 - Checkpoint.** Responder viaja por el broker IPC (U06); la pregunta la envía el broker.
- **S6 - Revisión.** La decisión de revisión usa un solo camino gobernado; la unidad de caracterización decide si es método del broker o subproceso del CLI, y lo documenta en ADR si cambia el contrato.
- **S7 - Aceptación no es confirmación.** La UI distingue `accepted` de transición confirmada, con el contrato A46.
- **S8 - Sin bypass.** No hay acceso directo de la UI a SQLite para leer eventos; las mutaciones pasan por casos de uso.
- **S9 - Pruebas y límites.** Recursos temporales, proveedores falsos y lo no ejecutado declarado.

## 4. Contrato de entrada

Issue #63; contratos A46; casos de uso de tarea/run/checkpoint/revisión; cliente IPC de U06; ADR 0050. Sin proveedor real ni datos del usuario.

## 5. Contrato de salida

Un flujo mínimo demostrable (crear→autorizar→ejecutar→responder→revisar) con servicios de Studio, frontend compuesto y pruebas con recursos temporales; sin cambios de gobernanza y sin cerrar #63.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** workspace y base SQLite efímeros en `t.TempDir()`, proveedor falso, socket IPC temporal; ninguna llamada a proveedores reales. Se prueba: rol delegado rechazado en cada mutación, revisión obsoleta por versión, command id repetido y checkpoint ya no respondable.

## 7. Archivos afectados

- `studio/session_service.go` y nuevos servicios de Studio (task, run, review)
- `studio/frontend/src/{tasks,events,overview}` (adaptadores reales y composición)
- `pkg/ipc` (solo si la caracterización confirma que falta un método)
- `docs/decisions/` (si la decisión de revisión cambia el contrato)
- `pdd/tasks/studio-task-flow-u07.md`, `pdd/progress/studio-task-flow-u07.md`

## 8. Unidades propuestas

### WU1 - Caracterizar los casos de uso del flujo (S1) - entregada
- **Alcance:** mapa de task/run/checkpoint/review con citas, qué guarda tiene cada entrada y qué falta para Studio. Sin código de producción.
- **Salida:** `docs/architecture/studio-task-flow-u07.md`; decisión S6: la revisión va por un método aditivo del broker IPC, no por subproceso ni extracción in-process.
- **Evidencia:** `studio/` no puede importar `internal/`, así que el broker es el único camino que conserva la gobernanza sin duplicarla.

### WU2 - Lecturas A46 en Studio (S2, S9) - en curso
- **Alcance:** métodos de lectura del broker IPC que proyectan los DTO de A46 (`tasks/list`, `tasks/show`; después `runs/show` y `conversation/show`), con su adaptador en `pkg/ipc`. La restricción de módulos de WU1 descarta abrir stores desde `studio/`.
- **Pruebas:** broker real con base temporal; DTO con su `schema`; error tipado `task_not_found`; cliente falso en `pkg/ipc`.
- **Estimación:** 350-450 líneas (WU2a: lectura de Task; WU2b: Run y conversación).

### WU3 - Autorizar y ejecutar (S3, S4) - entregada
- **Alcance:** crear/aprobar tarea e iniciar el run por el caso de uso existente; guarda dentro del caso de uso.
- **Salida:** el broker sirve `runs/authorize` (aditivo al protocolo v1): compone la delegación del workspace, ejecuta el caso de uso existente (`delegate.Service.Execute`, que consume la revisión aprobada y llama a `AuthorizeRun`) y devuelve la proyección A46 `pandorx.studio.run/v1`. `pkg/ipc` añade `RunAuthorizationRequest` y `Session.AuthorizeRun`. El rol no viaja en el pedido: el broker lo deriva del estado del tablero con una tabla extensible (`plan`→`orchestrator`, `progress`→`implementer`, `review`→`reviewer`; `done` se rechaza con `human_approval_required` y una columna desconocida falla cerrada). La identidad del llamante sigue rechazándose con `unauthorized` dentro del caso de uso.
- **Pruebas:** rol delegado rechazado; tarea no aprobada no inicia; run idempotente; un caso por fase, `done` y columna no mapeada; agregar una entrada a la tabla no toca la lógica.
- **Estimación:** 350-450 líneas.

### WU4 - Revisión y cierre del flujo (S5, S6, S7) - entregada
- **Alcance:** decisión de revisión por el camino elegido en WU1; UI que distingue aceptación de confirmación.
- **Salida:** el broker sirve `jobs/review` sobre la suscripción viva del Job: deriva el lineage del Job, valida la revisión esperada (`stale_version`), ejecuta el mismo caso de uso del CLI (`decideReview` → `delegate.Service.Execute` con `ReviewDecision`) y responde `pandorx.studio.review_decision_result/v1` separando `accepted` de `transition.confirmed`. `pkg/ipc` añade `ReviewDecisionRequest`, `ReviewDecisionResult` y `Session.ReviewJob`; el adaptador de frontend en `studio/frontend/src/review/` solo deja leer `confirmed` al estrechar el tipo.
- **Pruebas:** versión obsoleta, comando repetido, aceptación sin transición.
- **Estimación:** 350-450 líneas.

### WU5 - Composición del frontend (S2, S7) - entregada
- **Alcance:** `App.tsx` compone los adaptadores reales con la selección de Job/tarea; mocks conservados para tests.
- **Salida:** `SessionService` expone por Wails las lecturas A46 (Task/Run/conversación), la autorización de run y la decisión de revisión sobre la sesión IPC; `App.tsx` compone esos adaptadores con la selección de Job/tarea y conserva los mocks cuando no hay binding Wails. El adaptador `studio/frontend/src/review/review-decision.ts` separa aceptación de confirmación: `confirmed` solo existe en la variante confirmada.
- **Pruebas:** build + typecheck del frontend (`npm run build`) y prueba Go del binding sobre un broker falso; la ventana Wails no se ejecuta en esta máquina (falta webkitgtk-6.0).
- **Estimación:** 300-400 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3 -> WU4 -> WU5 en Stacked PRs; WU4 y WU5 pueden ir en paralelo tras WU3 si no comparten archivos. Cada PR medido con `pdd pr-size` contra su base inmediata.

## 10. Riesgos

- **R1 - Duplicar un caso de uso existente.** WU1 lo mapea antes de escribir.
- **R2 - Decisión de revisión mal ubicada.** Es una decisión de arquitectura explícita (S6) con ADR si cambia el contrato.
- **R3 - Wails no ejecutable en algunas máquinas.** Se valida con build del frontend y pruebas Go; la ventana se declara.
- **R4 - Gobernanza bypasseada desde la UI.** Toda mutación llama al caso de uso con su guarda; prueba por rol delegado.
- **R5 - Crecimiento del PR.** Stacked por WU.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Ejecutar WU1 (caracterización) antes de comprometer las siguientes.
- **D2:** La decisión de revisión se resuelve en WU1 entre método del broker o subproceso del CLI.
- **D3:** No cerrar #63 ni issues relacionados automáticamente.

## 12. Estado final y verificación

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/studio-task-flow-u07.md` | pending |
| Lecturas A46 | Sí | `go test ./studio/...` (servicios) | pending |
| Gobernanza | Sí | `go test ./studio/... -run TestDelegatedRoles` | pending |
| Frontend | Sí | `cd studio/frontend && npm run build` | pending |
| Tamaño por PR | Sí | `pandorx pdd pr-size --base <base> --head HEAD` | pending |

## 13. Mapa criterio de aceptación de la issue -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| Crear, autorizar, ejecutar, responder y revisar sin bypass | Flujo de prueba con base temporal y proveedor falso | WU3, WU4 |
| Pruebas, resultados y limitaciones | Evidencia por WU; límite de Wails declarado | Todas |
| Preservar contratos y datos reales | Recursos temporales; suite existente | Todas |
