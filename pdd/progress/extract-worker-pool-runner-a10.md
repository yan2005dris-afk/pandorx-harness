# Plan: [A10] Extraer una frontera de pool/runner sin cambiar política

Status: progress

## 1. Descripción y alcance
[A10] Extraer una frontera de pool/runner sin cambiar política

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Dos PRs apilados para respetar el límite de 600 líneas. PR1 extrae el pool y conecta la CLI; PR2 añade pruebas de contrato y evidencia, con base en PR1. A10 se considera completa cuando ambos están integrados.

## 2. Dependencias previas
- A09 #35 merged in PR #100
- A06 #32 merged in PR #96; preserve its effective concurrency resolution

## 3. Specs numeradas
- **S1**: S1: Contrato compartido de ejecución — Introducir una frontera reutilizable para el ciclo del pool que use un único contrato de runner tanto con concurrency=1 como con concurrency=N. La CLI permanece como composition root y adapta executeJob existente al contrato; no mover su lógica de lease, heartbeat, checkpoints, worktrees ni publicación de resultados.
- **S2**: S2: Preservar políticas actuales de modos once y continuo — Usar el mismo mecanismo de claim/admisión/ejecución para `--once` y el worker continuo, conservando sus políticas observadas: once drena la cola y retorna error si hubo fallos; continuo sigue sondeando y reporta fallos sin terminar. Mantener reserva antes de claim, límite por proceso, identidad de worker y manejo actual de errores/cancelación.
- **S3**: S3: Evidencia de equivalencia y límites — Añadir pruebas con fakes para concurrency 1 y N, saturación, liberación de slot después de error de claim/runner y cancelación del continuo; mantener las pruebas SQLite/integración existentes de pérdida de lease, checkpoints y eventos. Registrar en PDD los contratos, resultados y lo que queda fuera (scheduler multiproceso y cambios de política).

## 4. Contrato de entrada
Worker CLI actual, servicio Claim de jobs, admissionGate y executeJob; modos once/continuo y concurrency resueltos por configuración existente.

## 5. Contrato de salida
Una abstracción de pool/runner en la capa de aplicación usada por ambos modos, adaptadores en CLI, pruebas que preservan políticas y semánticas de lease/admisión/checkpoint, y evidencia en el PDD.

## 6. Seguridad y resiliencia
Cambio estructural sin modificar estados persistidos ni autorización. Mantener fencing, heartbeat cancelable y cleanup/checkpoint actuales; sin proveedores reales ni datos reales en tests.
- Destructive Testing Plan:
  Usar SQLite, repositorios y workspaces temporales con t.TempDir; fakes controlables para claimer, runner, admisión y reloj/delays; cancelar contextos y liberar goroutines desde cleanup.

## 7. Archivos afectados
- `cmd/pandorx/worker_cmd.go`
- `cmd/pandorx/worker_cmd_test.go`
- `internal/orchestration/app/workerpool/pool.go`
- `internal/orchestration/app/workerpool/pool_test.go`
- `pdd/progress/extract-worker-pool-runner-a10.md`

## 8. Evidencia y garantías observadas

### S1: frontera compartida de pool/runner
- `internal/orchestration/app/workerpool` contiene `Pool.Drain` y `Pool.Serve`, con contratos inyectados para claim, admission y runner. Ambos modos despachan cada job por `Runner.Run(ctx, job, leaseTTL)` para concurrency 1 o N.
- `cmd/pandorx/worker_cmd.go` conserva la composición: adapta el admission gate y el `executeJob` existente. `executeJob` sigue siendo responsable de autorización, heartbeat/fencing, worktree, checkpoint, completion y eventos; no se movieron esos paths.
- Los workers conservan el ID `worker-<pid>-<index>`, adquieren la reserva antes de Claim y la liberan ante claim vacío/error y al terminar el runner.

### S2: políticas preservadas
- `Drain` conserva startup grace de 150 ms, retry de 50 ms al observar cola vacía mientras hay claims/ejecuciones en curso, drenaje hasta idle y retorno `ErrJobsFailed` solo si falló la ejecución de un job. Los errores de Claim se registran y terminan ese worker como antes.
- `Serve` conserva polling cada 500 ms, reporta errores de claim/runner y sigue trabajando hasta cancelación; espera que terminen los workers y devuelve el error del contexto.
- La abstracción coordina un proceso. No agrega límites compartidos entre procesos, retries, prioridades ni transiciones nuevas.

### S3: verificación
- `TestDrainUsesOneRunnerContractAtConcurrencyOneAndN` prueba concurrency 1 y 3 con runner bloqueable, saturación, drenaje completo, TTL propagado y liberación de reservas.
- `TestDrainReleasesAdmissionAfterClaimAndRunnerErrors` verifica la liberación ante ambos errores y conserva el manejo diferenciado.
- `TestServePollsUntilCancellationAndReleasesAdmission` y `TestServeContinuesAfterRunnerFailure` verifican apagado por contexto y que el modo continuo no se detiene tras un fallo del runner.
- Pruebas existentes de `cmd/pandorx` cubren drenaje, admisión, pérdida de lease que cancela el provider, ausencia de checkpoint tras perder lease y aprobación de review.

### Registro de verificación
- **C1 — S1/S2/S3; required: yes; state: passed.** Comando: `go test -race ./internal/orchestration/app/workerpool ./cmd/pandorx -run 'Test(Drain|Serve|WorkerRunOnceContinuousDrain|WorkerRunOnceAdmissionConcurrency|WorkerAdmissionReservationPrecedesClaim|ExecuteJobLeaseLossCancelsProviderAndPreservesNewOwner|ExecuteJobDoesNotCheckpointAfterLeaseIsReclaimed|WorkerHonorsQueuedReviewApproval)' -count=3`. Exit code: `0`. Salida: `workerpool` pasó en `2.432s`; `cmd/pandorx` pasó en `27.301s` bajo race detector.
- **C2 — S1/S2; required: yes; state: passed.** Comando: `go vet ./internal/orchestration/app/workerpool ./cmd/pandorx`. Exit code: `0` (encadenado tras C1).
- **C3 — S1/S2; required: yes; state: passed.** `gofmt -w` y `gofmt -l` sobre los tres archivos Go afectados; exit code `0`, `gofmt -l` no imprimió archivos.
- **C4 — S1/S2/S3; required: yes; state: passed.** `git diff --check`; exit code `0`, sin errores de whitespace.
- **C5 — S1/S2/S3; required: yes; state: passed.** `pandorx pdd pr-size --base origin/develop --head e2baa51` dio `505/600`; `pandorx pdd pr-size --base e2baa51 --head HEAD` dio `290/600`.
- **C6 — S1/S2/S3; required: no; state: not_run.** No se ejecutó `go test ./...`; CI y pruebas adicionales quedan para los PRs.
