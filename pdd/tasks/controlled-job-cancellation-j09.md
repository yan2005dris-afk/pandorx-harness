# Task: Cancelación controlada de trabajos (JOB-09)

Slug: controlled-job-cancellation-j09
Status: active
Date: 2026-12-16

## Context

Cancelación controlada de trabajos (JOB-09, #10). Plan aprobado en `pdd/progress/controlled-job-cancellation-j09.md`. No rehacer lo ya integrado por A15/A16 (#108-#110): recuperar y completar las brechas verificadas (G1-G10).

## Specs

S1. Recuperación idempotente: un Job en `cancelling` se reconcilia sin reejecutarlo ni fabricar evidencia; repetir no duplica eventos ni efectos.
S2. Consistencia terminal: todos los consumidores tratan `cancelled` como terminal y `cancelling` como no terminal.
S3. Motivo: el motivo sanitizado (código + texto) se conserva en el Job y sobrevive confirmación, reinicio y cascada; la CLI lo acepta y lo muestra.
S4. Grupo: cancelar los miembros cancelables con resultado por miembro, sin sobrescribir terminales y de forma idempotente.
S5. Cascada: reconstruir el árbol con datos existentes, cancelar el objetivo antes que sus descendientes, no lanzar trabajo nuevo y dejar resultado parcial recuperable.
S6. Pausados: cancelar `needs_input`/`awaiting_review_approval` de forma explícita y auditada dentro de una cascada.
S7. Reintentos: una cancelación nunca reencola; la carrera con `ScheduleRetry` tiene un solo ganador y estado final inequívoco.
S8. Procesos y recursos: reutilizar `cliexec`; Windows con Job Object (WU5); slot liberado al retornar el runner; temporales limpiados; worktrees preservados por defecto.
S9. Compatibilidad y verificación: migración aditiva, bases SQLite temporales, dos conexiones para carreras, `-race` en paquetes afectados y sin pruebas destructivas contra datos reales.

## Tasks

- [x] T1: WU1 - recuperación de `cancelling` (conservador + `--force-indeterminate`), consistencia terminal y carrera con `ScheduleRetry`.
- [x] T2: WU2 - motivo persistido (`cancel_reason`) con `--reason` sanitizado.
- [x] T3: WU3 - cancelación de grupo con resultado por miembro.
- [x] T4: WU4 - cascada recursiva padre→hijos y estados pausados.
- [x] T5: WU5 - Windows Job Object para descendientes (paralelo).
- [x] T6: WU6 (opcional) - retención/limpieza explícita de worktrees.
- [ ] T7: Verificar con `-race`, bases temporales y carreras; medir el diff por PR.

## Log

- L1: Task creado desde el plan aprobado el 2026-12-16.
- L2 (2026-12-16): T1 completado. Reconciliación de `cancelling` con evidencia (Attempt `cancelled`) y `--force-indeterminate` → `failed/cancellation_indeterminate`; `result_code=cancelled` y limpieza de lease/retry; `cancelled` terminal en esperas, grupo y lotes hijos; carrera cancelación/reintento probada con dos conexiones. Diff: 581 líneas añadidas (599 con eliminaciones); `go build ./...` y `go test -race` de los paquetes tocados en verde.
- L3 (2026-12-17): T2 completado. `cancel_reason` aditivo (esquema fresco + migración, versión workspace 10); campo en dominio y `delegateJobColumns`; `reason` en `RequestCancellation` y `--reason` en la CLI. Motivo = código fijo `human_requested` + texto libre sanitizado (controles fuera, 280 runas, credenciales redactadas); repeticiones no sobrescriben; el evento durable conserva solo la causa categórica. Se muestra en status/wait/watch y se conserva al confirmar, reconciliar y leer desde otra conexión. Diff: 371 líneas añadidas (463 con eliminaciones); `go build ./...`, `go vet ./...` y `go test -race` de los paquetes tocados en verde.
- L4 (2026-12-17): T3 completado. `GroupCancellationRepository` + `Service.RequestGroupCancellation`: una transacción recorre el grupo y aplica el CAS individual por miembro (queued→cancelled, running con lease/Attempt vigentes→cancelling) con evento y motivo por Job; terminales se informan sin mutarse y los pausados (`needs_input`/`awaiting_review_approval`) se saltan porque su transición es de WU4. El código fijo del motivo sigue siendo `human_requested` (el alcance de grupo lo lleva el resultado por miembro). CLI `pandorx job cancel --group <id> [--reason]`, exclusivo con el Job posicional y con `--force-indeterminate`, protegido por `requireParentOrchestrator` como `job children`. Diff: 515 líneas añadidas (532 con eliminaciones); `go build ./...`, `go vet` y `go test -race` de los paquetes tocados en verde.
- L5 (2026-12-17): T4 completado. Transición humana de pausados (`needs_input`/`awaiting_review_approval`) a `cancelled` sin lease, con evento y motivo, aplicada también a la cancelación de grupo; `RequestCascadeCancellation` reconstruye el árbol con `delegation_child_decisions` + `group_id` (CTE recursiva con `UNION` acotada por profundidad), cancela el objetivo primero y cada descendiente no terminal en su propia transacción, reenumerando hasta punto fijo; resultado por Job con profundidad y repetición idempotente que recupera despachos tardíos; CLI `job cancel <job-id> --cascade` con el guard de `job children`. Diff: 589 líneas añadidas (639 con eliminaciones); `go build ./...`, `go vet` y `go test -race` de los paquetes tocados en verde.
- L5 (2026-12-17): T5 completado. Job Object de Windows en `cliexec`: tras `Start` el proceso se asigna a un Job privado con `KILL_ON_JOB_CLOSE|BREAKAWAY_OK` (hook posterior a `Start` vía `commandTree.attach`); la cancelación cierra el handle y termina el árbol. Si la asignación falla (jobs anidados/restricciones del host) se conserva la cancelación del hijo directo y el motivo se registra en el `RunError`. Al terminar sin cancelación se limpian los límites antes de cerrar para no matar descendientes (paridad con Unix y workers detached). Pruebas Windows actualizadas: el descendiente debe morir al cancelar y sobrevivir al cierre normal. Diff: 265 líneas añadidas (297 con eliminaciones); `go build ./...`/`go vet ./...` nativos y `GOOS=windows go build/vet ./...` más la compilación del binario de pruebas Windows en verde; la ejecución Windows queda pendiente de CI.
- L6 (2026-12-17): T6 completado. Retención de worktrees explícita al cancelar: `--worktree-retention preserve|cleanup` en el worker (`preserve` por defecto, opción de diagnóstico; `cleanup` de mantenimiento). La limpieza corre solo tras confirmar la cancelación, con el timeout acotado existente; `cleanup` elimina el worktree y la rama vacía, y si hay trabajo lo persiste (commit + patch + rama) antes de borrar el directorio. Nunca limpia worktrees de ticket ni los conservados para revisión. Un fallo de limpieza se registra (`worktree_state=cleanup_failed`) sin tumbar el worker. Diff: 341 líneas añadidas (343 con eliminaciones); `go build ./...`, `go vet ./...` y `go test -race` de los paquetes tocados en verde.
