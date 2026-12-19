# ADR 0046: Los presupuestos de ejecución se declaran por ejecución, se cargan a un solo ledger y se enforzan antes de invocar

- **Status:** Accepted
- **Date:** 2026-12-19
- **Deciders:** Pandorx project owner
- **Work item:** `resources-budgets-a43` (A43, épica #77)
- **Related:** [ADR 0034](0034-context-package-manifest.md) (dueño de presupuestos de prompt), [ADR 0036](0036-per-attempt-observability.md) (medición por intento), [ADR 0037](0037-job-execution-timeout.md) (tiempo por intento), [ADR 0038](0038-worker-concurrency-pipeline.md) (worker), [ADR 0040](0040-execution-run-authorization.md) (ExecutionRun), [ADR 0045](0045-context-reproducibility.md) (ventana e historial), auditoría [A43](resources-budgets-a43.md).

---

## Contexto

La auditoría A43 encontró que el consumo de ejecución se mide pero casi no se enforza:

- El gate de tokens/coste suma solo steps medidos y corre en el bucle principal y en la corrección (`internal/orchestration/app/run_flow/service.go:950-954,1168-1175`; `internal/orchestration/app/gates/token_budget_gate.go:23-59`), pero no en el diseño inicial, la reanudación de plan, `RunDelegated` ni el chat. El flow sintetizado de una delegación no declara presupuesto (`run_delegated.go:935-960`), así que en la ruta del worker el gate está desactivado.
- Los conteos del proveedor no son uniformes: cada adaptador fija sus flags y el gate descarta valores marcados como no medidos (`internal/orchestration/domain/receipt.go:87-121`; `providers/claude/claude.go:208-215`; `providers/gemini/gemini.go:146-158`; `providers/junie/junie.go:286-291`). Una llamada fallida no produce step y su uso no se puede recuperar (`cmd/pandorx/worker_cmd.go:941-957`).
- No hay presupuesto durable por ejecución: `ExecutionRun` no lo tiene (`internal/project/domain/execution_run.go:90-104`) y `FrozenConfig` sella solo `budget_lines` y `execution_timeout_ms` (`internal/orchestration/domain/frozen_config.go:14-47`).
- No hay tope de turnos; el loop de corrección solo lo cortan las líneas cambiadas o el deadline del intento (`service.go:1161-1251`; `run_delegated.go:615-648`).
- El reporte está fragmentado: `job stats` agrega uso medido por Job e intento (`internal/project/app/delegate_jobs/stats.go:299-361`), el recibo solo agrega el orchestrator (`internal/orchestration/domain/lineage.go:736-748`) y `status`/`lineage show` no muestran consumo.

El ADR 0036 §7 ya separó la medición del enforcement y dejó este último como decisión propia (`docs/decisions/0036-per-attempt-observability.md:71-81`). El ADR 0034 §5 asigna los gates post-hoc a A43.1 y el §9 pide clasificarlos, decidir si son duros y verificar que nada se enforza dos veces (`docs/decisions/0034-context-package-manifest.md:228,282-291`).

## Decisión

### D1. El presupuesto pertenece a la ejecución, es durable y se hereda restrictivamente

Un presupuesto de ejecución se declara por ejecución con tres límites independientes: tokens, coste USD y turnos. Cero desactiva cada límite; los negativos son inválidos. Valores y semántica entran en el fingerprint canónico de la petición (versión nueva), en el registro durable del Job y en `FrozenConfig`.

Un Job hijo hereda el más restrictivo entre su declaración y el remanente del padre: nunca es más laxo. Un reintento **no recibe un presupuesto nuevo**: continúa contra el mismo ledger del Job/ExecutionRun, con el remanente ya descontado y sin volver a contar lo gastado. Esto no contradice que el timeout sea por intento (ADR 0037): el tiempo acota la liveness de un proceso; tokens, coste y turnos acotan el gasto total del trabajo.

### D2. Un solo ledger por ejecución, alimentado por steps sellados

El consumo se agrega una vez por `StepRecord`, desde todos los lineages del Job (propio y de cada intento), igual que ya hace `job stats` (`internal/project/adapters/sqlite/delegate_job_stats_repository_sqlite.go:57-92`). La atribución por intento es solo reporte; el ledger del Job no se reparte ni se duplica. Cada valor es medido, estimado o desconocido, y desconocido nunca se presenta como cero (`stats.go:127-141`).

### D3. El enforcement usa el contador propio; el del proveedor se registra

El contador que decide es el heurístico del harness, el mismo de A42, identificado por id y versión (`internal/context_mgmt/domain/token_counter.go:7-27`; `internal/orchestration/app/run_flow/context_package.go:19-20`). Su estimación por step se persiste con el step para que sobreviva reinicios y reintentos. Los conteos del proveedor se guardan con sus flags para conciliar, pero no deciden: pueden faltar, llegar con flag falsa o no existir en llamadas fallidas.

Si el remanente es desconocido (steps legacy sin estimación), se enforza el límite inferior conocido y se marca `unverified`; no se bloquea solo por desconocimiento ni se asume gasto cero.

### D4. Se enforza antes de invocar, en toda ruta

Antes de cada llamada al proveedor se comprueba el ledger contra el presupuesto declarado, en `Run`, `RunDelegated`, diseño inicial, reanudación de plan, correcciones y cualquier ruta nueva que invoque. Un límite agotado impide la llamada; nunca se comprueba únicamente después de gastar. El timeout del intento sigue siendo un deadline externo (ADR 0037) y la ventana del prompt sigue siendo de A42 (ADR 0045): A43 no los re-enforza.

### D5. El agotamiento es tipado y durable, nunca silencioso

El agotamiento devuelve `ErrExecutionBudgetExceeded{Limit, Used, Max}` y produce un resultado durable: `result_code` `execution_budget_exceeded`, evento con causa propia y estado terminal `escalated` con el trabajo preservado, nunca `done`. No se reintenta un trabajo sin presupuesto. En `pandorx run` sin Job, el lineage se persiste escalado y el error tipado se devuelve al llamador.

Precedencia en el cierre del intento: cancelación humana > timeout del intento > presupuesto agotado > resultado normal. Una cancelación pedida por una persona no se convierte en fallo de presupuesto.

### D6. Turnos = steps sellados; los intentos se acotan aparte

Un turno es una llamada completada y sellada como step. El presupuesto de turnos cuenta steps, no reintentos: los reintentos ya están acotados por `max_attempts` (`internal/project/domain/delegate_recovery_policy.go:6-9`). Así el tope es calculable del ledger sin un contador nuevo y corta el loop de corrección aunque las líneas cambiadas no avancen.

### D7. El reporte es aditivo y honesto

`status`, `lineage show`, `job stats` y el recibo muestran presupuesto, consumido y restante, distinguiendo medido, estimado y desconocido. En el recibo el agregado es un campo nuevo opcional; los campos de orchestrator existentes se conservan y un recibo viejo sigue validando con su mismo hash. No se reinterpreta ningún campo existente.

### D8. Gobernanza

Sin MCP nuevo y sin cierre automático de issues. #77 y sus relaciones siguen abiertas hasta decisión humana.

## Consecuencias

Positivas: un gasto declarado se detiene antes de la siguiente llamada; el mismo ledger explica gate, recibo y `job stats`; los reintentos no reinician el gasto; el agotamiento deja un estado que un humano puede retomar.

Negativas: se añaden campos durables y una versión de fingerprint; leer el agregado por step cuesta consultas; el contador propio es una estimación y puede desviarse del proveedor, por eso se reporta `unverified` y se conserva el conteo reportado. Un proveedor sin medición sigue siendo visible como desconocido, no como cero.

## Alternativas consideradas

- **Enforzar con los conteos del proveedor:** se descarta porque faltan en llamadas fallidas, no son uniformes y marcarían desconocido como cero o bloquearían sin datos.
- **Presupuesto por intento como el timeout:** se descarta para tokens/coste/turnos; un reintento multiplicaría el gasto permitido. El tiempo conserva su decisión por intento.
- **Enforzar en el ensamblador de contexto:** se descarta; el ensamblador ya posee el presupuesto del prompt (ADR 0034/0045) y enforzar el consumo ahí duplicaría el dueño.
- **Solo reportar, sin bloqueo:** es el estado actual y no acota nada; el ADR 0036 §7 ya lo agotó.
- **Reservar memoria exacta por Job:** sin evidencia; el umbral actual de `MemAvailable` y los límites de scheduling son suficientes para A43.2.

## Non-goals

No se re-deciden timeout (ADR 0037), concurrencia y orden del worker (ADR 0038), ventana o compactación (A42), autorización (ADR 0040) ni presupuestos de chat interactivo sin ExecutionRun. No se promete una reserva exacta de memoria ni una matriz de cuotas por proveedor.
