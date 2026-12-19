# Plan: [A45] Propiedad y lifecycle de sesiones: dueño, reanudación, cierre y reconciliación

Slug: sessions-lifecycle-a45
Status: proposed
Fecha: 2026-12-19
Epic: [#79](https://github.com/yan2005dris-afk/pandorx-harness/issues/79)
Base: `origin/develop` `ae911a3` · Worktree: `.pandorx/worktrees/a45-sessions-audit` (`feat/a45-sessions-audit`)
Auditoría: `docs/architecture/sessions-lifecycle-a45.md`
ADR: `docs/decisions/0048-provider-session-ownership.md`
Ticket: `pdd/tasks/sessions-lifecycle-a45.md`

## 1. Descripción y alcance

A45.1 queda entregada por la auditoría de este PR: separa los seis significados de "sesión", documenta que el handle del proveedor es un string opaco en cuatro lugares sin dueño ni cierre, y que la reanudación solo valida proveedor/modelo en el worker delegado. Esta unidad planifica el contrato de propiedad y lifecycle en WU1-WU4. A45.2 (PTY/ConPTY) queda condicionada a U08a y al supervisor de A31: no se prototipa ahora.

Alcance: documentar y decidir; mapear cada criterio de la épica a evidencia o WU; proponer unidades con alcance y tamaño; contrastar con A37, A41, A44, A36, A38, A28 y A31 para no duplicar. Fuera de alcance: implementar las WUs; PTY/attach/detach; un lease de reanudación (ADR 0011); retención del contenido o del store del proveedor; crear issues individuales; cerrar #79 ni issues relacionados.

Tamaño estimado: L (~1,550-1,950 líneas con pruebas para las WUs; esta entrega documental es S, ~560 líneas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU4), cada una ≤600 líneas contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `ae911a3`:

| Capacidad | Dónde existe hoy |
|---|---|
| Contrato de sesión en el puerto | `internal/orchestration/app/run_flow/port.go:234-245,286-291` |
| Elección reanudar/reenviar por capacidad | `internal/orchestration/app/run_flow/service.go:2454-2463` (A41 WU3) |
| Handle persistido en chat, step y revisión de plan | `internal/chat/domain/chat.go:175-178`; `internal/orchestration/domain/receipt.go:117`; `lineage.go:233-263` |
| Identidad de conversación | `internal/chat/domain/chat.go:51-64`; ADR 0041 |
| Estados terminales de lineage | `internal/shared/domain/state.go:54-66`; `internal/orchestration/domain/lineage.go:17-27` |
| Job, intento y worktree | `internal/project/domain/delegate_job.go:152-153,184-185`; `cmd/pandorx/worker_cmd.go:679-819` |
| Detección R8 de handles | `cmd/pandorx/pdd_chat.go:94-108` |
| Proceso por turno y ownership | `internal/orchestration/adapters/providers/cliexec/cliexec.go:101-199`; `docs/architecture/runtime-startup-ownership-a31.md` |
| Sesión IPC separada | `docs/architecture/job-subscription-local-ipc-v1.md:65-82` |

A45.1 no está implementada. A37 difirió el lifecycle del handle a A45.1 y ADR 0041 D5 lo repitió (`docs/architecture/chat-sessions-a37.md:372`; `docs/decisions/0041-chat-conversation-identity.md:87-90`). A41 entregó la elección de camino; A44 entregó referencias de artefactos, que no son handles de sesión. Se cita la frontera, no se implementa. Se requiere aprobación humana antes de implementar cualquier WU.

## 3. Specs numeradas

- **S1 - Identidad y dueño.** El handle es opaco y lleva proveedor, modelo, dueño y fecha; el string legado se lee como dueño desconocido y se adopta una vez.
- **S2 - Dueño único.** Dueño es la conversación de chat o la lineage; reanudar no cambia de dueño y un dueño ajeno es error tipado.
- **S3 - Apertura perezosa.** Solo el primer turno sin handle abre; el adaptador posee el id y el harness lo persiste en el dueño.
- **S4 - Reanudación verificada.** Dueño existente, estado reanudable, proveedor y modelo se comprueban antes de reanudar en toda ruta; sin fallback silencioso.
- **S5 - Cierre explícito.** Cerrar es idempotente, deja tombstone y nunca reanuda; borrar o limpiar la conversación cierra su sesión.
- **S6 - Huérfanas.** Reconciliación con dry-run por defecto detecta dueño terminal/ausente o handle sin mensajes; nunca reutiliza; `--apply` cierra.
- **S7 - Errores tipados.** Caducada, cerrada, ajena y no disponible; un error transitorio conserva el handle y no hay reintento en bucle.
- **S8 - Separación.** Sesión del proveedor, proceso de invocación, sesión IPC y terminal son conceptos distintos; attach/detach es A45.2.
- **S9 - Compatibilidad y gobernanza.** Payloads aditivos, sello intacto, sin segundo store de conversaciones, sin MCP nuevo y sin cierre automático de issues.
- **S10 - Reporte honesto.** El reporte nombra dueño, proveedor, modelo y estado; no imprime el handle completo (ADR 0013).

## 4. Contrato de entrada

Épica #79 leída completa; issue #64 (U08) leída; auditorías A37, A41, A44, A38, A36 y A31; ADR 0013, 0040, 0041, 0044, 0045, 0046 y 0047 como frontera. Base `origin/develop` `ae911a3` en el worktree `a45-sessions-audit`. Se inspeccionan código, tests y documentos existentes; no se requiere credencial, proveedor ni servicio externo. No se abren bases del usuario.

## 5. Contrato de salida

Este PR entrega la auditoría con citas archivo:línea, el ADR 0048, el ticket `pdd/tasks/sessions-lifecycle-a45.md` y este plan. Las WUs futuras entregan la identidad tipada con dueño, la política de reanudación con errores tipados, el cierre idempotente y la reconciliación de huérfanas. No se promete PTY/attach (A45.2), un lease de reanudación ni la limpieza del store del proveedor, y no se cierra la épica.

## 6. Seguridad y resiliencia

Esta unidad es documental y de solo lectura: no ejecuta proveedores, workers, terminales ni bases del usuario. Las WUs futuras tocan `orchestration/domain`, `run_flow`, `chat`, `project` y adaptadores SQLite/CLI.

- **Destructive Testing Plan:** solo lectura en esta unidad. Las WUs usarán proveedores falsos, bases SQLite efímeras en `t.TempDir()` y fixtures sin secretos; nunca la base, los Jobs, los worktrees, los stores de proveedores ni los procesos reales del usuario. Probar: un proveedor cambiado no recibe el handle; un error transitorio no borra la sesión; una sesión cerrada no se reanuda; cerrar dos veces es no-op; borrar la conversación cierra el handle; la reconciliación sin `--apply` no escribe; una huérfana cerrada no se reutiliza; un handle legado se adopta una sola vez; el sello de un step viejo no cambia. Cada recurso se limpia incluso al fallar.
- El handle es un identificador opaco, no una credencial: no autoriza nada (ADR 0032/0040) y no se imprime completo.
- Sin secretos nuevos: se guardan ids, proveedor, modelo, dueño y fechas, nunca prompts ni salidas.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/sessions-lifecycle-a45.md`
- `docs/decisions/0048-provider-session-ownership.md`
- `pdd/tasks/sessions-lifecycle-a45.md`
- `pdd/progress/sessions-lifecycle-a45.md`

WUs futuras: `internal/orchestration/domain/` (`lineage.go`, `receipt.go` y un tipo de sesión), `internal/orchestration/app/run_flow/` (`port.go`, `service.go`, `run_delegated.go`, `step_record.go`, `review_lineage.go`, `review_lenses.go`, `initial_design.go`), `internal/orchestration/adapters/tui/` (`chat.go`, `chat_conversation.go`, `chat_update.go`), `internal/chat/` (`domain`, `adapters/sqlite`, `app/manage_session`), `internal/project/domain/` y adaptadores SQLite, `cmd/pandorx/` (`setup_chat.go`, `pdd_chat.go`, `worker_cmd.go`, un comando de reconciliación) y pruebas/fixtures.

## 8. Unidades propuestas

### WU1 - Identidad tipada y dueño de la sesión (A45.1)
- **Base:** `develop`. **Alcance:** S1, S2, S9.
- **Diseño:** `ProviderSession` en el dominio de orquestación con `ID` opaco, `Provider`, `Model`, `OwnerKind` (chat/lineage), `OwnerID` y `OpenedAt`. `ChatSession`, `StepRecord` y `PlanRevision` lo ganan como campo opcional y conservan el string legado, que se lee como dueño desconocido. La adopción ocurre una vez, tras un turno exitoso, y no reescribe payloads históricos. No cambia el sello (`receipt.go:171-210` no incluye el handle).
- **Pruebas:** roundtrip JSON de v3/v4 y filas legacy; handle legado con dueño desconocido; adopción única y no adopción tras fallo; el sello de un step previo conserva su identidad; dos dueños no comparten valor.
- **Archivos y estimación:** `orchestration/domain/{lineage.go,receipt.go}` + tipo, `chat/domain/chat.go`, `run_flow/{step_record.go,initial_design.go}`, adaptadores SQLite, pruebas; 350-450 líneas.

### WU2 - Reanudación verificada y errores tipados (A45.1)
- **Base:** WU1. **Alcance:** S3, S4, S7, S8, S10.
- **Diseño:** `ResolveProviderSession(owner, ref, stored, ownerResumable)` puro que devuelve el handle a enviar o `ErrSessionExpired`, `ErrSessionClosed`, `ErrSessionForeign` o `ErrSessionUnavailable`. Se aplica en orquestador, planner, revisión de plan, lentes, implementer/corrección, worker delegado y chat; el dueño y el par proveedor/modelo se comprueban en todas. `SessionResumed` queda informativo y no decide propiedad. En el chat, solo caducada/cerrada retiran el handle; un transitorio lo conserva. Si una ruta decide abrir sesión nueva, lo declara; no lo hace en silencio.
- **Pruebas:** tabla por ruta; proveedor cambiado no recibe el id; modelo cambiado no recibe el id; dueño ajeno tipado; cerrada y caducada no se reanudan; transitorio conserva; una sesión sin continuidad recibe historial, no id.
- **Archivos y estimación:** `run_flow/{service.go,run_delegated.go,review_lineage.go,review_lenses.go,port.go}`, `orchestration/adapters/tui/{chat_conversation.go,chat_update.go}`, `chat/app/manage_session`, pruebas; 450-550 líneas.

### WU3 - Cierre explícito e idempotente (A45.1)
- **Base:** WU2. **Alcance:** S5, S9, S10.
- **Diseño:** puerto opcional `SessionCloser` del proveedor y servicio `CloseProviderSession` del harness. El dueño mutable (chat) borra el handle activo y registra cierre; la lineage añade una lista acotada de sesiones retiradas con fecha y causa, aditiva y fuera del sello. `ClearSession` y `DeleteSession` cierran antes de limpiar/borrar. Doble cierre es no-op y un handle desconocido no es error. El reporte distingue cierre del harness de cierre del proveedor.
- **Pruebas:** doble cierre; cierre de desconocido; clear/delete cierran; tras el cierre no se reanuda; tombstone legible; no se mutan steps sellados.
- **Archivos y estimación:** `orchestration/domain/lineage.go`, `run_flow/port.go`, `chat/{domain,adapters/sqlite,app/manage_session}`, `cmd/pandorx/setup_chat.go`, pruebas; 350-450 líneas.

### WU4 - Reconciliación de huérfanas (A45.1)
- **Base:** WU3. **Alcance:** S6, S10.
- **Diseño:** `pandorx session reconcile [--workspace] [--json] [--apply]`, dry-run por defecto. Detecta handles de chat sin mensajes o de conversación ausente, y handles de lineage terminal o cuyo Job está terminal/ausente. Con `--apply` cierra por WU3 y reporta dueño, proveedor, modelo y estado sin imprimir el handle completo. Comparte la detección con R8 sin cambiar su solo-lectura. Nunca reutiliza lo reportado.
- **Pruebas:** dry-run no escribe; `--apply` cierra; terminal no se reutiliza; doble reconciliación idempotente; Job podado; conversación borrada; reporte sin handle completo.
- **Archivos y estimación:** `cmd/pandorx/` (comando), `run_flow`, `chat/adapters/sqlite`, `project/adapters/sqlite`, pruebas; 400-500 líneas.

### A45.2 - Prototipo PTY/ConPTY - condicionada
- **No es WU de esta cadena.** Depende de A45.1, de un supervisor de procesos (ADR 0031) y de U08a con destino de Studio decidido. El contrato de A45.1 deja la separación lista; no se prototipa un PTY sin consumidor.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3 -> WU4, en Stacked PRs. WU3 y WU4 pueden ir en paralelo después de WU2 si no comparten archivos. Cada WU se mide contra su base inmediata con `pdd pr-size` y no supera 600 líneas. Total estimado: 1,550-1,950 líneas con pruebas. Esta entrega documental es un solo commit, sin push, PR ni cierre.

## 10. Riesgos

- **R1 - Reescribir historia sellada.** El cierre es tombstone aditivo; los steps no se mutan y el sello no cubre el handle.
- **R2 - Descartar una sesión válida.** Tipar el error: transitorio conserva, caducada/cerrada retira.
- **R3 - Reanudar tras cambio de proveedor/modelo.** Validación común en todas las rutas.
- **R4 - Reconciliación destructiva.** Dry-run por defecto, criterio de dueño terminal/ausente y nada reportado se reutiliza.
- **R5 - Falsa sensación de cierre.** Sin borrado del proveedor, el reporte declara cierre solo del harness.
- **R6 - Número de ADR ocupado.** 0048 está libre; si otra rama lo toma, se renumera.
- **R7 - Deriva a PTY.** A45.2 queda condicionada.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0048 como contrato de propiedad, reanudación, cierre y reconciliación de sesiones.
- **D2:** Aceptar A45.1 como entregada por la auditoría y descomponerla en WU1-WU4.
- **D3:** Mantener A45.2 condicionada a U08a y al supervisor de A31, sin prototipo ahora.
- **D4:** Implementar primero identidad/dueño (WU1) y reanudación (WU2); cierre y reconciliación después.
- **D5:** No cerrar #79 ni issues relacionados automáticamente.

## 12. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/sessions-lifecycle-a45.md` | passed |
| Whitespace y alcance del worktree | Sí | `git diff --cached --check`; `git status --short --branch` | 4 archivos previstos |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed |

## 13. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A45.1: contratos de attach/detach/close, propiedad y recuperación definidos | §1-§3 de la auditoría; ADR 0048 D1-D8; S1-S8 | WU1-WU4 (attach/detach en A45.2) |
| A45.2: crear, attach y detach sin cancelar job; buffers y reinicios | No hay PTY ni consumidor; condicionada | A45.2 |
| Épica: decisiones aplicables y alternativas con ADR | ADR 0048; §4 de la auditoría | Documental |
| Épica: unidades resueltas o descartadas justificadamente | §3 de la auditoría; §8 de este plan | Documental |
| Épica: compatibilidad y gobernanza, sin cierre automático | S9; D5; §6 de este plan | Documental |
| Dueño único, handle opaco, reanudar no transfiere | `TestProviderSessionKeepsOneOwner`, `TestResumeDoesNotTransferOwnership` | WU1, WU2 |
| Cierre explícito e idempotente; no sobrevive al borrado | `TestCloseIsIdempotent`, `TestDeleteConversationClosesSessionBeforeDeleting` | WU3 |
| Huérfana detectada y cerrada, nunca reutilizada | `TestReconcileDryRunWritesNothing`, `TestReconciledSessionIsNeverReused` | WU4 |
| Errores tipados: caducada, cerrada, ajena | `TestSessionErrorsAreTyped`, `TestTransientErrorKeepsTheSession` | WU2 |
