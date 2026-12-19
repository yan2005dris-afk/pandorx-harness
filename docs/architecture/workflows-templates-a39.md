# Workflows y plantillas versionadas (A39.1)

- **Estado:** Propuesta de auditoría (sin código de producción; el contrato se propone en [ADR 0043](../decisions/0043-versioned-flow-templates.md))
- **Fecha:** 2026-12-18
- **Base observada:** `origin/develop` en `d92c350` (worktree `.pandorx/worktrees/a39-workflows-audit`, rama `feat/a39-workflows-audit`)
- **Épica:** [#73 - A39 Workflows y plantillas versionadas](https://github.com/yan2005dris-afk/pandorx-harness/issues/73)
- **Entradas:** auditorías [A35](versioned-refinement-a35.md), [A36](execution-run-a36.md), [A38](human-checkpoints-a38.md), [A40](authorization-boundaries-a40.md), [A42](context-package-a42.md); ADR 0033, 0034, 0039, 0040, 0041, 0042
- **Plan y evidencia:** [`pdd/progress/workflows-templates-a39.md`](../../pdd/progress/workflows-templates-a39.md)

A39 pide inventariar el flujo **Direct/Governed** y las decisiones existentes (A39.1) y
definir una **plantilla versionada de un flujo existente** (A39.2), sin crear un motor
genérico. "Workflow" no es un tipo del dominio: el nombre real es `FlowSpec`, y
"plantilla" cubre hoy varias familias distintas que este documento separa.

## Resumen

- Un workflow es un `FlowSpec` YAML o construido en código. Hay tres entradas cableadas
  (YAML del CLI, flow PDD de la TUI y flow delegado), el chat por YAML sin cablear y el
  diseño inicial; ninguna guarda la identidad del contenido: el lineage solo fija
  `FlowName` (`internal/orchestration/domain/lineage.go:39`).
- "Direct" no es una plantilla: es un flag de ejecución (`DirectFulfillment`) que se
  persiste en la configuración, pero solo lo consume un servicio sin cablear y lo fuerza
  el diseño inicial. El flujo gobernado cableado es `pdd` (`cmd/pandorx/setup_flow.go:183-204`).
- El versionado ya existe para capacidades, configuración congelada, propuestas y
  esquemas SQLite; no existe para la plantilla de flujo, sus prompts ni el documento PDD
  generado. A42/ADR 0034 es dueño del ensamblado de prompts, así que A39 versiona la
  plantilla como unidad, no la composición.
- A39.1 queda resuelta por esta auditoría. A39.2 se confirma y se acota a identidad,
  fijación en la instancia y fixture de compatibilidad: 3 WUs, sin registro ni tabla nueva.

## 1. Lo que ya existe

### 1.1 Entradas de workflow y una sola máquina de ejecución

- **YAML del usuario.** `pandorx run --flow <file>` carga con `LoadFlowSpec`
  (`internal/orchestration/domain/flow.go:259-265`; `internal/orchestration/adapters/cli/cli_run.go:92,215`)
  y reanuda con `--lineage` (`cli_run.go:220`). `FlowSpec` declara nombre, providers, steps,
  lentes, `review_plan`, presupuesto y perfiles de dominio (`flow.go:40-54`); `Validate`
  impone un orquestador, al menos un implementer y un reviewer con lentes
  (`flow.go:70-235`).
- **Flujo PDD de la TUI.** Es código, no archivo: `pddFlowSpec` arma
  orchestrator → planner → implementer → reviewer con prompts inline y las cinco lentes
  (`cmd/pandorx/setup_flow.go:183-204`), y `setupFlowRunner` lo ejecuta con el ledger de
  aprobaciones y el proyector de refinamiento (`setup_flow.go:92-103`).
- **Flujo delegado.** Se sintetiza por corrida con `delegatedFlowSpec`
  (`internal/orchestration/app/run_flow/run_delegated.go:893-920`): worker implementer +
  reviewer, nombre `delegate:<rol>` (`internal/orchestration/app/delegate/service.go:688`).
- **Chat por YAML.** `send_message` carga un `FlowPath` (`internal/chat/app/send_message/service.go:113,293`),
  pero `NewService` solo lo construyen pruebas (`service_test.go:68,189,236`): la ruta no
  está cableada en producción.
- **Diseño inicial.** Reutiliza el step orchestrator del flow PDD y fuerza
  `DirectFulfillment` (`internal/orchestration/app/run_flow/initial_design.go:15-25,111`).

### 1.2 Direct frente a Governed: un flag, no una plantilla

- `DirectFulfillment` salta implementer y reviewer y sella el lineage en `approved` con
  el único step del orquestador (`internal/orchestration/app/run_flow/types.go:70-76`;
  `service.go:918-988`).
- Se persiste como `RoleAssignments.DirectFulfillment`
  (`internal/governance/domain/config.go:65-73`), la TUI lo muestra y lo conserva al
  guardar (`internal/orchestration/adapters/tui/models.go:94-97`;
  `models_selection.go:277`) y `project status` lo imprime (`cmd/pandorx/project_status_cmd.go:198,300`).
- En el árbol, el único consumidor es `send_message` (sin llamador de producción,
  `service.go:314`) y el diseño inicial, que lo fuerza (`initial_design.go:111`).
  `pandorx run` y la ruta formal de la TUI no lo leen: el "modo directo" configurable es
  hoy inerte, y no hay toggle en la interfaz (solo se preserva el valor leído).

### 1.3 Familias de plantillas y qué las versiona

| Familia | Representación | Identidad/versión hoy | Se fija en la instancia |
|---|---|---|---|
| Flow YAML | `FlowSpec` (`flow.go:40-54`) | Ninguna: solo `name` | Solo `FlowName` |
| Flow PDD integrado | `pddFlowSpec` (`setup_flow.go:183-204`) | Ninguna: `name: "pdd"` | Solo `FlowName` |
| Flow delegado | `delegatedFlowSpec` (`run_delegated.go:893-920`) | Ninguna: `delegate:<rol>` | Solo `FlowName` |
| Prompt de step | Constante Go o `prompt_template` YAML (`internal/orchestration/domain/prompt_templates.go:5-69`; `review_lineage.go:24-31`) | Ninguna | `PromptHash`, que casi siempre hashea la referencia o la tarea (A42; `service.go:874-896`) |
| Perfil de dominio | `pandorx.profile/v1` (`internal/orchestration/domain/profile.go:11,23-43`) | Schema, sin versión | No: es contexto, no identidad de despacho |
| Perfil de agente/capacidades | `AgentProfile`/`Skill`/`MCPServer` con `id`+`version` (`internal/governance/domain/capability.go:125-137`) | Sí | `ResolvedCapabilities` en el lineage (`lineage.go:96-99`) |
| Documento PDD (task/plan) | Render Go de `plan_scaffold` (`internal/pdd/app/plan_scaffold/service.go:137-277`) | Ninguna | `Revision:` CAS del documento vivo (ADR 0033) |
| Configuración congelada | `FrozenConfig` por step (`internal/orchestration/domain/frozen_config.go:14-47`) | `pandorx.delegation.config/v1` | `ConfigHash` en el lineage (`lineage.go:119-121,195-209`) |
| Config de máquina | JSON (`internal/governance/domain/config.go:76-129`) | `schema_version: 1` (`config.go:28-30,400-414`) | N/A |
| Esquema SQLite | Migraciones del workspace | `schema_migrations` v21 (`internal/shared/platform/sqlite/engine.go:24`) | N/A |
| Hooks/manifiestos | Bloques gestionados (`internal/governance/app/apply_hooks/templates.go`) | Ninguna | N/A |

### 1.4 Qué fija hoy una instancia

- El lineage guarda `FlowName` (`lineage.go:39`), que se persiste en `lineages.flow_name`
  (`internal/shared/platform/sqlite/schema_workspace.go:8-17`) y en el payload JSON.
- El recibo usa `PolicyHash: digestFlowName(l.FlowName)` (`lineage.go:605,720-723`): es el
  hash del **nombre**, no de la política ni del contenido del flow.
- `FrozenConfig` fija rol, provider, modelo, skills, capacidades, lentes, presupuesto,
  timeout, rama, política PDD y revisión obligatoria (`frozen_config.go:14-47`), pero **no**
  el `prompt_template` del step.
- A35 fija propuestas y aprobaciones (ADR 0039); A36 fija revisión de tarea y
  configuración en el `ExecutionRun` (ADR 0040); A38 fija la identidad del checkpoint
  humano (ADR 0042). Ninguna fija la plantilla que produjo el flow.

## 2. Brechas

| ID | Brecha | Evidencia | Impacto | Dueño |
|---|---|---|---|---|
| G1 | `FlowSpec` no tiene `schema` ni `version`: el formato es "v0.1" solo en un comentario | `flow.go:22,40-54` | No hay identidad declarada de la plantilla | A39.2 |
| G2 | El lineage fija solo el nombre; `PolicyHash` hashea el nombre | `lineage.go:39,605,720-723` | El recibo no atestigua qué plantilla corrió | A39.2 |
| G3 | Reanudar compara nombre y tarea, no contenido | `service.go:748` | Editar el YAML cambia una instancia en curso sin aviso | A39.2 |
| G4 | No hay hash canónico ni fixture dorado; el test de ejemplos afirma frases del prompt, no identidad | `example_flows_contract_test.go:10-64` | Una versión publicada puede mutar en silencio | A39.2 |
| G5 | Los flows integrados son código: un cambio redefine el mismo nombre | `setup_flow.go:183-204`; `run_delegated.go:893-920` | Deriva invisible entre binarios que reanudan el mismo lineage | A39.2 |
| G6 | El toggle Direct se persiste pero no lo consume ninguna ruta cableada; la distinción es implícita | `initial_design.go:111`; `send_message/service.go:314` | Se documenta un modo que no se ejecuta | A39.1 |
| G7 | La ruta de chat por YAML no está cableada | `send_message/service.go:35`; `service_test.go:68` | No hay instanciación de plantilla por chat que versionar | A37/A39.1 |
| G8 | Los perfiles de dominio declaran schema pero no versión; los embebidos cambian con el binario | `profile.go:11,23-43`; `internal/orchestration/adapters/embed/profile_catalog_embed.go:38-61` | El contexto del proyecto no tiene identidad reproducible | Inventario |
| G9 | Las plantillas de documentos PDD son Go fijo sin versión de plantilla | `plan_scaffold/service.go:137-277` | El documento versiona su contenido, no la plantilla que lo generó | A33/A35 |
| G10 | La identidad de los prompts pertenece a A42/ADR 0034 y no existe todavía | `prompt_templates.go:5-69`; ADR 0034; `context-package-a42.md:14-25` | Duplicar el manifiesto de contexto si A39 versiona prompts por separado | A42 |

## 3. Disposición de las unidades candidatas

**A39.1 - Confirmada; resuelta por esta auditoría.** El mapa de entradas, puntos de
extensión y permisos está arriba: flow YAML, flow PDD integrado, flow delegado, diseño
inicial directo y chat sin cablear. La autorización no cambia con el versionado: el
guardarraíl de rol (`RequireParentOrchestrator`, `delegated_context.go:21-27`) y la
política de delegación siguen siendo la frontera (A40). No se crea plantilla nueva ni
motor genérico.

**A39.2 - Confirmada y acotada.** Es necesaria porque una instancia en curso no puede
distinguir la plantilla que empezó de la que el archivo o el binario ofrecen ahora
(G2/G3/G5). Se limita a: identidad `(schema, name, version)` + hash canónico, fijación en
el lineage, deriva tipada al reanudar, fixture versionado del flujo PDD existente y prueba
de que la aprobación obligatoria sigue aplicándose. 3 WUs.

**Descartado:**

- Un registro, catálogo o tabla `flow_templates`: no hay consumidor que lo pida y
  contradice "ningún motor genérico por defecto" (épica #73).
- Versionar por separado cada `prompt_template`: A42/ADR 0034 es dueño del paquete de
  contexto; el hash del flow ya cubre el texto embebido.
- Versionar los documentos PDD (`plan_scaffold`): su ciclo de vida es la revisión del
  documento vivo de A33/A35, no una plantilla ejecutable.
- Versionar los perfiles de dominio: son contexto de proyecto; lo que se despacha ya fija
  `ResolvedCapabilities` con versión.
- Actualizar automáticamente instancias en curso a la última versión.
- Cerrar issues automáticamente.

## 4. Lo que A39 no debe duplicar

- **A35 / ADR 0039:** propuestas numeradas, ledger de aprobaciones y proyección a la
  revisión de tarea. A39 fija la plantilla; no decide propuestas ni aprueba nada.
- **A36 / ADR 0040:** `ExecutionRun`, revisión congelada y `FrozenConfig` por despacho.
  A39 complementa lo que falta en `FrozenConfig` (el prompt del step), no lo reemplaza.
- **A37 / ADR 0041:** identidad de conversación y sesión de chat.
- **A38 / ADR 0042:** identidad y respuesta de checkpoints humanos.
- **A42 / ADR 0034:** composición, procedencia y presupuesto del prompt. A39 versiona la
  plantilla como unidad; A42 versiona el manifiesto de lo que se compone con ella.
- **A33/A34:** revisión y CAS del documento PDD; la plantilla generada no es un segundo
  contador de revisión.
- **A40:** autorización. La fijación de versión es integridad, no permiso.

## 5. Límites

- Auditoría de código y documentos en la base citada; se ejecutaron solo las pruebas de
  `internal/orchestration/domain`, `internal/pdd/app/plan_scaffold` y
  `internal/chat/app/send_message` (en verde). No se invocaron providers ni procesos.
- La afirmación "sin llamador de producción" para `send_message` se verificó por búsqueda
  del constructor en el árbol, no por un grafo de llamadas.
- No se midió comportamiento entre plataformas.

## Fuentes

- `internal/orchestration/` (`domain/flow.go`, `domain/lineage.go`, `domain/profile.go`, `domain/prompt_templates.go`, `domain/frozen_config.go`, `app/run_flow/`, `app/delegate/`, `adapters/{cli,tui,embed}/`); `internal/governance/` (`domain/`, `app/apply_hooks/`); `internal/pdd/app/plan_scaffold/`; `internal/shared/platform/sqlite/`; `cmd/pandorx/setup_flow.go`; `internal/chat/app/send_message/`
- `examples/{claude,hybrid,mock,frontend,codex,agy}-flow/plan.yaml`; ADR 0033, 0034, 0039, 0040, 0041, 0042; `docs/architecture/{versioned-refinement-a35.md,execution-run-a36.md,human-checkpoints-a38.md,authorization-boundaries-a40.md,context-package-a42.md}`
