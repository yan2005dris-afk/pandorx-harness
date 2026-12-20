# Caracterización U07: flujo de tarea, ejecución y revisión (WU1)

Issue: [#63](https://github.com/yan2005dris-afk/pandorx-harness/issues/63)
Plan: `pdd/progress/studio-task-flow-u07.md`
Base: `origin/develop` `a0bebf8`
Contratos: [`studio-contracts-a46.md`](studio-contracts-a46.md); ADR 0050

## 1. Método

Solo lectura: se localizan los casos de uso existentes de tarea, run, checkpoint y revisión, su guarda de autorización y qué superficie tienen para Studio. Se cita archivo:línea. No se ejecutaron proveedores ni se abrieron bases del usuario.

## 2. Mapa de casos de uso

| Paso del flujo | Caso de uso real | Guarda | Superficie para Studio |
|---|---|---|---|
| Crear/leer tarea | Tablero SQLite con CAS por revisión: `internal/pdd/app/board/board.go:49-83,86+` | Autorización del CLI (A40) | Importable solo desde el módulo principal; `studio/` no puede importar `internal/` |
| Aprobar propuesta | Ledger de refinamiento: `internal/pdd/app/refinement/ledger.go:40`; `internal/pdd/domain/approval.go:74-78,134-140` | `RequireParentOrchestrator` en el comando (A40) | Igual |
| Autorizar y crear run | `internal/orchestration/app/delegate/authorize.go:64-90` (`AuthorizeRun`) | `ErrRunDelegatedRole` dentro del caso de uso (A17/A40); exige tarea congelada con slug y plan hash | Igual; `ExecutionRunIDForJob` une Job y run (`authorize.go:238`) |
| Responder checkpoint | `internal/project/app/delegate_jobs/answer.go:60` (`AnswerCheckpoint`) | Valida respondible, comando y rol; el broker la invoca: `cmd/pandorx/job_stdio.go:277-321` | Sí: por IPC (U06, `pkg/ipc` `Session.Answer`/`AnswerSelections`) |
| Decidir revisión | `internal/orchestration/app/delegate/service.go:169-176,483,736,786` (`Execute` con `ReviewDecision`/`TargetID`) | `RequireParentOrchestrator` en `cmd/pandorx/review_approval_cmd.go:74-132` más la gobernanza del servicio | No desde `studio/` sin más extracción |

## 3. Restricción decisiva

`studio/` es un módulo Go separado y **no puede importar `internal/`**: el único código del harness que Studio reutiliza hoy es `pkg/ipc` (ADR 0050, U06). Invocar `AuthorizeRun`, el ledger o `delegate.Service` desde el backend de Studio exigiría mover esos casos de uso y su composición a paquetes públicos, un refactor grande con riesgo de duplicar gobernanza.

## 4. Decisión del camino de revisión (S6)

Se decide **extender el broker IPC** con un método de revisión (`jobs/review`), en lugar de subproceso del CLI o extracción in-process:

- El broker ya posee la base y ya aplica mutaciones gobernadas (la respuesta a checkpoint, §2): es el mismo patrón y no crea una segunda vía.
- La lógica de decisión (`delegate.Service.Execute` con `ReviewDecision`) y su guarda viven detrás del broker, en el módulo principal; Studio no gana lógica propia.
- Un subproceso acoplaría el escritorio a que el binario CLI esté instalado y a parsear su salida.
- La extracción in-process se pospone hasta que Studio necesite más que mutaciones puntuales (U07 no lo exige).

El método es aditivo al protocolo v1 (como `jobs/answer`); su contrato se documenta en `job-subscription-local-ipc-v1.md` en la unidad que lo implemente.

## 5. Alcance derivado

- WU2 (lecturas A46): Task/Run/conversación pueden leerse con los DTO de A46 desde el módulo principal y exponerse al frontend por servicios Wails; no requieren `internal/` en Studio.
- WU3 (autorizar y ejecutar): si necesita `AuthorizeRun` in-process, se decide con el mismo criterio: método del broker antes que mover gobernanza.
- WU4 (revisión): implementa `jobs/review` en el broker con pruebas de rol delegado, versión obsoleta y command id.

## 6. Límites declarados

- No se ejecutó el flujo completo contra un proveedor real.
- La ventana Wails requiere webkitgtk-6.0; se validó con build del frontend y pruebas Go.
- Las lecturas A46 aún no tienen servicio en Studio: WU2.
