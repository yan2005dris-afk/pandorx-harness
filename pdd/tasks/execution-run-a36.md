# Task: [A36] ExecutionRun y autorización de ejecución

Slug: execution-run-a36
Status: proposed
Date: 2026-12-18
Epic: [#70](https://github.com/yan2005dris-afk/pandorx-harness/issues/70)

## Context

A36 pide definir ExecutionRun (identidad y límites entre tarea, revisión
congelada, Job, intento y linaje), persistirlo congelado con referencia al Job y
autorizar su inicio solo desde una revisión aprobada y autorizada, de forma
idempotente y recuperable, sin prometer efectos externos exactamente una vez.
La auditoría (`docs/architecture/execution-run-a36.md`) encontró que Job,
Attempt, Lineage y Step existen por separado, que la revisión de tarea de A34 y
el ledger de aprobaciones de A35 no tienen consumidor de ejecución, y que
`resolveTicket` relee el plan sin congelar representación ni revisión. El
contrato está en el ADR 0040. Esta unidad no implementa código de producción.

## Specs

S1. Identidad propia (`run_id` opaco) sobre Job/Attempt/Lineage/Step, con
referencias opacas y sin cardinalidades no probadas.
S2. Revisión congelada `(slug, representación, revisión, status, plan_hash)` al
autorizar; el despacho no la relee y la deriva se reporta.
S3. Configuración resuelta congelada con hash canónico.
S4. Autorización explícita atada a la revisión aprobada y a la decisión de
política de A40.2, con base registrada.
S5. Idempotencia por clave y hash; una aprobación autoriza como máximo un run;
un reintento no duplica run ni Job.
S6. Concurrencia por CAS sobre la fila del run, no sobre `lineages.Save`.
S7. Fallo y recuperación desde estado durable; aceptación distinta de
transición confirmada; resultado incierto `indeterminate`; nunca exactly-once
externo.
S8. Migración aditiva v18 -> v19 sin backfill inventado.
S9. Visibilidad de solo lectura, sin cierre automático de issues ni MCP nuevo.
S10. Entrega documental validada, sin push, PR ni cierre de issues.

## Out of scope

- Implementar las WUs: este work item solo entrega documentos.
- Redefinir Attempt (A13), el ledger de aprobaciones (A35) o la revisión de
  tarea (ADR 0033).
- Prometer exactamente-una-vez para efectos externos.
- Crear issues individuales o cerrar la épica #70.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea y brechas G1-G10.
- [ ] A36.1, A36.2 y A36.3 confirmadas, acotadas o descartadas con justificación.
- [ ] ADR 0040 con identidad, revisión congelada, autorización, idempotencia,
      concurrencia, recuperación y límite de efectos externos.
- [ ] Plan con secciones 1-7 canónicas en orden, WUs de 600 líneas o menos y
      estimación total.
- [ ] Plan validado con `pdd validate plan` y cambio medido con `pdd pr-size`.
- [ ] Sin cambios de producción, sin push, sin PR y sin cierre de issues.

## Evidence

- Auditoría: `docs/architecture/execution-run-a36.md`
- ADR: `docs/decisions/0040-execution-run-authorization.md`
- Plan y evidencia: `pdd/progress/execution-run-a36.md`

## Tasks

- [x] T1 (WU1): ExecutionRun, esquema v19 y repositorio con CAS e idempotencia (S1, S5, S6, S8).
- [x] T2 (WU2): congelar revisión de tarea y configuración resuelta, con deriva tipada (S2, S3).
- [x] T3 (WU3): autorizar e iniciar solo desde revisión aprobada y autorizada, idempotente (S4, S5).
- [x] T4 (WU4): concurrencia, fallo y recuperación desde estado durable (S6, S7).
- [x] T5 (WU5): visibilidad, doctor, manifiesto de contexto y documentación (S9).

## Log

- L1 (2026-12-18): unidad documental en `feat/a36-execution-run-audit`:
  auditoría A36.1, ADR 0040 y plan con cinco WUs. Sin código de producción.
- L2 (2026-12-18): WU1 (T1) en `feat/a36-run-domain-wu1`: dominio
  `ExecutionRun`, esquema workspace v19 y repositorio SQLite con CAS por
  `generation` e idempotencia por clave+hash. Pruebas con `-race` en verde.
- L3 (2026-12-18): WU2 (T2) en `feat/a36-frozen-config-wu2`: `FrozenTask` con
  hash versionado y deriva tipada, `FrozenConfig` canónico en el payload del
  lineage y `RequestHash` del run derivado en el dominio. Pruebas con `-race`
  en verde.
- L4 (2026-12-18): WU3 (T3) en `feat/a36-run-authorization-wu3`: `AuthorizeRun` consume la
  aprobación aplicada (o la ventana legacy) y A40.2; run+Job idempotentes con `AttachJob` por CAS.
- L5 (2026-12-18): WU4 (T4) en `feat/a36-run-recovery-wu4`: `Service.Reconcile` enlaza el Job
  ya encolado, proyecta Job/intentos sobre el run con CAS por generación y marca
  `indeterminate` un intento perdido; crash inyectado en cada punto con dos conexiones SQLite.
- L6 (2026-12-18): WU5 (T5) en `feat/a36-run-visibility-wu5`: `run show|list` en solo lectura,
  R7 en `pdd doctor`, `execution_run_id` opaco en el manifiesto y mapa criterio -> prueba en el plan.
  Pruebas con `-race` en verde.
