# Plan: Auditar sesiones y mensajes de chat existentes (A37.1)

Status: progress

## 1. Descripción y alcance

Auditoría documental de la conversación y las sesiones de chat existentes en
`pandorx-harness`, primera unidad de la épica A37 (#71). El alcance es mapear la
superficie vigente, el modelo de sesión y mensaje, la persistencia SQLite, la
relación con proveedor/modelo y con tareas/runs, y las lagunas frente a una
conversación por tarea. No implementa A37.2 ni modifica código de producción.

Tamaño estimado: S (documental, ~380 líneas en 3 archivos).
Estrategia de entrega: un PR documental a `develop`, con máximo de 600 líneas frente a su base inmediata.

## 2. Dependencias previas

- Épica A37 [#71](https://github.com/yan2005dris-afk/pandorx-harness/issues/71); unidad candidata A37.1. Prerrequisito indicado: A01 #27, cerrada.
- Base observada: `origin/develop` en `98f4c986204b232ba739e119bf3d115dc8abdb33` (merge del PR #166).
- Decisiones vigentes a contrastar: [ADR 0013](../../docs/decisions/0013-orchestrator-persistent-session.md) (sesión persistente del orquestador), [ADR 0011](../../docs/decisions/0011-chat-session-concurrent-agents.md) (concurrencia por sesión, propuesta), [ADR 0016](../../docs/decisions/0016-pdd-plan-driven-development.md) (PDD) y `docs/pdd/roles/orchestrator.md`.
- Formato de referencia: A31.1 (`pdd/review/inventory-runtime-startup-ownership-a31-1.md`, `docs/architecture/runtime-startup-ownership-a31.md`).

## 3. Specs numeradas

- **S1 — Mapear composición y superficies del chat.** Identificar dónde se compone el chat (CLI, TUI, adapters), qué comandos lo exponen y qué servicios de `internal/chat` están cableados en producción frente a los que solo existen en tests; distinguir la superficie vigente de la histórica Wails que ya no está en el árbol.
- **S2 — Inventariar modelo, persistencia y ciclo de vida.** Trazar `ChatSession`, `ChatMessage`, `manage_session`, `send_message`, `compact_context` y el repositorio SQLite; documentar tablas, claves, índices, identidad de sesión y mensaje, orden, límites, transacciones, validaciones y migración/compatibilidad de payloads.
- **S3 — Trazar proveedor, modelo y sesión del proveedor.** Seguir cómo se resuelve el modelo del orquestador por turno, cómo viajan `SessionID`/`History` y la procedencia por mensaje, qué adapters mantienen sesión propia y qué se persiste (o no) de esa relación.
- **S4 — Contrastar con tareas/runs y registrar lagunas y decisión.** Comparar la conversación con `tasks`, `lineages` y el árbol `pdd/`; documentar qué identidad falta para una conversación por tarea, riesgos, límites y si A37.2 se confirma o descarta, sin proponer implementación.

## 4. Contrato de entrada

Worktree sobre `origin/develop` en `98f4c98`; issue épica #71 con la unidad A37.1; A01 #27 cerrada. Código existente de `internal/chat`, TUI de `pandorx setup`, esquema SQLite del workspace y documentación de decisiones. El Plan Maestro no está en el worktree, así que las unidades posteriores (A38, A45, A35) no se contrastan por contenido.

## 5. Contrato de salida

- `docs/architecture/chat-sessions-a37.md` con hallazgos verificables (archivo:línea), mapa de componentes, boceto de datos, pruebas existentes, decisión de seguimiento, riesgos y límites.
- `pdd/tasks/chat-sessions-audit-a37.md` y este plan con evidencia y specs cubiertas.
- Solo documentación: sin cambios de producción, esquema, protocolos ni comportamiento; la épica #71 permanece abierta.

## 6. Seguridad y resiliencia

Auditoría read-only de código, documentos y tests existentes. No se abre la base de datos real del usuario ni se lanzan sesiones de chat o proveedores. Los únicos tests ejecutados usan `t.TempDir` y proveedores falsos. No se tocan credenciales, sesiones del proveedor ni procesos.
- **Destructive Testing Plan:** Sin pruebas destructivas. Solo inspección y tests de paquete con almacenamiento temporal.

## 7. Archivos afectados

- `docs/architecture/chat-sessions-a37.md`
- `pdd/tasks/chat-sessions-audit-a37.md`
- `pdd/progress/chat-sessions-audit-a37.md`

## 8. Evidencia y decisión

Fuente de la evidencia: lectura de `internal/chat/**`, `cmd/pandorx/setup_chat.go`, `setup_cmd.go`, `setup_flow.go`, `internal/orchestration/adapters/tui/chat*.go`, `internal/shared/platform/sqlite/schema_workspace.go`, `internal/pdd/**` y de los ADR 0011/0013/0016. El detalle con líneas está en `docs/architecture/chat-sessions-a37.md`.

S1: la única superficie vigente es el chat de la TUI de `pandorx setup` (`setup_cmd.go:105-223`). `send_message`, `manage_session` y `EventEmittingSink` existen pero solo se componen en tests; la TUI usa directamente el repositorio SQLite a través de su puerto `Conversations` (`tui/model.go:333-354`, `setup_chat.go:178-219`).

S2: la persistencia es `chat_sessions(id, payload, updated_at)` + `chat_messages(session_id, id, created_at, payload)` en la SQLite del workspace (`schema_workspace.go:267-281`). La sesión de la TUI se deriva de `sha256(workspace)` (`setup_chat.go:232-237`), mientras `manage_session.CreateSession` generaría ids aleatorios (`manage_session/service.go:22-41`). El orden se resuelve en memoria con sort inestable y sin `ORDER BY`/`LIMIT` en SQL (`chat_repository_sqlite.go:107-139`). No hay validación de `Schema` al leer ni migración de payloads; las tablas se crean con `CREATE TABLE IF NOT EXISTS`.

S3: el modelo del rol orchestrator se resuelve por turno (`setup_chat.go:36-58`); el puerto transporta `SessionID`/`History` (`run_flow/port.go:169-204`) y devuelve `SessionID`/`SessionResumed` (`:206-244`). Se persiste un único `ProviderSessionID` por sesión, sin proveedor/modelo que lo posea (`chat.go:85-88`), aunque la procedencia por mensaje (provider, model, tokens, costo) sí existe (`chat.go:46-54`).

S4: la conversación y los runs están en el mismo SQLite pero sin identidad compartida: `tasks.chat_session_id` y `tasks.lineage_id` existen y nadie los escribe (`board_store_sqlite.go:27-67`; `task_cmd.go:33-68`); `ChatMessage.LineageID` solo lo setea el servicio no cableado (`send_message/service.go:346`); los turnos del flujo formal no se guardan en `chat_messages` (`chat_update.go:155-206,267-309`) y los conversacionales no crean lineage (`chat_conversation.go:151-155`).

Decisión: A37.2 se confirma como necesaria, acotada a identidad (tarea/run), orden, migración/compatibilidad y unificación del camino conversacional. A38, A45 y A35 no se confirman ni descartan: sus specs no están en el worktree y quedan pendientes de contraste con el Plan Maestro. No se propone implementación en esta unidad.

| Specs | Requerido | Estado | Comando exacto | Resultado y salida observada | Enlace |
|---|---|---|---|---|---|
| S1 | sí | passed | `go build ./internal/chat/... ./cmd/pandorx` | exit 0; sin salida. | local, sin enlace |
| S1–S4 | sí | passed | `go test ./internal/chat/... -count=1` | exit 0; 6 paquetes `ok` (bus, sqlite, compact_context, manage_session, send_message, domain) y `adapters` sin tests. | local, sin enlace |
| S1–S4 | sí | passed | `go test ./internal/orchestration/adapters/tui -run 'Chat\|Conversation\|Provider\|Plan' -count=1` | exit 0; `ok ... 1.088s`. | local, sin enlace |
| S1 | sí | passed | `go test ./cmd/pandorx -run 'TestCapabilitySentence' -count=1` | exit 0; `ok ... 0.005s`. | local, sin enlace |
| S1–S2 | sí | passed | `grep -rn "send_message.NewService\|manage_session.NewService" --include=*.go .` | solo coincidencias en `*_test.go`; ninguna composición de producción. | inline |
| S2–S4 | sí | passed | `grep -rn "ChatSessionID\|chat_session_id" --include=*.go .` | solo dominio/adaptador del board y el DDL; ningún escritor de producción. | inline |
| S3 | sí | passed | `grep -rn "SessionID\|History" --include=*.go internal/orchestration/adapters/providers` | adapters claude, antigravity, codex, gemini y junie con manejo propio de sesión/historial. | inline |
| S1–S4 | sí | passed | `pandorx pdd validate plan pdd/progress/chat-sessions-audit-a37.md` | exit 0; las 7 secciones canónicas están presentes y ordenadas. | local, sin enlace |
| S1–S4 | sí | passed | `pandorx pdd doctor` | 3 hallazgos R4 preexistentes en otros planes (`controlled-job-cancellation-j09`, `events-questions-mock-u05`, `multiprovider-job-scheduling-j10`); ninguno en los archivos nuevos. | local, sin enlace |
| S1–S4 | sí | passed | `git diff --check` | exit 0; sin salida. | local, sin enlace |
| S1–S4 | no | not_run | Abrir una sesión de chat real o llamar un proveedor | Fuera del alcance read-only; no se ejecutó. | N/A |

## 9. Revisión y memoria

- Se contrastaron los ADR 0011, 0013 y 0016, `docs/pdd/roles/orchestrator.md` y `docs/app/surface.md`; este último describe bridges Wails históricos que no existen en el árbol.
- No se consultó ni modificó la base de datos del usuario; no se reclamó entrada del tablero para este slug.
- El Plan Maestro no está en el worktree: la relación con A38, A45 y A35 queda como pregunta abierta para el humano.

### A37.2 (implementada)

Decisiones aplicadas en la rama `feat/audit-chat-sessions-a37`:

- **Identidad del mensaje**: `session_id` + `task_id` (nullable) + `lineage_id`
  (nullable). `ChatMessage.TaskID` es nuevo; el payload solo guarda la identidad
  que el llamador conoce y nunca la inventa. `send_message.SendRequest.TaskID` la
  propaga al turno y el ack conserva `LineageID` cuando hay lineage.
- **Orden estable**: `ListMessages` ordena en SQL por `(created_at, id)` y empuja
  el `LIMIT` a la consulta; un límite devuelve los últimos N en orden ascendente.
  No hizo falta columna de secuencia: el orden total ya es determinista.
- **Payload versionado**: se escribe `pandorx.chat/v2`; se siguen leyendo v1 y
  payloads sin schema, y un schema desconocido se rechaza. Es una versión de
  JSON, tolerada por lectores viejos (ignoran campos desconocidos), así que el
  esquema workspace sigue en 12 y no hay migración DDL.
- **Store**: `MessageCount` incrementa solo al insertar un mensaje nuevo;
  re-guardar el mismo id no cuenta. `SaveMessage` exige una sesión existente y
  ya no puede crear una con `WorkspaceDir` vacío.
- La sesión legacy derivada del workspace (`sha256(workspace)`) se conserva como
  hilo histórico.

### A37.3 (pendiente)

Unificar el camino conversacional de la TUI con `send_message` y persistir los
turnos del flujo formal con su lineage: hoy la TUI habla directo al repositorio y
los mensajes del flujo `REQ` solo viven en memoria. Esa unidad dará un escritor de
producción a la identidad `task_id`/`lineage_id` de la conversación.
