# Plan: Audit and versioned manifest of the context package (A42.1-A42.2)

Status: progress

## 1. Descripción y alcance

Auditar el contexto que pandorx entrega al modelo en la base de `develop`, con criterio de la unidad A42.1 de la épica [#76](https://github.com/yan2005dris-afk/pandorx-harness/issues/76): grafo de productores/consumidores, precedencia y procedencia, y dónde se aplica cada presupuesto.

La unidad A42.2 continúa este plan el 2026-12-17: define el manifiesto versionado de un paquete de contexto en `docs/decisions/0034-context-package-manifest.md`, sin implementarlo ni tocar código de producción. La unidad A42.2 envuelve la ruta viva (`internal/orchestration/app/run_flow` y su composición por rol); la compactación del chat TUI y el cableado o retirada de `context_mgmt/app/*` quedan en unidades aparte.

La base observada es `develop` en `98f4c986204b232ba739e119bf3d115dc8abdb33`. El trabajo es documental y read-only: no modifica código de producción, no ejecuta providers ni tests, no abre bases reales del usuario.

Entregables:
- `docs/architecture/context-package-a42.md` — auditoría con hallazgos, grafo, precedencia/procedencia, mapa de presupuestos, riesgos y límites (A42.1).
- `docs/decisions/0034-context-package-manifest.md` — ADR del manifiesto versionado (A42.2).
- `pdd/tasks/context-package-audit-a42.md` — ticket de la unidad.
- Este documento — plan vivo y evidencia.

Fuera de alcance: implementar el manifiesto (A42.2 lo define, no lo implementa), conectar o retirar `context_mgmt/app/*`, compactar el chat TUI, cambiar presupuestos, providers, esquema o comportamiento. A43.1 queda como decisión de seguimiento.

Tamaño estimado: M (~150-400 líneas de documentación por unidad; A42.1 entregada, A42.2 ~300-450).
Estrategia de entrega: Un PR documental por unidad a `develop`, con máximo de 600 líneas frente a su base inmediata, sin cambios de producción.

## 2. Dependencias previas

- A01 (#27) cerrada: caracterización del runtime en `docs/architecture/runtime-characterization-v1.md`, que ya declara los presupuestos como área parcial y pendiente.
- A31.1 (#65): auditoría de ownership del runtime; este trabajo reutiliza su método documental y su distinción entre hecho de código, cobertura por tests y arquitectura objetivo.
- No depende de A42.2: esta auditoría es su entrada.
- A43.1 (épica #77) depende de A42.1 y consume el contrato definido en A42.2; este mapa de presupuestos es evidencia parcial para esa unidad.

## 3. Specs numeradas

- **S1 — Productores y consumidores:** mapear cada bloque que llega al modelo (tarea, plantilla, perfil de proyecto, memoria recuperada, conocimiento técnico, salida previa, mandato de lente, capacidades, historial de chat, sesión de proveedor) con productor, consumidor y archivo:línea; separar rutas vivas de componentes sin consumidor de producción.
- **S2 — Precedencia y procedencia:** documentar el orden de concatenación por rol, la sustitución de variables de plantilla, el comportamiento cuando falta una fuente y qué procedencia se registra (StepRecord, Lineage, CompactionEvent) frente a la que se pierde.
- **S3 — Presupuestos:** tabular cada límite de contexto/tokens con valor, punto de aplicación, alcance y clasificación medido/estimado/declarado.
- **S4 — Riesgos y seguimiento:** registrar truncados silenciosos y pérdidas de procedencia; confirmar o descartar A42.2 y alimentar A43.1; no proponer implementación.

## 4. Contrato de entrada

Código y tests del worktree en `feat/audit-context-package-a42` sobre `origin/develop` en `98f4c98`. Issue #76 leída completa. Épicas relacionadas #70 (A36) y #77 (A43) consultadas solo para estado de dependencias. No se requiere credencial ni servicio externo.

## 5. Contrato de salida

Un documento de arquitectura Markdown con hallazgos citados por archivo:línea, diagrama de productores/consumidores, tabla de precedencia, tabla de variables de plantilla, mapa de presupuestos, riesgos, tests a consultar, decisión de seguimiento y límites (A42.1) y, para A42.2, un ADR en `docs/decisions/` con el contrato del manifiesto, las alternativas descartadas y los criterios de migración. El PDD conserva la evidencia de comandos y la decisión. Solo documentación.

## 6. Seguridad y resiliencia

Auditoría read-only del código, documentos y tests existentes. No ejecutar providers ni workers, no abrir bases reales, no manipular procesos ni crear fixtures persistentes. No se leen secretos: las referencias son a archivos y líneas del repositorio.

- Destructive Testing Plan:
  No destructive tests. Read-only inspection only; do not access the user's SQLite databases, launch runtime processes, or create persistent resources.

## 7. Archivos afectados

- `docs/architecture/context-package-a42.md` — auditoría (nuevo, A42.1).
- `docs/decisions/0034-context-package-manifest.md` — ADR del manifiesto (nuevo, A42.2).
- `pdd/tasks/context-package-audit-a42.md` — ticket de la unidad (actualizado).
- `pdd/progress/context-package-audit-a42.md` — este plan/evidencia (actualizado).

## 8. Evidencia

S1/S2: La ruta viva del chat conversacional compone `conversationalPrompt` + `capabilitySentence` y reenvía como máximo 20 mensajes de historial (`internal/orchestration/adapters/tui/chat_conversation.go:37-42,53-55,65-84`; `cmd/pandorx/setup_chat.go:96-108`). La ruta de flujo compone por rol con concatenación de plantilla, perfil de proyecto, bloque de memoria, referencia de salida previa y mandato de lente (`internal/orchestration/app/run_flow/service.go:1209-1276,1278-1355,1733-1823,1900-2010`; `review_lenses.go:36-141`). `context_mgmt/app/prompt` y `context_mgmt/app/compaction` no tienen consumidor de producción; solo `context_mgmt/domain` se importa desde recall y main (`internal/project/app/recall/service.go:10,54,63`; `cmd/pandorx/main.go:31,161,209`).

S2: La precedencia es posicional y difiere por rol (perfil→memoria→plantilla en orchestrator/planner; memoria→plantilla en implementer/correction; mandato→plantilla en reviewer). `renderPrompt` deja literales las variables desconocidas (`service.go:2260-2269`). `previous_output` significa referencia, findings o contenido según el paso (`types.go:169`; `service.go:1937-1947`; `examples/claude-flow/plan.yaml:72,98`). La procedencia durable es por step (`PromptHash`, tokens/costo con flags en `internal/orchestration/domain/receipt.go:87-121`) y por lineage para memoria (`lineage.go:114-171`); no hay manifiesto por bloque y el prompt no se persiste.

S3: Se inventariaron presupuestos de inyección (memoria 1200→750/1000; candidatos 50/5; historial 20), disparo de compactación (70% de la ventana del catálogo), gates post-hoc (tokens/costo del flow solo en el loop de corrección; 200 líneas de corrección; 400 de diff), truncamientos (200 líneas por archivo en destilación; 16 KiB en spans; snippets de UI) y cuatro estimadores de tokens distintos. El detalle con archivo:línea está en `docs/architecture/context-package-a42.md`.

S4: A42.2 se confirma: no existe un paquete/manifiesto único y la procedencia no permite reconstruir un prompt; sus identificadores de esquema ya existen sin consumidor. A43.1 se confirma y queda parcialmente alimentada por el mapa de presupuestos; todavía debe cubrir recursos de proceso/proyecto y clasificar medido/estimado/desconocido. No se confirma trabajo de implementación sobre cache breakpoints ni compactación, porque no tienen consumidor de producción.

| Specs | Required | State | Exact command | Exit/result and observed output | Output link |
|---|---:|---|---|---|---|
| S1 | yes | passed | `pandorx code outline internal/context_mgmt/app/prompt/builder.go --max-results 50` | 0; 23 símbolos AST (`PromptBuilder`, `Build`, `EstimateTokens`...), sin llamador externo. | `internal/context_mgmt/app/prompt/builder.go` |
| S1 | yes | inconclusive | `pandorx code lookup PromptBuilder` | 0; `{"results":[],"count":0}`. Se amplió con `rg` y lectura directa. | Inline |
| S1 | yes | inconclusive | `pandorx code navigate references internal/context_mgmt/app/prompt/builder.go --line 83 --column 6` | 0; `{"status":"disabled","locations":null}`. Se amplió con `rg`. | Inline |
| S1/S2 | yes | passed | `rg -n "context_mgmt/app\|context_mgmt/domain" --glob '*.go'` | 0; solo imports de `context_mgmt/domain` en `recall/service.go:10` y `cmd/pandorx/main.go:31`; ningún import de `app/*`. | Inline |
| S1 | yes | passed | `rg -n "NewPromptBuilder\|NewDeterministicCompactor" --glob '*.go'` | 0; solo definiciones y `_test.go`; cero llamadores de producción. | Inline |
| S1 | yes | passed | `rg -n "send_message\\.NewService" --glob '*.go'` | 0; solo `service_test.go`; el adaptador SQLite implementa el puerto, no construye el servicio. | Inline |
| S1 | yes | passed | `rg -n -i "compact" internal/orchestration/adapters/tui cmd/pandorx --glob '*.go'` | 0; solo banner compacto y plan JSON compacto; ninguna compactación de chat cableada. | Inline |
| S3 | yes | passed | `rg -n "budgetTokens\|DefaultRecallTokenBudget\|contextRecallBudgetTokens\|contextTotalBudgetTokens" --glob '*.go'` | 0; 1200 en `run_flow/port.go:86`, topes 750/1000 en `cmd/pandorx/main.go:149-151,226-227`. | Inline |
| S2-S4 | no | not_run | Tests | No ejecutados según el alcance read-only. Referencias fuente en `docs/architecture/context-package-a42.md`. | N/A |
| S4 | no | inconclusive | `pandorx memory search "A42 context package prompt compaction token budget"` | Sin base de proyecto inicializada en el worktree (`database not found`); no se consultó decisión previa. | Inline |

La auditoría A42.1 distingue hechos de source de cobertura indicada por nombres de tests. No creó requisito de manifiesto ni cambió comportamiento; la confirmación de A42.2 fue una decisión de necesidad de diseño, no una propuesta de implementación. La unidad A42.2 (§10) es la que define el contrato, sin implementarlo.

## 9. Memoria y decisiones

- `pandorx memory search` no estuvo disponible en este worktree; no se registraron ni consultaron decisiones de proyecto. Los hallazgos se basan en lectura de código y tests citados.
- Decisión A42.1: A42.2 se confirma como unidad de diseño; A43.1 se confirma y recibe el mapa de presupuestos. No se propone implementación.
- Decisión A42.2: se acepta el ADR 0034. El manifiesto `pandorx.context_package/v1` pertenece a la ruta viva; precedencia global única; `previous_output` siempre referencia; un dueño de presupuestos; conocimiento técnico con tope de 1000 tokens. Sin cambios de producción; el requisito de `PromptHash` completo queda para A44.
- Se conserva la épica #76 abierta y no se cierra ninguna issue relacionada.

## 10. Unidad A42.2 — Manifiesto versionado de un paquete de contexto

Status: completada el 2026-12-17, pendiente de review. Entrega: `docs/decisions/0034-context-package-manifest.md`.

### 10.1 Alcance

Define el contrato del manifiesto que envuelve la ruta viva (`run_flow` y su composición por rol), sin implementarlo. Fuera de alcance: cablear o retirar `context_mgmt/app/*` (unidad aparte), la compactación del chat TUI, y la corrección de `PromptHash` (requisito registrado para A44). El presupuesto del conocimiento técnico sí entra: se define su límite y punto de aplicación.

### 10.2 Specs

- **S5 — Esquema versionado:** bloques con rol, fuente, presupuesto aplicado, truncamiento y hash; invariante de reconstrucción; identidad estable `package_id` y `prompt_hash` separado.
- **S6 — Precedencia y variables:** rango global único de 13 slots; cada rol declara un subconjunto; `previous_output` es referencia; placeholders tipados y sin fuga silenciosa.
- **S7 — Presupuestos y esquemas:** dueño único, prevención de doble conteo y bypass, tope del conocimiento técnico, relación con `pandorx.prompt/v1`, `pandorx.compaction/v1` y `pandorx.context_mgmt/v1`.
- **S8 — Compatibilidad y siguientes unidades:** migración M0-M4, interfaz con A36.1 y criterios para A43.1/A44.

### 10.3 Decisiones registradas

- **D1 (humano):** el manifiesto envuelve la ruta viva `run_flow`, no solo `context_mgmt`.
- **D2 (humano):** la compactación del chat TUI queda fuera de la unidad.
- **D3 (humano):** el conocimiento técnico sí entra; límite de 1000 tokens por paquete aplicado en su productor (`docretriever`), separado de los 1000 de memoria.
- **D4 (humano):** `PromptHash` = hash del prompt entero se registra como requisito para A44; no se corrige aquí.
- **D5:** esquema `pandorx.context_package/v1` con invariante de reconstrucción y `package_id` determinista; `prompt_hash` es el hash del prompt exacto.
- **D6:** un rango global de precedencia; cada rol declara un subconjunto; la colocación en el template gana al slot y el manifiesto registra `placement`.
- **D7:** `previous_output` es siempre referencia; el contenido usa nombres explícitos (`previous_diff`, `reviewer_findings`, `plan_output`); `correction_context` existe solo como compatibilidad.
- **D8:** el ensamblador es dueño del plan de presupuestos y del total; la fuente aplica su tope y reporta; un contador por paquete; los conteos del proveedor no gobiernan.
- **D9:** no se renombra ni retira ningún esquema existente; `pandorx.prompt/v1` queda como artefacto interno sin consumidor de producción.
- **D10:** migración M0-M4 con prompts byte-idénticos hasta M2; cambios declarados en M3 (conocimiento) y M4 (placeholders y `previous_output`).

### 10.4 Evidencia

| Specs | Required | State | Exact command | Exit/result and observed output | Output link |
|---|---:|---|---|---|---|
| S5-S8 | yes | passed | `gh issue view 76` | 0; épica A42 con las unidades candidatas y el criterio de A42.2. | Issue #76 |
| S5-S8 | yes | passed | Lectura completa de `docs/architecture/context-package-a42.md` | 153 líneas; 15 hallazgos, grafo, precedencia, mapa de presupuestos, riesgos R1-R10 y decisión de seguimiento. | `docs/architecture/context-package-a42.md` |
| S5-S8 | yes | passed | Lectura de `internal/context_mgmt/{app/prompt,app/compaction,domain}` y de las funciones de rol de `run_flow` | 0; los tres ids de esquema y la composición por rol contrastados con el código en la base 98f4c98. | Inline en el ADR 0034 |
| S5-S8 | yes | passed | `python3` (parseo del bloque JSON del ADR) | 0; 1 bloque JSON, válido. | `docs/decisions/0034-context-package-manifest.md` |
| S5-S8 | yes | passed | `pandorx pdd validate plan pdd/progress/context-package-audit-a42.md --strict` | 0; "Plan ... satisfies canonical PDD structure (7 sections present and ordered)". | Inline |
| S5-S8 | yes | passed | `git status --short` | 0; `M` plan, `M` ticket y `??` ADR 0034; sin código de producción. | Inline |

### 10.5 Unidades que quedan confirmadas para después

- **A42.3 (implementación del manifiesto):** no existe como issue; requiere PDD propio y debe entregar el fixture dorado, el validador y la migración M1-M2 con prompts byte-idénticos.
- **Unidad aparte (cableado o retirada de `context_mgmt/app/*`):** pendiente; el ADR 0034 no la decide.
- **A43.1 (épica #77):** confirmada; consume `budget_plan`/`totals` y posee los gates y los recursos no-prompt.
- **A36.1 (épica #70):** sin issue creada; el ADR 0034 define la interfaz que debe cumplir.
- **A44:** registra el requisito de `PromptHash` completo.
