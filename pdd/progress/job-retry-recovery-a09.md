# Plan: Políticas durables de reintento y recuperación de Jobs

Status: progress

## 1. Descripción y alcance

Implementar políticas durables de reintento y recuperación de Jobs.

Tamaño estimado: XL (~900-1500 líneas).

Estrategia de entrega: dos PRs apilados, cada uno con menos de 600 líneas de diff:

- PR1 apunta a `develop` y añade la política configurable y scheduling durable de reintentos.
- PR2 apunta a PR1 e integra clasificación tipada en el worker y recuperación segura de leases.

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
- `cmd/pandorx/worker_cmd.go`
- Migraciones de workspace SQLite y pruebas.

## 8. Evidencia de implementación y verificaciones

### Límites de las unidades de trabajo

- **PR1 — scheduling durable (S2, parte de S4):** política y configuración por Job, persistencia/migración, scheduling atómico de reintentos y filtro de Claim por fecha vencida. Base: `develop`; objetivo verificable: un retry elegible sobrevive a reinicio y no se reclama antes de tiempo.
- **PR2 — clasificación y recuperación (S1, S3, S4):** conectar únicamente fallos tipados pre-efecto, no reintentar fallos ambiguos/revisión, y terminalizar leases expirados como indeterminados sin reejecución. Base: PR1; objetivo verificable: los casos indeterminados producen cero nuevos Attempts.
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
| S1-S2, S4 (policy, request hash, migración SQLite) | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./internal/project/domain ./internal/project/app/delegate_jobs ./internal/shared/platform/sqlite -count=1` | exit 0 | Los tres paquetes `ok`; sqlite `0.457s` | passed | Sin enlace; stdout local |
| S1-S4 (gofmt de Go modificados) | Sí | `git diff --name-only -- '*.go' \| xargs -r gofmt -w` | exit 0 | Sin salida; formato aplicado | passed | Sin enlace; stdout local |
| S1-S4 (diff whitespace) | Sí | `git diff --check` | exit 0 | Sin salida | passed | Sin enlace; stdout local |
| S1-S4 (suite completa y lease indeterminado final) | Sí | Pendiente de ejecutar tras completar PR2 | Sin resultado todavía | PR2 no finalizado en esta etapa | not_run | No disponible |
| Issue #9 fuera del alcance S1-S4 (execution_timeout, Retry-After/fallback y accounting de recursos por intento/global) | Sí, reportar gap | Revisión de issue #9 y búsqueda de modelo Go/SQL | No implementado: el issue menciona estos campos/capacidades, pero el PDD no los aprueba; `DelegateAttempt` no contiene tokens/costo y el gate existente suma por ejecución/lineage | No ampliar alcance sin actualizar el PDD | not_run | [Issue #9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) |

### Gaps de alcance del issue #9

- El issue propone `execution_timeout`, `Retry-After`, fallback de provider y consumo de recursos por intento con presupuesto global. No hay `execution_timeout`/`attempt_count` en el esquema Go/SQL; `DelegateAttempt` solo conserva referencias a lineage/step y estado/códigos, mientras `EvaluateTokenBudget` agrega métricas dentro de una ejecución. Se dejan fuera del cambio aprobado y requieren decisión/PDD separado.
- Los errores post-start (incluidos timeout, rate limit o network errors ambiguos) siguen fallando cerrados según A14; el único retry autorizado es una clasificación tipada confirmada pre-efecto.

## 9. Memoria del proyecto

- Consultada la memoria del proyecto para A14, fallos pre-efecto, contador de retries y generaciones de lease; la búsqueda especificada no devolvió coincidencias.
- Los contratos locales de A14 y A08 se verificaron en `pdd/progress/minimal-recovery-policy-a14.md`, `pdd/tasks/minimal-recovery-policy-a14.md` y `pdd/tasks/separate-job-attempt-a08.md`.