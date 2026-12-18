# Plan: [A37] Conversaciones y sesiones de chat: identidad por tarea y registro de mensajes

Slug: chat-sessions-a37
Status: progress
Fecha: 2026-12-18
Epic: [#71](https://github.com/yan2005dris-afk/pandorx-harness/issues/71)
Base: `origin/develop` `3a6ab1d` · Worktree: `.pandorx/worktrees/a37-chat-sessions-audit` (`feat/a37-chat-sessions-audit`)
Auditoría: `docs/architecture/chat-sessions-a37.md`
ADR: `docs/decisions/0041-chat-conversation-identity.md`

## 1. Descripción y alcance

Completar A37.2 sin duplicar lo que A37.1/A37.2 (#170) y A33-A36 ya entregaron:
identidad estable de la conversación por tarea, identidad de trabajo de cada
mensaje en los puertos existentes, orden monótono por sesión y verificación de la
migración y compatibilidad de las sesiones existentes. El ADR 0041 fija el
contrato.

Alcance: identidad de conversación `(workspace, tarea)` con hilo legacy intacto;
registro de `task_id`/`lineage_id` y persistencia de turnos formales; secuencia
monótona con migración aditiva; verificación de compatibilidad y documentación.

Fuera de alcance: implementar las WUs, la propiedad/lifecycle de la sesión del
proveedor (A45.1), los DTO de Studio (A46.1), las mutaciones de checkpoint
(A46.2/A38), la retención del contenido y el cierre de la épica #71.

Tamaño estimado: L (~1,900-2,300 líneas con pruebas para las WUs; este PR documental es S).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU4), cada una ≤600 líneas
contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `3a6ab1d`:

| Capacidad | Dónde existe hoy |
|---|---|
| Dominio, puertos y repositorio de chat | `internal/chat/domain/chat.go:16-149`; `internal/chat/app/{send_message,manage_session}/`; `internal/chat/adapters/sqlite/chat_repository_sqlite.go:19-374` |
| Persistencia de chat en workspace SQLite | `internal/shared/platform/sqlite/schema_workspace.go:283-297`; v19 en `engine.go:24` |
| Superficie de chat y composición | `cmd/pandorx/setup_cmd.go:205-220`; `cmd/pandorx/setup_chat.go:129-249`; `internal/orchestration/adapters/tui/model.go:339-355` |
| Identidad de tarea y revisión | A33/A34: `internal/pdd/domain/revision.go`; `internal/pdd/adapters/sqlite/board_store_sqlite.go`; ADR 0033 |
| Aprobaciones y vínculo a conversación | A35: `internal/orchestration/domain/lineage.go:46-49`; `internal/pdd/app/refinement/projection.go:139-140`; ADR 0039 |
| Run autorizado | A36: `internal/project/domain/execution_run.go:82-101`; `schema_workspace.go:401-430`; ADR 0040 |
| Sesión persistente del orquestador | ADR 0013; `internal/orchestration/app/run_flow/port.go:193-200,236-238` |

A37.1 está auditada y A37.2 tiene una primera entrega en #170. A01 (#27) está
cerrada. A38 (#72), A45 (#79) y A46 (#80) se citan por issue para no duplicar su
alcance.

## 3. Specs numeradas

- **S1 - Identidad de conversación.** Clave estable `(workspace, scope)` con
  `scope` vacío o `task:<task_id>`; el id actual del workspace no cambia.
- **S2 - Sesión activa.** Sesión de tarea perezosa; el flujo formal recibe la
  sesión del chat activo, no una derivada del workspace.
- **S3 - Identidad de mensaje.** `task_id`/`lineage_id` opcionales, opacos y
  persistidos tal cual; el store no inventa identidad y no se añade `run_id`.
- **S4 - Turnos formales.** Plan, decisión y resultado se persisten por el puerto
  existente; los conversacionales se etiquetan cuando conocen su tarea.
- **S5 - Orden monótono.** Secuencia estrictamente creciente por sesión asignada
  por el store en la misma transacción; re-guardar no reordena; el límite
  conserva su semántica.
- **S6 - Migración y compatibilidad.** Migración aditiva v19 -> v20 idempotente,
  backfill del orden actual, lectura v1/v2/v3 y verificación sobre base previa.
- **S7 - Proveedor desacoplado.** El handle sigue siendo un string opaco por
  conversación; provider/modelo no entran en la clave (A45.1).
- **S8 - Un solo store.** Se extienden el dominio y el repositorio existentes;
  no se crea otra base, tabla de mensajes ni servicio de conversaciones.
- **S9 - Gobernanza.** Ningún código cierra issues y no se añade MCP.
- **S10 - Entrega documental.** Auditoría, ADR, ticket y plan validados; sin
  código de producción, push, PR ni cierre de issues.

## 4. Contrato de entrada

Épica #71 y sus unidades A37.1/A37.2; auditoría A37.1 y primera A37.2 (#170);
A33-A36 integradas; A01 #27 cerrada. Base `origin/develop` `3a6ab1d`, worktree
sobre `feat/a37-chat-sessions-audit`. Contratos vigentes: ADR 0013 (sesión del
orquestador), 0033 (revisión de tarea), 0039 (aprobaciones), 0040 (run
autorizado) y 0041 (este contrato). Se requiere aprobación humana del plan PDD
antes de implementar.

## 5. Contrato de salida

Este PR entrega la re-auditoría, el ADR 0041, el ticket y este plan. Las WUs
futuras entregan: clave de conversación y resolución de sesión con el hilo legacy
intacto, identidad de mensaje escrita por la TUI con turnos formales persistidos,
secuencia monótona con migración v20 probada en ida y vuelta, y una verificación
de solo lectura con informe de incompatibilidades. No se promete una conversación
por run ni se cierra la épica.

## 6. Seguridad y resiliencia

Este PR es documental: solo lectura. Las WUs tocan la base SQLite del workspace y
el flujo del chat, por eso el plan exige pruebas destructivas explícitas.

- **Destructive Testing Plan:** solo bases SQLite temporales (`t.TempDir`) y
  documentos sintéticos. Verificar la migración v19 -> v20 con backup y rollback
  sobre copias efímeras; equivalencia de esquema fresco y migrado; dos conexiones
  que guardan en la misma sesión sin repetir secuencia; re-guardado sin
  reordenar; lectura de payloads v1, v2 y v3; apertura de una base previa legacy;
  y un fallo inyectado entre el insert del mensaje y el update de la sesión para
  comprobar que no queda una secuencia parcial. Cada recurso se limpia incluso al
  fallar y nunca se abre la base, las sesiones o los procesos reales del usuario.
- La conversación no es una frontera de seguridad: la autorización de tarea y
  run vive en A36/A40 y ADR 0032. La identidad de chat solo atribuye.
- Contenido sensible: los mensajes guardan prompt y salida completos; este plan
  no añade retención ni redacción y lo deja como deuda explícita.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/chat-sessions-a37.md`
- `docs/decisions/0041-chat-conversation-identity.md`
- `pdd/tasks/chat-sessions-a37.md`
- `pdd/progress/chat-sessions-a37.md`

WUs futuras (por contexto, sin tocar en este PR): `internal/chat/domain/`,
`internal/chat/adapters/sqlite/`, `internal/chat/app/{send_message,manage_session}/`,
`internal/orchestration/adapters/tui/`, `cmd/pandorx/{setup_chat.go,setup_flow.go}`,
`internal/shared/platform/sqlite/` (`schema_workspace.go`, `engine.go`, migración
v20), `internal/pdd/adapters/sqlite/board_store_sqlite.go` y sus pruebas.

## 8. Unidades propuestas

### WU1 - Identidad de conversación por tarea y sesión activa
- **Base:** `develop`. **Alcance:** S1, S2, S8.
- **Diseño:** `ChatSession` gana `TaskID`/`LineageID` opcionales y una función
  pura `ConversationID(workspace, scope)` que conserva el id actual para `scope`
  vacío y deriva `cs_<sha256(workspace + "\x00" + scope)[:8]` para `task:<id>`;
  el payload pasa a v3 y el lector acepta v1-v3. `setupConversations` resuelve el
  alcance y crea la sesión perezosamente. El puerto `Conversations` gana la
  resolución por alcance; la tarea activa sale de `PendingPlan` o del flujo
  formal y, sin tarea, se usa el hilo general. `setup_flow.go` pasa la sesión
  activa como `RunFlowRequest.ChatSessionID`.
- **Pruebas:** ids deterministas y distintos por tarea, hilo legacy con el mismo
  id, reapertura que encuentra la sesión, plan pendiente en su alcance y lineage
  guardado con la sesión activa.
- **Archivos y estimación:** dominio de chat, `setup_chat.go`, TUI
  (`model.go`, `chat_conversation.go`), `setup_flow.go` y pruebas; 500-600 líneas.

### WU2 - Registrar la identidad de trabajo de los mensajes
- **Base:** WU1. **Alcance:** S3, S4.
- **Diseño:** el `ChatMessage` de la TUI lleva `TaskID`/`LineageID` y `SaveMessage`
  los pasa cuando los conoce (plan pendiente, decisión, requirement formal). Se
  persisten los turnos formales con `LineageID`: plan recibido, decisión y
  resumen/resultado, además de los conversacionales. `RequirementRequest` y
  `flowCompletedMsg` transportan la tarea y el lineage necesarios; el store no
  completa identidad y un mensaje sin ella sigue siendo válido. No se añade
  `run_id`: el run se resuelve por `execution_runs.lineage_id` o
  `Lineage.ExecutionRunID` (ADR 0040).
- **Pruebas:** reabrir muestra el plan con su lineage, la decisión se persiste,
  los conversacionales sin tarea quedan sin identidad y el repositorio sigue
  aceptando identidad vacía u opcional.
- **Archivos y estimación:** `internal/orchestration/adapters/tui/chat*.go`,
  `cmd/pandorx/setup_chat.go`, `internal/chat/domain/chat.go` y pruebas;
  450-550 líneas.

### WU3 - Secuencia monótona por sesión y migración v20
- **Base:** WU2. **Alcance:** S5, S6.
- **Diseño:** `chat_messages` gana `seq INTEGER` e índice `(session_id, seq)` en
  la migración v19 -> v20, con backfill por `(created_at, id)` usando
  `ROW_NUMBER() OVER (PARTITION BY session_id ...)`. `SaveMessage` calcula
  `COALESCE(MAX(seq),0)+1` en la misma transacción que inserta y actualiza la
  sesión; un id existente conserva su `seq`. `ListMessages` ordena por `seq`, con
  fallback `(created_at, id)` para filas sin secuencia (binario viejo), y
  conserva `limit` (los más recientes, devueltos del más viejo al más nuevo). La
  migración es idempotente, con backup, y no toca payloads ni ids.
- **Pruebas:** empates de timestamp, re-guardado, dos conexiones, backfill que
  preserva el orden anterior, esquema fresco vs migrado, rollback y payload
  legacy.
- **Archivos y estimación:** `schema_workspace.go`, `engine.go`,
  `chat_repository_sqlite.go` y pruebas; 500-600 líneas.

### WU4 - Verificación de compatibilidad, informe y documentación
- **Base:** WU3. **Alcance:** S6, S7, S9.
- **Diseño:** prueba de integración con una base fixture v19 que contiene una
  sesión de workspace, mensajes v1/v2/sin schema y una tarea con
  `chat_session_id`/`lineage_id`: abrir con el binario nuevo, leer todo, crear una
  sesión de tarea y comprobar que no colisiona ni reescribe la existente.
  Comprobación de solo lectura en `pandorx pdd doctor`: sesión con schema no
  soportado, mensaje de sesión de tarea sin identidad, tarea cuyo
  `chat_session_id` no existe y handle de proveedor sin conversación. Solo
  informa; no borra ni repara. Documentar la brecha del proveedor (A45.1) y la de
  retención.
- **Pruebas:** fixture v19, doctor con y sin hallazgos, y ausencia de escrituras
  durante el informe.
- **Archivos y estimación:** `internal/pdd/app/pdd_doctor/`, pruebas de sqlite de
  chat, documentación; 400-500 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3 -> WU4, en Stacked PRs. Cada WU se mide contra su base
inmediata con `pdd pr-size` y no supera 600 líneas. Total estimado: 1,900-2,300
líneas con pruebas. Esta entrega documental es un solo commit; si la suma supera
600 líneas, se recorta prosa o se apila el plan como segundo commit documentando
el corte. No se hace push, no se abre PR y no se cierra la épica.

## 10. Riesgos

- **R1 - Hilos de tarea vacíos.** Las tareas existentes no tienen conversación de
  tarea; se mitiga manteniendo el hilo general y sin reescribir punteros (D2).
- **R2 - Mensajes históricos sin atribución.** No se inventa identidad; WU4 los
  lista.
- **R3 - Migración v20 con binarios viejos.** Filas nuevas sin `seq`: el lector
  mantiene el fallback y la prueba de dos conexiones lo cubre.
- **R4 - Divergencia TUI vs servicios.** WU2 usa el puerto existente; unificar
  los caminos queda como unidad aparte.
- **R5 - Handle de proveedor obsoleto.** Se mantiene el borrado tras fallo; la
  propiedad es A45.1.
- **R6 - Duplicar A35/A36.** La conversación no reemplaza al ledger ni al run.
- **R7 - Colisión del número de ADR.** 0041 está libre; si otra rama lo toma, se
  renumera al integrar.
- **R8 - Contenido sensible sin retención.** Deuda documentada; no se resuelve en
  A37.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0041 como contrato de A37.2.
- **D2:** Sesión por tarea (recomendada) frente a solo etiquetar mensajes en el hilo del workspace.
- **D3:** `seq` como columna de workspace v20 (recomendada) frente a una clave de orden derivada sin DDL.
- **D4:** Payload v3 para la identidad de sesión (recomendado) frente a mantener v2 con campos opcionales.
- **D5:** Diferir la propiedad de la sesión del proveedor a A45.1.
- **D6:** No cerrar la épica #71 ni issues relacionados automáticamente.

## 12. Evidencia de exploración

En `feat/a37-chat-sessions-audit` sobre `origin/develop` `3a6ab1d`:

- `gh issue view 71`, `27`, `79` y `80`: unidades de A37 y límites de A45/A46.
- Lectura de `internal/chat/**`, `cmd/pandorx/{setup_chat.go,setup_flow.go,setup_cmd.go}`,
  `internal/orchestration/{adapters/tui/chat*.go,domain/lineage.go,app/run_flow/}`,
  `internal/pdd/{app/refinement,adapters/sqlite}`, `internal/project/domain/execution_run.go`
  y `internal/shared/platform/sqlite/{schema_workspace.go,engine.go}`.
- Contraste con ADR 0011, 0013, 0033, 0039, 0040 y las auditorías A33-A36 y A37.1.
- `go test ./internal/chat/... -count=1`, `go test ./internal/orchestration/adapters/tui -run 'Chat|Conversation|Provider' -count=1`
  y `go test ./cmd/pandorx -run 'TestCapabilitySentence' -count=1`: en verde.

## 13. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/chat-sessions-a37.md` | passed |
| Whitespace | Sí | `git diff --cached --check` antes del commit | passed |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed 599/600 |
| Alcance del worktree | Sí | `git status --short --branch` | 4 archivos previstos |

## 14. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A37.1: mapa de `manage_session`, mensajes, persistencia, proveedor y lagunas | Re-auditoría con citas en `docs/architecture/chat-sessions-a37.md`; no repite #170 | Documental |
| A37.2: mensajes con identidad y orden definidos | `TestConversationIDIsStableAndScoped`, `TestTUITurnPersistsTaskIdentity`, `TestListMessagesUsesMonotonicSequence` | WU1-WU3 |
| A37.2: migración y compatibilidad de sesiones existentes verificadas | `TestV19WorkspaceChatCompatibility` (fixture de workspace v19 real con sesión, mensajes v1/v2/sin schema y tarea vinculada), `TestWorkspaceV19MigratesChatMessageSequence` | WU3/WU4 |
| A37.2: informe de solo lectura de lo no atribuible | `TestPddDoctorReportsChatFindings` (con hash de la base sin cambios), `TestPddDoctorChatCleanWorkspace`; R8 no es auto-corregible | WU4 |
| A37.2: mediante puertos existentes, sin segundo store | `ChatRepositorySQLite` sigue implementando ambos puertos; no hay tabla ni servicio nuevos | WU1/WU3 |
| Épica: auditar, documentar con ADR, resolver unidades y preservar compatibilidad sin cerrar issues | Auditoría, ADR 0041, §8 y esta tabla; #71 sigue abierta | Documental |

WU4 se mide contra WU3 con `go run ./cmd/pandorx pdd pr-size --base 54943a5 --head HEAD`
(≤600 líneas) y se verifica con `go build ./...`, `go vet ./...` y
`go test -race ./internal/chat/... ./internal/shared/platform/sqlite/... ./internal/orchestration/adapters/tui/... ./internal/pdd/app/pdd_doctor/... ./cmd/pandorx/...`.
