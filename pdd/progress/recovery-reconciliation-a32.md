# Plan: [A32] Recovery y reconciliación: inventario y prueba de reinicio

Status: plan
Fecha: 2026-12-20
Issue: [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66)
Base: `origin/develop` `25cd687`
Auditoría: `docs/architecture/recovery-reconciliation-a32.md`

## 1. Descripción y alcance

A32 pide inventariar qué pasa tras una caída con los leases, los checkpoints humanos y los worktrees, y probar que un lease vencido se reconcilia sin doble propietario ni pérdida de evidencia. La auditoría A32.1 ya está escrita en el documento citado: mapa por camino con evidencia archivo:línea y prueba existente, más los huecos G1-G5.

Alcance:

1. A32.1: inventario documentado de la recuperación (hecho).
2. A32.2: un test de reinicio real que cierre y reabra la base y pruebe la reconciliación única del lease vencido.

Fuera de alcance: cambios de esquema; un coordinador o daemon de recuperación; barrido automático de reservas nativas; política de retención de worktrees (decisión de operación); reintento automático de efectos remotos inciertos.

Tamaño estimado: S-M (~150 líneas con pruebas).
Estrategia de entrega: Single PR a develop, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop` `25cd687`: A01 (#27), A12 (#38) y A13 (#39) resueltas en su alcance. El repositorio de Jobs ya finaliza leases vencidos en cada claim (`delegate_job_repository_sqlite.go:708-711,948-1005`) y hay pruebas con dos conexiones (`delegate_job_lease_test.go:229`). El hueco es el reinicio: cerrar y reabrir la base, no solo dos handles vivos.

## 3. Specs numeradas

- **S1 - Mapa de recuperación.** Cada camino (lease, cancelación, checkpoint, worktree, ExecutionRun, native fallback, sesión del proveedor) queda con estado durable tras la caída, quién lo recupera, efecto indeterminado y evidencia citada.
- **S2 - Reinicio simulado.** El test cierra la base tras vencer el lease y la reabre; el siguiente claim no obtiene el Job.
- **S3 - Un solo propietario.** No hay segunda generación de lease ni segundo attempt; el Job queda `failed` con `lease_expired_indeterminate` en la misma generación.
- **S4 - Evidencia intacta.** El attempt original queda `lease_lost` y el evento indeterminado aparece exactamente una vez, también tras un segundo claim.
- **S5 - Sin reintento automático.** Ningún camino re-encola el Job ni reintenta el efecto remoto incierto.
- **S6 - Solo recursos temporales.** El test usa `t.TempDir()`; nunca la base ni los Jobs del usuario.

## 4. Contrato de entrada

Issue #66 completa; repositorio de Jobs, worker y pruebas de lease existentes. No se requiere credencial, proveedor ni servicio externo.

## 5. Contrato de salida

La auditoría `docs/architecture/recovery-reconciliation-a32.md` y el test `TestExpiredLeaseIsReconciledOnceAfterRestart` en `internal/project/adapters/sqlite/`. Sin cambios de producción, sin esquema nuevo y sin cerrar #66.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** base SQLite efímera en `t.TempDir()`; se simula la muerte del worker con un lease vencido y el reinicio con un segundo `Open`. Nunca se tocan Jobs, worktrees ni procesos reales. Se verifica que el Job no se reutiliza y que no se duplica evidencia.

## 7. Archivos afectados

- `docs/architecture/recovery-reconciliation-a32.md`
- `internal/project/adapters/sqlite/delegate_job_restart_recovery_test.go`
- `pdd/tasks/recovery-reconciliation-a32.md`, `pdd/progress/recovery-reconciliation-a32.md`
