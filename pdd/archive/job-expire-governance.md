# Plan: Proteger expiración administrativa de jobs

Status: done

## 1. Descripción y alcance

Cerrar la brecha concreta de transición administrativa identificada en #2: `Expire` se documenta como expiración de un job en cola, pero su predicado permite modificar también `running`, `needs_input` y `awaiting_review_approval`. Restringirla atómicamente a `queued` y verificar que no puede interferir con un claim concurrente. Mantener `ExpireClaimed`, que utiliza lease y es la ruta del TTL del worker.

Tamaño estimado: M (~150–350 líneas).
Estrategia de entrega: Single PR a develop actualizado, máximo 600 líneas contra la base real. Si la auditoría detecta más de 600 líneas o dependencias nuevas, parar y proponer Stacked PRs antes de ampliar el alcance.

Fuera de alcance: centralización general de la máquina de estados (#7), cancelación completa de jobs (#10), cambios de proveedores, garantía universal para procesos Windows o efectos remotos ya aceptados. #2 solo se cerrará tras contrastar también esos límites con sus criterios y una decisión humana.

## 2. Dependencias previas

- Base `origin/develop` en `241c336` o posterior; verificar la referencia remota al iniciar la implementación.
- El P0 previo y la serie #22–#25 están integrados. La ruta de TTL utiliza `ExpireClaimed`; `Service.Expire` es un método público de aplicación sin consumidores de producción encontrados mediante búsqueda de referencias en este repositorio. Confirmar navegación y consumidores externos conocidos antes de cambiar el contrato.
- La rama de planificación es `plan/job-expire-governance`, en worktree aislado; preservar el checkout original y cambios no relacionados.
- Delegación seleccionada por el usuario: antes del encargo verificar `pandorx delegation status` y perfiles efectivos; usar CLI con linaje. No activar revisión automática sin autorización específica.

## 3. Specs numeradas

- **S1 — Estado permitido:** `Expire` solo actualiza una fila si `state = 'queued'`; conserva motivo y fecha terminal; rechaza `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired`, `skipped` y estados desconocidos, sin modificar ningún campo. Preservar `ErrNotFound` para cero filas, salvo que la auditoría demuestre un contrato distinto y se apruebe el cambio.
- **S2 — Fencing existente:** `ExpireClaimed` solo opera con lease vigente y coincide propietario, generación y estado. Retener sus errores y semántica; probar que un worker antiguo no puede expirar un job reclamado por otro.
- **S3 — Carrera:** ejecutar expiración administrativa y claim con dos conexiones independientes y barreras. En cada ejecución exactamente una transición gana: `expired` sin invocación del proveedor, o `running` con expiración rechazada. Cubrir también un job que se reencola y actualizar el fixture para evitar suposiciones sobre orden.
- **S4 — Auditoría:** inspeccionar llamadas de `Expire`, `ExpireClaimed`, `ResumeWithAnswer`, `ResolveSuspendedJob` y decisiones hijas; registrar qué contratos quedan cubiertos y qué falta para #2. No introducir cambios de comportamiento en otras transiciones sin aprobación.
- **S5 — Gates:** probar matriz de estados, inexistente, terminal, carrera, recuperación, S2 y pruebas existentes de TTL; `go test -race` en paquetes afectados, tests dirigidos de `cmd/pandorx`, builds exigidos por CI y `pandorx pdd pr-size`.

## 4. Contrato de entrada

`Expire(ctx, id, reason, finishedAt)` conserva su firma. Puede solicitarse sobre cualquier ID, pero solo un job `queued` es elegible. `finishedAt` vacío mantiene la normalización existente. `ExpireClaimed(ctx, Lease, reason, finishedAt)` conserva su firma y propiedad de lease. La concurrencia y el estado previo se comprueban en el `UPDATE`, no mediante una lectura previa sin predicado.

## 5. Contrato de salida

- `queued` → `expired`: se guarda motivo y fecha una sola vez; retorno `nil`.
- Job ausente o en otro estado: `ErrNotFound`, sin cambios ni evento de transición.
- `ExpireClaimed` con lease perdido: `ErrLeaseLost`, sin cambios.
- Claim/expiración concurrentes: una sola transición efectiva; no hay ejecución de un job ya expirado ni expiración de uno ya reclamado.
- Las referencias a #2 deben indicar que ningún fencing local revierte publicaciones remotas ya aceptadas ni garantiza procesos que escapan del grupo gestionado. No cerrar el issue automáticamente.

## 6. Seguridad y resiliencia

Pruebas destructivas solo con SQLite en `t.TempDir` y repositorios/ejecutables falsos controlados. Dos conexiones independientes, barreras y plazos acotados; repetir bajo `-race`, verificar estado y datos finales en cada resultado. No intervenir bases, jobs, worktrees ni proveedores reales. Mantener transacciones cortas y consultas parametrizadas. No se requiere migración ni modificación de datos existentes.

## 7. Archivos afectados

- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`: predicado de `Expire` y comentarios.
- `internal/project/adapters/sqlite/delegate_job_*test.go`: pruebas de estados, carreras y regresión de fencing.
- `internal/project/app/delegate_jobs/`: solo si la auditoría muestra que los contratos o comentarios requieren ajuste compatible.
- Mocks o consumidores existentes únicamente si las pruebas lo requieren. No modificar `docs/tesis/**`.

## 8. Evidencia

- **S4/S5 — plan y specs (requerido: sí; estado: passed).** `pandorx pdd read job-expire-governance`; código 0, salida con `Status: progress` y specs S1–S5. El plan aprobado indicado por el encargo también está presente en `/tmp/pandorx-job-expire-plan/pdd/progress/job-expire-governance.md`; no se amplió su alcance.
- **S4 — memoria del proyecto (requerido: sí; estado: inconclusive).** `pandorx memory search "SQLite DelegateJob Expire ExpireClaimed transiciones"`; código 1, `database not found .../pandorx.db. Has the project been initialized?`. No se pudo recuperar memoria de este workspace; no se escribió un recuerdo sin procedencia verificable. Sin enlace persistente.
- **S5 — base de tamaño (requerido: sí; estado: passed).** `git branch --show-current && git rev-parse HEAD && git rev-parse origin/develop && git merge-base HEAD origin/develop`; código 0; `origin/develop` y el merge-base son `241c336c053af93dd518c469582c151237934042`, la base mínima del plan.
- **S1 — rojo previo (requerido: sí; estado: passed).** `go test ./internal/project/adapters/sqlite -run '^TestExpireOnlyQueuedJobs$' -count=1`; código de salida 1, esperado para la reproducción anterior al fix. Falló porque `Expire` devolvió `nil` para `running`, `needs_input`, `awaiting_review_approval` y `unexpected`; terminales y `queued` no fallaron. Salida observada en la transcripción de ejecución; no se generó URL/log persistente.
- **S1 — matriz, normalización y reencolado tras el fix (requerido: sí; estado: passed).** `go test ./internal/project/adapters/sqlite -run '^TestExpireOnlyQueuedJobs$|^TestExpireQueuedJobNormalizesZeroFinishedAt$|^TestExpireRequeuedJob$|^TestExpireAndClaimRaceOnRequeuedJob$' -count=1`; código 0, `ok .../internal/project/adapters/sqlite 0.267s`. Comprueba todos los estados de S1, inexistente/`ErrNotFound`, conservación de campos, normalización de `finishedAt` cero y `needs_input → queued → expired`.
- **S2/S3/S5 — regresión de fencing, TTL y carrera (requerido: sí; estado: passed).** `go test -race ./internal/project/adapters/sqlite -count=1`; código 0, `ok .../internal/project/adapters/sqlite 38.740s`. Incluye `TestLostLeaseCannotWrite` (lease vieja retorna `ErrLeaseLost` y el job sigue `running` bajo el worker nuevo), tests existentes de TTL/recovery y diez iteraciones de carrera `Expire`/`Claim` con dos conexiones SQLite independientes y job reencolado.
- **S4 — auditoría de consumidores (requerido: sí; estado: passed).** Búsquedas exactas en `internal/**/*.go`: `\.Expire\(` (6 resultados), `\.ExpireClaimed\(` (7), `ResumeWithAnswer\(` (10) y `ResolveSuspendedJob\(` (8); búsqueda adicional `Decision|decision|child|Child` en `internal/orchestration/app/delegate` (15 resultados). `Expire` solo se reenvía desde `Service` y no tiene caller de producción interno; el caller de producción de `ExpireClaimed` es `Service.Claim` para TTL. `ResumeWithAnswer` reencola desde `needs_input`; la decisión del review resuelve el job hijo vía `ResolveSuspendedJob`, cuyo `UPDATE` exige `awaiting_review_approval` o `needs_input` y `lease_expires_at IS NULL`. Las búsquedas cubren este repositorio; no se inspeccionaron repositorios externos. Referencias: [repositorio SQLite](../../internal/project/adapters/sqlite/delegate_job_repository_sqlite.go#L466-L505), [servicio](../../internal/project/app/delegate_jobs/service.go#L67-L92), [transiciones suspendidas](../../internal/project/adapters/sqlite/delegate_job_repository_sqlite.go#L709-L764), [decisión del review](../../internal/orchestration/app/delegate/service.go#L640-L730).
- **S5 — tests dirigidos de `cmd/pandorx` (requerido: sí; estado: passed).** `go test ./cmd/pandorx -run '^(TestWorkerEnqueueClaimCycle|TestExecuteJobLeaseLossCancelsProviderAndPreservesNewOwner|TestExecuteJobDoesNotCheckpointAfterLeaseIsReclaimed)$' -count=1`; código 0, `ok .../cmd/pandorx 0.801s`. Salida en la transcripción; sin URL persistente.
- **S5 — intento con selección demasiado amplia (requerido: no; estado: failed).** `go test ./cmd/pandorx -run 'Test.*(Worker|Lease|Queue|TTL|Recover)' -count=1`; código 1. El patrón incluyó accidentalmente `TestDelegateCommandQueuesSQLiteOnlyTicket`, que rechazó el comando por el rol implementer; no es una prueba de expiración. Se repitió con nombres explícitos (fila anterior), sin ejecutar la suite completa de `cmd/pandorx`.
- **S5 — formato (requerido: sí; estado: passed).** `test -z "$(gofmt -l ./cmd ./internal)"`; código 0, salida vacía.
- **S5 — vet (requerido: sí; estado: passed).** `go vet ./...`; código 0, salida vacía.
- **S5 — build local y ejecución (requerido: sí; estado: passed).** `go build ./cmd/pandorx` y `go run ./cmd/pandorx version`; ambos código 0; versión observada `pandorx 0.1.0`.
- **S5 — builds de la matriz CI (requerido: sí; estado: passed).** `GOOS=linux GOARCH=amd64 CGO_ENABLED=0 GOFLAGS=-trimpath go build ./cmd/pandorx`; `GOOS=darwin GOARCH=amd64 CGO_ENABLED=0 GOFLAGS=-trimpath go build ./cmd/pandorx`; `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 GOFLAGS=-trimpath go build ./cmd/pandorx`. Los tres códigos 0 y salida vacía.
- **S5 — suite CI completa (requerido: sí en `.github/workflows/ci.yml`; estado: not_run).** El comando del job es `go test ./... -count=1 -timeout 10m -skip 'TestDelegateCommandRunsTheDelegationAndSealsTheStep|TestDelegateCommandWithEventsFlag|TestProjectScopeRollsTheCatalogBackWhenTheConfigCannotBeWritten|TestSetRoleAssignmentsForScopeProjectSyncsTheProjectCatalog|TestProbeTheSetupWritesTheMachine|TestProbeTheInstallationIsIdempotent|TestProbeTheSetupFromTheHomeDirectory'`. No se ejecutó porque el usuario prohibió la suite completa de `cmd/pandorx`; se ejecutaron los tests dirigidos y el paquete SQLite completo con `-race`. No existe ejecución/log remoto de CI ni enlace.
- **S5 — límite de tamaño del worktree (requerido: sí; estado: passed).** `git diff --numstat origin/develop && wc -l internal/project/adapters/sqlite/delegate_job_expire_test.go`; contra `origin/develop`/merge-base `241c336c053af93dd518c469582c151237934042`: 76 líneas del PDD, 28 de la spec, 3 adiciones + 3 eliminaciones del repositorio y 204 líneas del test nuevo: 314 líneas de diff (sumando adiciones y eliminaciones), menor que 600.
- **S5 — gate de tamaño final (requerido: sí; estado: passed).** El CI del PR [#85](https://github.com/yan2005dris-afk/pandorx-harness/pull/85) ejecutó el gate contra la base real; run `48640126684` concluyó `success` (el worktree local antes del commit medía 314 líneas).
- **S5 — CI remota posterior a publicación (requerido: no; estado: passed).** PR #85, head `5129415eb215d903aee8471d5a1f097f3f9ed3c4`, se integró mediante `d2f93ee407d68c5088826890fb4beee3b2864353`. El run CI `48639752462` concluyó `success`; los builds y lint/vet requeridos por el workflow pasaron. La nota anterior sobre no publicar reflejaba el estado del worktree antes de abrir el PR y queda sustituida por esta evidencia.

## 9. Revisión y memoria

Implementación limitada al cambio de estado local: el `UPDATE` administrativo solo puede pasar `queued → expired`; `ExpireClaimed` conserva su fencing por propietario/generación/estado/vigencia. `ResumeWithAnswer` y `ResolveSuspendedJob` fueron auditados y no se modificaron. No se verificaron consumidores fuera de este repositorio. Esto no revierte efectos remotos aceptados ni garantiza detener procesos que escapan del grupo gestionado; tampoco establece una garantía universal en Windows. Esos límites y los demás criterios de #2 siguen requiriendo contraste y decisión humana; no cerrar #2.

La revisión manual del orquestador está completada según la evidencia inferior; no se ejecutó revisión automática. La memoria del proyecto se registró después de integrar el PR: ID `queued-only-expire-policy-integrated-in-pr-85`, categoría `history`, estado `approved`, procedencia `agent`, fuente [PR #85](https://github.com/yan2005dris-afk/pandorx-harness/pull/85). La búsqueda de verificación `pandorx memory search --source memory --category history --limit 20 "queued-only Expire policy integrated in PR #85 d2f93ee"` recuperó ese ID. La base ahora está accesible; el fallo de búsqueda anterior era una limitación del sandbox y no una decisión pendiente.

### Revisión manual del orquestador

- Linaje `a99ba1f3fe2275f2`, job `job-1796926720675284565`: el implementer terminó y el checkpoint de Pandorx permanece en `awaiting_review_approval`; no se inició revisión automática.
- Revisado el predicado `state = 'queued'`, la matriz de estados y la carrera con dos conexiones. Comprobación independiente: `GOCACHE=/tmp/pandorx-review-go-cache go test -race ./internal/project/adapters/sqlite -run 'TestExpireOnlyQueuedJobs|TestExpireQueuedJobNormalizesZeroFinishedAt|TestExpireRequeuedJob|TestExpireAndClaimRaceOnRequeuedJob|TestLostLeaseCannotWrite|TestDelegateJobExpireStaleQueuedJobs' -count=3 -timeout=120s` → exit 0, `ok ... 8.805s`.
- `pandorx plan validate ... --strict` y `git diff --check origin/develop...HEAD` → exit 0. Tamaño antes de esta nota: 314/600 líneas.
- Se mantiene #2 abierta: faltan evaluar los límites de efectos externos, la máquina de estados administrativa completa y la compatibilidad con consumidores externos no conocidos en el repositorio. #28 solo cubría la transición administrativa de expiración a `queued`.
