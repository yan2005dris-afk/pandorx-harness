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

Plan aprobado en el board SQLite de Pandorx (`persist-job-attempt-identity-a13`, estado `progress`), schema workspace v6 y consumidores de `Claim`/`Lease` inspeccionados. La implementación original quedó limitada por Section 7 del plan aprobado. Después, el usuario amplió expresamente el alcance para actualizar cinco tests de `internal/shared/platform/sqlite` que esperaban v6 y volver a ejecutar las suites afectadas. Esa ampliación cubrió `delegation_group_events_migration_test.go`, `legacy_memory_migration_test.go`, `project_memory_migration_test.go`, `project_memory_ranking_migration_test.go` y `workspace_memory_readonly_test.go`; no autorizó más cambios de producción.

## 5. Contrato de salida

Una identidad por claim aceptado, retornada en el `DelegateJob` reclamado; esquema versionado v7; atomicidad de Job/Attempt/evento; Jobs existentes preservados sin backfill inferido; diff máximo 600 líneas.

## 6. Seguridad y resiliencia

Las pruebas usan SQLite temporal (`t.TempDir()`) y conexiones independientes. Ninguna DB real, prompt, output, error o secreto se usó. No se inició CI ni reviewer automático, y no se cerró issue ni abrió PR.

## 7. Archivos afectados

- `internal/project/adapters/sqlite/delegate_job_lease_test.go`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`
- `internal/project/adapters/sqlite/delegate_job_schema_equivalence_test.go`
- `internal/project/app/delegate_jobs/job_repository.go`
- `internal/project/domain/delegate_attempt.go`
- `internal/project/domain/delegate_job.go`
- `internal/shared/platform/sqlite/delegation_group_events_migration_test.go`
- `internal/shared/platform/sqlite/engine.go`
- `internal/shared/platform/sqlite/engine_test.go`
- `internal/shared/platform/sqlite/legacy_memory_migration_test.go`
- `internal/shared/platform/sqlite/project_memory_migration_test.go`
- `internal/shared/platform/sqlite/project_memory_ranking_migration_test.go`
- `internal/shared/platform/sqlite/schema_workspace.go`
- `internal/shared/platform/sqlite/workspace_memory_readonly_test.go`
- `pdd/progress/persist-job-attempt-identity-a13.md` (registro de implementación, ampliación aprobada y evidencia).
- Total: 15 archivos, incluyendo la implementación autorizada inicialmente y los cinco tests añadidos con aprobación posterior.

## 8. Evidencia

### S1 — Contrato y consumidores

La tabla `delegation_attempts` registra ID opaco, Job, `lease_generation`, owner y hora. `Claim` asigna `AttemptID` al Job devuelto dentro de la transacción ganadora; el campo no se persiste duplicado en `delegation_jobs`. `Lease` conserva `JobID`, `WorkerID` y `Generation`; no se cambió la identidad de fencing ni los predicados de escritura. Cada reclaim/resume reclama un nuevo Attempt; el Job existente no garantiza inicio del proveedor. Los consumidores de Claim fueron inspeccionados; cambiar callers fuera de Section 7 no es necesario para exponer el ID en el Job reclamado.

### S2 — Esquema y migración

Workspace schema v7 crea `delegation_attempts` con `UNIQUE(job_id, lease_generation)`. La migración recrea la tabla y conserva el Job previo, sin inventar Attempts históricos. La comparación de esquema verifica tabla fresca frente a v6 migrado. La prueba SQLite dirigida observó v6→v7 y cero filas de Attempt para un Job legacy sin evidencia de claims.

### S3 — Atomicidad y concurrencia

El Attempt se inserta tras ganar el CAS y antes del evento existente, dentro de la misma transacción. Pruebas inyectan fallos tanto en la inserción de Attempt como en la del evento y confirman que Job/generación/eventos/Attempts revierten juntos. Dos conexiones independientes producen un solo claim ganador y Attempt; reclaim y resume crean IDs nuevos con generaciones 1, 2 y 3 y preservan el historial.

### S4 — Verificación

Cada fila tiene exactamente un estado: `passed`, `failed`, `not_run` o `inconclusive`. Los outputs no tienen enlace persistente; se conserva aquí el comando y salida observada. La primera suite completa detectó cinco expectativas obsoletas de schema v6; los cinco tests están incluidos en Section 7 y se actualizaron a v7. La suite completa pasó después de la corrección.

| Spec IDs | Check | Requerido | Comando exacto / CI job | Exit code / resultado | Salida observada | Enlace de salida | Estado |
|---|---|---:|---|---|---|---|---|
| S1-S4 | Leer plan aprobado del board | Sí | `pandorx task show 'persist-job-attempt-identity-a13' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` | 0 | Slug y `plan_markdown` correctos; status `progress`; especifica Claim aceptado y archivos Section 7. | Sin enlace persistente; salida CLI. | passed |
| S1-S4 | Consultar memoria del proyecto | Sí | `pandorx memory search 'persist-job-attempt-identity-a13 SQLite migrations workspace schema v7 verification scope gate' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory` | 0 | 5 coincidencias; no surgió una decisión directa sobre este scope gate; JOB-07/JOB-08 siguen como propuestas. | Sin enlace persistente; salida CLI. | passed |
| S2, S4 | Aprobación y corrección del scope gate | Sí | Autorización humana explícita en Issue Task (sin comando CLI) | Aprobado | Alcance limitado a los cinco tests listados en Section 7 y este PDD; producción y otros archivos quedan fuera. | Instrucción de usuario en esta tarea; no hay enlace independiente. | passed |
| S2 | Reproducir migración roja antes del cambio | Sí | `go test ./internal/shared/platform/sqlite -run '^TestWorkspaceV6MigratesAttemptTableWithoutBackfill$' -count=1` | 1 (fallo esperado) | `workspace schema version = 6, want 7`; el test reprodujo migración ausente. | Sin enlace persistente; salida de terminal. | passed |
| S2, S4 | Cinco tests de migración/solo lectura con expectativas v7, repetidos en esta continuación | Sí | `go test ./internal/shared/platform/sqlite -run 'Test(WorkspaceV5MigratesGroupEventsWithoutLosingCursor|LegacyMemoryMigrationDropsEmptyTables|ProjectMemoryMigrationSnapshotFailureCommitsAndRebuildsOnNextOpen|ProjectMemoryRankingMigrationBackfillsMetadata|OpenReadOnlyWarnsForPendingWorkspaceMigrationWithoutMutation)$' -count=1` | 0 | `internal/shared/platform/sqlite` `ok` (0.315s); incluyen schema esperado v7 y warning `older than 7`. | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S1-S4 | Suite completa de paquetes afectados antes de corregir expectativas | No; validación diagnóstica histórica | `go test ./internal/project/adapters/sqlite ./internal/shared/platform/sqlite -count=1` | 1 | `internal/project/adapters/sqlite` pasó; `internal/shared/platform/sqlite` falló en cinco expectativas workspace v6 obsoletas, resueltas en los reruns posteriores. | Sin enlace persistente; salida de terminal. | failed |
| S1-S4 | Suite completa de paquetes afectados tras actualizar expectativas (repetida en esta continuación) | Sí | `go test ./internal/project/adapters/sqlite ./internal/shared/platform/sqlite -count=1` | 0 | `internal/project/adapters/sqlite` `ok` (3.704s); `internal/shared/platform/sqlite` `ok` (0.748s). | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S2-S4 | Migración, equivalencia, carrera, reclaim/resume y rollback dirigido | Sí | `go test ./internal/project/adapters/sqlite ./internal/shared/platform/sqlite -run 'Test(WorkspaceV6MigratesAttemptTableWithoutBackfill|MigratedSchemaMatchesFreshSchema|TwoWorkersClaimTheSameJobOnce|ClaimAttemptsPersistAcrossReclaimAndResume|ClaimAttemptInsertFailureRollsBackJobAndEvent|ClaimEventInsertFailureRollsBackAttemptAndJob)$' -count=1` | 0 | `internal/project/adapters/sqlite` `ok` (0.272s); `internal/shared/platform/sqlite` `ok` (0.157s). | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S3-S4 | Carrera dirigida con race detector | Sí | `go test -race ./internal/project/adapters/sqlite -run 'Test(TwoWorkersClaimTheSameJobOnce|ClaimAttemptsPersistAcrossReclaimAndResume)$' -count=1` | 0 | `internal/project/adapters/sqlite` `ok` (1.394s); sin reporte del race detector. | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S1-S4 | Formato de los cinco tests autorizados | Sí | `gofmt -d internal/shared/platform/sqlite/delegation_group_events_migration_test.go internal/shared/platform/sqlite/legacy_memory_migration_test.go internal/shared/platform/sqlite/project_memory_migration_test.go internal/shared/platform/sqlite/project_memory_ranking_migration_test.go internal/shared/platform/sqlite/workspace_memory_readonly_test.go` | 0 | Salida vacía; sin diferencias de formato. | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S1-S4 | Whitespace en el diff contra develop | Sí | `git diff --check develop --` | 0 | Salida vacía; sin diagnósticos. | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S1-S4 | Tamaño del diff contra develop | Sí | `git diff --numstat develop -- | awk '{a+=$1; d+=$2; n++} END {total=a+d; printf "files=%d added=%d deleted=%d total=%d limit=600\n", n, a, d, total; if (total > 600) exit 1}'` | 0 | `files=15 added=386 deleted=14 total=400 limit=600`. | Sin enlace persistente; salida de terminal de esta sesión. | passed |
| S1-S4 | Scope acumulado del worktree | Sí | `git diff --name-only develop...HEAD` y `git status --short --branch` | 0 | Rama `feat/persist-job-attempt-identity-a13`; 15 archivos, todos enumerados en Section 7. La continuación solo actualizó los cinco tests aprobados y este PDD; la implementación de producción corresponde al alcance inicial aprobado. | Sin enlace persistente; salida CLI de esta sesión. | passed |
| S1-S4 | CI | No; no se inició | Ninguno | No ejecutado | No hay job ni logs. | No disponible. | not_run |
| S1-S4 | Reviewer automático | No; no iniciado | Ninguno | No ejecutado | No se inició reviewer automático. | No disponible. | not_run |

### Límites y estado

- Los fallos de diagnóstico previos por expectativas v6 están resueltos: la suite completa y los checks dirigidos/race se repitieron y pasaron. Ningún check requerido actual queda sin evidencia.
- No se inició CI ni reviewer automático, no se cerró issue y no se abrió PR.
