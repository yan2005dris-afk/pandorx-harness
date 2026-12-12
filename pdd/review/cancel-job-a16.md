# Plan: [A16] Implementar cancelación individual para un executor soportado

Status: review

## 1. Descripción y alcance

Implementar cancelación explícita de un Job individual a través del executor local compartido `cliexec`. Un comando `pandorx job cancel <job_id>` registra la solicitud en la base workspace; el worker activo la observa durante el heartbeat, cancela su contexto y espera a que el executor reporte el fin del proceso administrado. Se persiste `queued → cancelled` cuando no hay proceso activo y `running → cancelling → cancelled` para una ejecución activa. La respuesta distingue “solicitud aceptada/en curso” de “proceso administrado detenido”.

El alcance es un Job por invocación, sin cancelación de grupos, hijos ni procesos remotos. Unix mantiene la garantía existente de detener el grupo privado de procesos; Windows detiene solo el proceso hijo directo. La evidencia indica la garantía por plataforma y no afirma que efectos remotos se reviertan ni que descendientes desacoplados hayan terminado. Si no se confirma el fin del proceso administrado, el Job permanece `cancelling` y no se reencola automáticamente.

Tamaño estimado: M. Estrategia de entrega: Stacked PRs. La medición del primer diff completo dio 693 líneas, por lo que la entrega aprobada se divide en dos PRs apilados. PR1 `feat/cancel-job-a16-core`, base `develop`, contiene modelo/transiciones/eventos, operaciones SQLite/servicio y propagación de AttemptID en el lease del worker con sus pruebas; deja la cancelación inerte, sin comando ni comportamiento público expuesto. PR2 `feat/cancel-job-a16-executor`, base `feat/cancel-job-a16-core`, conecta CLI, heartbeat/worker y `cliexec`, añade pruebas integradas y cierra la evidencia PDD. Cada diff debe quedar bajo 600 líneas frente a su base inmediata; la issue #42 solo se resuelve al integrar PR2.

## 2. Dependencias previas

- A15 #41, contrato candidato de cancelación, integrada en PR #108 (merge commit `9bc68273bbfee731854aac36d78f60ef5d4a9abb`).
- A07 #33, matriz de transiciones/eventos, integrada.
- A13, identidad durable de Attempt y fencing por `lease_generation`, integrada.
- Base PR1: `develop` en `9bc68273bbfee731854aac36d78f60ef5d4a9abb`. Base PR2: rama `feat/cancel-job-a16-core`.

## 3. Specs numeradas

- **S1 — Solicitud y estados:** añadir `cancelling` y `cancelled` a la máquina de estados. La solicitud desde `queued` termina directamente en `cancelled`; desde `running` hace CAS a `cancelling` ligada al Attempt y lease_generation actuales. Estados pausados y terminales rechazan la solicitud sin mutación. Repetir una solicitud ya aceptada devuelve el estado actual sin emitir eventos duplicados.
- **S2 — Persistencia y concurrencia:** ampliar el port/service y el repositorio SQLite con operaciones de petición y confirmación. Mantener estados y `delegation_group_events` atómicos; una carrera con Claim, Complete, Fail, Heartbeat o una segunda cancelación tiene un ganador CAS. `cancelling` nunca es claimable; las escrituras del owner antiguo siguen cercadas.
- **S3 — Worker y executor:** durante Heartbeat, reconocer una petición de cancelación para el mismo Attempt como causa tipada distinta de pérdida de lease o error SQLite. Cancelar el contexto de `executeJob`, propagarlo a `cliexec`, y persistir `cancelled` únicamente después de que el runner vuelva con la cancelación confirmada del proceso administrado. No convertir la cancelación en `failed` desde el defer genérico ni publicar `done`.
- **S4 — CLI y evidencia:** añadir `pandorx job cancel <job_id>` con salida clara para `cancelled` inmediato, `cancelling` aceptado, repetición idempotente, Job inexistente y estados no cancelables. Registrar actor categórico y causa sin texto sensible. Preservar logs, lineage/steps, worktree y archivos parciales según el comportamiento actual; exponer que son parciales y que no hubo rollback de efectos externos.
- **S5 — Verificación por plataforma:** probar estados y CAS con SQLite temporal y dos conexiones; usar procesos hijos controlados para comprobar terminación Unix y el límite Windows de proceso hijo directo/`WaitDelay`. No ejecutar pruebas destructivas contra procesos o datos reales.

## 4. Contrato de entrada

Issue #42 y A15 revisadas. En `develop` el dominio admite `queued`, `running`, pausados y estados terminales, pero no cancelación; `ValidateDelegateJobTransition` centraliza las transiciones. `delegation_jobs.state` es texto, sin CHECK de estados, y el journal durable ya registra eventos de transición. `JobRepository` ofrece `Heartbeat` pero no operación de cancelación. `pandorx job` no tiene subcomando `cancel`. El worker propaga cancelación de contexto y `cliexec.Run` ya administra procesos: Unix usa grupo privado y Windows termina solo al hijo directo. La base local parte del merge de A15 `9bc68273bbfee731854aac36d78f60ef5d4a9abb`.

## 5. Contrato de salida

- Comando individual `pandorx job cancel <job_id>` con respuesta que no confunde aceptación con parada confirmada.
- Estados/transiciones/eventos durables, idempotentes y protegidos por CAS/fencing.
- El worker cancela el proceso `cliexec` gestionado y solo registra terminal `cancelled` tras confirmación local; proceso incierto queda en `cancelling`, sin reclaim automático.
- Pruebas de transiciones, competencia y procesos controlados. Limitaciones Unix/Windows documentadas.
- Entrega apilada: PR1 aporta la base durable sin activar comportamiento público; PR2 completa cancelación CLI/worker/executor. Ambos diffs quedan bajo 600 líneas contra su base inmediata; la issue #42 solo se cierra con PR2.
- Actualización de este PDD con comandos exactos, resultados, cobertura faltante y diff-size. No se cierran issues relacionadas.

## 6. Seguridad y resiliencia

- La escritura local autorizada sobre la base del proyecto es el límite de acceso del subcomando; no se inventa identidad de usuario ni un endpoint remoto.
- Guardar eventos en la misma transacción que el CAS y sin texto libre sensible.
- Exigir el Attempt y `lease_generation` que originaron la petición; no permitir al owner cercado completar, fallar o publicar tras cancelarse.
- `cancelling` no es terminal ni claimable. La pérdida de worker o evidencia ambigua no se transforma en `cancelled` ni reencola trabajo; reconciliación tras crash queda como limitación explícita.
- No prometer terminación de procesos fuera de la garantía de `cliexec` de cada plataforma ni rollback de efectos externos.
- Pruebas de procesos con temporales y ejecutables hijos controlados; nunca matar procesos ajenos.

## 7. Archivos afectados

### PR1 — `feat/cancel-job-a16-core` (base `develop`)

- `internal/project/domain/delegate_job.go`
- `internal/project/domain/delegate_job_transition.go` y pruebas
- `internal/project/domain/delegate_group.go` (actores/causas)
- `internal/project/app/delegate_jobs/job_repository.go` y `service.go`
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` y pruebas de repositorio/eventos
- `cmd/pandorx/worker_cmd.go` (propagar AttemptID en el lease existente) y `cmd/pandorx/lease_test_helper_test.go`
- `pdd/tasks/cancel-job-a16.md`
- `pdd/progress/cancel-job-a16.md` (plan aprobado y evidencia del PR1)

### PR2 — `feat/cancel-job-a16-executor` (base `feat/cancel-job-a16-core`)

- `cmd/pandorx/job_cmd.go` o nuevo `cmd/pandorx/job_cancel.go`, con pruebas CLI
- `cmd/pandorx/worker_cmd.go` y pruebas de cancelación de worker
- `internal/orchestration/adapters/providers/cliexec` y pruebas de proceso controlado multiplataforma
- `pdd/progress/cancel-job-a16.md` (evidencia final; mover a review al completar)

## 8. Evidencia de verificación

- La proyección inicial de un único PR midió 693 líneas, por encima del límite de 600; se dividió en dos PRs apilados aprobados por el usuario.
- PR1 `feat/cancel-job-a16-core`, base `develop` (`9bc68273`): Pandorx midió 409/600 líneas (`+400 -9`). Recomendó dividir por superar 400, pero cumple el límite máximo.
- PR2 `feat/cancel-job-a16-executor`, base PR1 (`fa651005`): Pandorx midió 307/600 líneas (`+300 -7`), incluido el movimiento del PDD a revisión.
- Pruebas dirigidas ejecutadas en el worktree completo: `go test ./internal/project/domain ./internal/project/adapters/sqlite ./cmd/pandorx -run 'TestValidateDelegateJobTransition|TestCancellationTransitionsAreDurableIdempotentAndAttemptFenced|TestCancellationEventFailureRollsBackAndCompleteRaceHasOneWinner|TestExecuteJobCancellationWaitsForProviderReturn|TestJobCancelCommandReportsIdempotentStates' -count=1` y `go test ./internal/orchestration/adapters/providers/cliexec -run 'TestRun(CancellationStopsManagedProcessTree|BoundsWaitForDetachedDescendant)' -count=1`; ambos comandos pasaron. `git diff --check` pasó tras retirar un salto sobrante de EOF.
- La compilación cruzada de la prueba Windows y `go vet ./...` constan como pasados por el implementer; no se ejecutó runtime Windows. La suite completa `go test ./...` no se considera validada.
