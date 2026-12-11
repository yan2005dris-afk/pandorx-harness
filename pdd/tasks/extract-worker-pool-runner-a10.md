# Task: [A10] Extraer una frontera de pool/runner sin cambiar política

Slug: extract-worker-pool-runner-a10
Status: active
Date: 2026-12-11

## Context

[A10] Extraer una frontera de pool/runner sin cambiar política

## Specs

S1. S1: Contrato compartido de ejecución: Introducir una frontera reutilizable para el ciclo del pool que use un único contrato de runner tanto con concurrency=1 como con concurrency=N. La CLI permanece como composition root y adapta executeJob existente al contrato; no mover su lógica de lease, heartbeat, checkpoints, worktrees ni publicación de resultados.
S2. S2: Preservar políticas actuales de modos once y continuo: Usar el mismo mecanismo de claim/admisión/ejecución para `--once` y el worker continuo, conservando sus políticas observadas: once drena la cola y retorna error si hubo fallos; continuo sigue sondeando y reporta fallos sin terminar. Mantener reserva antes de claim, límite por proceso, identidad de worker y manejo actual de errores/cancelación.
S3. S3: Evidencia de equivalencia y límites: Añadir pruebas con fakes para concurrency 1 y N, saturación, liberación de slot después de error de claim/runner y cancelación del continuo; mantener las pruebas SQLite/integración existentes de pérdida de lease, checkpoints y eventos. Registrar en PDD los contratos, resultados y lo que queda fuera (scheduler multiproceso y cambios de política).

## Tasks

- [ ] T1: Auditar y registrar contratos actuales de --once, continuo, admissionGate y executeJob
- [ ] T2: Definir la interfaz mínima pool/runner y extraer el ciclo común a la capa de aplicación
- [ ] T3: Adaptar la CLI conservando modos once/continuo y ejecución de executeJob
- [ ] T4: Añadir pruebas de concurrencia 1/N, saturación, errores, liberación y cancelación
- [ ] T5: Ejecutar pruebas dirigidas de lease, checkpoints y eventos; registrar evidencia y límites

## Log

- L1: Task scaffolded for slug "extract-worker-pool-runner-a10": [A10] Extraer una frontera de pool/runner sin cambiar política.
