# Timeout de ejecución por trabajo (JOB-08-R1 / #161)

Base observada: `origin/develop` en `e7807ad` (2026-12-17).

Issue: [#161](https://github.com/yan2005dris-afk/pandorx-harness/issues/161) (JOB-08-R1),
seguimiento de [#9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9) (JOB-08).
Relacionadas: [#2](https://github.com/yan2005dris-afk/pandorx-harness/issues/2) (fencing del Job),
[#10](https://github.com/yan2005dris-afk/pandorx-harness/issues/10) (JOB-09 cancelación),
[#40](https://github.com/yan2005dris-afk/pandorx-harness/issues/40) (A14 política de recuperación).

Tickets relacionados: `pdd/tasks/job-expire-governance.md` (expiración administrativa),
`pdd/tasks/controlled-job-cancellation-j09.md` (cancelación controlada),
`pdd/tasks/minimal-recovery-policy-a14.md` (reintentos).
Decisión: [`ADR 0037`](../decisions/0037-job-execution-timeout.md).
Plan: `pdd/progress/job-execution-timeout.md`.

## Resumen ejecutivo

- **No existe `execution_timeout` en el código.** No está en el tipo `DelegateJob`
  (`internal/project/domain/delegate_job.go:32-165`), ni en el esquema
  (`internal/shared/platform/sqlite/schema_workspace.go:139-180`), ni en el contexto de ejecución del
  worker (`cmd/pandorx/worker_cmd.go:349`), ni en la huella de solicitud
  (`internal/project/app/delegate_jobs/request_hash.go:24-41`). La revisión de JOB-08 ya lo había
  declarado fuera de alcance (`pdd/review/job-retry-recovery-a09.md:101,105`).
- **Lo que sí acota hoy:** el TTL de cola (30 min por defecto, solo Jobs en espera), el lease con
  heartbeat (30 min por defecto, renovado mientras el worker viva), la cancelación humana de JOB-09,
  el grace de apagado del worker (30 s) y algunos timeouts de proveedor que en producción quedan en
  cero para los adaptadores CLI.
- **El hueco principal:** un proveedor que se cuelga *con el worker vivo* mantiene el heartbeat, renueva
  el lease para siempre y deja el Job en `running` indefinidamente. El lease detecta un worker muerto,
  no una ejecución colgada.
- **Recuperable vs indeterminado:** solo se reintenta un fallo tipado demostrado antes del efecto
  externo (`internal/orchestration/adapters/providers/cliexec/cliexec.go:208-213`;
  `cmd/pandorx/worker_cmd.go:418-430`). Un timeout posterior al inicio, un lease vencido o una
  cancelación no confirmada no se reintentan; el lease vencido queda
  `failed/lease_expired_indeterminate` (`internal/project/adapters/sqlite/delegate_job_repository_sqlite.go:897-942`)
  y la cancelación no confirmada queda en `cancelling` hasta reconciliación explícita (`:1490-1559`).
  El timeout no tiene hoy clasificación propia: la causa `DelegateRecoveryCauseTimeoutIndeterminate`
  existe pero no tiene ningún uso de producción
  (`internal/project/domain/delegate_recovery_policy.go:30,68-73`).
- **Relación con la expiración administrativa:** `Expire` solo pasa `queued → expired`
  (`delegate_job_repository_sqlite.go:959-977`) y `ExpireClaimed` exige el lease vigente del worker
  (`:944-957`). Ninguna puede detener un Job `running` cuyo worker sigue vivo. El ticket
  `job-expire-governance` cubre la primera; #161 es un problema distinto y no se unifica con él.

## 1. Dónde se aplica hoy un límite

| Mecanismo | Dónde | Qué acota | Qué no acota |
|---|---|---|---|
| TTL de cola (`30m`) | `DefaultQueuedTTL` y `Claim` en `internal/project/app/delegate_jobs/service.go:13,101-115`; `ExpireClaimed` en `delegate_job_repository_sqlite.go:944-957` | Un Job que llevó demasiado tiempo en `queued` (se expira al reclamarlo) | La ejecución: desde el claim el Job es `running` |
| Expiración administrativa | `Expire` en `delegate_job_repository_sqlite.go:959-977` | Solo `queued → expired` | Jobs activos, pausados o terminales |
| Lease + heartbeat | Flags `--lease` en `cmd/pandorx/worker_cmd.go:176`; heartbeat en `:345-358,842-891`; `Heartbeat` en `delegate_job_repository_sqlite.go:1267-1302`; finalización en `:885-942` | Un worker que dejó de renovar el lease (murió, perdió la base o perdió el Job) | Una ejecución colgada con worker vivo: el heartbeat es un goroutine aparte que sigue renovando |
| Cancelación (JOB-09) | `RequestCancellation` y CAS en `delegate_job_repository_sqlite.go:1306-1436`; `ConfirmCancellation` en `:1438-1464`; reconciliación en `:1466-1616`; CLI `cmd/pandorx/job_cancel.go:14-130` | Una parada pedida por una persona: `running → cancelling`, causa en el contexto, terminación del árbol de proceso y confirmación |
| Grace de apagado del worker | `--shutdown-grace` (30 s) en `worker_cmd.go:178`; `ServeGracefully` en `internal/orchestration/app/workerpool/pool.go:187-223` | Cuánto espera el worker a que terminen los runners antes de cancelarlos | La duración del Job; si un runner no responde, el apagado espera más allá del grace (`pool.go:190-191,219-221`) |
| Timeout de invocación del proveedor | `cliexec.Spec.Timeout` en `internal/orchestration/adapters/providers/cliexec/cliexec.go:84-92,107-117` | Una llamada al binario/HTTP si el adaptador configura `Timeout` | El intento completo; en producción los adaptadores CLI se construyen sin timeout (`internal/orchestration/adapters/cli/cli_run.go:631,646-690`) |
| Timeout de limpieza | `cleanupContext` (30 s) en `worker_cmd.go:832-840` | El trabajo de worktree después del Job | La ejecución del proveedor |
| Espera del cliente | `job wait --timeout` (15 min) en `cmd/pandorx/job_cmd.go:467`; `wait_task` (900 s) en `internal/orchestration/adapters/delegation/wait_task.go:22,72-82` | Cuánto espera quien observa | El Job: al vencer solo deja de esperar |

Nota: los timeouts HTTP de algunos adaptadores sí existen por defecto (por ejemplo
`opencode.go:55-59`, `ollama.go:53-57`, `gemini.go:33-38`, `minimax.go:35-41`), pero son por
invocación y no sustituyen un presupuesto del intento.

## 2. Dónde no se aplica ningún límite

- **No hay deadline por Job ni por intento.** `executeJobWithRetryJitter` deriva `execCtx` con
  `context.WithCancelCause` y no con deadline (`worker_cmd.go:349-359`); el pool entrega un contexto
  sin fecha límite (`pool.go:197`); `ProviderRequest` no lleva timeout
  (`internal/orchestration/app/run_flow/port.go:169-204`).
- **Un proveedor colgado no agota el lease.** El heartbeat corre en su propio goroutine
  (`worker_cmd.go:351,845-891`) y `Heartbeat` solo actualiza `lease_expires_at`/`heartbeat_at`
  (`delegate_job_repository_sqlite.go:1269-1302`): no mira `started_at`, ni el progreso, ni el
  proveedor. Mientras el worker viva, el Job queda `running` para siempre.
- **La expiración del lease no se materializa sin otro claim.** `finalizeExpiredLeases` se ejecuta
  dentro de `Claim`/`ClaimScheduled` (`delegate_job_repository_sqlite.go:393,678`). Sin worker que
  reclame, la fila sigue `running`: `job wait` la interpreta localmente como `failed`
  (`cmd/pandorx/job_cmd.go:411-419`) pero no la persiste; `wait_task` ni siquiera la interpreta
  (`wait_task.go:87-108`); `status --watch` termina con "worker lost" al ver el heartbeat muerto
  (`cmd/pandorx/status_watch.go:14-15,67-69`).
- **Un Job en `cancelling` no se resuelve solo.** Si el worker muere o el proveedor ignora el
  contexto, la fila queda en `cancelling`; `reconcileCancellingJobs` solo repara si el intento ya
  está `cancelled` (`delegate_job_repository_sqlite.go:1466-1488`) y el cierre forzado es explícito
  (`:1490-1559`).
- **Un proveedor que ignora el contexto retiene el slot.** `cliexec` mata el grupo de proceso al
  cancelar (`cliexec.go:101-117`; `command_unix.go:12-27`; en Windows, Job Object), pero si el
  código del adaptador no retorna, el runner no retorna y el slot del pool queda ocupado
  (`pool.go:154-164,257-261`). `WaitDelay` solo acota la espera por los pipes de salida
  (`cliexec.go:20,117`).
- **La carrera "terminó justo después del deadline" no está cerrada.** Tras `Execute`, solo se
  comprueba la causa de cancelación (`worker_cmd.go:647-649`); si el proveedor ignoró el deadline y
  devolvió éxito, el checkpoint sí comprueba cualquier causa (`:662-689`) pero las pausas
  (`:692-722`) y `Complete` (`:726-731`) no. En un workspace sin worktree, un timeout podría
  terminar en `done`.
- **No hay señal fiable de "efecto iniciado" en el momento del timeout.** `providerEffects.started`
  se marca *después* de que `Complete` retorna (`worker_cmd.go:734-749`): una llamada colgada no
  retornó, así que parece "no iniciada" aunque el proveedor ya haya aceptado trabajo. La decisión de
  reintento posterior no puede distinguir pre-efecto de post-efecto durante un cuelgue.
- **`job-expire-governance` no cubre esto.** Su alcance es la transición administrativa de Jobs en
  cola (`pdd/tasks/job-expire-governance.md:11-17`); el timeout de ejecución necesita lease, proceso
  y clasificación de resultado.

## 3. Qué pasa si un proveedor se cuelga sin heartbeat

Se distinguen cuatro escenarios:

| Escenario | Estado del Job | Lease | Resultado actual |
|---|---|---|---|
| A. Proveedor colgado, worker vivo y heartbeat sano | `running` indefinidamente | Se renueva cada minuto | Ningún límite. `status --watch` informa `heartbeat_alive=true`; `job wait` espera hasta su propio timeout; el slot queda ocupado |
| B. Proveedor colgado y heartbeat detenido (worker muerto, base inaccesible o lease perdido) | `running` hasta el siguiente claim | Expira en ≤ TTL | El siguiente claim lo finaliza como `failed/lease_expired_indeterminate` con intento `lease_lost` (`delegate_job_repository_sqlite.go:897-942`). Sin siguiente claim, nada se persiste |
| C. Persona pide cancelar mientras está colgado | `cancelling` | Deja de renovarse al pasar a `cancelling` (`Heartbeat` devuelve `ErrCancellationRequested`, `:1296-1298`) | El contexto se cancela y `cliexec` mata el árbol. Si el proveedor retorna, se confirma `cancelled` o se registra el fallo. Si no retorna, queda `cancelling` y requiere reconciliación con evidencia o `--force-indeterminate` (`:1490-1559`) |
| D. Timeout de proveedor configurado | `running` | Se renueva | Solo acota esa llamada. En producción los adaptadores CLI no lo configuran |

En A no hay "sin heartbeat": el heartbeat sigue vivo precisamente porque el worker está vivo. El
lease no es un detector de ejecución colgada, sino de propiedad del worker.

## 4. Recuperable vs indeterminado

Clasificación observada (A14 y JOB-09):

| Situación | Evidencia disponible | Decisión | Estado persistido |
|---|---|---|---|
| Fallo transitorio antes del efecto | Error tipado del arranque del proceso (`RetryableBeforeEffect`, `cliexec.go:208-213`) o rate limit probado pre-efecto | Reintento permitido | `queued` con `retry_count+1` y `next_attempt_at` (`delegate_job_repository_sqlite.go:805-842`); intento `failed` |
| Fallo tras iniciar o resultado ambiguo | El proveedor pudo aceptar trabajo | Sin reintento automático | `failed`; intento `failed`; `result_code` solo si el proveedor lo tipó (`provider_auth_failed`, `provider_project_trust_required`, `provider_capability_unavailable`, `provider_rate_limited`; `internal/orchestration/app/run_flow/provider_failure.go:13-22`; `internal/orchestration/app/delegate/service.go:651-660`) |
| Lease vencido | `lease_expires_at <= now` | Sin reintento y sin reclaim | `failed/lease_expired_indeterminate`; intento `lease_lost` (`:897-942`) |
| Cancelación pedida y proceso detenido | Intento `cancelled` o retorno del executor | Confirmación | `cancelled` (`:1438-1464`) |
| Cancelación pedida y no confirmada | Sin evidencia de parada | Queda pendiente | `cancelling`; con fuerza explícita `failed/cancellation_indeterminate` (`:1565-1616`) |
| Timeout de ejecución | No existe | No clasificado | Hoy caería en `failed` genérico (`worker_error`) o, en el caso de la carrera descrita, potencialmente en `done` |

Los puntos de decisión `indeterminate` del código son el lease vencido y la cancelación no
confirmada. El timeout no participa: la causa tipada
`DelegateRecoveryCauseTimeoutIndeterminate` no se usa fuera de las pruebas de la política.

## 5. Relación con `job wait`, `cancel` y la expiración administrativa

| Superficie | Qué hace | Qué no hace |
|---|---|---|
| `job wait` / `wait_task` | Observan hasta un estado terminal o un timeout de espera; `job wait` infiere `failed` si el lease de un `running` ya venció (`job_cmd.go:411-419`) | No cancelan el Job, no imponen un límite de ejecución y no persisten la inferencia. `wait_task` no infiere nada (`wait_task.go:87-108`) |
| `job cancel` | Es el único mecanismo actual para detener una ejecución colgada; `--force-indeterminate` cierra una cancelación no confirmada | Requiere una persona que lo pida; no limita duración; con lease vencido el CAS no aplica (`delegate_job_repository_sqlite.go:1367-1370`) y responde `ErrNotCancelable` |
| `Expire` / `ExpireClaimed` | Expiran Jobs en cola o recién reclamados con lease vigente | No tocan un `running` con worker vivo ni prueban que el proceso se detuvo |
| Límite de ejecución propuesto | Un deadline del intento que termina el proceso y clasifica el resultado | No reemplaza al lease ni a la cancelación: el lease sigue siendo la autoridad de escritura y la cancelación humana tiene precedencia |

Conclusión de unificación: **no se unifica**. `job-expire-governance` sigue siendo el ticket de la
expiración administrativa (cola); #161 necesita un mecanismo distinto, con lease, terminación de
proceso y resultado tipado. El ticket previo se cita y no se modifica.

## 6. Clasificación propuesta (resumen del ADR 0037)

- El presupuesto es **por intento**, configurado por Job; se mide desde el claim (`started_at`) y no
  consume espera en cola, backoff ni pausas humanas.
- Al vencer se **cancela el intento** (mismo primitivo que JOB-09), se termina el árbol de proceso y
  se detiene el heartbeat. No es expiración administrativa.
- Si el proveedor **no llegó a invocarse** (probado), aplica la política de reintento existente con
  código `execution_timeout`.
- Si se invocó o no puede probarse, el Job queda `failed/execution_timeout_indeterminate`, sin
  reintento automático. **Nunca `done` después del deadline.**
- Un heartbeat vivo no extiende el deadline; un lease vencido conserva
  `lease_expired_indeterminate`; una cancelación humana conserva su precedencia.

## 7. Límites y preguntas abiertas

- La terminación depende de que el adaptador del proveedor respete el contexto. `cliexec` garantiza
  el árbol del subproceso, no el retorno del código Go del adaptador. Un adaptador que ignore el
  contexto sigue ocupando el slot hasta que retorne; el lease, ya sin heartbeat, lo finalizará como
  indeterminado tras el TTL.
- Queda la carrera mínima entre la comprobación de la causa y el `UPDATE` terminal. Se mitiga
  comprobando la causa inmediatamente antes de cada escritura; cerrarla del todo exigiría un
  predicado de deadline en el CAS, que este ADR no incluye.
- El default concreto y la superficie de configuración (flag por Job vs configuración compartida) se
  fijan en el ADR y el plan; la evidencia local (Jobs históricos de este workspace, máximo observado
  ~18 min) solo orienta el valor conservador.
- No se añade contabilidad de consumo por intento más allá del detalle del evento: el esquema de
  intentos no guarda tokens/coste.
