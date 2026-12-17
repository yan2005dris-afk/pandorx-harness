# Plan: Audit prompt builder, compaction and budget (A42.1)

Status: progress

## 1. Descripción y alcance

Auditar el contexto que pandorx entrega al modelo en la base de `develop`, con criterio de la unidad A42.1 de la épica [#76](https://github.com/yan2005dris-afk/pandorx-harness/issues/76): grafo de productores/consumidores, precedencia y procedencia, y dónde se aplica cada presupuesto.

La base observada es `develop` en `98f4c986204b232ba739e119bf3d115dc8abdb33`. El trabajo es documental y read-only: no modifica código de producción, no ejecuta providers ni tests, no abre bases reales del usuario.

Entregables:
- `docs/architecture/context-package-a42.md` — auditoría con hallazgos, grafo, precedencia/procedencia, mapa de presupuestos, riesgos y límites.
- `pdd/tasks/context-package-audit-a42.md` — ticket de la unidad.
- Este documento — plan vivo y evidencia.

Fuera de alcance: implementar un manifiesto de paquete de contexto, conectar o retirar `context_mgmt/app/*`, cambiar presupuestos, providers, esquema o comportamiento. A42.2 y A43.1 quedan como decisiones de seguimiento, no como trabajo de este PR.

Tamaño estimado: M (~150-400 líneas de documentación).
Estrategia de entrega: Un PR documental a `develop`, con máximo de 600 líneas frente a su base inmediata, sin cambios de producción.

## 2. Dependencias previas

- A01 (#27) cerrada: caracterización del runtime en `docs/architecture/runtime-characterization-v1.md`, que ya declara los presupuestos como área parcial y pendiente.
- A31.1 (#65): auditoría de ownership del runtime; este trabajo reutiliza su método documental y su distinción entre hecho de código, cobertura por tests y arquitectura objetivo.
- No depende de A42.2: esta auditoría es su entrada.
- A43.1 (épica #77) depende de A42.1; este mapa de presupuestos es evidencia parcial para esa unidad.

## 3. Specs numeradas

- **S1 — Productores y consumidores:** mapear cada bloque que llega al modelo (tarea, plantilla, perfil de proyecto, memoria recuperada, conocimiento técnico, salida previa, mandato de lente, capacidades, historial de chat, sesión de proveedor) con productor, consumidor y archivo:línea; separar rutas vivas de componentes sin consumidor de producción.
- **S2 — Precedencia y procedencia:** documentar el orden de concatenación por rol, la sustitución de variables de plantilla, el comportamiento cuando falta una fuente y qué procedencia se registra (StepRecord, Lineage, CompactionEvent) frente a la que se pierde.
- **S3 — Presupuestos:** tabular cada límite de contexto/tokens con valor, punto de aplicación, alcance y clasificación medido/estimado/declarado.
- **S4 — Riesgos y seguimiento:** registrar truncados silenciosos y pérdidas de procedencia; confirmar o descartar A42.2 y alimentar A43.1; no proponer implementación.

## 4. Contrato de entrada

Código y tests del worktree en `feat/audit-context-package-a42` sobre `origin/develop` en `98f4c98`. Issue #76 leída completa. Épicas relacionadas #70 (A36) y #77 (A43) consultadas solo para estado de dependencias. No se requiere credencial ni servicio externo.

## 5. Contrato de salida

Un documento de arquitectura Markdown con hallazgos citados por archivo:línea, diagrama de productores/consumidores, tabla de precedencia, tabla de variables de plantilla, mapa de presupuestos, riesgos, tests a consultar, decisión de seguimiento y límites. El PDD conserva la evidencia de comandos y la decisión. Solo documentación.

## 6. Seguridad y resiliencia

Auditoría read-only del código, documentos y tests existentes. No ejecutar providers ni workers, no abrir bases reales, no manipular procesos ni crear fixtures persistentes. No se leen secretos: las referencias son a archivos y líneas del repositorio.

- Destructive Testing Plan:
  No destructive tests. Read-only inspection only; do not access the user's SQLite databases, launch runtime processes, or create persistent resources.

## 7. Archivos afectados

- `docs/architecture/context-package-a42.md` — auditoría (nuevo).
- `pdd/tasks/context-package-audit-a42.md` — ticket de la unidad (nuevo).
- `pdd/progress/context-package-audit-a42.md` — este plan/evidencia (nuevo).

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

La auditoría distingue hechos de source de cobertura indicada por nombres de tests. No crea requisito de manifiesto ni cambia comportamiento; la confirmación de A42.2 es una decisión de necesidad de diseño, no una propuesta de implementación.

## 9. Memoria y decisiones

- `pandorx memory search` no estuvo disponible en este worktree; no se registraron ni consultaron decisiones de proyecto. Los hallazgos se basan en lectura de código y tests citados.
- Decisión A42.1: A42.2 se confirma como unidad de diseño; A43.1 se confirma y recibe el mapa de presupuestos. No se propone implementación.
- Se conserva la épica #76 abierta y no se cierra ninguna issue relacionada.
