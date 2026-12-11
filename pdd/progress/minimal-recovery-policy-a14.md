# Plan: [A14] Definir y probar una política mínima de recuperación

Status: progress

## 1. Descripción y alcance

Caracterizar los caminos actuales de fallo/recovery de Jobs y añadir una política pura, tipada y fail-closed para decidir si una causa sería reintentable, si agotó su presupuesto y qué demora le corresponde. Separa el retry ordinal de `DelegateAttempt` y de `lease_generation`: Claim exitoso, reclaim y resume no son equivalentes a reintentos de proveedor.

Política aprobada: como máximo **3 reintentos** después de la ejecución inicial; backoff exponencial determinista de **1 s, 2 s y 4 s**, limitado por un cap explícito de **30 s**. La política calcula una decisión, pero no encola ni ejecuta retries. No cambia el worker, estados de Job, SQLite, proveedor/modelo ni comportamiento de lease recovery en este PR. El failover intra-flujo que ya está configurado se caracteriza por separado y no se modifica.

Son reintentables únicamente causas explícitas y tipadas, verificadas como anteriores a iniciar cualquier efecto externo. Errores posteriores al comienzo de una llamada externa, timeout/cancelación con resultado incierto, lease perdido y causas desconocidas son `indeterminate` y devuelven no reintentar/escalar. Errores de autorización, autenticación y confianza son permanentes. No se usa texto libre de error para inferir seguridad.

El PDD de implementación deberá confirmar durante la caracterización que esta decisión cabe en un diff máximo de 600 líneas. Si implementar scheduling, contar retries durablemente o distinguir efectos exige nuevos estados/esquema, esa integración queda como follow-up con su propio plan. Tamaño estimado: M (~100–400 líneas).

Estrategia de entrega: Single Pull Request a `develop`, máximo 600 líneas frente a `develop`.

## 2. Dependencias previas

- A12 (#38) y A13 (#39) integradas: #39 añadió Attempts por claim, no una cuenta de retries.
- Contratos de transiciones/eventos de A07 (#33) y evidencia de concurrencia de A11 (#37).
- Consultar JOB-06 y JOB-08 como propuestas; no tratarlas como decisiones aprobadas.

## 3. Specs numeradas

- **S1 — Caracterizar caminos actuales:** seguir `worker_cmd` desde el resultado de provider hasta `Fail`/`FailProvider`, identificar códigos tipados existentes, failover intra-flujo y reclaim de lease vencido. Registrar los límites de lo que puede probarse sobre efectos externos.
- **S2 — Clasificación segura:** exponer clases tipadas retryable-before-effect, permanent, indeterminate y unknown. Default fail-closed; el error de proveedor libre no basta para probar que no fue aceptado. No cambiar proveedor sin autorización ni alterar el failover existente.
- **S3 — Presupuesto/demora:** policy pura con `MaxRetries=3`, ordinal explícito separado de Attempt y del lease generation, backoff 1s/2s/4s y cap 30s. Tras presupuesto agotado, devolver no retry. No persistir el ordinal ni programar ejecución en esta unidad.
- **S4 — Evidencia/límites:** pruebas de tabla para cada clase, límites ordinales, demoras exactas/cap y causas desconocidas; verificar que el evaluator no realiza I/O ni cambia estado. Usar tests temporales y comandos acotados.

## 4. Contrato de entrada

Issue #40 abierta y desbloqueada por #39; A12 #38 y A13 #39 integradas. Base de trabajo: rama nueva `feat/minimal-recovery-policy-a14` desde `origin/develop` en `78c8ff7595c8a95da7e45d5625686ca8e6443896`. Inspección inicial observó `ProviderFailure` tipado para auth/trust; `Fail`/`FailProvider` llevan el Job a failed; `CascadeFailoverStrategy` realiza failover solo dentro del flujo configurado; `Claim` puede reclamar de nuevo un `running` con lease vencido. El historial A13 confirma que Attempts incluyen reclaim/resume, por lo que no equivalen a retry count.

## 5. Contrato de salida

Paquete de dominio con clasificación y cálculo determinista de decisión/budget/delay, documentado y cubierto por tests unitarios. Unknown/indeterminate jamás es retryable. Sin integración automática con worker, sin re-ejecución, cambio de proveedor, scheduling, persistencia, migración o transición de estado. Se anota si la política necesita follow-up para llegar a scheduling seguro y qué evidencia falta.

## 6. Seguridad y resiliencia

- Clasificar fail-closed para prevenir duplicación de efectos externos cuando su resultado sea incierto.
- Los claims/reclaims/resumes no se usan como contador de reintentos.
- No agregar fallback de proveedor ni alterar las reglas de autorización existentes.
- Tests puros, sin proveedores, DB real ni datos de usuario. Diff <=600 líneas; si se necesita persistencia/scheduler, parar y proponer una unidad posterior en vez de ampliar alcance.

## 7. Archivos afectados

- `internal/project/domain/delegate_recovery_policy.go` (nuevo evaluador puro y tipos de decisión).
- `internal/project/domain/delegate_recovery_policy_test.go` (nuevo; matriz de clases, budget y backoff).
- `pdd/progress/minimal-recovery-policy-a14.md` (este documento al pasar a progreso; evidencia y límites).

Fuera de alcance: `cmd/pandorx/worker_cmd.go`, `internal/project/adapters/sqlite/**`, schema/migrations, provider adapters y failover strategy.
