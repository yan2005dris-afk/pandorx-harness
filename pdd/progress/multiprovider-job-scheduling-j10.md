# Plan: [#11] [JOB-10] Scheduling multiproveedor con límites y prioridades

Status: approved (validado por el humano el 2026-12-16)

Fecha: 2026-12-16 · Base: `origin/develop` `986d8d9` · Worktree:
`.pandorx/worktrees/job-10-multiprovider-scheduling` (`feat/job-10-multiprovider-scheduling`)

> Ubicación: este borrador se escribe en `docs/plan/` por pedido explícito. El artefacto PDD
> canónico del repo es `pdd/tasks/<slug>.md` (luego `pdd/review/<slug>.md`); si el humano
> aprueba continuar, conviene moverlo a `pdd/tasks/multiprovider-job-scheduling-j10.md` sin
> cambiar el contenido.


## 1. Descripción y alcance

Evolucionar el scheduling del worker para considerar las restricciones de cada proveedor y
aplicar límites de forma segura con varios procesos worker sobre la misma SQLite (hallazgo
JOB-10). Este plan construye sobre el scheduling durable de reintentos ya integrado en
`develop` (PRs #157–#159, JOB-08) y no lo duplica: reutiliza `DelegateRecoveryDecision`,
`ScheduleRetry`, `next_attempt_at`, `retry_count`, `max_attempts`, el evento `retry_scheduled`
y la clasificación tipada de `internal/project/domain/delegate_recovery_policy.go`.

Objetivos, en orden de valor: (1) límites entre procesos, globales y por proveedor/modelo;
(2) prioridad y anti-inanición; (3) `Retry-After` y rate limits; (4) fallback explícito y
auditable con capacidades requeridas; (5) registro de la configuración efectiva;
(6) presupuestos de tokens/coste (condicionado a decisión humana).

**Fuera de alcance:** rediseñar `workerpool.Pool` (#14), gobernanza de delegaciones anidadas
(#12), protocolo JSON-RPC/STDIO/IPC, sustituir SQLite como cola, y cualquier sustitución
silenciosa de modelo/proveedor.

## 2. Dependencias previas

- **#8 (JOB-07)**: en review; ya aportó Attempts y fencing. No se altera su semántica.
- **#9 (JOB-08)**: integrado en `develop`; este issue absorbe el único pendiente, `Retry-After`.
- **A06/A05**: precedencia de concurrencia ya resuelta; no redefinirla.
- **A11/#37**: evidencia y arnés multiproceso (`internal/orchestration/app/workerpool/multiprocess_test.go`);
  dos procesos con `concurrency=2` alcanzaron máximo agregado 4 y claims únicos.
- **A14**: se conserva fail-closed; `Retry-After` nunca vuelve reintentable un resultado ambiguo.
- Cada Work Unit que agregue columnas/tablas sube `workspaceSchemaVersion` y actualiza las
  pruebas compartidas que fijan el número.

## 3. Specs numeradas

- **S1 — Límites entre procesos:** límites de concurrencia globales y por proveedor/modelo aplicados
  sobre todos los workers que comparten la base. Un proveedor saturado no bloquea a otros: el
  claim salta scopes sin capacidad. Nada depende de memoria de un proceso.
- **S2 — Prioridad y anti-inanición:** prioridad explícita por Job, mayor primero, desempate
  determinista. Un Job que espera más de un umbral configurable se promueve. Regla pura,
  determinista y testeable con reloj inyectado.
- **S3 — Retry-After y rate limits:** señal tipada desde el adaptador del proveedor (no matching
  de strings en el scheduler); siguiente intento con `Retry-After` respetado, tope propio y jitter
  acotado; cooldown de proveedor compartido que no bloquea a otros. Nunca se reintenta un fallo
  ambiguo o posterior a efecto.
- **S4 — Admisión por recursos:** se conserva el gate local de memoria; la capacidad durable de
  S1 es la nueva dimensión. Se documenta lo que sigue siendo local/heurístico.
- **S5 — Fallback explícito y auditable:** configurable y desactivable (default compatible:
  apagado), solo con candidatos declarados y validando capacidades, permisos, modelo solicitado,
  herramientas, restricciones del proyecto, presupuesto y gobernanza. Decisión registrada. Nunca
  sustituye en silencio cuando la configuración exige un proveedor/modelo estricto.
- **S6 — Capacidades requeridas:** un request puede exigirlas; se validan contra el adaptador
  resuelto antes de encolar y antes de ejecutar. Sin fallback permitido, falla con código claro.
- **S7 — Configuración efectiva registrada:** política resuelta (origen y valores) persistida y
  expuesta en el log. Los límites globales vienen de configuración compartida, no de flags
  divergentes por proceso.
- **S8 — Compatibilidad y entrega:** comportamiento actual intacto por defecto; migraciones
  aditivas; APIs/CLI conservadas; cada PR ≤600 líneas contra su base inmediata; pruebas con
  recursos temporales.
- **S9 — Presupuestos de tokens/coste (condicional):** con uso medido, persistir por intento y
  aplicar presupuesto por proveedor/ventana. Sin medición, advertir y no bloquear. Sujeto a
  aprobación humana.

## 4. Contrato de entrada

Job durable existente, lease con generación/AttemptID, política de scheduling desde configuración
compartida, señal tipada de fallo (A14 + `Retry-After` demostrable), catálogo de roles,
proveedores disponibles, capacidades de adaptador y perfiles de gobernanza.

## 5. Contrato de salida

Claim que elige el Job elegible de mayor prioridad con capacidad en sus scopes, sin exceder
límites entre procesos y sin bloquearse por un proveedor saturado. Prioridad visible en CLI/JSON
y en el request hash. Reintentos con `Retry-After` acotado cuando es seguro, cooldown compartido y
trazable. Fallback opt-in auditable. Configuración efectiva persistida. Comportamiento idéntico al
actual sin configuración nueva.

## 6. Seguridad y resiliencia

- `Retry-After` solo ajusta el momento del siguiente intento de fallos ya reintentables
  pre-efecto; un rate limit post-arranque sigue siendo ambiguo y no se reejecuta (A14).
- El scheduler consume señales tipadas; el parsing de stderr/headers vive en el adaptador.
- Fallback apagado por defecto; sin sustitución silenciosa; modelo estricto intacto.
- Toda escritura conserva predicados CAS y lease; un worker sin lease no reserva ni libera
  capacidad ajena.
- Un worker no retiene un slot local mientras espera capacidad de un proveedor saturado.
- La selección con capacidad corre bajo el lock de escritura de SQLite para que conteo y CAS
  sean atómicos entre procesos; transacciones cortas e indexadas.
- Migraciones aditivas, idempotentes y tolerantes a que otro proceso migre primero; sin backfill
  inventado.
- Pruebas solo con SQLite temporal (`t.TempDir`), Jobs sintéticos, proveedores fake, reloj
  inyectado y dos conexiones/procesos independientes.

## 7. Archivos afectados

Áreas y archivos previstos (el detalle por WU está en la §9; cada PR mide contra su base):

- `cmd/pandorx/` - `worker_cmd.go`, `delegate_cmd.go`, `job_cmd.go`.
- `internal/project/domain/` - `delegate_job.go`, `delegate_recovery_policy.go`, nuevo `scheduling_policy.go`.
- `internal/project/adapters/sqlite/` - `delegate_job_repository_sqlite.go`, nuevo `scheduler_config_sqlite.go`, migraciones del esquema workspace y pruebas de prioridad/capacidad.
- `internal/project/app/` - admisión del worker (`worker_admission.go`) y servicio de jobs.
- `internal/governance/domain/` - `config.go`, `provider_registry.go`; `internal/governance/app/manage_config/service.go`.
- `internal/orchestration/app/workerpool/` - `pool.go` y pruebas multiproceso.
- `internal/orchestration/app/run_flow/` - `failover_strategy.go`, `provider_failure.go`, `port.go`.
- `internal/orchestration/adapters/providers/cliexec/` y `internal/orchestration/adapters/process/` - spawner y ejecución.
- `pdd/tasks/`, `pdd/progress/` - este ticket y su plan.

## 8. Estado actual verificado

**Ya existe y se reutiliza**
- Cola durable `delegation_jobs` con claim CAS, `lease_generation` como fencing, `delegation_attempts`
  por claim y eventos durables (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`).
  El candidato se elige con `ORDER BY seq ASC LIMIT 1`: FIFO estricto, sin prioridad ni noción
  de proveedor.
- Reintentos durables (JOB-08): `ScheduleRetry` bajo lease, contadores separados de
  `attempt_number`, `next_attempt_at`, evento `retry_scheduled`, backoff exponencial capado a
  30 s con jitter inyectable, y reintento solo para fallos tipados pre-efecto
  (`cliexec.RetryableBeforeEffect`). Post-start es fail-closed.
- Concurrencia y admisión **por proceso**: `--concurrency`/`PANDORX_WORKER_CONCURRENCY`
  (default 5, A06), gate de memoria `PANDORX_WORKER_MIN_FREE_MB` (default 2048 MiB),
  `workerpool.Pool` local, y spawner detached con throttle de 10 s
  (`cmd/pandorx/worker_cmd.go`, `worker_admission.go`, `internal/orchestration/app/workerpool/pool.go`,
  `internal/orchestration/adapters/process/worker_spawner.go`).
- Saturación para native overflow: `running + queued >= WorkerConcurrencyCeiling()`, una
  heurística, no un límite aplicado (`internal/orchestration/app/delegate/native_overflow.go`).
- Proveedores/capacidades: registro en `internal/governance/domain/provider_registry.go`;
  `ProviderCapabilitySet`, `ProviderReadsWorkspace` y `ProviderResponse` con tokens/coste y
  flags de medición en `internal/orchestration/app/run_flow/port.go`.
- Fallback de flow dormido: `FailoverStrategy`/`CascadeFailoverStrategy`
  (`internal/orchestration/app/run_flow/failover_strategy.go`), no conectado en producción
  (`RunFlowRequest.FailoverStrategy` queda nil) y con detección de cuota por strings.
- Journal `delegation_group_events` con `cause_code` y `lease_generation`, sin payload de
  detalle; `delegation_attempts` conserva proveedor/modelo efectivos y códigos sanitizados.
- Esquema de workspace **v9** (`workspaceSchemaVersion = 9`, "durable delegate retry scheduling").

**Falta (brecha JOB-10)**
- Ningún límite global ni por proveedor/modelo entre procesos; techo de slots, memoria y
  throttle son por proceso (A05/A11).
- Sin prioridad (columna, flag u orden distinto de `seq`), sin anti-inanición.
- Sin manejo de `Retry-After` (pendiente anotado desde #9): ni extracción tipada, ni tope, ni
  jitter, ni cooldown compartido.
- Sin rate limiting compartido ni presupuesto de tokens entre intentos (el budget actual es
  por ejecución sobre steps del lineage).
- Admisión de recursos solo por memoria local.
- Fallback sin política configurable, sin filtro de capacidades/permisos y sin auditoría.
- Sin registro durable de la configuración efectiva del scheduler.

## 9. Unidades de trabajo propuestas

Total estimado: **XL (~2.700–3.200 líneas)** en 6–7 Work Units apiladas. WU1–WU6 cubren los
criterios 1–5 del issue; WU7 es condicional.

| WU | Alcance | Specs | Depende de | Estimado |
|---|---|---|---|---|
| J10-WU1 | Prioridad durable y orden de claim (schema v10) | S2, S8 | `origin/develop` | ~420–480 |
| J10-WU2 | Política de scheduling y configuración efectiva (schema v11) | S7, S4 | WU1 | ~350–450 |
| J10-WU3 | Capacidad global y por proveedor/modelo en el claim | S1, S4 | WU2 | ~500–580 |
| J10-WU4 | Promoción anti-inanición | S2 | WU3 | ~200–280 |
| J10-WU5 | `Retry-After` y cooldown de proveedor (schema v12) | S3 | WU3 | ~450–550 |
| J10-WU6 | Fallback explícito y capacidades requeridas (schema v13) | S5, S6 | WU2 | ~450–550 |
| J10-WU7 | Presupuestos de tokens/coste (condicional, schema v14) | S9 | WU5 | ~450–550 |

### J10-WU1 — Prioridad durable y orden de claim

Columna `priority INTEGER NOT NULL DEFAULT 0` + índice `(state, priority DESC, seq ASC)`.
Rango propuesto `[-100, 100]` (mayor = más prioritario). `--priority` en `pandorx delegate`
solo con `--background` (igual que `--max-attempts`), campo `Priority` en `delegate.Request`.
`request_hash` sube a fingerprint v3 e incluye prioridad (idempotencia la reconcilia). Claim:
`ORDER BY priority DESC, seq ASC`; con default 0 se conserva el FIFO actual. El status JSON
expone la prioridad.

Archivos: `internal/project/domain/delegate_job.go`, `internal/project/app/delegate_jobs/{request_hash,service}.go`,
`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go` y pruebas de repositorio y
equivalencia de esquema, `internal/shared/platform/sqlite/{schema_workspace,engine}.go` y pruebas
de versión, `internal/orchestration/app/delegate/{types,service}.go`, `cmd/pandorx/delegate_cmd.go`.
Verificación: migración v9→v10 sin backfill; fresh/migrado equivalentes; orden por prioridad y
empate por `seq`; hash distinto por prioridad; validación de rango y flag.

### J10-WU2 — Política de scheduling y configuración efectiva

Tipo `SchedulingPolicy` (propuesta: `internal/project/domain/scheduling_policy.go` para lo que el
claim necesita) con `GlobalLimit`, `ProviderLimits`, `ModelLimits`, `PriorityAgingWait`,
`MaxBoost`, `RetryAfterCap`, `RetryAfterJitter`, `FallbackMode`, `FallbackChains`,
`DailyTokenBudgets`. Sección `scheduling` en la configuración de máquina/workspace
(`internal/governance/domain/config.go`), validada, con defaults que reproducen el
comportamiento actual. Precedencia propuesta workspace > máquina > default (validar contra la
resolución existente). Los límites globales salen solo de configuración compartida; los flags
del worker siguen gobernando lo local y no pueden ampliar el límite compartido. Registro durable:
tabla `delegation_scheduler_configs(hash PK, recorded_at, recorded_by, source, config_json)`;
`INSERT OR IGNORE` al arrancar el worker + línea de log con hash y valores. Lectura opcional
`pandorx job scheduler-config --json`.

Archivos: `internal/governance/domain/config.go`, `internal/governance/app/manage_config/service.go`,
`internal/project/domain/scheduling_policy.go` (nuevo), `internal/orchestration/adapters/cli/delegation_composition.go`,
`cmd/pandorx/worker_cmd.go` (+ `job_cmd.go` si hay lectura), `internal/project/adapters/sqlite/scheduler_config_sqlite.go`
(nuevo), `internal/shared/platform/sqlite/{schema_workspace,engine}.go`.
Verificación: tabla de precedencia; defaults compatibles; límites inválidos rechazados; hash
estable y deduplicado; migración v10→v11; lectura de la configuración.

### J10-WU3 — Capacidad global y por proveedor/modelo en el claim

Interfaz opcional `ScheduledClaimRepository.ClaimScheduled(ctx, workerID, ttl, policy)` para no
romper adaptadores ni fakes. En SQLite, dentro de una transacción con lock de escritura desde el
inicio (verificar `_txlock=immediate` en el driver `modernc.org/sqlite`, o `sql.Conn` +
`BEGIN IMMEDIATE`; decidir con una prueba de dos procesos): finalizar leases vencidos; contar
Jobs en `running`/`cancelling` con lease vigente por proveedor y por proveedor/modelo; calcular
scopes saturados (si el global lo está, no reclamar); seleccionar el mejor candidato excluyendo
saturados; ejecutar el CAS existente con Attempt y evento; confirmar. Un proveedor saturado solo
se excluye para ese claim; otro con capacidad se toma en la misma pasada. Error tipado
`ErrCapacitySaturated` (o hint) para que el pool duerma con `PollInterval` en lugar de girar.
Alternativa considerada: tabla de slots residentes; se descarta como diseño inicial por su segunda
fuente de verdad y limpieza por expiración, reevaluable si la medición muestra contención
inaceptable.

Archivos: `internal/project/app/delegate_jobs/{job_repository,service}.go`,
`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`,
`internal/project/adapters/sqlite/delegate_job_capacity_test.go` (nuevo),
`internal/project/domain/scheduling_policy.go`, `cmd/pandorx/worker_cmd.go`,
`internal/orchestration/app/workerpool/pool.go` (solo espera/error si hace falta) y el arnés
multiproceso existente.
Verificación: dos procesos con límite por proveedor 1 y dos proveedores → máximo 1 por proveedor
y ambos progresan; global 2 entre dos procesos con `concurrency=2`; proveedor saturado no impide
otro; carrera con conexiones independientes; latencia de claim comparada con A11; `-race`.

### J10-WU4 — Promoción anti-inanición

Regla determinista de dos niveles:
`ORDER BY CASE WHEN queued_at <= :cutoff THEN 0 ELSE 1 END, priority DESC, queued_at ASC, seq ASC`
con `cutoff = now - starvationWait` (default propuesto 15 min, menor que el TTL de cola de 30
min). Alternativa documentada: envejecimiento continuo por Job; se prefiere dos niveles por ser
más simple de razonar y probar. Reloj inyectado, sin `time.Now()` dentro de la regla pura.

Archivos: `internal/project/domain/scheduling_policy.go`, `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`,
`delegate_job_priority_test.go` (nuevo/ampliado), `cmd/pandorx/worker_cmd.go`,
`internal/orchestration/adapters/cli/delegation_composition.go`.
Verificación: un Job prioritario perpetuo no posterga indefinidamente al de prioridad baja más
allá del umbral; orden dentro del nivel urgente; desactivación por umbral 0/negativo según
contrato; reloj inyectado.

### J10-WU5 — Retry-After y cooldown de proveedor

Señal tipada del adaptador, p. ej.
`run_flow.ProviderRateLimit{Provider, Model, RetryAfter, RetryAfterKnown, BeforeEffect}`. Solo el
adaptador que conoce su CLI/API la construye (HTTP 429 + header en modo API; patrón documentado
del CLI si existe); el worker y el scheduler no parsean texto libre. `ProviderFailure`/
`ResultCode` se amplían con `provider_rate_limited` sanitizado. Cálculo puro:
`delay = min(max(retryAfter, backoff), retryAfterCap)` y
`jitter ∈ [0, min(retryAfterJitter, delay/2)]`; defaults propuestos cap 15 min y jitter 30 s;
`retryAfter > cap` se recorta registrando `capped=true`. Cooldown compartido en
`delegation_provider_cooldowns(scope PK, until, reason_code, source, job_id, updated_at)`; el
claim excluye scopes con `until > now` y un cooldown no bloquea a otros proveedores. Si el rate
limit no es demostrablemente pre-efecto, el Job no se reintenta (fail-closed) pero el cooldown sí
se registra para los demás Jobs del proveedor. Auditoría: columna aditiva `detail TEXT` en
`delegation_group_events` con JSON acotado y sanitizado (`retry_after_ms`, `delay_ms`, `capped`,
`jitter_ms`, `source`) mediante `appendJobEventDetailTx` para no tocar todos los llamadores; causa
nueva `provider_cooldown_set` y reutilización de `retry_scheduled`.

Archivos: `internal/orchestration/app/run_flow/provider_failure.go`, adaptadores de proveedor que
puedan demostrar la señal (la auditoría de WU1 decide la lista), `internal/orchestration/adapters/providers/cliexec/cliexec.go`
si aplica, `internal/project/domain/{delegate_recovery_policy,delegate_group}.go`,
`internal/project/app/delegate_jobs/{service,job_repository}.go`,
`internal/project/adapters/sqlite/{delegate_job_repository_sqlite,delegate_job_events_sqlite,delegate_job_retry_test}.go`,
`internal/shared/platform/sqlite/{schema_workspace,engine}.go`, `cmd/pandorx/worker_cmd.go`.
Verificación: tabla de casos (sin header, header pequeño/enorme/inválido, jitter acotado, cap);
rate limit pre-efecto se reprograma no antes del `Retry-After` efectivo; post-efecto no se
reejecuta y deja cooldown; dos workers no reclaman el mismo scope en cooldown; migración
v11→v12; evento con detalle sanitizado.

### J10-WU6 — Fallback explícito y capacidades requeridas

`fallback_mode: off | explicit` (default `off`) con cadenas por rol o proveedor, solo candidatos
declarados. Cada candidato se valida: existe en `cfg.Providers`, adaptador con `HasFlowAdapter`,
capacidades requeridas compatibles, permisos/MCP/tools heredados del perfil, restricciones del
proyecto, presupuesto y `allow_model_override` si cambia de modelo; cadena inválida se rechaza al
configurar/encolar. Se conecta `RunFlowRequest.FailoverStrategy` en el camino real
(`internal/orchestration/adapters/delegation` → `delegate` → `run_flow`) con una estrategia que
use señales tipadas y candidatos validados; default `StrictFailoverStrategy`. `failed_attempts`
ya llega al StepRecord; se agrega candidato elegido y causa al evento durable, sin secretos.
Capacidades requeridas: `RequiredCapabilities []string` en `delegate.Request` y en el Job
(`required_capabilities TEXT NOT NULL DEFAULT '[]'`, schema v13), incluidas en el request hash;
se validan al encolar y al arrancar el worker; faltante → `provider_capability_unavailable`, sin
sustitución. El fallback a nivel de Job (cambiar proveedor/modelo efectivo y reencolar) queda
fuera: requiere separar `requested_*` de `effective_*` y aprobación explícita.

Archivos: `internal/governance/domain/config.go`, `internal/orchestration/app/run_flow/{failover_strategy,service}.go`,
`internal/orchestration/app/delegate/{service,types}.go`,
`internal/orchestration/adapters/delegation/{config,service}.go`,
`internal/project/domain/delegate_job.go`, `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`,
`internal/shared/platform/sqlite/{schema_workspace,engine}.go`, `cmd/pandorx/{delegate,worker}_cmd.go`.
Verificación: fallback off conserva el comportamiento actual; solo rota a candidato válido; modelo
estricto no se sustituye; capacidad faltante se rechaza; decisión visible; cadena inválida
rechazada; migración v12→v13.

### J10-WU7 — Presupuestos de tokens/coste (condicional)

Columnas de uso en `delegation_attempts` (tokens in/out, coste y flags de medición) desde
`ProviderResponse`; agregación por proveedor y día UTC en el claim; al agotarse, cooldown hasta
el siguiente corte reutilizando la tabla de WU5; uso no medido con política `allow|warn` (default
warn), nunca bloqueo por valor inventado.

Archivos: `internal/project/domain/delegate_job.go`, `internal/project/app/delegate_jobs/*`,
`internal/project/adapters/sqlite/{delegate_job_repository_sqlite,delegate_job_events_sqlite}.go`,
política y `cmd/pandorx/worker_cmd.go`, schema/engine y pruebas.

## 10. Verificación propuesta

No hay resultados que reportar: propuesta sin código. Cada Work Unit registrará por check specs,
comando exacto, salida observada y estado `passed|failed|not_run|inconclusive`.

| Specs | Check propuesto |
|---|---|
| S1 | `go test -race ./internal/project/adapters/sqlite -run '^TestClaimRespectsProviderCapacity' -count=1` |
| S1 | `go test ./internal/orchestration/app/workerpool -run '^TestMultiprocess' -count=1` (límite global y por proveedor con dos procesos) |
| S2 | `go test ./internal/project/adapters/sqlite -run '^(TestClaimPriorityOrder|TestPriorityStarvationPromotion)' -count=1` |
| S3 | `go test ./internal/project/domain ./internal/project/adapters/sqlite -run 'RetryAfter|ProviderCooldown' -count=1` |
| S3 | `go test ./cmd/pandorx -run '^TestExecuteJob' -count=1` |
| S4 | `go test ./cmd/pandorx -run '^(TestAdmissionGate|TestMinFreeMemBytes)' -count=1` |
| S5, S6 | `go test ./internal/orchestration/app/run_flow ./internal/orchestration/app/delegate -run 'Failover|Fallback|Capabilit' -count=1` |
| S7 | `go test ./internal/shared/platform/sqlite ./cmd/pandorx -run 'SchedulerConfig' -count=1` |
| S8 | `go test ./internal/project/... ./internal/orchestration/... ./internal/shared/platform/sqlite ./cmd/pandorx -count=1` |
| S8 | `go vet ./internal/... ./cmd/pandorx`; `gofmt -l` sobre los Go tocados; `git diff --check` |
| S8 | `pandorx pdd pr-size --base <base-inmediata> --head HEAD` por Work Unit (≤600) |

## 11. Riesgos

- **Contención de SQLite** al sostener el lock de escritura durante la selección. Mitigación:
  índice de claim, transacción corta, conteo acotado, medición con el arnés de A11 y
  alternativa de tabla de reservas si excede lo aceptable.
- **Sobreadmisión** por una transacción deferred que asciende a escritura. Mitigación: lock
  desde el inicio y prueba de dos procesos que intente exceder el límite.
- **Migraciones repetidas** y pruebas que fijan la versión de schema. Mitigación: una subida por
  Work Unit y actualización conjunta de las pruebas compartidas.
- **`Retry-After` usado para reintentar un resultado ambiguo.** Mitigación: solo señal tipada
  pre-efecto; post-efecto fail-closed y solo cooldown.
- **Fallback que viola gobernanza o cambia el modelo pedido.** Mitigación: default off,
  validación, auditoría y prohibición de sustitución silenciosa.
- **Inanición o inversión de prioridad.** Mitigación: promoción por espera determinista.
- **Límites divergentes entre procesos** por flags distintos. Mitigación: límites globales solo
  desde configuración compartida.
- **Presupuesto de tokens sin datos medidos.** Mitigación: no bloquear sin medición.
- **Relojes distintos entre procesos.** SQLite es local; usar un `now` por claim y reloj
  inyectado en pruebas. Sin coordinación multi-máquina.
- **Windows:** el gate de memoria ya es no-op sin `/proc/meminfo`; la capacidad es SQLite.

## 12. Decisiones resueltas (aprobación humana 2026-12-16)

1. **Prioridad:** rango `[-100, 100]`, default 0, mayor = más prioritario; `--priority` solo con `--background`.
2. **Anti-inanición:** `starvationWait` de 15 min con dos niveles (aprobado frente a envejecimiento continuo).
3. **Alcance de límites:** global + proveedor + proveedor/modelo. "Por proyecto" = por base de datos (un workspace = una base); no se añade columna de proyecto.
4. **Origen de límites:** solo configuración compartida; no se permiten flags divergentes por worker.
5. **`Retry-After`:** cap 15 min y jitter 30 s; si el valor anunciado supera el cap se recorta y se documenta. Solo adaptadores que puedan demostrarlo (API primero; CLI solo con patrón documentado).
6. **Rate limit post-efecto:** no se reintenta el Job, solo cooldown, aunque el proveedor anuncie `Retry-After`.
7. **Fallback:** en este issue basta a nivel de step reutilizando `FailoverStrategy`; el fallback a nivel de Job (proveedor/modelo efectivo, `requested_*`/`effective_*`) requiere issue y aprobación aparte.
8. **Modelo estricto:** sí por defecto; solo se cambia con `allow_model_override=true` y una cadena que declare el modelo.
9. **Presupuestos de tokens:** se difieren a #13; WU7 no entra en #11. Si se mide, se advierte sin bloquear hasta tener medición fiable.
10. **Registro de configuración efectiva:** log durable del worker en WU2; no se añade tabla dedicada ni subcomando por ahora.

## 13. Revisión y autorización

Propuesto; requiere aprobación humana antes de tocar código de producción. No se abre ni publica
PR, no se cierra #11 y no se ejecuta reviewer automático sin autorización posterior. Al aprobarse
el PDD, acordar el modo de ejecución y medir cada Work Unit con `pandorx pdd pr-size` contra su
base inmediata antes de avanzar a la siguiente.
