# Task: [A39] Workflows y plantillas versionadas: identidad de plantilla y fijación en la instancia

Slug: workflows-templates-a39
Status: proposed
Date: 2026-12-18
Epic: [#73](https://github.com/yan2005dris-afk/pandorx-harness/issues/73)

## Context

A39 pide inventariar el flujo Direct/Governed y las decisiones existentes
(A39.1) y definir una plantilla versionada de un flujo existente (A39.2), sin
crear un motor genérico. La auditoría (`docs/architecture/workflows-templates-a39.md`)
muestra que un workflow es un `FlowSpec` YAML o construido en código, que la
instancia guarda solo `FlowName` y que reanudar compara nombre y tarea: editar
la plantilla cambia en silencio una instancia en curso. A35, A36, A38 y A42 ya
versionan o fijan otras capas; ninguna fija la plantilla de flujo. El contrato
está en el ADR 0043. Esta unidad no implementa código de producción.

## Specs

S1. `FlowSpec` declara `schema` (`pandorx.flow/v1`) y `version`; un hash canónico cubre el contenido ejecutable normalizado.
S2. Misma identidad `(schema, name, version)` implica mismo hash; cambiar contenido exige copiar y editar con versión nueva, nunca mutar la publicada.
S3. El lineage fija `(schema, version, hash)` al crearse; reanudar exige coincidencia exacta y una instancia en curso no cambia de versión.
S4. Una instancia legacy sin pin adopta uno una sola vez al reanudar y después nunca se re-fija.
S5. La migración es aditiva: la identidad viaja en el payload del lineage, sin DDL; si luego se necesita columna, es una migración posterior a v21 con backup.
S6. El versionado no omite la aprobación obligatoria: checkpoints de plan/revisión y ledger ADR 0039 siguen aplicándose e idempotentes.
S7. Fixture versionado de un flujo existente (PDD integrado) con manifiesto dorado `(name, version, hash)` y prueba de estabilidad/unicidad.
S8. `lineage show` expone schema, versión y hash; la deriva es un error tipado y accionable con ambas identidades.
S9. Sin MCP nuevo, sin cierre automático de issues; #73 sigue abierta.
S10. Entrega documental validada; sin código de producción, push, PR ni cierre de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega documentos.
- Un registro, catálogo, tabla o motor genérico de plantillas.
- Versionar prompts por separado (A42/ADR 0034), documentos PDD (A33/A35), perfiles de dominio, capacidades o hooks.
- Actualizar automáticamente instancias en curso.
- Crear issues individuales o cerrar la épica #73.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea que inventaría workflow, plantilla, versión e instanciación sin duplicar A35/A36/A38/A42.
- [ ] A39.1 resuelta y A39.2 confirmada y acotada; unidades clasificadas como necesarias o descartadas.
- [ ] ADR 0043 con identidad, inmutabilidad, fijación, adopción legacy, migración y preservación de aprobaciones.
- [ ] Plan con secciones 1-7 canónicas, WUs ≤600 líneas y estimación total.
- [ ] Plan validado con `pdd validate plan` y cambio medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y ADR: `docs/architecture/workflows-templates-a39.md`,
  `docs/decisions/0043-versioned-flow-templates.md`.
- Plan y evidencia: `pdd/progress/workflows-templates-a39.md`.

## Tasks

- [x] T1 (WU1): identidad de plantilla de flujo y hash canónico (S1, S2, S7).
- [x] T2 (WU2): fijación en el lineage y deriva tipada al reanudar (S3, S4, S5, S8).
- [x] T3 (WU3): fixture versionado, compatibilidad y aprobación preservada (S6, S7, S9).

## Log

- L1 (2026-12-18): unidad documental en `feat/a39-workflows-audit` sobre
  `origin/develop` `d92c350`: auditoría A39.1, ADR 0043 y plan con tres WUs. Sin
  código de producción, push ni PR.
- L2 (2026-12-18): WU1 en `feat/a39-flow-spec-version-wu1` (apilada sobre
  `feat/a39-workflows-audit` `5f72ef4`): `schema`/`version` del FlowSpec, hash
  canónico, inmutabilidad de la versión publicada y flows PDD/delegado
  versionados. Sin DDL.
- L3 (2026-12-18): WU2 en `feat/a39-lineage-pin-wu2` (apilada sobre WU1
  `37c6ad1`): pin `(schema, version, hash)` en el payload del lineage, deriva
  tipada al reanudar, adopción única legacy y `PolicyHash` del recibo atestando
  el pin. Sin DDL.
- L4 (2026-12-18): WU3 en `feat/a39-template-verification-wu3` (apilada sobre
  WU2 `777e5a8`): fixture `pdd-governed` v1/v2 con manifiesto dorado, dorados
  del flow PDD y del delegado, compatibilidad v1 fijada frente a v2 publicada,
  error claro de versión fijada desaparecida, aprobación de plan obligatoria con
  replay y decisión documentada de conservar el request original al reanudar
  delegado. Sin DDL.
