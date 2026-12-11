# Review — job-state-machine

Status: review

## Dictamen

approved

La revisión manual del PR #86 no encontró defectos bloqueantes en las transiciones implementadas. El alcance de auditoría durable se separó explícitamente en la issue #87 y la issue #7 se actualizó antes del merge.

## Specs

- S1 ✅ — Se inventariaron estados, escritores, callers, actores, leases y evidencia de auditoría.
- S2 ✅ — Se definió una política pura de transiciones con actores explícitos y error estable para cambios inválidos.
- S3 ✅ — Las escrituras SQL conservan sus predicados CAS; las operaciones de worker mantienen owner, generación y lease vigente.
- S4 ✅ — Se conservaron recuperación, terminales, aprobaciones humanas y reanudaciones existentes.
- S5 ✅ — La matriz documenta la cobertura durable existente; la auditoría general pendiente quedó en la issue #87.
- S6 ✅ — Las pruebas locales reportadas y todos los gates del CI del PR pasaron; la evidencia observada se detalla abajo.

## Verificación observada

- PR #86 mergeado en `develop` como `ecf3732b07de416fbc805b9a4ff29f205403354d` el 2026-12-10.
- Diff del PR: 539 líneas computadas por la regla de límite de 600; el gate `PR diff at most 600 lines` pasó.
- Pasaron `go test -race ./internal/project/domain ./internal/project/adapters/sqlite ./internal/project/app/delegate_jobs`, `env -u PANDORX_DELEGATED_ROLE CGO_ENABLED=0 GOFLAGS=-trimpath go test ./...`, `go vet ./...` y `make fmt-check`, según las evidencias del PR.
- CI pasó en Ubuntu, macOS y Windows, además de `lint and vet` y `release configuration`: [ejecución CI](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/48661603691).
- La delegación del reviewer independiente no produjo veredicto: OpenCode respondió 429 por límite de uso gratuito. El dictamen anterior es revisión manual del orquestador.
- Seguimiento de auditoría durable de transiciones: [issue #87](https://github.com/yan2005dris-afk/pandorx-harness/issues/87).

## 1. Descripción y alcance

Implementar la issue #7 sobre la base actual de `develop`. Primero caracterizar las transiciones y sus consumidores; luego definir una política central para los estados existentes y hacer que las mutaciones de SQLite la apliquen con compare-and-set. Preservar fencing de lease, recuperación, revisión humana y operaciones administrativas ya aprobadas.

No añadir estados (`retry_wait`, `cancelling`, `cancelled`), no cambiar permisos ni incorporar un bus de eventos nuevo. Si el inventario descubre que completar una transición requiere cambios de contrato o persistencia de eventos no cubiertos, detener esa parte y proponer un plan específico antes de ampliar alcance.

Tamaño observado: 539 líneas de diff computadas contra la base inmediata `develop`; permanece bajo el límite de 600. El PR #86 ya fue mergeado.
Estrategia de entrega: Single Pull Request a `develop`.

## 2. Dependencias previas

- Issue #2 cerrada tras integrar fencing, guards de expiración y pruebas de concurrencia.
- Base verificada: `origin/develop` en `d2f93ee407d68c5088826890fb4beee3b2864353`.
- Componentes a reutilizar: `DelegateJobState`, predicados SQL actuales, `ErrLeaseLost`, `VerifyLease`, transiciones de pausa/reanudación y eventos existentes.
- Modo elegido por el usuario: delegación Pandorx con implementer. La revisión automática se autorizó después; el proveedor reviewer OpenCode no pudo completar sus lentes porque alcanzó el límite gratuito (HTTP 429). Se completó revisión manual del orquestador.

## 3. Specs numeradas

- **S1 — Inventario fiel:** enumerar estados y toda operación/caller que escribe estado; registrar estado de origen/destino, actor, lease requerido, autorización, terminalidad y evento/evidencia. Identificar rutas indirectas de revisión y recuperación.
- **S2 — Modelo central:** definir una función/tabla pura de transiciones para los estados existentes. Rechazar transiciones inválidas y terminales protegidos con error estable. Las excepciones administrativas deben ser explícitas y nombradas; no inferir autorización desde el estado solamente.
- **S3 — Persistencia CAS:** las operaciones de SQLite aplican estado de origen/destino esperado en el `UPDATE`; las mutaciones operativas conservan owner, `lease_generation` y vigencia. Una carrera tiene un solo ganador y no modifica campos ante rechazo.
- **S4 — Compatibilidad:** mantener el comportamiento observado de claim/recovery, Complete/Fail/Skip, checkpoint humano, `ResumeWithAnswer`, `ResolveSuspendedJob`, `Expire` y `ExpireClaimed`. No modificar formato persistido ni crear migración sin necesidad probada.
- **S5 — Auditoría de transición:** reutilizar el registro durable/eventos existentes donde aplique; documentar con precisión las transiciones que no emiten evento y por qué. No afirmar cobertura durable completa ni crear almacenamiento paralelo.
- **S6 — Verificación:** pruebas de tabla de transición, cada mutación crítica, terminales, flujos humanos, dos conexiones SQLite independientes y ejecución `-race`; ejecutar paquetes afectados, `go vet` y gates CI disponibles.

## 4. Contrato de entrada

- Entradas: estado persistido, comando de transición, identidad del worker/lease cuando aplique y datos de la operación.
- El modelo de dominio valida la combinación estado actual → destino y la clase de actor; el repositorio hace la mutación atómica con el mismo estado esperado y fencing vigente para escrituras operativas.
- Los caminos administrativos explícitos usan guardas CAS sobre estados suspendidos o queued; no pueden escribir sobre un job en ejecución ni terminal.
- No cambiar las APIs públicas salvo que la auditoría demuestre una laguna imposible de cerrar internamente; en tal caso, presentar el cambio de contrato antes de implementarlo.

## 5. Contrato de salida

- Transición permitida: exactamente una modificación coherente de estado y campos asociados.
- Transición inválida, estado obsoleto o lease perdido: error estable, cero filas modificadas y ningún efecto secundario/evento terminal atribuible a la transición rechazada.
- Dos operaciones concurrentes incompatibles: una gana y la otra recibe conflicto; no se sobrescriben resultados ni se rompen pausas humanas.
- La matriz documenta qué transiciones dejan evento durable y cuáles quedan pendientes de trabajo separado.

## 6. Seguridad y resiliencia

- Probar con SQLite temporal; usar dos conexiones independientes y barreras deterministas para las carreras.
- **Plan de pruebas destructivas:** toda prueba de concurrencia, estado terminal, lock contention o rollback usa DB/repositorio efímero bajo `t.TempDir`; inyectar fallos y comprobar que el estado previo y los datos sobreviven a la transición rechazada. No apuntar a la base real ni a worktrees del usuario.
- No modificar jobs, bases o worktrees reales. No llamar proveedores externos.
- Preservar owner, fencing, idempotencia y estados terminales. No introducir fallback silencioso ni reintentos.
- Evitar una lectura previa como sustituto de CAS: la condición debe residir en la mutación SQL.
- Revisar que las respuestas humanas y la recuperación de leases no queden atrapadas por una regla genérica incorrecta.

## 7. Archivos afectados

- `internal/project/domain/delegate_job.go`: modelo/errores puros de transición si la auditoría confirma que deben vivir allí.
- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` y pruebas relacionadas: CAS y cobertura de estados.
- `internal/project/app/delegate_jobs/`: contrato de errores o coordinación, solo si es necesario.
- Adaptador de eventos solo si el registro existente puede cubrir la transición sin crear otro mecanismo.
- `pdd/review/job-state-machine.md`: inventario, decisiones, comandos y resultados observados.

## 8. Evidencia

### S1 — Inventario observado

Estados persistidos existentes: `queued`, `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired` y `skipped`. No se encontraron otros estados de job en el modelo.

| Origen → destino | Operación / actor | Lease y autorización | Terminal | Evento durable de transición |
|---|---|---|---|---|
| nuevo → `queued` | `Enqueue`, aplicación | Sin lease; alta de job | No | Solo fila de `delegation_jobs` |
| `queued` → `running` | `Claim`, worker | Claim CAS; asigna owner y aumenta `lease_generation` | No | Solo fila de job |
| `running` → `running` | `Claim`, recuperación de lease vencido | Requiere expiración en la consulta y CAS por estado/generación; renueva owner/fencing | No | Solo fila de job; `Recovered` es metadata en memoria |
| `running` → `done` / `failed` / `expired` / `skipped` | `Complete`, `Fail`, `FailProvider`, `ExpireClaimed`, `Skip`, worker | Owner, generación y lease vigente; condición SQL | Sí | Solo fila de job, con resultado/error asociado |
| `running` → `needs_input` / `awaiting_review_approval` | `PauseNeedsInput` / `PauseAwaitingReview`, worker | Owner, generación y lease vigente; libera lease en la misma escritura | No | Solo fila de job; pregunta/output y lineage asociados |
| `queued` → `expired` | `Expire`, administración/TTL | Sin lease; CAS limitado a `queued` | Sí | Solo fila de job |
| `needs_input` → `queued` | `ResumeWithAnswer`, respuesta humana | Sin lease; CAS limitado a `needs_input`, excluye checkpoint hijo | No | Solo fila de job; respuesta persistida |
| `needs_input` → `queued` | `ResumeInputCheckpoint`, decisión del checkpoint hijo | Sin lease; CAS por `id`, `step_id`, pregunta y estado; requiere decisión del checkpoint | No | Fila de job y registro durable existente `delegation_child_decisions` |
| `needs_input` / `awaiting_review_approval` → `done` / `awaiting_review_approval` | `ResolveSuspendedJob`, resolución administrativa de revisión | Sin lease vivo; CAS limitado a estados suspendidos | `done` sí; revisión no | Solo fila de job; si el destino es el mismo estado de revisión, actualiza datos sin cambiar estado |

Los callers del ciclo humano están en `internal/orchestration/app/delegate/service.go`; la reanudación del checkpoint hijo está implementada por `ResumeInputCheckpoint` y sus decisiones se guardan por separado. Heartbeat renueva lease pero no cambia estado. Los únicos writers de estado de job identificados están en `delegate_job_repository_sqlite.go` y `delegate_child_decisions.go`; las mutaciones usan condiciones SQL con el estado esperado y las mutaciones de worker conservan owner, generación y lease vigente. El `UPDATE` de `internal/shared/platform/sqlite/engine.go` solo rellena `queued_at` durante una migración y no cambia `state`. Las expiraciones por edad de cola se coordinan en `delegate_jobs.Service.Claim` y se aplican mediante `ExpireClaimed`.

S5: antes de #87, los triggers `trg_delegation_group_job_insert` y `trg_delegation_group_job_state` sí escribían eventos `job_state` en `delegation_group_events` para jobs agrupados, además de los eventos de publicación PR; no cubrían jobs sin grupo, recuperación `running → running` ni estado anterior, actor, causa o generación. #87 amplía el feed compartido y reemplaza esos triggers por append explícito en la transacción CAS. `delegation_child_decisions` sigue registrando la decisión específica del checkpoint.

### S6 — Verificación

| Spec IDs | Check | Requerido | Comando / CI | Resultado / salida observada | Enlace | Estado |
|---|---|---|---|---|---|---|
| S2 | Tabla de transiciones y error estable | Sí | `go test ./internal/project/domain ./internal/project/adapters/sqlite ./internal/project/app/delegate_jobs -count=1` | Exit 0; los tres paquetes reportaron `ok` | No disponible (terminal local) | passed |
| S3–S6 | Transiciones administrativas permitidas, rechazo sin mutación y carrera respuesta/resolución | Sí | `go test ./internal/project/adapters/sqlite -run 'TestResolveSuspendedJob|TestResumeWithAnswerAndResolveSuspendedJobRaceHasOneWinner' -count=1` | Exit 0; paquete SQLite `ok` (0.401s) | No disponible (terminal local) | passed |
| S3–S6 | Fencing, transiciones y carrera con dos conexiones bajo race detector | Sí | `go test -race ./internal/project/domain ./internal/project/adapters/sqlite ./internal/project/app/delegate_jobs` | Exit 0; dominio y servicio `ok` (caché), SQLite `ok` (51.470s) | No disponible (terminal local) | passed |
| S6 | Suite completa, ejecución con el rol heredado del agente | No (diagnóstico ambiental) | `CGO_ENABLED=0 GOFLAGS=-trimpath go test ./... -count=1 -timeout 10m` | Exit 1; `cmd/pandorx` recibió el rechazo de `PANDORX_DELEGATED_ROLE=implementer`; los demás paquetes reportaron `ok` | No disponible (terminal local) | failed |
| S6 | Suite completa en contexto normal de CI | Sí | `env -u PANDORX_DELEGATED_ROLE CGO_ENABLED=0 GOFLAGS=-trimpath go test ./... -count=1 -timeout 10m` | Exit 0; todos los paquetes `ok`, incluido `cmd/pandorx` (119.814s) | No disponible (terminal local) | passed |
| S6 | Vet de todos los paquetes | Sí | `go vet ./...` | Exit 0; sin diagnósticos | No disponible (terminal local) | passed |
| S6 | Formato Go, igual que CI | Sí | `make fmt-check` | Exit 0; sin archivos sin formato | No disponible (terminal local) | passed |
| S6 | Fuzz de frontmatter, igual que CI | Sí | `go test ./internal/orchestration/app/apply_skills -run '^$' -fuzz '^FuzzParseSkill$' -fuzztime=15s -parallel=2` | Exit 0; 188355 ejecuciones, 12 casos interesantes nuevos (17 total) | No disponible (terminal local) | passed |
| S6 | Build Linux y comando de versión | Sí | `build_dir=.tmp-job-state-machine-build; if [ -e "$build_dir" ]; then exit 1; fi; mkdir "$build_dir" || exit; trap 'rm -f "$build_dir/pandorx"; rmdir "$build_dir"' EXIT; CGO_ENABLED=0 GOFLAGS=-trimpath go build -o "$build_dir/pandorx" ./cmd/pandorx && "$build_dir/pandorx" version` | Exit 0; `pandorx 0.1.0`; temporal eliminado por `trap` | No disponible (terminal local) | passed |
| S6 | Builds CI macOS y Windows | Sí | CI `.github/workflows/ci.yml`, job `build` (macos-latest, windows-latest) | Ambos jobs pasaron en la ejecución del PR | [macOS](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/48661603691/job/149563679999) · [Windows](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/48661603691/job/149563680174) | passed |
| S6 | Configuración de release | Sí | CI `.github/workflows/ci.yml`, job `release configuration` (`goreleaser check`) | Job CI passed | [release configuration](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/48661603691/job/149563679344) | passed |
| S6 | Límite PR de 600 líneas, diff de worktree completo | Sí | Gate CI `PR diff at most 600 lines` | Exit 0; el PR #86 registró 532 adiciones y 7 eliminaciones = 539/600 líneas | [CI](https://github.com/yan2005dris-afk/pandorx-harness/actions/runs/48661603941/job/149563680348) | passed |
| S6 | Higiene del diff | Sí | `git diff --check` | Exit 0; sin errores de whitespace | No disponible (terminal local) | passed |
| S2 | Observar prueba roja antes de implementar el modelo | Sí (metodología) | `go test ./internal/project/domain -run TestValidateDelegateJobTransition -count=1` antes del cambio | No se ejecutó antes de implementar; no existe salida roja previa verificable | No disponible | not_run |

La búsqueda `pandorx memory search "delegate job state transitions fencing"` terminó con exit 1 porque falta `~/.pandorx/projects/job-state-machine-439f9f20/pandorx.db`. No se registró una decisión de memoria sin fuente.

## 9. Revisión y memoria

El contexto de esta reanudación confirma la aprobación humana del plan y autoriza la implementación en este worktree. Implementación lista para revisión humana; no se ejecutó revisión automática ni se publicó/cerró la issue. En revisión manual, comprobar cada caller y criterio de #7, comprobar diff ≤600 líneas y no cerrar issues siguientes automáticamente. La memoria del proyecto sigue bloqueada por la base SQLite inexistente; no registrar una decisión sin fuente verificable.

### Revisión manual del orquestador

- Se revisó `ValidateDelegateJobTransition`, sus actores y todos los escritores de estado encontrados. Las mutaciones mantienen CAS; las escrituras del worker comprueban owner, generación y lease vigente.
- Se revisaron resolución humana, reanudación de checkpoint hijo, terminales y la carrera `ResumeWithAnswer`/`ResolveSuspendedJob`. No se encontraron defectos bloqueantes en el diff.
- Se encontró que la issue #7 pedía auditoría durable general. El PDD aprobado dejó esa cobertura fuera de alcance; se creó la issue #87 y se actualizó #7 para hacer explícita la división antes del merge.
- La revisión delegada con OpenCode no completó sus lentes por HTTP 429 (límite gratuito), por lo que no se atribuye un veredicto al reviewer automático.
- PR #86 se mergeó en `develop` como `ecf3732b07de416fbc805b9a4ff29f205403354d`; todos sus gates CI pasaron. El diff medido fue 539/600 líneas.
