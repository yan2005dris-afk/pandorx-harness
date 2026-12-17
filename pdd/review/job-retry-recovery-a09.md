# Plan: Políticas durables de reintento y recuperación de Jobs

Status: review

## 1. Descripción y alcance

Implementar políticas durables de reintento y recuperación de Jobs.

Tamaño estimado: XL (~900-1500 líneas).

Estrategia de entrega: tres PRs apilados, cada uno con menos de 600 líneas de diff:

- PR1 apunta a `develop` y añade la política configurable y scheduling durable de reintentos.
- PR2 apunta a PR1 e integra clasificación tipada en el worker y recuperación segura de leases.
- PR3 apunta a PR2 y contiene las correcciones acotadas de revisión: extraer el helper de scheduling de retry y endurecer el fencing de `ScheduleRetry` frente a leases vencidos.

## 2. Dependencias previas

- A14 minimal-recovery-policy (#40, PR #107).
- A08 Job/Attempt (#8).
- JOB-01 fencing de lease.
- JOB-03 queued_at y TTL.
- `develop` 6454698.

## 3. Specs numeradas

- **S1**: Política conservadora y explícita — integrar `EvaluateDelegateRecovery` y la clasificación tipada existente. Solo reintentar errores transitorios confirmados antes de iniciar efectos externos; errores permanentes, ambiguos, timeout posterior al inicio, cancelación y lease perdido fallan cerrados.
- **S2**: Scheduling durable y presupuesto — persistir política configurable, `max_attempts`, `retry_count` independiente de `attempt_number`/`lease_generation`, `next_attempt_at` y último código de error. Soportar reintentos deshabilitados y backoff exponencial acotado con jitter inyectable/determinista en pruebas.
- **S3**: Ejecución y recuperación segura — Claim solo ejecuta Jobs cuyo `next_attempt_at` ya venció. Integrar clasificación de fallos en worker sin reintentar fallos de revisión/corrección. Un lease vencido después de iniciar el proveedor se marca indeterminado y no se reejecuta automáticamente; conservar auditoría por Attempt y consumo/presupuesto global.
- **S4**: No duplicar efectos externos — probar crash/fallo antes y después del inicio del proveedor, agotamiento de reintentos, errores permanentes, lease expirado y concurrencia SQLite; no cambiar proveedor/modelo sin autorización.

## 4. Contrato de entrada

`DelegateJob` y configuración efectiva de reintentos; error tipado de run_flow/provider; estado durable de Job y `DelegateAttempt`; lease con fencing generation.

## 5. Contrato de salida

Reintentos seguros programados durablemente con backoff+jitter y auditoría, respetando A14; errores no seguros o indeterminados no se reejecutan. Ningún cambio de proveedor implícito.

## 6. Seguridad y resiliencia

Riesgo principal: duplicación de efectos si se reejecuta tras fallo ambiguo o lease vencido. Falla cerrada salvo clasificación tipada pre-efecto; preservar fencing, budget global y separación entre retries y correcciones del reviewer.

Pruebas destructivas: SQLite efímera en `t.TempDir`; pruebas de crash entre claim/start/failure, reloj inyectado, dos conexiones concurrentes, rollback transaccional y estrés repetido. No invocar proveedores reales ni modificar datos persistentes.

## 7. Archivos afectados

- `internal/project/domain/delegate_recovery_policy.go`
- `internal/project/domain/delegate_job.go`
- `internal/project/app/delegate_jobs/`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`
- `internal/project/adapters/sqlite/delegate_job_retry_test.go`
- `cmd/pandorx/worker_cmd.go`
- Migraciones de workspace SQLite y pruebas.
- `pdd/progress/job-retry-recovery-a09.md`
- `pdd/review/job-retry-recovery-a09.md`

## 8. Evidencia de implementación y verificaciones

### Límites de las unidades de trabajo

- **PR1 — scheduling durable (S2, parte de S4):** política y configuración por Job, persistencia/migración, scheduling atómico de reintentos y filtro de Claim por fecha vencida. Base: `develop`; objetivo verificable: un retry elegible sobrevive a reinicio y no se reclama antes de tiempo.
- **PR2 — clasificación y recuperación (S1, S3, S4):** conectar únicamente fallos tipados pre-efecto, no reintentar fallos ambiguos/revisión, y terminalizar leases expirados como indeterminados sin reejecución. Base: PR1; objetivo verificable: los casos indeterminados producen cero nuevos Attempts.
- **PR3 — correcciones del reviewer:** extraer el scheduling retry del `defer` grande del worker y comprobar el lease contra el reloj actual; añadir regresión para lease vencido con `failedAt` anterior. Base: PR2; objetivo verificable: menos complejidad dentro del flujo principal y ningún retry tras expirar el lease.
- Medir cada diff de unidad frente a su base real; máximo 599 líneas añadidas/eliminadas por PR. No publicar ni integrar desde este rol.

### Estrategia de pruebas

- TDD por cada unidad: primero añadir regresiones para persistencia/scheduling y seguridad de leases; ejecutar las pruebas dirigidas y confirmar el fallo esperado antes de implementar.
- Usar DBs temporales, conexiones SQLite independientes y proveedores falsos; ningún proveedor real ni datos persistentes.
- Validar que el retry ordinal no cambia `attempt_number` ni `lease_generation`, que Claim no consume Jobs con `next_attempt_at` futuro, que el jitter es acotado y determinista con la función inyectada y que cualquier error sin prueba tipada falla cerrado.

### Reporte de verificaciones

Se registrará una fila por check con specs, carácter requerido, comando/job exacto, resultado/código de salida, salida observada, estado y enlace a la salida cuando esté disponible. Valores permitidos de estado: `passed`, `failed`, `not_run`, `inconclusive`.

| Specs | Requerida | Comando / job exacto | Resultado | Salida observada | Estado | Enlace de salida |
|---|---|---|---|---|---|---|
| S2-S4 (scheduling durable, reinicio, due filter y contadores) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/adapters/sqlite -run '^TestDelegateJobRetry' -count=1` | exit 0 | `ok .../internal/project/adapters/sqlite 0.039s` | passed | Sin enlace; stdout local |
| S2 (default max_attempts e idempotencia) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/orchestration/app/delegate -count=1` | exit 0 | `ok .../internal/orchestration/app/delegate 0.010s` | passed | Sin enlace; stdout local |
| S1-S2, S4 (policy, request hash, migración SQLite) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/domain ./internal/project/app/delegate_jobs ./internal/shared/platform/sqlite -count=1` | exit 0 | domain `0.007s`; delegate_jobs `0.161s`; shared/sqlite `0.457s`; todos `ok` | passed | Sin enlace; stdout local |
| S1, S4 (clasificación tipada del proceso) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/orchestration/adapters/providers/cliexec -count=1` | exit 0 | `ok .../cliexec 1.736s` | passed | Sin enlace; stdout local |
| S3 (regresión roja al simular el wiring original `nil`) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJobSchedulesPreEffectRetryWithInjectedJitter$' -count=1` | exit 1 | Falló como se esperaba antes de restaurar jitter: `jitter input = 0s, want 1s initial backoff` | failed | Sin enlace; stdout local |
| S3 (misma regresión con callback inyectado) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJobSchedulesPreEffectRetryWithInjectedJitter$' -count=1` | exit 0 | `ok .../cmd/pandorx 0.042s` tras restaurar callback | passed | Sin enlace; stdout local |
| S1-S4 (fencing, lease indeterminado, jitter worker) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^Test(HeartbeatReportsLostLease|ExecuteJobLeaseExpiryCancelsProviderAndFailsIndeterminate|ExecuteJobDoesNotCheckpointAfterLeaseExpires|ExecuteJobSchedulesPreEffectRetryWithInjectedJitter|WorkerRetry)' -count=1` | exit 0 | `ok .../cmd/pandorx 0.282s` | passed | Sin enlace; stdout local |
| S1-S4 (persistencia, attempts y scheduling SQLite) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/adapters/sqlite -count=1` | exit 0 | `ok .../internal/project/adapters/sqlite 2.104s` | passed | Sin enlace; stdout local |
| S1-S4 (formato de Go modificados) | Sí | `git diff --name-only -- '*.go' \| xargs -r gofmt -w` | exit 0 | Sin salida; formato aplicado | passed | Sin enlace; stdout local |
| S1-S4 (whitespace del diff final) | Sí | `git diff --check` | exit 0 | Sin salida | passed | Sin enlace; stdout local |
| S1-S4 (suite completa) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./... -count=1` | exit 0 | `cmd/pandorx 123.017s`; todos los paquetes con tests reportaron `ok`; paquetes sin tests reportaron `[no test files]` | passed | Sin enlace; stdout local |
| PR1 (diff bajo 600; `develop` local resultó obsoleto) | Sí | `pandorx pdd pr-size --base develop --head HEAD` | exit 1 | Base local con merge-base `62b1791`: `+1414 -114`, `1528/600`; base incorrecta para el worktree | failed | Sin enlace; stdout local |
| PR1 (diff contra base real `origin/develop`) | Sí | `pandorx pdd pr-size --base origin/develop --head job-retry-recovery-a09-pr1` | exit 0 | merge-base `6454698`: `+466 -50`, `516/600`; recomendación no obligatoria de dividir sobre 400 | passed | Sin enlace; stdout local |
| PR2 (diff apilado bajo 600) | Sí | `pandorx pdd pr-size --base job-retry-recovery-a09-pr1 --head job-retry-recovery-a09-pr2` | exit 0 | merge-base `5a3a4fd`: `+425 -161`, `586/600`; advierte recomendación no obligatoria de dividir sobre 400 | passed | Sin enlace; stdout local |
| PR3 (parche de revisión sobre PR2) | Sí | `git diff --numstat job-retry-recovery-a09-pr2 \| awk '{added += $1; deleted += $2} END {total = added + deleted; printf "added=%d deleted=%d total=%d\n", added, deleted, total; exit total >= 600}'` | exit 0 | `added=85 deleted=23 total=108` incluyendo las correcciones del PDD; PR3 base diff <600 líneas | passed | Sin enlace; stdout local |
| Causa del paso invalidado previo | Sí | `pandorx status 'd4b1c0ce2bac1ce0' --json --workspace '/tmp/pandorx-job-retry-a09'` | exit 0 | Respuesta: `status=failed`, `summary=invalidated`. Inspección completa: `state=invalidated`, `steps=0`, `lens_results=0`, `correction_attempts=0`, `changed_lines=0`; causa ausente/no disponible | inconclusive | Sin enlace; stdout local |
| S1, S3, S4 (regresión roja: retry con lease expirado y `failedAt` anterior) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/adapters/sqlite -run '^TestDelegateJobRetrySchedulingRejectsExpiredLease$' -count=1` | exit 1 | Antes del fix: `schedule retry with expired lease = <nil>, want ErrLeaseLost` | failed | Sin enlace; stdout local |
| S1, S3, S4 (retry rechaza lease expirado) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/adapters/sqlite -run '^TestDelegateJobRetrySchedulingRejectsExpiredLease$' -count=1` | exit 0 | `ok .../internal/project/adapters/sqlite 0.017s` | passed | Sin enlace; stdout local |
| S1, S3, S4 (jitter y scheduling del worker) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestExecuteJobSchedulesPreEffectRetryWithInjectedJitter$' -count=1` | exit 0 | `ok .../cmd/pandorx 0.039s` | passed | Sin enlace; stdout local |
| S1-S4 (suite SQLite completa) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/adapters/sqlite -count=1` | exit 0 | `ok .../internal/project/adapters/sqlite 2.204s` | passed | Sin enlace; stdout local |
| S1-S4 (formato de los archivos Go modificados) | Sí | `gofmt -w cmd/pandorx/worker_cmd.go internal/project/adapters/sqlite/delegate_job_repository_sqlite.go internal/project/adapters/sqlite/delegate_job_retry_test.go` | exit 0 | Sin salida | passed | Sin enlace; stdout local |
| S1-S4 (suite completa) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./... -count=1` | exit 0 | `cmd/pandorx 125.968s`; todos los paquetes con tests reportaron `ok`; los paquetes sin tests reportaron `[no test files]` | passed | Sin enlace; stdout local |
| Issue #9: capacidades adicionales no cubiertas por el contrato actual | Sí, reportar gap | Comparar [issue #9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) con el plan y modelo Go/SQL | `execution_timeout` job-level y accounting de recursos de todos los intentos no se agregaron; se conserva el gate global existente por ejecución. `retry_count` y `DelegateAttempt.Number` quedan separados | No ampliar alcance sin actualizar el PDD | not_run | [Issue #9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) |

### Gaps de alcance del issue #9

- El issue propone `execution_timeout`, `Retry-After`, fallback de provider y registrar recursos de todos los intentos. El PDD exige preservar el presupuesto global existente, que sigue aplicado por `EvaluateTokenBudget` sobre los steps de una ejecución; no se añadió contabilidad de tokens/costo por `DelegateAttempt` ni agregación cross-attempt. Los Attempts enlazan lineage/step; `retry_count` y `DelegateAttempt.Number` siguen siendo contadores distintos. Si se requiere contabilizar todos los intentos o persistir un timeout por Job, hace falta alcance aprobado adicional.
- Los errores post-start (incluidos timeout, rate limit o network errors ambiguos) siguen fallando cerrados según A14; solo se autoriza retry para una clasificación tipada confirmada pre-efecto. No se implementó Retry-After ni fallback de provider, coherente con el contrato conservador/no cambiar proveedor.
- El despacho correctivo de Pandorx quedó `invalidated` por scope gate porque el worktree reanudado evaluó una versión anterior de la Sección 7; el rechazo nombró `delegate_job_retry_test.go` y `pdd/review/job-retry-recovery-a09.md`. Ambos paths ya están declarados aquí. Los cambios correctivos y sus pruebas quedaron en la rama PR3 local, pero ese despacho no produjo un resultado sellado; la CLI tampoco permitió reusar su worktree porque estaba registrado para `fix/job-retry-recovery-a09-review`, no para `feat/job-retry-recovery-a09`.
- Excepción aprobada por el usuario el 2026-12-17: se acepta dejar sin causa el lineage invalidado `d4b1c0ce2bac1ce0`, porque la inspección completa muestra `steps=0`, `lens_results=0`, `correction_attempts=0`, `changed_lines=0`. No hay cambios o decisiones de implementación atribuibles a ese intento. El rerun del lineage `34e4c1f1c4bf7612` revisó el snapshot anterior a PR3; sus hallazgos de código no se consideran una revisión del commit PR3 actual.

## 9. Memoria del proyecto

- Consultada la memoria del proyecto para A14, fallos pre-efecto, contador de retries y generaciones de lease; la búsqueda especificada no devolvió coincidencias.
- Los contratos locales de A14 y A08 se verificaron en `pdd/progress/minimal-recovery-policy-a14.md`, `pdd/tasks/minimal-recovery-policy-a14.md` y `pdd/tasks/separate-job-attempt-a08.md`.
