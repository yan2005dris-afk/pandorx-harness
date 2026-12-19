# Task: [A42] Contexto y paquetes reproducibles: re-auditoría y unidades restantes

Slug: context-packages-a42
Status: proposed
Date: 2026-12-18
Epic: [#76](https://github.com/yan2005dris-afk/pandorx-harness/issues/76)

## Context

A42 pide seguir la evolución de contexto y paquetes reproducibles contrastando lo existente antes de duplicar. A42.1 (auditoría de prompt builder, compactación y presupuesto) y A42.2 (manifiesto versionado, ADR 0034) ya se integraron en #169. Esta unidad re-audita la base `6c140e7`, corrige lo que cambió desde `98f4c98` (A37 WU1-WU4, A39 WU1-WU3, A41 WU1-WU3), y decide qué falta para que un paquete sea reproducible: historial fiel, compactación con invariantes, ventana respetada y procedencia por bloque. El contrato nuevo está en el ADR 0045. Esta unidad no implementa código de producción.

## Specs

S1. Un paquete se congela antes del despacho, se identifica por hash canónico y no cambia entre reintentos del mismo intento con las mismas entradas.
S2. La procedencia es por referencia e incluye identidad de plantilla (A39), turnos (A37) y memoria; nunca contenido ni secretos.
S3. El historial reenviado es una proyección de turnos persistidos con id, rol y secuencia; no se parafrasea ni se colapsa system a user.
S4. El replay se acota por tokens, no por número de mensajes, en todas las rutas.
S5. La compactación preserva turnos formales e identidad, da procedencia al resumen, reemplaza al rango en replay y verifica que el total baja.
S6. `MaxContextTokens` se resuelve por el modelo de la llamada; el exceso falla con error tipado y todo truncamiento es declarado y visible.
S7. Cada token tiene un solo propósito y dueño; el conocimiento técnico tiene tope propio y no hay doble conteo.
S8. `previous_output` es siempre referencia; el contenido usa nombres explícitos y los placeholders no se filtran en silencio.
S9. Los esquemas son aditivos; sin MCP nuevo; ningún código cierra issues.
S10. Entrega documental validada: sin código de producción, push, PR ni cierre de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega documentos.
- Cablear o retirar `context_mgmt/app/*` y cablear cache breakpoints.
- Compactar el chat TUI en este PR, cambiar proveedores o esquema.
- Crear issues individuales o cerrar la épica #76.

## Acceptance criteria

- [ ] Re-auditoría con citas archivo:línea que corrige A42.1 donde la base cambió y no repite su inventario.
- [ ] A42.1 y A42.2 clasificadas como entregadas; A42.3-A42.7 como necesarias o diferidas, con descartes justificados.
- [ ] ADR 0045 con identidad inmutable, procedencia, historial, compactación, ventana y gobernanza, sin re-decidir el ADR 0034.
- [ ] Plan con secciones canónicas 1-7 en orden, WUs ≤600 líneas, validado con `pdd validate plan` y medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Re-auditoría y disposición: `docs/architecture/context-packages-a42.md`.
- Contrato y plan: `docs/decisions/0045-context-reproducibility.md`, `pdd/progress/context-packages-a42.md`.

## Tasks

- [x] T1 (WU1): manifiesto en la ruta viva M1-M2 con fixture dorado (S1, S2).
- [x] T2 (WU2): dueño de presupuestos, tope de conocimiento y ventana M3 (S6, S7).
- [x] T3 (WU3): compactación con invariantes (S3, S5).
- [x] T4 (WU4): historial en todas las rutas (S3, S4).
- [x] T5 (WU5): variables estrictas y `previous_output` M4 (S8).

## Log

- L1 (2026-12-18): re-auditoría documental en `feat/a42-context-packages-audit` sobre `origin/develop` `6c140e7`: A42.1/A42.2 confirmadas como entregadas, ADR 0045 y plan con cinco WUs. Sin código de producción, push ni PR.
- L2 (2026-12-18): WU1 en `feat/a42-context-manifest-wu1` sobre `458a817`: manifiesto `pandorx.context_package/v1` con `package_id`/`prompt_hash` canónicos, procedencia por referencia (A39, A37, memoria), ensamblador/validador en implementer, corrección y lentes, y fixture dorado. 599/600 líneas.
- L3 (2026-12-18): WU2 en `feat/a42-context-budget-wu2` sobre WU1 `c8f36c5`: `budget_plan` en el paquete con un solo contador, topes de memoria/conocimiento desde `run_flow` (conocimiento acotado a 1000 con marcador visible), ventana del modelo de cada rol en `RunFlowRequest` con descarte declarado y `ErrContextPackageOverBudget`, conteos del proveedor solo registrados, y gate de tokens/costo antes de cada paso. 595/600 líneas.
- L4 (2026-12-19): WU3 en `feat/a42-compaction-invariants-wu3` sobre WU2 `285694c`: compactación con invariantes (ADR 0045 D4): turnos formales e identidad preservados, resumen con procedencia (ids, hashes, tokens, presupuesto) que reemplaza su rango, re-chequeo del total con fallback al original, artefacto persistido sin borrar originales y proyección de replay `EffectiveMessages`. 596/600 líneas.
- L5 (2026-12-19): WU4 en `feat/a42-history-all-routes-wu4` sobre WU3 `80aa5cd`: una sola decisión `ChooseSessionPath` (ADR 0044 D8) en orchestrator, planner, plan review, implementer, corrección, reviewer, worker delegado, re-review y chat; replay proyectado de turnos persistidos con id/rol/secuencia y marcador `Formal`, acotado por tokens (`BoundHistory`) con presupuesto del modelo de cada rol; sin turno user sintético (lo faltante se marca `degraded`); TUI con identidad, rol system preservado y vista `EffectiveMessages`; `ModelContextWindows` propagada por `send_message` y `RunDelegated`.
- L6 (2026-12-19): WU5 en `feat/a42-strict-vars-wu5` sobre WU4 `fa8ad50`: registro tipado de variables en `orchestration/domain` (referencia, diff, findings, plan, compuesto legacy), `previous_output` solo como referencia y contenido en `previous_diff`/`reviewer_findings`/`plan_output` (+ `correction_context` de ventana), sustitución de un solo pase con errores tipados (`ErrUnknownTemplateVariable`, `ErrMissingTemplateVariable`) y modo legacy opt-in que registra `unresolved_unknown` y marca el paquete `degraded`; plantillas por defecto migradas y flujo PDD publicado como versión 2.
