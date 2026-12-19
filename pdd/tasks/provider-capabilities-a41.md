# Task: [A41] Capacidades de proveedores: declaración veraz y consumo seguro

Slug: provider-capabilities-a41
Status: proposed
Date: 2026-12-18
Epic: [#75](https://github.com/yan2005dris-afk/pandorx-harness/issues/75)

## Context

A41 pide caracterizar las capacidades declaradas por adaptador (A41.1) y
consumir una capacidad para elegir un camino seguro (A41.2). La auditoría
(`docs/architecture/provider-capabilities-a41.md`) muestra que la mecánica ya
existe: `ProviderCapabilitySet` con tres banderas, reporter por adaptador,
normalización, validación, persistencia en el Job y en `FrozenConfig`, y
fallback explícito validado. Lo que falta es que la declaración sea verdadera y
comprobable, que "desconocida" no se confunda con "ninguna", que el vocabulario
se pueda extender sin tocar consumidores, y que `session_continuity` elija el
camino de reanudación. El contrato está en el ADR 0044. Esta unidad no
implementa código de producción.

## Specs

S1. Una capacidad la declara el adaptador que la implementa; nunca se infiere del nombre del modelo.
S2. Toda capacidad declarada se prueba contra el comportamiento observable del adaptador (conformidad), y toda capacidad no declarada se trata como ausente.
S3. El valor cero significa "no soporta"; no hay camino que asuma soporte. Un requisito ausente falla con error tipado que nombra proveedor y capacidad.
S4. Un hecho tiene una sola fuente de verdad: el registro de gobernanza para hechos estáticos del proveedor, `ProviderCapabilitySet` para comportamientos opcionales del adaptador.
S5. El vocabulario es cerrado y aditivo: añadir una capacidad no rompe a los consumidores existentes; quitar o renombrar exige un nombre nuevo.
S6. El conjunto describe al adaptador, no al modelo; el catálogo no duplica capacidades por modelo.
S7. `SessionContinuity` se consume: sin ella se reenvía historial y no se pasa id de sesión; con ella se pasa la sesión.
S8. Un requisito de capacidad puede expresarse en `pandorx run` y se valida antes de invocar; el fallback solo elige candidatos que lo satisfacen.
S9. Sin MCP nuevo, sin cierre automático de issues; #75 sigue abierta.
S10. Entrega documental validada; sin código de producción, push, PR ni cierre de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega documentos.
- Una matriz de capacidades por modelo en el catálogo, o mover el presupuesto de contexto (A42/ADR 0034).
- Propiedad y lifecycle de sesión, PTY/ConPTY (A45 #79), o persistir el conjunto declarado en `FrozenConfig`.
- Un registro, tabla o motor nuevo de capacidades; crear issues individuales o cerrar la épica #75.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea que separa los vocabularios de capacidad, su descubrimiento, validación y consumo, sin duplicar A42/A45.
- [ ] A41.1 y A41.2 clasificadas como necesarias o descartadas con justificación; desajustes declaración/comportamiento documentados.
- [ ] ADR 0044 con fuente de verdad, estado desconocido, vocabulario aditivo, verificación y consumo de sesión.
- [ ] Plan con secciones canónicas 1-7 en orden, WUs ≤600 líneas, validado con `pdd validate plan` y medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y ADR: `docs/architecture/provider-capabilities-a41.md`,
  `docs/decisions/0044-provider-capabilities.md`.
- Plan y evidencia: `pdd/progress/provider-capabilities-a41.md`.

## Tasks

- [x] T1 (WU1): declaraciones veraces y prueba de conformidad (S1, S2, S6).
- [x] T2 (WU2): vocabulario único, desconocido y extensión aditiva (S3, S4, S5).
- [x] T3 (WU3): la capacidad elige el camino y requisito en `run` (S7, S8).

## Log

- L1 (2026-12-18): unidad documental en `feat/a41-provider-capabilities-audit`
  sobre `origin/develop` `1ca7f57`: auditoría A41.1, ADR 0044 y plan con tres
  WUs. Sin código de producción, push ni PR.
- L2 (2026-12-18): WU1 en `feat/a41-truthful-capabilities-wu1` (base `492acf7`):
  Antigravity declara `SessionContinuity`; Ollama deja de declarar `LiveOutput`;
  Gemini y MiniMax dejan de declarar `CapabilityRecords`. Pruebas de conformidad
  por capacidad en `run_flow`, comportamiento de los cuatro adaptadores y aviso
  de `--live` actualizado. Sin push ni PR.
- L3 (2026-12-18): WU2 en `feat/a41-capability-registry-wu2` (base `11d4c60` =
  WU1): tabla única de descriptores de capacidad; `workspace_reading` respaldada
  por `WorkspaceReader`; `RuntimeHasAdapter` y `CredentialFor` derivados del
  registro; materialización cableada en Codex, MiniMax Code y Ollama (el camino
  HTTP rechaza registros con error tipado). Sin push ni PR.
- L4 (2026-12-18): WU3 en `feat/a41-session-requirement-wu3` (base `135485c` =
  WU2): `SessionContinuity` elige reanudar o reenviar historial en Planner y
  worker delegado; `--require-capability` en `pandorx run` valida por step antes
  de invocar y antes de cambiar de candidato de fallback. Pruebas falsas para
  replay/resume, rechazo/elegibilidad de fallback y requisito en `run`. Sin push
  ni PR.
