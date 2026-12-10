# ADR 0010: Iteración 2 del Desktop Studio — Chat a la Izquierda, Linaje a la Derecha

- **Status:** Proposed
- **Date:** 2026-10-18
- **Supersedes:** none
- **Builds on:** ADR 0003 (Wails desktop framework), ADR 0008 (three-pane desktop studio)

## Context

El PR #1 (`feat/ui-glassmorphism-gobernanza`) consolidó el layout del desktop como **sidebar de navegación + main content**. La sidebar es estrictamente de tabs (Ejecutar / Gobernanza / Configuración / Catálogo); no hay conversación, no hay linaje en vivo.

El usuario plantea una iteración posterior: el chat conversacional con el orquestador a la **izquierda** y un panel lateral **colapsable a la derecha** que muestre la trazabilidad/linaje (JSON de StepRecords, diffs del implementador, veredicto del reviewer, recibo criptográfico sellado).

## Rationale

1. **Separación de propósitos.** El chat es prosa + intención; el linaje es técnico y de auditoría. Mezclar JSONs en la conversación mata el scroll y rompe el ritmo conversacional.
2. **Carga cognitiva.** Un linaje de pandorx con 4 lentes + corrección excede cómodamente 2000 líneas de JSON. Inline en el chat es ilegible.
3. **Patrón conocido.** Slack/Discord (conversación por sección) + VS Code / Chrome DevTools (panel lateral colapsable). El usuario ya opera con ese modelo mental.

## Open Decisions (todavía sin resolver)

1. **Ubicación de las tabs actuales (Ejecutar / Gobernanza / Configuración / Catálogo).** Opciones:
   - Sub-sidebar angosta con iconos junto al chat (estilo VS Code).
   - Top-bar horizontal sobre el chat (estilo Slack).
   - Comandos slash dentro del chat (estilo ChatGPT).
2. **Motor del chat conversacional.** Persistencia en `.pandorx/chat.json` vs bbolt; streaming de eventos desde Wails vs polling; wrapper sobre `App.RunFlow` vs agente conversacional independiente.
3. **Panel derecho: en vivo vs post-ejecución.** Si es en vivo, requiere Wails event emitter canalizando StepRecords a medida que se sellan. Si es post-ejecución, basta con `GetLineage(id)` al cerrar el flow.

## Consequences (esperadas)

- Refactor del layout raíz del frontend: la sidebar de tabs desaparece o se subdivide.
- Introduce un subsistema de chat (persistencia, render, entrada/salida).
- Si el panel es en vivo: nuevo contrato Wails para emitir eventos de StepRecord.
- Si es post-ej: cambio menor (un selector de historial que carga un linaje ya persistido en bbolt).

## Scope

Esta iteración **no entra** en el PR #1 (`feat/ui-glassmorphism-gobernanza`). Queda registrada como propuesta para una sesión futura con tiempo dedicado a diseñar el motor conversacional.