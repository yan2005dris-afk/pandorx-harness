# Propiedad y lifecycle de sesiones (A45.1)

- **Estado:** Propuesta de auditoría (sin código de producción; el contrato se propone en [ADR 0048](../decisions/0048-provider-session-ownership.md))
- **Fecha:** 2026-12-19
- **Base observada:** `origin/develop` en `ae911a3` (worktree `.pandorx/worktrees/a45-sessions-audit`, rama `feat/a45-sessions-audit`)
- **Épica:** [#79 - A45 Propiedad y lifecycle de sesiones](https://github.com/yan2005dris-afk/pandorx-harness/issues/79)
- **Entradas:** auditorías [A37](chat-sessions-a37.md), [A41](provider-capabilities-a41.md), [A44](artifacts-references-a44.md), [A38](human-checkpoints-a38.md), [A36](execution-run-a36.md), [A31](runtime-startup-ownership-a31.md); ADR 0013, 0040, 0041, 0044, 0045, 0046
- **Plan y evidencia:** [`pdd/progress/sessions-lifecycle-a45.md`](../../pdd/progress/sessions-lifecycle-a45.md)

A45 pide separar la sesión del proveedor, el IPC y la terminal, y definir propiedad y
recuperación. Esta auditoría contrasta el código real: un handle de proveedor es un
string opaco guardado en cuatro lugares, sin dueño, sin cierre y sin reconciliación;
el proceso del proveedor vive un turno; el IPC tiene su propia "sesión" de conexión y
la terminal es solo la TUI. A45.1 se confirma y se descompone en WU1-WU4 (contrato,
reanudación, cierre y reconciliación). A45.2 (PTY/ConPTY) queda condicionada: no hay
consumidor hasta que Studio decida destino y exista supervisor de procesos.

## 1. Lo que ya existe

### 1.1 Seis cosas distintas que se llaman "sesión"

| Término | Qué es | Quién la posee | Dónde persiste |
|---|---|---|---|
| Conversación de chat | hilo durable por `(workspace, alcance)` | chat/TUI | `chat_sessions`, `chat_messages` (ADR 0041) |
| Sesión del proveedor | handle opaco sobre el store del proveedor | el proveedor la crea; el harness la guarda | payload de chat, step, revisión de plan, recibo |
| Proceso de invocación | un CLI por turno, stdin string | `cliexec` y el contexto del llamador | nada |
| Sesión de conexión IPC | una conexión al broker de jobs | broker, por proceso | nada (máx. 8 conexiones) |
| Sesión de terminal | la TUI actual; un PTY futuro | TUI / A45.2 | nada |
| Lineage / Job / intento / worktree | ejecución y trabajo durable | `run_flow` / `project` / worker | SQLite del workspace y `.pandorx/worktrees` |

La colisión de vocabulario es real: el broker documenta "session" para una conexión
(`docs/architecture/job-subscription-local-ipc-v1.md:65-82`), el chat llama sesión a
su conversación (`internal/chat/domain/chat.go:163-181`) y el puerto del proveedor
llama sesión a un id del proveedor (`internal/orchestration/app/run_flow/port.go:234-241`).
A45.1 debe fijar los términos, no fusionarlos.

### 1.2 El handle del proveedor

- **Contrato:** `ProviderRequest.SessionID`/`History` y
  `ProviderResponse.SessionID`/`SessionResumed`
  (`internal/orchestration/app/run_flow/port.go:234-245,286-291`). El comentario ya
  dice que el id es vacío en el primer turno y que el proveedor abre la sesión.
- **Creación:** la decide cada adaptador, no el harness. Claude genera un UUID y pasa
  `--session-id` al abrir o `--resume` al seguir
  (`internal/orchestration/adapters/providers/claude/claude.go:112-127`); Antigravity
  pasa `--conversation` y prefiere el id que responde el CLI
  (`.../antigravity/antigravity.go:156-173`); Junie, OpenCode, MiniMax Code y Devin
  leen el id de su stream (`junie/stream.go:62-69`; `junie/junie.go:293,357`;
  `opencode/opencode.go:301,399`; `mcode/mcode.go:150`; `devin/session.go:23-26`;
  `devin/devin.go:167`). Gemini, MiniMax API y Ollama no tienen sesión de servidor
  (`docs/architecture/provider-capabilities-a41.md:62-63`).
- **Persistencia (cuatro copias, ningún dueño explícito):**
  `ChatSession.ProviderSessionID` (`internal/chat/domain/chat.go:175-178`),
  `StepRecord.ProviderSessionID` (`internal/orchestration/domain/receipt.go:117`),
  `PlanRevision.ProviderSessionID` (`internal/orchestration/domain/lineage.go:233-263`)
  y el espejo en memoria de la TUI (`internal/orchestration/adapters/tui/chat.go:95-98`).
  ADR 0013 ya pedía que el harness poseyera abrir, persistir, reutilizar y degradar
  (`docs/decisions/0013-orchestrator-persistent-session.md:43-58`); no se persistió el
  dueño.

### 1.3 Quién reanuda y con qué validación

`ChooseSessionPath` decide reanudar o reenviar historial según la capacidad declarada
`SessionContinuity` (`internal/orchestration/app/run_flow/service.go:2454-2463`, A41
WU3). Cada ruta busca el handle en un lugar distinto:

| Ruta | Fuente del handle | Valida proveedor/modelo/dueño |
|---|---|---|
| Chat conversacional | `ChatSession.ProviderSessionID` leído al vuelo (`tui/chat_conversation.go:142-147`) | **No** |
| Orquestador del flujo | último step de orquestador (`service.go:1401,2527-2537`) | **No** |
| Planner y revisión de plan | última revisión de plan (`service.go:1478-1482`; revisión `:1729`) | **No** |
| Revisión por lentes | último step de lente (`review_lineage.go:202`; `review_lenses.go:109`) | **No** |
| Implementer / corrección | último step de trabajo (`service.go:1978,2170`) | **No** |
| Worker delegado | último step del worker (`run_delegated.go:255-272,1041-1057`) | **Sí**: proveedor y modelo deben coincidir |

Un cambio de modelo del rol entre turnos hace que el handle de un proveedor se envíe a
otro adaptador en todas las rutas menos la delegada. A37 ya lo anotó como G7
(`docs/architecture/chat-sessions-a37.md:355-357`) y lo difirió a A45.1.

### 1.4 Quién cierra y quién recupera

- **Nadie cierra.** El puerto del proveedor no tiene operación de cierre
  (`port.go:207-292`) y ningún código llama a borrar o cerrar una sesión del
  proveedor. El único "cierre" es descartar el handle del chat cuando **cualquier**
  error ocurre en un turno (`tui/chat_conversation.go:161-173`), más resets en memoria
  (`tui/chat_update.go:175,211,246,299`). Un error transitorio de red descarta una
  sesión válida, y el siguiente turno la pierde.
- **Limpiar o borrar no cierra.** `ClearSession` borra mensajes y conserva el handle
  (`internal/chat/adapters/sqlite/chat_repository_sqlite.go:216-249`);
  `DeleteSession` borra la fila sin avisar al proveedor (`:337-351`). Ambos servicios
  existen pero no se componen en producción
  (`internal/chat/app/manage_session/service.go:64-77`).
- **Recuperación:** al reabrir el chat se relee la conversación y el handle se lee en
  el siguiente turno (`tui/chat_conversation.go:236-298`); en flujos se reescanea el
  último step (`service.go:2527-2537`) o la última revisión de plan (`:1478-1482`).
  `pandorx pdd doctor` R8 detecta un handle sin mensajes y una tarea que apunta a una
  conversación inexistente, en solo lectura (`cmd/pandorx/pdd_chat.go:94-108`).

### 1.5 Proceso, terminal e IPC

Cada turno del proveedor es un proceso de vida corta: `cliexec.Run` lanza el CLI con
stdin string, captura stdout/stderr y espera (`internal/orchestration/adapters/providers/cliexec/cliexec.go:101-199`).
No hay PTY, attach, detach ni terminal interactiva en el árbol; la única terminal es
la TUI de Bubble Tea. El IPC de jobs es un broker aparte
(`docs/architecture/job-subscription-local-ipc-v1.md:65-82`) y no participa del
handle del proveedor.

### 1.6 Relación con jobs, intentos y worktrees

- El Job guarda `lineage_id` (`internal/project/domain/delegate_job.go:152-153`) y el
  intento guarda proveedor, modelo, lineage y step
  (`delegate_job.go:184-185`; `internal/shared/platform/sqlite/schema_workspace.go:195-216`),
  pero **ninguno guarda el handle de sesión**.
- Cada ejecución del worker posee un worktree aislado, desechable o de ticket
  (`cmd/pandorx/worker_cmd.go:679-781`; A31 §"Process and ownership map").
- Un **reintento** vuelve a encolar el mismo Job como intento nuevo
  (`internal/project/app/delegate_jobs/service.go:208-223`) y ejecuta una **lineage
  nueva** (`cmd/pandorx/worker_cmd.go:797-819`; `initial_design.go:30-34`), salvo la
  reanudación por respuesta humana, que reabre la lineage pausada
  (`worker_cmd.go:685-706`). La sesión del intento fallido queda huérfana: nadie la
  reanuda y nadie la cierra.
- `job prune` borra Jobs, intentos y eventos, no lineages
  (`cmd/pandorx/job_prune.go:14-62`; `docs/architecture/artifacts-references-a44.md:60`),
  así que los handles sobreviven a la poda de su Job.
- `ExecutionRun` referencia Job, intento, lineage y step
  (`internal/project/domain/execution_run.go:80-101`), no la sesión.

## 2. Brechas

| ID | Brecha | Evidencia | Impacto | Dueño |
|---|---|---|---|---|
| G1 | El handle no lleva proveedor, modelo ni dueño | `chat.go:175-178`; `lineage.go:238`; `receipt.go:117` | Se reanuda una sesión ajena o de otro proveedor | A45.1 (WU1/WU2) |
| G2 | No hay cierre, caducidad ni tombstone | `port.go:207-292`; sin llamada a cerrar en adaptadores | Sesiones y datos del proveedor viven para siempre | A45.1 (WU3) |
| G3 | Huérfanas sin reconciliación | reintento crea lineage nueva (`worker_cmd.go:797-819`); `ClearSession` conserva el handle (`chat_repository_sqlite.go:216-249`); R8 solo detecta un caso y no repara (`pdd_chat.go:94-108`) | Handles resumibles que ya no representan trabajo vivo | A45.1 (WU4) |
| G4 | `SessionResumed` no es prueba | Antigravity y Junie lo derivan de la petición (`antigravity.go:172`; `junie/stream.go:68`); el mock también (`providers/mock/mock.go:122-124`) | La propiedad no puede depender de ese flag | A45.1 (WU2) |
| G5 | Errores de sesión sin tipo | `chat_conversation.go:161-173` descarta con cualquier error | Un fallo transitorio pierde la sesión; no se distingue caducada/cerrada/ajena | A45.1 (WU2) |
| G6 | Reanudación concurrente sin lease | No hay lock de lineage ni de chat; ADR 0011 sigue *Proposed* | Dos dueños pueden reanudar el mismo handle | ADR 0011, frontera |
| G7 | El handle completo se imprime | `pdd_chat.go:106-107` frente a ADR 0013:118-119 | Expone un identificador que ADR 0013 pidió no imprimir | A45.1 (WU4) |
| G8 | Sin retención del store del proveedor | Nada poda `~/.claude`, `~/.codex` ni equivalentes | Privacidad y disco fuera del alcance del harness | A37 (unidad de privacidad) |
| G9 | No hay PTY/attach/detach | `cliexec.go:101-199`; ausencia de `pty` en `go.mod` | No se puede abrir terminal controlada sobre un job | A45.2, condicionada |
| G10 | El chat reutiliza el handle tras cambiar el modelo del orquestador | `chat_conversation.go:142-147` sin proveedor/modelo | Turno enviado al adaptador equivocado | A45.1 (WU2) |
| G11 | Poda de Job deja viva la sesión | `job_prune.go:14-62`; sin FK de lineage al Job | Huérfana invisible tras la poda | A45.1 (WU4) |
| G12 | El sello del step no cubre el handle | `receipt.go:171-210` no incluye `ProviderSessionID` | El cierre o la limpieza no rompen identidad, pero tampoco se detectan | A45.1 (WU1/WU3) |

## 3. Disposición de las unidades candidatas

**A45.1 - Confirmada y acotada.** Es el contrato de propiedad y lifecycle del
handle, no la terminal. Se descompone en WU1 (identidad y dueño aditivos), WU2
(política de reanudación y errores tipados), WU3 (cierre explícito e idempotente) y
WU4 (reconciliación de huérfanas). El lifecycle del handle que A37 difirió
(`docs/architecture/chat-sessions-a37.md:372`) y que ADR 0041 D5 volvió a diferir
(`docs/decisions/0041-chat-conversation-identity.md:87-90`) queda cubierto aquí.

**A45.2 - Condicionada, fuera de esta cadena.** El prototipo PTY/ConPTY no tiene
consumidor en el harness: cada turno es un proceso de un solo uso
(`cliexec.go:101-199`), no hay superficie de attach y el supervisor de procesos de
A31 es un contrato propuesto, no implementado
(`docs/architecture/runtime-supervisor-drain-contract-a31.md:1-20`). U08a (#64) pide
terminales para Studio, pero el destino tecnológico de Studio (#61) no está decidido.
Se confirma como trabajo futuro de la épica, después de A45.1 y del supervisor, no
como prototipo ahora: un PTY sin consumidor sería código muerto.

**Descartado como unidad propia:**

- Un segundo store de conversaciones: ADR 0041 D5 ya lo rechazó y el dueño guarda el
  handle.
- TTL automático como mecanismo principal: el proveedor no publica caducidad; se
  detecta caducada cuando la reanudación falla y se reconcilia por estado del dueño.
- Attach/detach de terminal real dentro de A45.1: es A45.2.
- Un lease de reanudación: es concurrencia de agentes (ADR 0011), no propiedad.
- Cerrar #79 o issues relacionados automáticamente.

## 4. Contraste con otras épicas

- **A37 / ADR 0041:** A37 entregó identidad y orden de conversación; dejó el handle
  sin dueño (G7). A45 no re-decide identidad de chat: añade propiedad al handle.
- **A41 / ADR 0044:** A41 declara `SessionContinuity` y A41 WU3 hizo que la capacidad
  eligiera reanudar o reenviar (`service.go:2454-2463`). A45 consume esa decisión; no
  re-declara capacidades ni corrige adaptadores.
- **A44 / ADR 0047:** las referencias de artefactos son otra cosa: un handle de sesión
  no es contenido recuperable por hash ni lo poda `artifact prune` (vive en el store
  del proveedor). U08a separa terminales y lifecycle de artefactos.
- **A36 / ADR 0040:** `ExecutionRun` referencia lineage y step, no sesión; el dueño de
  la sesión se expresa sobre lineage/conversación, sin duplicar el run.
- **A38 / ADR 0042:** el checkpoint humano reanuda una sesión existente; A45 define
  quién es el dueño de esa reanudación y qué error es reanudar otra.
- **A31:** posee procesos por invocación; A45 no crea un supervisor ni un daemon.
- **A28:** el IPC es transporte de eventos; su "sesión" es una conexión, no el handle
  del proveedor.
- **ADR 0013:** el harness posee el lifecycle del lado del harness; el proveedor posee
  el id. A45 cierra esa asignación.

## 5. Riesgos

- **R1 - Reescribir historia sellada.** El cierre debe ser un tombstone aditivo; los
  steps sellados no se mutan (el handle no está en el sello, `receipt.go:171-210`).
- **R2 - Descartar una sesión válida por un error transitorio.** Tipar el error antes
  de decidir, y conservar el handle salvo caducidad o cierre probados.
- **R3 - Reanudar tras un cambio de proveedor/modelo.** Validar el dueño en todas las
  rutas, no solo en el worker delegado.
- **R4 - Reconciliación destructiva.** Dry-run por defecto, criterio de dueño
  terminal/ausente y nunca reutilizar lo reportado.
- **R5 - Falsa sensación de cierre.** Si el proveedor no expone borrado, el cierre es
  del harness y el reporte lo dice; no se promete limpiar su store.
- **R6 - Número de ADR ocupado.** 0048 está libre; si otra rama lo toma, se renumera.
- **R7 - Deriva a PTY.** A45.2 no entra en esta cadena.

## 6. Límites

Auditoría de código y documentos en la base citada, solo lectura. No se invocó ningún
proveedor, no se abrió una sesión real ni se ejecutaron procesos de terminal. Los
tests se citan como aserciones del repositorio, no como ejecución de esta unidad. El
Plan Maestro no está en el worktree: A45.2 se contrasta por su issue y por U08a, no
por una spec completa.

## Fuentes

- `internal/orchestration/app/run_flow/{port.go,service.go,run_delegated.go,step_record.go,review_lineage.go,review_lenses.go,context_package.go}`; `internal/orchestration/domain/{lineage.go,receipt.go}`; `internal/orchestration/adapters/providers/*`; `internal/orchestration/adapters/providers/cliexec/cliexec.go`; `internal/orchestration/adapters/tui/{chat.go,chat_conversation.go,chat_update.go}`; `internal/orchestration/adapters/delegation/task_status.go`
- `internal/chat/{domain/chat.go,adapters/sqlite/chat_repository_sqlite.go,app/manage_session}`; `internal/project/domain/{delegate_job.go,execution_run.go}`; `internal/shared/platform/sqlite/schema_workspace.go`; `cmd/pandorx/{setup_chat.go,pdd_chat.go,worker_cmd.go,job_prune.go}`
- ADR 0013, 0040, 0041, 0044, 0045, 0046; `docs/architecture/{chat-sessions-a37.md,provider-capabilities-a41.md,artifacts-references-a44.md,human-checkpoints-a38.md,execution-run-a36.md,runtime-startup-ownership-a31.md,job-subscription-local-ipc-v1.md}`
