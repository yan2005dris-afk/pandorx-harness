# Task: [A43] Recursos y presupuestos: auditoría y unidades restantes

Slug: resources-budgets-a43
Status: proposed
Date: 2026-12-19
Epic: [#77](https://github.com/yan2005dris-afk/pandorx-harness/issues/77)

## Context

A43 pide seguir la evolución de recursos y presupuestos contrastando primero lo existente. Esta auditoría confirma que la medición por step, el timeout por intento (ADR 0037), el pipeline del worker (ADR 0038) y los límites de scheduling ya existen; A43.2 queda satisfecha por A11 (#37 cerrada) y no necesita issue nuevo. Lo que falta es el presupuesto de ejecución durable (tokens, coste, turnos), su enforcement antes de invocar en todas las rutas y un resultado tipado y reportado. El ADR 0046 fija esas decisiones. Esta unidad no implementa código de producción.

## Specs

S1. Un presupuesto de ejecución es un límite declarado por ejecución (tokens, coste, turnos), validado, con 0 = desactivado y parte del fingerprint.
S2. El presupuesto de ejecución pertenece al Job/ExecutionRun; el de contexto pertenece a A42. Ningún presupuesto se enforza dos veces.
S3. El consumo se mide por step una vez y se agrega a un solo ledger; medido, estimado y desconocido nunca se confunden con cero.
S4. El enforcement ocurre antes de invocar en toda ruta, nunca solo después de gastar; desconocido no se presenta como cero.
S5. Superar un presupuesto termina con error tipado y estado durable (escalado, trabajo preservado), nunca `done` ni en silencio.
S6. Un reintento no reinicia el presupuesto ni re-cuenta el gasto ya contabilizado; un hijo hereda el remanente más restrictivo.
S7. Los límites locales del worker (slots, memoria) no se presentan como globales; los compartidos viven en el claim SQL (ADR 0038; política de scheduling).
S8. `status`, `lineage show`, `job stats` y el recibo reportan presupuesto, consumido y restante con medido/estimado/desconocido.
S9. Los esquemas son aditivos; sin MCP nuevo; ningún código cierra issues. Entrega documental sin push, PR ni cierre.

## Out of scope

- Implementar las WUs: este work item solo entrega auditoría, ADR, ticket y plan.
- Re-decidir timeout, concurrencia, ventana de contexto, compactación o autorización.
- Presupuestos de chat interactivo sin ExecutionRun.
- Crear issues individuales o cerrar la épica #77.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea que separa declarado, consumido, enforzado y reportado por recurso.
- [ ] A43.1 clasificada como entregada y A43.2 como ya satisfecha, con evidencia y descartes justificados.
- [ ] ADR 0046 con decisiones irreversibles y alternativas, sin re-decidir ADR 0034/0036/0037/0038/0045.
- [ ] Plan con secciones canónicas 1-7 en orden, WUs ≤600 líneas, validado con `pdd validate plan` y medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y disposición: `docs/architecture/resources-budgets-a43.md`.
- Contrato y plan: `docs/decisions/0046-execution-budgets.md`, `pdd/progress/resources-budgets-a43.md`.

## Tasks

- [x] T1 (WU1): presupuesto durable declarado por ejecución (S1, S2, S9).
- [x] T2 (WU2): ledger único y gate antes de invocar en todas las rutas (S3, S4, S6, S7).
- [x] T3 (WU3): agotamiento tipado y reporte aditivo (S5, S8).

## Log

- L1 (2026-12-19): auditoría documental en `feat/a43-resources-budgets-audit` sobre `origin/develop` `1660122`: A43.1 entregada, A43.2 ya satisfecha, ADR 0046 y plan con tres WUs. Sin código de producción, push ni PR.
- L2 (2026-12-19): WU1 en `feat/a43-durable-budget-wu1` (apilada sobre `feat/a43-resources-budgets-audit`): `ExecutionBudget` (tokens, coste, turnos) en la petición, el ticket y `FrozenConfig`; columnas durables `max_tokens`/`max_cost_usd`/`max_turns` en `delegation_jobs` con migración aditiva e idempotente v21→v22; fingerprint de petición v7 y de configuración v2; herencia restrictiva al hijo y sin reset en reintento. Sin enforcement todavía (WU2).
- L3 (2026-12-19): WU2 en `feat/a43-budget-ledger-wu2` (apilada sobre WU1): estimación propia persistida por step (contador heurístico id/versión, sello aditivo), ledger único por ejecución (semilla durable del Job + steps del lineage, sin doble conteo por step id), gate antes de invocar en todas las rutas (`Run`, `RunDelegated`, diseño inicial, reanudación de plan, lentes, correcciones), `max_turns` en `FlowSpec` (hash canónico v2) y presupuesto en el flow sintetizado de delegación (v2). Turnos = steps sellados; intentos siguen acotados por `max_attempts`.
- L4 (2026-12-19): WU3 en `feat/a43-budget-report-wu3` (apilada sobre WU2): `ErrExecutionBudgetExceeded` de dominio, `result_code` `execution_budget_exceeded`, evento y estado terminal escalado (nunca `done`) unificado en `Run`/`RunDelegated`; el worker persiste el código y no reintenta; `status`, `lineage show`, `job stats` y el recibo muestran presupuesto/consumido/restante (medido/estimado/desconocido, campo de recibo aditivo que preserva hashes viejos); el hijo hereda el remanente del padre y un padre agotado no despacha.
