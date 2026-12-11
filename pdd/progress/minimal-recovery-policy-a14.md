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
- `pdd/tasks/minimal-recovery-policy-a14.md` (spec del work item, versionada con el plan aprobado).
- `pdd/progress/minimal-recovery-policy-a14.md` (este documento al pasar a progreso; evidencia y límites).

Fuera de alcance: `cmd/pandorx/worker_cmd.go`, `internal/project/adapters/sqlite/**`, schema/migrations, provider adapters y failover strategy.

## 8. Evidencia de implementación y verificaciones

### Caracterización (S1)

- `cmd/pandorx/worker_cmd.go:226-239, 250-280`: el heartbeat cancela la ejecución al perder el lease; un error terminal se persiste con `FailProvider` si hay código de proveedor, o con `Fail` en otro caso. `ErrLeaseLost` suprime la publicación de fallo del worker obsoleto. No se añadió scheduling ni re-ejecución.
- `internal/orchestration/app/run_flow/provider_failure.go:3-15`: `ProviderFailure` expone código y mensaje; los códigos existentes de auth y confianza son explícitos. Ambos se clasifican como permanentes por la nueva política.
- `internal/orchestration/app/run_flow/failover_strategy.go:59-115`: el failover en cascada existente busca cuota/rate-limit en texto y rota candidatos dentro del flujo; queda sin cambios y no se usa como prueba de que una llamada no produjo efectos externos.
- `internal/project/app/delegate_jobs/job_repository.go:16-19, 26-47` y `internal/project/domain/delegate_attempt.go:9-16`: `Claim` crea una identidad de attempt durable y `LeaseGeneration` es el token de fencing; ninguno es el ordinal de retries.
- No se encontró evidencia suficiente para inferir «sin efecto externo» de un error genérico, timeout/cancelación o texto de proveedor. Solo el cause tipado `TransientBeforeEffect` permite retry y su contrato exige que quien lo informe haya verificado que no comenzó ningún efecto externo. La política no está conectada a un productor en este cambio.

### Implementación y límites (S2–S4)

- Añadidos `DelegateRecoveryCause`, `DelegateRecoveryClass`, clasificación cerrada y evaluación pura con ordinal explícito de retries ya usados. Auth, autenticación, confianza y causas permanentes no reintentan; efecto iniciado, resultado incierto, timeout, cancelación, lease perdido, unknown y valores inválidos fallan cerrados.
- `DelegateRecoveryMaxRetries` es 3 después de la ejecución inicial. Los retries 1, 2 y 3 reciben 1s, 2s y 4s; el backoff determinista queda limitado a 30s. El ordinal es independiente de `DelegateAttempt` y `LeaseGeneration`.
- La evaluación solo devuelve clase, decisión, presupuesto, ordinal y demora; no hace I/O, persiste, programa, ejecuta ni cambia estados. El follow-up de scheduling seguro requiere su propio plan y evidencia verificable en el límite de llamadas externas y de persistencia del ordinal.
- Los archivos de código añadidos son `internal/project/domain/delegate_recovery_policy.go` y `internal/project/domain/delegate_recovery_policy_test.go`. No se modificaron worker, adapters, schema, proveedor ni failover.

### Reporte de verificaciones

Cada fila indica el estado observado de esa ejecución. No hubo job CI ni enlace persistente de stdout; los comandos se ejecutaron localmente en el worktree A14.

| Specs | Requerida | Comando / job exacto | Resultado | Salida observada | Estado | Enlace de salida |
|---|---|---|---|---|---|---|
| S4 (diagnóstico TDD previo a implementación) | No; fase roja esperada | `go test ./internal/project/domain -run DelegateRecovery` | exit code 1 | `FAIL ... [build failed]`; los símbolos `DelegateRecoveryCause`, `DelegateRecoveryClass` y API relacionada aún no existían | failed | No disponible; salida local no persistida |
| S2, S3, S4 (matriz de causas, presupuesto, backoff y determinismo) | Sí | `gofmt -w internal/project/domain/delegate_recovery_policy.go internal/project/domain/delegate_recovery_policy_test.go && go test ./internal/project/domain -run DelegateRecovery` | exit code 0 | `ok github.com/yan2005dris-afk/pandorx/internal/project/domain 0.003s` | passed | No disponible; salida local no persistida |
| S2–S4 (suite completa del paquete de dominio) | Sí | `go test ./internal/project/domain` | exit code 0 | `ok github.com/yan2005dris-afk/pandorx/internal/project/domain 0.006s` | passed | No disponible; salida local no persistida |
| S2–S4 (repetición con CGO desactivado antes de publicar) | Sí | `CGO_ENABLED=0 go test ./internal/project/domain -count=1` | exit code 0 | `ok github.com/yan2005dris-afk/pandorx/internal/project/domain 0.006s` | passed | Salida de esta sesión |
| S4 (formato y whitespace) | Sí | `gofmt -d internal/project/domain/delegate_recovery_policy.go internal/project/domain/delegate_recovery_policy_test.go && git diff --check` | exit code 0 | Sin salida; formato y chequeo completados sin hallazgos | passed | No disponible; salida local no persistida |
| S1-S4 (revisión manual del cambio) | Sí | Lectura de `delegate_recovery_policy.go`, `delegate_recovery_policy_test.go`, PDD y diff completo contra `develop` | Sin hallazgos bloqueantes | La clasificación y el budget cumplen el contrato aprobado; unknown, indeterminate, cause inválido y pérdida de lease no permiten retry. La ausencia de integración con worker es una limitación explícita del plan. | passed | Revisión de esta sesión |
| S4 (repetición independiente de prueba dirigida) | Sí | `go test ./internal/project/domain -run 'Test(ClassifyDelegateRecoveryCause|EvaluateDelegateRecoveryPolicy|DelegateRecoveryBackoffIsCapped|EvaluateDelegateRecoveryPolicyIsDeterministic)$' -count=1` | exit code 0 | `ok github.com/yan2005dris-afk/pandorx/internal/project/domain 0.003s` | passed | Salida de esta sesión |
| S1-S4 (tamaño acumulado del PR frente a develop) | Sí | `git diff --numstat origin/develop...HEAD; git diff --numstat; wc -l internal/project/domain/delegate_recovery_policy.go internal/project/domain/delegate_recovery_policy_test.go` | exit code 0 | 81 líneas del plan/spec comprometidas + 38 líneas de evidencia local + 219 líneas de código/tests nuevos = **338 líneas**, bajo el límite 600. | passed | Salida de esta sesión |
| S4 (suite fuera del paquete afectado) | No | `go test ./...` | no ejecutado | Omitido: la política es pura y la suite específica más la suite completa del paquete de dominio cubren el alcance; no se modificaron consumidores ni integraciones | not_run | No aplica |

## 9. Memoria del proyecto

- Consultada `pandorx memory search "A14 retry recovery policy classification budget delay uncertain external effects"` (3 coincidencias). JOB-06 (`job-06-p1-centralizar-y-proteger-la-m-quina-de-estados-del-job`) y JOB-08 (políticas de reintentos y recuperación) siguen siendo propuestas; ninguna se promovió a decisión aprobada.
- No se escribió una nueva memoria: A14 define una política pura sin decidir todavía cómo aplicarla al scheduler/worker.
