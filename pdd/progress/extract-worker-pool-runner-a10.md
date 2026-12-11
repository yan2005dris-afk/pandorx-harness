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
