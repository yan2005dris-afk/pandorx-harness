# pandorx engineering docs

Documentación de Pandorx como producto de software: estado comprobado, prioridad
vigente, roadmap e ideas futuras no comprometidas.

La metodología vive en [`../pdd/`](../pdd/README.md) y los procesos del harness
en [`../process/`](../process/README.md). Los ADRs viven en
[`../decisions/`](../decisions/) y son compartidos por todo el producto.

**Nota:** este directorio **no** contiene planes de implementación. Un plan de un
work item vive en `pdd/<work-item>/plan.md` (ADR 0016), no acá.

## Documents

- [Project summary](./project-summary.md) — estado actual del producto.
- [Roadmap](./roadmap.md) — fases 0 a 5.
- [Inventario histórico de CLI y configuración](./cli-configuracion-estado.md) — snapshot previo no reconciliado con el árbol actual.
- [Ideas futuras no comprometidas](./futuro-no-comprometido.md) — posibilidades
  discutidas, separadas del estado y del roadmap aprobado.

## Architecture decision records

Los 16 ADRs, en [`../decisions/`](../decisions/):

| ADR | Decisión |
|---|---|
| [0001](../decisions/0001-platform-shape.md) | Un core con clientes TUI y desktop |
| [0002](../decisions/0002-skills-and-mcp.md) | Catálogo compartido de skills y perfiles MCP |
| [0003](../decisions/0003-claude-capability-materialization.md) | Materialización de capacidades de Claude |
| [0003](../decisions/0003-wails-desktop-application.md) | Deprecar Wails en favor de TUI y CLI |
| [0004](../decisions/0004-nestjs-backend-framework.md) | NestJS como framework del backend generado |
| [0005](../decisions/0005-planner-two-phase-reasoning.md) | Razonamiento en dos fases del Planner |
| [0006](../decisions/0006-deterministic-repo-inspector-and-agents-md.md) | Inspector determinista y materialización de `AGENTS.md` |
| [0007](../decisions/0007-native-embedded-project-memory-bbolt.md) | Memoria de proyecto embebida en bbolt |
| [0008](../decisions/0008-desktop-workspace-chat-tree-diff.md) | Workspace desktop: chat, árbol de archivos y diff |
| [0009](../decisions/0009-adaptive-architecture-wizard-question-tree.md) | Wizard de arquitectura adaptativa — árbol de preguntas |
| [0010](../decisions/0010-desktop-studio-chat-left-lineage-right.md) | Desktop Studio: chat a la izquierda, linaje a la derecha |
| [0011](../decisions/0011-chat-session-concurrent-agents.md) | Ejecución concurrente de agentes en una sesión de chat |
| [0012](../decisions/0012-external-agent-registry-and-detection.md) | Registro de agentes externos, detección de solo lectura |
| [0013](../decisions/0013-folder-structure-bounded-contexts.md) | Estructura de carpetas: bounded contexts con tres slots |
| [0014](../decisions/0014-adaptive-architecture-wizard-provenance.md) | Wizard: etapas resueltas con proveniencia registrada |
| [0015](../decisions/0015-delegation-mcp-server-and-global-catalog.md) | Delegación por MCP y catálogo global por máquina |
| [0016](../decisions/0016-pdd-plan-driven-development.md) | PDD es la metodología y tiene un solo árbol de artefactos |
| [0025](../decisions/0025-explicit-record-relations.md) | Relaciones tipadas entre memoria de proyecto y conocimiento global |

> **Deuda conocida:** hay dos ADR numerados `0003`
> ([materialización de Claude](../decisions/0003-claude-capability-materialization.md)
> y [Wails](../decisions/0003-wails-desktop-application.md)). No se renumeraron
> porque otros documentos ya los citan por número; renumerar es un work item
> propio con sus referencias.

## Documentation rules

- Record decisions that affect more than one package or interface.
- Prefer short ADRs with explicit status, context, decision, and consequences.
- Update the roadmap when a decision changes sequencing or scope.
- Keep implementation-specific details in package documentation and tests.
- Un plan de implementación no vive acá: vive en `pdd/<work-item>/plan.md`.

## Current status

See [Estado actual de Pandorx](./project-summary.md) for the current CLI/TUI
surfaces and [Roadmap](./roadmap.md) for the active priority. This index does
not duplicate implementation status, which can drift from the code.
