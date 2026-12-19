# ADR 0045: Reproducibilidad del paquete de contexto entre reintentos, compactación e historial

- **Status:** Accepted
- **Date:** 2026-12-18
- **Deciders:** Pandorx project owner
- **Work item:** `context-packages-a42` (A42, épica #76)
- **Related:** [ADR 0034](0034-context-package-manifest.md) (manifiesto del paquete), [ADR 0041](0041-chat-conversation-identity.md) (identidad y orden del chat), [ADR 0043](0043-versioned-flow-templates.md) (plantillas versionadas), [ADR 0044](0044-provider-capabilities.md) (sesión del proveedor), auditoría [A42](context-packages-a42.md)

---

## Contexto

El ADR 0034 define el sobre `pandorx.context_package/v1`: bloques, variables,
precedencia, dueño de presupuestos e invariantes de reconstrucción. No define qué
hace reproducible al paquete cuando el historial se reenvía, cuando se compacta o
cuando una llamada se reintenta. La auditoría A42 encontró que:

- El replay de historial en `run_flow` se sintetiza desde la salida sellada, no
  desde turnos persistidos (`internal/orchestration/app/run_flow/service.go:2412-2456`),
  y solo cubre planner y worker delegado (`:1468-1475`; `run_delegated.go:686-696`).
- La TUI reenvía los últimos 20 mensajes en memoria, sin ids y colapsando system a
  user (`internal/orchestration/adapters/tui/chat_conversation.go:65-84`;
  `cmd/pandorx/setup_chat.go:209-254`).
- La compactación persiste un resumen nuevo sin reemplazar el rango compactado
  (`internal/chat/app/send_message/service.go:186-196`; `ports.go:18-35`),
  conserva 80 caracteres por mensaje y puede descartar turnos formales
  (`internal/chat/app/compact_context/service.go:97-123,166-231`).
- `MaxContextTokens` solo lo consume esa compactación no cableada, con el modelo
  del orchestrator (`send_message/service.go:140-163`); `RunFlowRequest` no tiene
  ventana (`run_flow/types.go:12-120`).

Este ADR no re-decide el manifiesto: lo extiende. Decide identidad del paquete,
procedencia, historial, invariantes de compactación y ventana.

## Decisión

### D1. El paquete es una entrada inmutable, congelada antes del despacho

Un paquete se congela antes de llamar al proveedor y se identifica por el hash
canónico de su contenido (ADR 0034 §1: `package_id` sobre JSON canónico sin los
campos volátiles, y `prompt_hash` separado sobre los bytes exactos del prompt).
Un reintento del mismo intento con las mismas entradas reutiliza el mismo
`package_id` y el mismo `prompt_hash`; cualquier cambio (prompt, historial, versión
de plantilla, plan de presupuestos o versión del contador) produce un paquete nuevo
y conserva el anterior. El paquete referencia `execution_run_id`, `attempt_id`,
`step_id`, `lineage_id`, `task_revision_hash` y el pin de plantilla de A39 como
valores opacos, sin derivar cardinalidades (ADR 0034 §9; ADR 0040).

### D2. La procedencia es por referencia e incluye plantilla y turnos

Cada bloque registra `owner`, `ref`, `origin`, hash, bytes y tokens, y cuando
aplica la identidad exacta de su fuente: `FlowIdentity` con hash canónico para un
bloque de plantilla (ADR 0043 D1), ids de mensaje para un turno de chat (ADR 0041
D4), ids de memoria para un bloque de recall, y referencias de archivo para un
bloque de conocimiento. Una variable se atribuye a un único bloque (`counted_in`).
No se guarda contenido, secreto ni texto de memoria (ADR 0034 §2, invariante 4);
lo que no se puede atribuir se marca `degraded` con la razón, no se inventa.

### D3. El historial es una proyección de la conversación persistida

Los bloques `messages` son turnos persistidos, en orden, con id, rol, secuencia,
hash de contenido y tokens. No se parafrasean ni se sintetizan: un turno que no se
persistió no se reenvía, y el paquete registra el rango faltante como `degraded`.
Los turnos system conservan su rol; nunca se presentan como user. El límite del
replay es el presupuesto del paquete en tokens, no un número de mensajes. Los
turnos formales no se descartan.

En la ruta de flujo solo pueden sembrar historial los `StepRecord` sellados que
conservaron prompt y salida; el texto user fabricado por el replay actual
("Continue the work…") no es historial y no se reenvía.

### D4. La compactación preserva identidad y turnos formales

Una compactación transforma un rango contiguo de turnos **no formales** en un
bloque de resumen con los ids y hashes de sus fuentes, tokens y presupuesto
cargado. Los originales permanecen en el store (append-only), pero la vista de
replay referencia el artefacto de compactación en lugar del rango: el resumen
nunca viaja junto al rango que resume. Los turnos formales (requerimiento, plan,
decisión, resultado y error, escritos por `saveFormalTurns`) y sus ids no se
compactan nunca.

Tras compactar, el conteo efectivo debe ser estrictamente menor; si no lo es, se
devuelve el historial original con `Triggered: false` y la razón. Una
compactación que no puede resumir devuelve el original (fallback safety). El
resumen no se marca como turno del usuario.

### D5. La ventana es un presupuesto duro, con error tipado y sin truncado silencioso

`MaxContextTokens` se resuelve para el modelo que ejecuta la llamada, no para el
del orchestrator, desde el catálogo (ADR 0034 §5: `window.max_tokens`,
`output_reserve`, `safety_margin` y `package_budget`). Si la ventana es
desconocida, se registra `window.source: unknown`, aplican los topes por bloque y
la política decide si el run puede continuar.

Si el paquete excede el presupuesto, el ensamblador aplica el orden de descarte
declarado en ADR 0034 §5 y, si los bloques requeridos solos exceden, falla con
`ErrContextPackageOverBudget` nombrando bloques y exceso. Cualquier truncamiento
es declarado, con política, marcador visible y registro en el manifiesto. Los
conteos reportados por el proveedor se registran en `reported` y nunca gobiernan
la aplicación del presupuesto.

### D6. Gobernanza

Ningún código cierra issues de GitHub; la épica #76 se cierra por decisión humana.
No se añade superficie MCP. Los esquemas son aditivos: un lector `v1` ignora
campos que no conoce (ADR 0034 §1), y este ADR no renombra ni retira artefactos de
0034, 0041, 0043 o 0044. La migración M1-M4 sigue siendo la de ADR 0034; este ADR
añade sus invariantes a M2-M3 y no cambia los bytes del prompt por sí mismo.

## Consecuencias

- Un paquete pasa a ser una entrada auditable del intento: el reintento no cambia lo que se envió.
- La compactación se vuelve observable y acotada; hoy crece el contexto en vez de reducirlo.
- El replay deja de inventar turnos y conserva la identidad de A37.
- Se añade metadata por llamada; su persistencia sigue el ciclo de vida del intento (A36.1).
- `context_mgmt/app/*` sigue sin cablear, el chat TUI sigue sin `/compact` y `StepRecord.PromptHash` sigue siendo el hash de entrada hasta A44.

## Alternativas consideradas

1. **Reconstruir el historial desde las salidas del lineage (estado actual).** Rechazada: produce una conversación que nunca ocurrió y no es reproducible.
2. **Persistir el resumen junto al historial original.** Rechazada: el contexto crece, la pérdida queda oculta y el presupuesto nunca baja.
3. **Aplicar la ventana solo en el proveedor.** Rechazada: el error llega tarde, sin tipo ni bloques culpables.
4. **Resolver la ventana con el modelo del orchestrator para todos los roles.** Rechazada: cada paso corre con otro modelo.
5. **Guardar el contenido del prompt en el manifiesto o reemplazar 0034.** Rechazada: 0034 ya decide el sobre y excluye el contenido; este ADR solo cubre lo que dejó fuera.

## Verificación

- `pandorx pdd validate plan pdd/progress/context-packages-a42.md` pasa con las siete secciones canónicas.
- Las specs S1-S10 cubren las decisiones D1-D6 del ADR y se asignan a WUs en §8 del plan.
- La unidad implementadora deberá entregar un fixture dorado con fuentes falsas y sin secretos que reconstruya el prompt byte a byte, y probar que reintento, compactación y exceso de ventana fallan cerrado.

## Fuentes

- `docs/architecture/context-packages-a42.md` (esta re-auditoría).
- `docs/decisions/0034-context-package-manifest.md`, `0041-chat-conversation-identity.md`, `0043-versioned-flow-templates.md`, `0044-provider-capabilities.md`.
- Código citado inline, en la base `6c140e7`.
