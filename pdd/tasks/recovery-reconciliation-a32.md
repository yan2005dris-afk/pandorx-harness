# Task: [A32] Recovery y reconciliación: inventario y prueba de reinicio

Slug: recovery-reconciliation-a32
Status: progress
Date: 2026-12-20
Issue: [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66)
Plan: `pdd/progress/recovery-reconciliation-a32.md`

## Context

A32 pide inventariar la recuperación tras una caída (leases, checkpoints, worktrees) y probar la reconciliación de un lease vencido tras un reinicio. La auditoría A32.1 está en `docs/architecture/recovery-reconciliation-a32.md`; A32.2 añade el test de reinicio real.

## Specs

S1. Cada camino de recuperación queda mapeado con estado tras la caída, quién recupera, efecto indeterminado y evidencia citada.
S2. El reinicio simulado cierra y reabre la base; el siguiente claim no obtiene el Job del worker muerto.
S3. Sin segunda generación de lease ni segundo attempt; `failed` + `lease_expired_indeterminate`.
S4. Attempt original `lease_lost` y evento indeterminado exactamente una vez, también tras un segundo claim.
S5. Sin reintento automático del efecto remoto incierto.
S6. Solo recursos temporales en las pruebas.

## Out of scope

- Cambios de esquema, coordinador de recuperación, barrido automático de reservas nativas, retención de worktrees.

## Tasks

- [x] T1 (A32.1): inventario de recuperación de leases, checkpoints y worktrees.
- [x] T2 (A32.2): test de reconciliación de lease vencido tras reinicio.

## Log

- L1 (2026-12-20): task y plan scaffolded para "recovery-reconciliation-a32" desde la issue #66.
- L2 (2026-12-20): A32.1 entregada en `docs/architecture/recovery-reconciliation-a32.md` (mapa de nueve caminos, pruebas existentes y huecos G1-G5) y A32.2 en `TestExpiredLeaseIsReconciledOnceAfterRestart` (cierre y reapertura de la base, mismo dueño único, evidencia única, sin reintento). Sin cambios de producción ni DDL.
