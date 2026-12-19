# Plan: [A42] Contexto y paquetes reproducibles: re-auditoría y unidades restantes

Slug: context-packages-a42
Status: proposed
Fecha: 2026-12-18
Epic: [#76](https://github.com/yan2005dris-afk/pandorx-harness/issues/76)
Base: `origin/develop` `6c140e7` · Worktree: `.pandorx/worktrees/a42-context-packages-audit` (`feat/a42-context-packages-audit`)
Auditoría: `docs/architecture/context-packages-a42.md`
ADR: `docs/decisions/0045-context-reproducibility.md`

## 1. Descripción y alcance

A42.1 y A42.2 ya están integradas en `develop` (#169): la auditoría de prompt
builder, compactación y presupuesto, y el ADR 0034 con el manifiesto
`pandorx.context_package/v1`. Esta unidad re-audita la base actual, corrige lo que
cambió desde `98f4c98`, y planifica lo que falta para que un paquete de contexto
sea reproducible: identidad inmutable, procedencia por referencia, historial fiel,
compactación con invariantes y ventana respetada. El ADR 0045 fija esas
invariantes sin re-decidir el sobre de 0034.

Alcance: documentar y decidir; mapear cada criterio de la épica a una evidencia o
WU; proponer A42.3-A42.7 con alcance y tamaño; contrastar con A37, A39, A41 y A36
para no duplicar. Fuera de alcance: implementar las WUs; cablear o retirar
`context_mgmt/app/*`; cablear cache breakpoints; compactar el chat TUI en este PR;
cambiar proveedores, esquema o comportamiento; cerrar la épica #76 ni issues
relacionados.

Tamaño estimado: L (~2,150-2,850 líneas con pruebas para las WUs; esta entrega documental es S, ~450-550 líneas).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU5); esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `6c140e7`:

| Capacidad | Dónde existe hoy |
|---|---|
| Auditoría A42.1 | `docs/architecture/context-package-a42.md` |
| Manifiesto A42.2 | `docs/decisions/0034-context-package-manifest.md` |
| Identidad y orden del chat (A37) | `internal/chat/domain/chat.go:51-64,89-110`; `internal/chat/adapters/sqlite/chat_repository_sqlite.go:99-104,151-180`; ADR 0041 |
| Plantillas versionadas (A39) | `internal/orchestration/domain/flow.go:329-387`; `lineage.go:397-433`; ADR 0043 |
| Capacidades y sesión (A41) | `internal/orchestration/app/run_flow/{port.go,capability_requirements.go,service.go}`; ADR 0044 |
| Run autorizado (A36/A40) | `internal/project/domain/execution_run.go:112-140`; ADR 0040 |
| Compactación existente | `internal/chat/app/compact_context/`; `internal/chat/app/send_message/service.go:154-201` |

A42.1 y A42.2 están entregadas como unidades. A36.1 (interfaz con ExecutionRun)
sigue como contrato declarado en ADR 0034 §9; A43.1 consume el mapa de
presupuestos; A44 registra el requisito de `PromptHash` completo. Se cita la
frontera, no se implementa. Se requiere aprobación humana del plan antes de
implementar cualquier WU.

## 3. Specs numeradas

- **S1 - Identidad inmutable.** Un paquete se congela antes del despacho, se identifica por hash canónico de contenido y no cambia entre reintentos del mismo intento con las mismas entradas.
- **S2 - Procedencia por referencia.** Cada bloque registra fuente, hash, bytes, tokens y, cuando aplica, la identidad de plantilla (A39), los ids de turno (A37) o de memoria; nunca contenido ni secretos.
- **S3 - Historial fiel.** El historial reenviado es una proyección ordenada de turnos persistidos con id, rol y secuencia; no se parafrasea, no se colapsa system a user y lo no persistido se marca `degraded`.
- **S4 - Replay acotado por tokens.** El límite del historial es el presupuesto del paquete, no un número de mensajes, y aplica en todas las rutas que reenvían.
- **S5 - Compactación con invariantes.** Los turnos formales y sus identidades nunca se compactan; el resumen tiene procedencia, reemplaza al rango en la vista de replay y el total efectivo baja; si no, se devuelve el original.
- **S6 - Ventana respetada.** `MaxContextTokens` se resuelve por el modelo de la llamada; el exceso falla con error tipado que nombra bloques y exceso; todo truncamiento es declarado y visible.
- **S7 - Dueño único de presupuestos.** Cada token tiene un solo propósito: selección, inyección, total del paquete, reportado o gate post-hoc; el conocimiento técnico tiene tope propio y no hay doble conteo.
- **S8 - Variables tipadas.** `previous_output` es siempre una referencia; el contenido usa nombres explícitos; un placeholder desconocido o faltante no se filtra en silencio.
- **S9 - Compatibilidad y gobernanza.** Los esquemas son aditivos; no se renombra ni retira un artefacto existente; sin MCP nuevo; ningún código cierra issues.
- **S10 - Entrega documental.** Auditoría, ADR, ticket y plan; sin código de producción, push, PR ni cierre de issues en esta unidad.

## 4. Contrato de entrada

Épica #76 leída completa; auditoría A42.1 y ADR 0034; auditorías A37/A39/A41 como frontera; ADR 0041/0043/0044. Base `origin/develop` `6c140e7` en el worktree
`a42-context-packages-audit`. Se inspeccionan código y tests existentes; no se
requiere credencial, proveedor ni servicio externo. No se abren bases del usuario.

## 5. Contrato de salida

Este PR entrega la re-auditoría con citas archivo:línea, el ADR 0045, el ticket
`pdd/tasks/context-packages-a42.md` y este plan. Las WUs futuras entregan la
implementación del manifiesto en la ruta viva, el dueño de presupuestos y la
ventana, la compactación con invariantes, el historial en todas las rutas y las
variables estrictas. No se promete cablear `context_mgmt/app/*` ni cache
breakpoints, y no se cierra la épica.

## 6. Seguridad y resiliencia

Esta unidad es documental y de solo lectura: no ejecuta proveedores, workers,
bases del usuario ni tests destructivos. Las WUs futuras tocan `run_flow`, `chat`
y sus adaptadores, y se prueban con proveedores falsos y `t.TempDir()`.

- **Destructive Testing Plan:** solo lectura en esta unidad. Las WUs usarán binarios y proveedores falsos, bases SQLite efímeras en `t.TempDir()` y fixtures sin secretos; nunca la base, los Jobs, los worktrees ni los procesos reales del usuario. Probar: reintento con entradas iguales reutiliza `package_id`; distinta entrada lo cambia; un resumen no puede dejar más tokens que el rango que reemplaza; un turno formal sobrevive a toda compactación; un exceso de ventana falla con `ErrContextPackageOverBudget`; un placeholder desconocido no se envía. Cada recurso se limpia incluso al fallar.
- La autorización no cambia: el guardarraíl de rol y la política de delegación siguen siendo la frontera (A40, ADR 0032/0040). Un presupuesto de contexto no autoriza nada.
- Sin secretos nuevos: la procedencia guarda ids, hashes y referencias, nunca valores.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/context-packages-a42.md`
- `docs/decisions/0045-context-reproducibility.md`
- `pdd/tasks/context-packages-a42.md`
- `pdd/progress/context-packages-a42.md`

WUs futuras: `internal/orchestration/app/run_flow/` (`service.go`, `types.go`,
`port.go`, `step_record.go`, `run_delegated.go`, `review_lineage.go`, pruebas),
`internal/chat/{app/compact_context,app/send_message,adapters/sqlite}/`,
`internal/orchestration/adapters/tui/` (replay y puerto `Conversations`),
`cmd/pandorx/setup_chat.go`, `internal/context_mgmt/domain/` si el contador se
reutiliza, y fixtures en `internal/orchestration/app/run_flow/testdata/`.

## 8. Unidades propuestas

### WU1 - Manifiesto en la ruta viva (M1-M2) + fixture dorado
- **Base:** `develop`. **Alcance:** S1, S2, S9.
- **Diseño:** las funciones de rol devuelven bloques en vez de concatenar strings;
  un ensamblador en `run_flow` los une con el mismo orden y separadores que hoy,
  calcula `package_id` y `prompt_hash`, y escribe el manifiesto de ADR 0034 con la
  extensión de 0045 D1/D2 (pin de plantilla, ids de turno, atribución de
  variables). Fixture dorado con fuentes falsas para implementer, corrección,
  reviewer y chat: prompt, historial y manifiesto JSON sin secretos. En M2 la
  precedencia pasa a ser el rango global declarado.
- **Pruebas:** reconstrucción (`sha256(prompt) == prompt_hash`); unicidad de
  fuente y slot; prompts byte-idénticos en M1 y M2; el fixture no contiene
  contenido de fuentes ni secretos.
- **Archivos y estimación:** `run_flow/{service.go,types.go,port.go,step_record.go}`,
  `run_flow/testdata/context-package/`, pruebas; 500-600 líneas.

### WU2 - Dueño de presupuestos, tope de conocimiento y ventana (M3)
- **Base:** WU1. **Alcance:** S6, S7, S9.
- **Diseño:** mover los topes ocultos (`min()` de memoria, 1200 del puerto) a un
  `budget_plan` que el ensamblador posee; el productor aplica su tope y reporta
  uso. `knowledge.total = 1000` se aplica en `docretriever` con truncado por
  sección y marcador. `MaxContextTokens` se resuelve por el modelo del step, con
  reserva de salida y margen; el exceso aplica el descarte de 0034 §5 y falla con
  `ErrContextPackageOverBudget` si los requeridos no caben. Un contador por
  paquete; los conteos del proveedor solo se registran.
- **Pruebas:** conocimiento truncado a 1000 con marcador; memoria dentro de su
  tope; dos fuentes no se cuentan dos veces; una ventana de 128k rechaza un
  paquete mayor con bloques culpables; el modelo del implementer fija la ventana;
  un proveedor que reporta más tokens no cambia la aplicación.
- **Archivos y estimación:** `run_flow/{service.go,port.go}`, `gates/`,
  `adapters/docretriever/composite.go`, `cmd/pandorx/main.go`, pruebas;
  500-600 líneas.

### WU3 - Compactación con invariantes
- **Base:** WU1. **Alcance:** S3, S5, S7.
- **Diseño:** el resumen de `compact_context` referencia ids/hashes de las fuentes,
  tokens y presupuesto; la vista de replay usa el artefacto de compactación en
  lugar del rango; los turnos formales (requerimiento, plan, decisión, resultado,
  error) y sus ids son intocables. Re-chequear el total y devolver el original con
  `Triggered: false` y razón si no baja. Persistir el artefacto y la referencia sin
  borrar originales; `send_message` deja de añadir el resumen junto al historial.
  Cablear `/compact` en la TUI solo si esta WU lo incluye explícitamente.
- **Pruebas:** un turno formal sobrevive; un resumen nunca deja más tokens que su
  rango; el replay no incluye el rango compactado; nada que resumir devuelve
  `Triggered: false`; un fallo devuelve el original; la identidad de los
  mensajes conservados no cambia.
- **Archivos y estimación:** `internal/chat/app/compact_context/`,
  `internal/chat/app/send_message/`, `internal/chat/adapters/sqlite/`, pruebas;
  300-450 líneas.

### WU4 - Historial en todas las rutas
- **Base:** WU2. **Alcance:** S3, S4, S6.
- **Diseño:** extender `chooseSessionPath` a orchestrator, implementer,
  corrección, reviewer y plan review. El replay se construye desde turnos
  persistidos (StepRecord con prompt/salida sellados o la conversación A37), no
  desde texto sintético; conserva id, rol y orden, y se acota por tokens. En la
  TUI, `Conversations` expone id, rol y secuencia, y el replay deja de colapsar
  system a user y de cortar por 20 mensajes. Resume/replay se decide una vez,
  según ADR 0044 D8, también en el chat.
- **Pruebas:** sin sesión se recibe historial con ids y sin id de sesión; con
  sesión se recibe el id; un turno system sigue siendo system; el corte es por
  tokens; los turnos formales no se pierden; lo no persistido se marca
  `degraded`; todas las rutas de rol pasan por la misma decisión.
- **Archivos y estimación:** `run_flow/service.go`, `run_flow/run_delegated.go`,
  `run_flow/review_lineage.go`, `tui/chat_conversation.go`, `tui/model.go`,
  `cmd/pandorx/setup_chat.go`, pruebas; 450-600 líneas.

### WU5 - Variables estrictas y `previous_output` (M4)
- **Base:** WU3/WU4. **Alcance:** S8, S9.
- **Diseño:** registro tipado; `previous_output` referencia; contenido en `previous_diff`, `reviewer_findings`, `plan_output`; ventana de compatibilidad con `correction_context` y modo legacy opt-in marcado `degraded`; placeholder desconocido falla o queda `unresolved_unknown`; un solo pase.
- **Pruebas:** corrección migrada equivalente; referencia sin contenido; requerida ausente falla; desconocida no se envía en estricto; valor inyectado no expande.
- **Archivos y estimación:** `run_flow/{service.go,types.go}`, `orchestration/domain/`, `examples/*-flow/`, pruebas; 400-600 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3/WU4 -> WU5, en Stacked PRs. WU3 y WU4 pueden ir en paralelo
después de WU2 si no comparten archivos. Cada WU se mide contra su base inmediata
con `pdd pr-size` y no supera 600 líneas. Total estimado: 2,150-2,850 líneas con
pruebas. Esta entrega documental es un solo commit, sin push, PR ni cierre.

## 10. Riesgos

- **R1 - El manifiesto documenta el accidente.** Si M1 no compara bytes, la precedencia queda como está. WU1 exige dorados byte-idénticos.
- **R2 - Compactación que empeora el contexto.** WU3 mide antes y después y falla cerrado.
- **R3 - Replay inventado o ventana equivocada.** WU4 solo reenvía lo persistido y WU2 resuelve la ventana por el modelo del step.
- **R4 - Doble conteo.** Un contador y una atribución por bloque en WU1/WU2.
- **R5 - Número de ADR ocupado.** 0045 está libre; si otra rama lo toma, se renumera.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0045 como contrato de reproducibilidad, sin reemplazar el ADR 0034.
- **D2:** Aceptar que A42.1 y A42.2 están entregadas y que la épica continúa con A42.3-A42.7.
- **D3:** Implementar primero WU1 (manifiesto + fixture) antes de tocar presupuestos u compactación.
- **D4:** Priorizar WU3 (compactación) sobre WU4 si hay que cortar alcance: hoy la compactación aumenta el contexto y pierde turnos.
- **D5:** No cerrar #76 ni issues relacionados automáticamente.

## 12. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/context-packages-a42.md` | passed |
| Whitespace y alcance del worktree | Sí | `git diff --cached --check`; `git status --short --branch` | 4 archivos previstos |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed |

## 13. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A42.1: grafo de productores/consumidores, precedencia y procedencia; presupuesto | Auditoría A42.1 (`context-package-a42.md`) y §2-§6 de esta re-auditoría | Entregada (#169) |
| A42.2: fixture reproduce bloques y procedencia sin secretos; adaptador conserva comportamiento | ADR 0034 (contrato); WU1 (fixture dorado y M1-M2 byte-idéntico) | A42.2 entregada; WU1 |
| Épica: decisiones aplicables con ADR y alternativas | ADR 0034 y ADR 0045; §9 de la auditoría | Documental |
| Épica: unidades resueltas o descartadas justificadamente | §9 de la auditoría; §8 de este plan | Documental |
| Épica: compatibilidad y gobernanza, sin cierre automático | §6 de este plan; D5 | Documental |
