# Task: [JOB-08-R1] Timeout de ejecución por trabajo

Slug: job-execution-timeout
Status: active
Date: 2026-12-17

## Context

Issue [#161](https://github.com/yan2005dris-afk/pandorx-harness/issues/161), seguimiento del alcance
restante de JOB-08 ([#9](https://github.com/yan2005dris-afk/pandorx-harness/issues/9)) después de
los PRs #157, #158 y #159. La propuesta original de #9 incluía `execution_timeout` como
campo/capacidad del Job; hoy no existe en el código y su revisión lo dejó fuera de alcance
(`pdd/review/job-retry-recovery-a09.md:101,105`).

La auditoría `docs/architecture/job-execution-timeout.md` (base `origin/develop` `e7807ad`) confirma
que el lease con heartbeat detecta un worker muerto, no una ejecución colgada: un proveedor que no
retorna mantiene el Job `running` para siempre mientras el worker siga vivo. La expiración
administrativa de `job-expire-governance` solo aplica a Jobs en cola y no puede detener un Job
activo; la cancelación de JOB-09 puede, pero requiere que una persona la pida.

Decisión: `docs/decisions/0037-job-execution-timeout.md`. Plan: `pdd/progress/job-execution-timeout.md`.

## Relación con otros tickets

- `pdd/tasks/job-expire-governance.md`: expiración administrativa de Jobs en cola. Se mantiene
  separado: no hay unificación porque el timeout de ejecución necesita lease, terminación de
  proceso y clasificación de resultado. No se modifica ese ticket.
- `pdd/tasks/controlled-job-cancellation-j09.md`: la terminación del árbol de proceso y la
  reconciliación de una cancelación no confirmada se reutilizan; el timeout no duplica la cascada.
- `pdd/tasks/minimal-recovery-policy-a14.md`: la clasificación de reintento (solo pre-efecto
  tipado) se conserva; el timeout posterior al inicio es indeterminado.

## Specs

- **S1 - Campo durable por Job.** `execution_timeout_ms INTEGER NOT NULL DEFAULT 0` en
  `delegation_jobs` (0 desactiva), migración aditiva idempotente, columna en el esquema fresco, en
  `delegateJobColumns` y en el INSERT de `Enqueue`. Los Jobs existentes quedan en 0. Un valor
  negativo o fuera del rango documentado se rechaza al crear el trabajo; la CLI valida lo mismo que
  el repositorio.
- **S2 - Huella y herencia.** El timeout efectivo entra en la huella canónica de solicitud (versión
  nueva); dos solicitudes que solo difieren en el timeout no se deduplican. Un Job hijo nunca
  supera el timeout efectivo de su padre y lo hereda cuando no lo pide.
- **S3 - Deadline del intento.** El worker deriva el deadline de `started_at` del claim más el
  timeout efectivo del Job, con `context.WithDeadlineCause` y una causa tipada; con 0 no hay
  deadline. La espera en cola, el backoff y las pausas humanas no consumen presupuesto porque cada
  intento arranca en su propio claim.
- **S4 - Al vencer.** Se cancela el contexto del intento, se detiene el heartbeat y se termina el
  árbol de proceso gestionado por `cliexec`. La persistencia usa el contexto de limpieza
  (background acotado) y el lease CAS; si el lease se perdió primero, gana el lease y no se publica
  evento de timeout. Ninguna escritura terminal o pausa posterior al deadline puede ocurrir.
- **S5 - Clasificación fail-closed.** Si se prueba que el proveedor no fue invocado (marcador
  puesto antes de la primera invocación), aplica la política de reintento existente con causa
  tipada de timeout pre-efecto y resultado `execution_timeout`. Si fue invocado o no puede
  probarse, el Job queda `failed/execution_timeout_indeterminate`, sin reintento automático, y
  nunca `done`. Un timeout nunca se reporta como `cancelled` sin confirmación del proceso.
- **S6 - Precedencia.** Heartbeat vivo no extiende el deadline. Lease vencido conserva
  `lease_expired_indeterminate`. Cancelación humana pendiente (`cancelling`) conserva su
  precedencia y su reconciliación; el timeout no la convierte en fallo de timeout.
- **S7 - Observabilidad.** Evento con causa de timeout y detalle acotado (timeout configurado,
  duración real, número de intento, proveedor/modelo y consumo disponible o `unknown`).
  `status`/`wait` exponen el timeout y el deadline del Job. `job wait` y `wait_task` conservan su
  significado: su timeout es de espera, no de ejecución.
- **S8 - Verificación.** Pruebas con proveedor falso que se cuelga, deadlines cortos, SQLite
  temporal, dos conexiones para carreras (timeout vs cancelación vs lease perdido), `-race` en los
  paquetes afectados y ninguna invocación real a proveedores.

## Tasks

- [x] T1 (WU1): campo durable, migración, huella, CLI y herencia (S1, S2).
- [x] T2 (WU2): deadline del intento, terminación y clasificación terminal (S3, S4, S5).
- [x] T3 (WU3): reintento pre-efecto, eventos y observabilidad, precedencia y pruebas de carrera (S6, S7).
- [ ] T4: ejecutar gates (`go build ./...`, `go vet ./...`, `go test -race` de los paquetes tocados),
  medir el diff por PR y registrar evidencia.

## Log

- L1 (2026-12-17): Issue #161 y ticket `job-expire-governance` leídos. Auditoría del código en
  `origin/develop` `e7807ad`: no existe `execution_timeout`; el lease no detecta ejecución colgada;
  `Expire` solo aplica a `queued`; la causa `TimeoutIndeterminate` no se usa en producción. Se decide
  mantener `job-expire-governance` separado y crear este ticket con ADR 0037.
- L2 (2026-12-17): WU1 implementada en `feat/job-timeout-field-wu1` (stack sobre
  `feat/job-timeout-audit`): columna durable `execution_timeout_ms` con migración v17, validación
  0..7d, default 60m, huella de request v6, flag `--execution-timeout` y herencia restrictiva a
  hijos. La ejecución efectiva del deadline queda para WU2.
- L3 (2026-12-17): WU2 implementada en `feat/job-timeout-enforce-wu2` (stack sobre WU1): deadline
  por intento desde `started_at` con causa `ErrExecutionTimeout`, marcador `invoked` puesto antes
  de la primera llamada al proveedor, finalización tipada `FailExecutionTimeout`
  (`execution_timeout` / `execution_timeout_indeterminate`) bajo el lease CAS, gates antes de
  pausas, checkpoint y `Complete`, y reintento pre-efecto con la política existente. Sin DDL nuevo.
  Queda para WU3: causa específica `DelegateRecoveryCauseTimeoutBeforeEffect` (WU2 reutiliza la
  transitoria pre-efecto), exposición del timeout/deadline en `status`/`wait`, detalle de consumo
  y pruebas de precedencia timeout/cancelación/lease.
- L4 (2026-12-17): WU3 implementada en `feat/job-timeout-exposure-wu3` (stack sobre WU2): causa
  `DelegateRecoveryCauseTimeoutBeforeEffect` clasificada retryable-before-effect y usada solo con
  `invoked == false`; detalle del timeout con consumo medido cuando existe o `usage=unknown`;
  `execution_timeout_ms` y `execution_deadline` expuestos en `task_status`, `wait_task`, `status`
  y `job wait` (texto y JSON, con `nil` cuando el valor es desconocido); pruebas de precedencia
  timeout vs cancelación pendiente y timeout vs lease vencido, más la carrera entre ambos con dos
  conexiones. Sin DDL nuevo.
