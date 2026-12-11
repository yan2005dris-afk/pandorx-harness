# Plan: [A13] Persistir identidad de intento con claim atómico

Status: progress

## 1. Descripción y alcance

Persistir una identidad durable para cada claim exitoso de un Job. Attempt identifica el ciclo de propiedad aceptado por Claim; cada claim nuevo, incluido reclaim y claim posterior a reanudación, crea un `attempt_id` opaco e inmutable. Un claim que pierde el CAS no crea Attempt. `lease_generation` sigue siendo el fencing token independiente; Attempt no garantiza que el proveedor haya comenzado. Rollback no debe dejar Job reclamado ni Attempt huérfano.

Se conserva el contrato actual de `DelegateJob` y las escrituras existentes siguen identificando Job y aplicando fencing por `lease_generation`. No se migran resultados, outputs, errores, prompts ni sesiones; no se implementan reintentos, retención, cancelación ni cambios de proveedor.

## 2. Dependencias previas

- A12 (#38) y contratos de fencing/eventos atómicos de A07 (#33) y A11 (#37).
- JOB-07 y JOB-08 siguen como propuestas en memoria, no como decisiones que amplíen este alcance.

## 3. Specs numeradas

- **S1 — Contrato de Attempt:** claim aceptado, ID opaco, único por Job/generación; reclaim y reanudaciones crean identidades nuevas; Claim/Lease conservan compatibilidad y `lease_generation` conserva fencing.
- **S2 — Persistencia/migración:** almacenamiento mínimo con Job, generación, owner y tiempo; unicidad por Job/generación; migración v6→v7 sin fabricar historial previo.
- **S3 — Claim atómico:** CAS, Attempt y evento se confirman/revierten juntos; perdedor no inserta y reclaim preserva Attempts anteriores.
- **S4 — Evidencia:** SQLite temporal para migración v6, equivalencia de esquema, rollback inducido y carrera de dos conexiones; verificar reclaim y límites.

## 4. Contrato de entrada

Plan aprobado en el board SQLite de Pandorx (`persist-job-attempt-identity-a13`, estado `progress`), schema workspace v6 y consumidores de `Claim`/`Lease` inspeccionados. Cambios de código limitados a la lista de Section 7 del plan del board.

## 5. Contrato de salida

Una identidad por claim aceptado, retornada en el `DelegateJob` reclamado; esquema versionado v7; atomicidad de Job/Attempt/evento; Jobs existentes preservados sin backfill inferido; diff máximo 600 líneas.

## 6. Seguridad y resiliencia

Las pruebas usan SQLite temporal (`t.TempDir()`) y conexiones independientes. Ninguna DB real, prompt, output, error o secreto se usó. No se inició CI ni reviewer automático, y no se cerró issue ni abrió PR.

## 7. Archivos afectados

- `pdd/progress/persist-job-attempt-identity-a13.md` (este registro; los demás archivos deben ser los enumerados en el plan del board).
- Se modificaron solo archivos de Section 7; cambios adicionales requerirían aprobación de alcance.

## 8. Evidencia

### S1 — Contrato y consumidores

La tabla `delegation_attempts` registra ID opaco, Job, `lease_generation`, owner y hora. `Claim` asigna `AttemptID` al Job devuelto dentro de la transacción ganadora; el campo no se persiste duplicado en `delegation_jobs`. `Lease` conserva `JobID`, `WorkerID` y `Generation`; no se cambió la identidad de fencing ni los predicados de escritura. Cada reclaim/resume reclama un nuevo Attempt; el Job existente no garantiza inicio del proveedor. Los consumidores de Claim fueron inspeccionados; cambiar callers fuera de Section 7 no es necesario para exponer el ID en el Job reclamado.

### S2 — Esquema y migración

Workspace schema v7 crea `delegation_attempts` con `UNIQUE(job_id, lease_generation)`. La migración recrea la tabla y conserva el Job previo, sin inventar Attempts históricos. La comparación de esquema verifica tabla fresca frente a v6 migrado. La prueba SQLite dirigida observó v6→v7 y cero filas de Attempt para un Job legacy sin evidencia de claims.

### S3 — Atomicidad y concurrencia

El Attempt se inserta tras ganar el CAS y antes del evento existente, dentro de la misma transacción. Pruebas inyectan fallos tanto en la inserción de Attempt como en la del evento y confirman que Job/generación/eventos/Attempts revierten juntos. Dos conexiones independientes producen un solo claim ganador y Attempt; reclaim y resume crean IDs nuevos con generaciones 1, 2 y 3 y preservan el historial.

### S4 — Verificación

Cada fila tiene exactamente un estado: `passed`, `failed`, `not_run` o `inconclusive`. Los outputs no tienen enlace persistente; se conserva aquí el comando y salida observada. La suite completa deja un fallo abierto por expectativas de versión en tests fuera de Section 7.

| Spec IDs | Check | Requerido | Comando exacto / CI job | Exit code / resultado | Salida observada | Enlace de salida | Estado |
|---|---|---:|---|---|---|---|---|
| S1-S4 | Leer plan aprobado del board | Sí | `pandorx task show 'persist-job-attempt-identity-a13' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` | 0 | Slug y `plan_markdown` correctos; status `progress`; especifica Claim aceptado y archivos Section 7. | Sin enlace persistente; salida CLI. | passed |
| S1-S4 | Consultar memoria del proyecto | Sí | `pandorx memory search 'persist-job-attempt-identity-a13 claim Attempt lease_generation reclaim resume schema v7' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory` | 0 | 5 coincidencias; JOB-07/JOB-08 son propuestas, sin decisión contradictoria. | Sin enlace persistente; salida CLI. | passed |
| S2 | Reproducir migración roja antes del cambio | Sí | `go test ./internal/shared/platform/sqlite -run '^TestWorkspaceV6MigratesAttemptTableWithoutBackfill$' -count=1` | 1 (fallo esperado) | `workspace schema version = 6, want 7`; el test reprodujo migración ausente. | Sin enlace persistente; salida de terminal. | passed |
| S2-S4 | Migración, equivalencia, carrera, reclaim/resume y rollback dirigido | Sí | `go test ./internal/project/adapters/sqlite ./internal/shared/platform/sqlite -run 'Test(WorkspaceV6MigratesAttemptTableWithoutBackfill|MigratedSchemaMatchesFreshSchema|TwoWorkersClaimTheSameJobOnce|ClaimAttemptsPersistAcrossReclaimAndResume|ClaimAttemptInsertFailureRollsBackJobAndEvent|ClaimEventInsertFailureRollsBackAttemptAndJob)$' -count=1` | 0 | Ambos paquetes `ok`; migración, comparación de esquema, carrera, reclaim/resume y dos causas de rollback pasaron. | Sin enlace persistente; salida de terminal. | passed |
| S3-S4 | Carrera dirigida con race detector | Sí | `go test -race ./internal/project/adapters/sqlite -run 'Test(TwoWorkersClaimTheSameJobOnce|ClaimAttemptsPersistAcrossReclaimAndResume)$' -count=1` | 0 | Paquete `internal/project/adapters/sqlite` `ok`; sin reporte del race detector. | Sin enlace persistente; salida de terminal. | passed |
| S1-S4 | Suites completas de paquetes afectados | No; validación ampliada | `go test ./internal/project/adapters/sqlite ./internal/shared/platform/sqlite -count=1` | 1 | El paquete de adapters pasó; cinco tests de sqlite fallaron porque esperan schema v6: `TestWorkspaceV5MigratesGroupEventsWithoutLosingCursor`, `TestLegacyMemoryMigrationDropsEmptyTables`, `TestProjectMemoryMigrationSnapshotFailureCommitsAndRebuildsOnNextOpen`, `TestProjectMemoryRankingMigrationBackfillsMetadata`, `TestOpenReadOnlyWarnsForPendingWorkspaceMigrationWithoutMutation`. Los archivos están fuera de Section 7. | Sin enlace persistente; salida de terminal. | failed |
| S1-S4 | Formato Go | Sí | `gofmt -d internal/project/domain/delegate_attempt.go internal/project/domain/delegate_job.go internal/project/app/delegate_jobs/job_repository.go internal/project/adapters/sqlite/delegate_job_repository_sqlite.go internal/project/adapters/sqlite/delegate_job_lease_test.go internal/project/adapters/sqlite/delegate_job_schema_equivalence_test.go internal/shared/platform/sqlite/engine.go internal/shared/platform/sqlite/engine_test.go internal/shared/platform/sqlite/schema_workspace.go` | 0 | Sin diferencias de formato. | Sin enlace persistente; salida de terminal. | passed |
| S1-S4 | Whitespace en cambios rastreados y progreso | Sí | `git diff --check develop -- && output=$(git diff --no-index --check /dev/null pdd/progress/persist-job-attempt-identity-a13.md 2>&1); rc=$?; if [ "$rc" -eq 1 ] && [ -z "$output" ]; then printf 'PDD progress: no whitespace diagnostics\n'; else printf '%s\n' "$output"; test "$rc" -eq 0; fi` | 0 | `PDD progress: no whitespace diagnostics`; `git diff --check` sin diagnósticos. | Sin enlace persistente; salida de terminal. | passed |
| S1-S4 | Tamaño del diff contra `develop` | Sí | `awk '{a+=$1; d+=$2; n++} END {total=a+d; printf "files=%d added=%d deleted=%d total=%d limit=600\n", n, a, d, total; if (total > 600) exit 1}' < <(git diff --numstat develop --; git diff --no-index --numstat /dev/null internal/project/domain/delegate_attempt.go || test $? -eq 1; git diff --no-index --numstat /dev/null pdd/progress/persist-job-attempt-identity-a13.md || test $? -eq 1)` | 0 | `files=10 added=370 deleted=6 total=376 limit=600`. `develop` y `merge-base HEAD develop` resuelven a `4b86b3714c307547580951bcf966a904b44d854d`. | Sin enlace persistente; salida de terminal. | passed |
| S1-S4 | Scope del worktree | Sí | `git status --short --branch` | 0 | Rama `feat/persist-job-attempt-identity-a13`; todos los cambios están en Section 7 (incluyendo este PDD de progreso). | Sin enlace persistente; salida de terminal. | passed |
| S1-S4 | CI | No; no se inició | Ninguno | No ejecutado | No hay job ni logs. | No disponible. | not_run |
| S1-S4 | Reviewer automático | No; prohibido por instrucción | Ninguno | No ejecutado | No se inició reviewer. | No disponible. | not_run |

### Límites y bloqueo

- La verificación dirigida pasa; la suite completa no está verde porque cinco pruebas de migración/solo lectura tienen expectativas de versión v6. Actualizarlas exige modificar `internal/shared/platform/sqlite/delegation_group_events_migration_test.go`, `legacy_memory_migration_test.go`, `project_memory_migration_test.go`, `project_memory_ranking_migration_test.go` y `workspace_memory_readonly_test.go`, archivos fuera de Section 7.
- Se detiene la implementación sin tocar esos archivos; queda pendiente autorización humana para ampliar el alcance y volver a ejecutar la suite completa. No se inició reviewer automático, no se cerró issue y no se abrió PR.