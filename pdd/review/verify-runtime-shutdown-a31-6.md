# Plan: Verify orderly runtime shutdown and resource cleanup (A31.6)

Status: review

## 1. Descripción y alcance

Verificar con pruebas de integración controladas que el worker continuo cumple el contrato aprobado en A31.2 e implementado en A31.3: al recibir stop deja de reclamar localmente, deja terminar el trabajo activo durante `--shutdown-grace`, solicita cancelación al expirar la gracia y no cierra DB/composición hasta que el pool, el runner y su cleanup hayan retornado.

La implementación de A31.3 ya incluye pruebas unitarias del pool y del comando. Esta unidad comprueba los límites entre proceso, comando y recursos con helpers deterministas. Primero identificar brechas de cobertura y comprobar qué puede verificarse con las fronteras actuales. Modificar producción solo si una prueba de regresión demuestra una violación concreta del contrato y la corrección cabe en el alcance; si implica cambiar el contrato, política de Job/lease/retry, procesos detached o terminación forzada, detenerse y reportar el hallazgo para un PDD aparte.

Fuera de alcance: introducir un supervisor/container genérico (A31.4 diferida), diagnóstico del runtime (A31.5 diferida), daemon, señales o transportes nuevos, estado durable de cancelación, hard-kill, matar procesos detached, cambiar política de Job/lease/retry o garantizar un límite absoluto de salida cuando un runner no responde.

Tamaño estimado: M (100–400 líneas; máximo 600 frente a la base inmediata). Estrategia de entrega: Single Pull Request a `develop`; priorizar pruebas. Si el arreglo necesario o el diff excede 600 líneas, detenerse y proponer corte separado.

## 2. Dependencias previas

- A31.2, contrato de drain, integrada en PR #149.
- A31.3, drain mínimo del worker, integrada en PR #150.
- A31.1, inventario de ownership, integrada en PR #148.
- A31.4 y A31.5 están diferidas y no son dependencias de esta verificación.

## 3. Specs numeradas

- **S1 — Stop y barrera local:** un proceso de worker controlado deja de iniciar nuevos claims al comenzar el drain. Un claim que ya estaba en curso se resuelve sin dejar un Job adquirido fuera del seguimiento del pool. No inferir ni probar parada de otros procesos worker.
- **S2 — Trabajo durante la gracia:** un runner sintético bloqueado hasta una señal de prueba puede terminar dentro de la gracia sin recibir cancelación prematura; el comando devuelve solo después de su retorno y cleanup.
- **S3 — Expiración de gracia:** al vencer una gracia corta, el runner recibe cancelación; el test espera su retorno controlado. El resultado del comando comunica expiración conforme a A31.3 y no se presenta como drain limpio. No exigir terminación si el helper ignora cancelación.
- **S4 — Orden de liberación:** demostrar con recursos/fakes observables que runner, heartbeat/cleanup y pool terminan antes de cerrar el sink/DB que usan. Las pruebas no deben depender de sleeps frágiles; usar canales, barreras o procesos helper con timeout de seguridad.
- **S5 — Aislamiento del proceso:** si la prueba requiere la ruta CLI/señal, usar el patrón helper-process de la suite y un proceso hijo cancelable y recogido por el test. Cubrir solo plataformas ejecutables en CI disponible; marcar explícitamente las verificaciones no ejecutadas nativamente.
- **S6 — Compatibilidad y evidencia:** confirmar que `worker --once`, estados durables, fencing, lease y retry mantienen su comportamiento relevante. Ejecutar suites dirigidas, race y vet sobre los paquetes afectados; no afirmar que se ejecutó la suite completa si expira o se interrumpe.

## 4. Contrato de entrada

Worker continuo con `ServeGracefully`, duración de gracia positiva, pool y runner controlables, señal de stop/cancelación y recursos de persistencia instrumentados para registrar el orden de cierre. La base de pruebas será efímera bajo `t.TempDir()` cuando se necesite SQLite. Los helpers no invocan providers reales ni modifican datos del usuario.

## 5. Contrato de salida

Pruebas repetibles que distinguen: fin normal dentro de la gracia; expiración que cancela y espera cleanup; carrera de claim durante stop; y orden de cierre de recursos. Los casos pasan por la ruta de integración más estrecha que ejerce cada ownership boundary. La salida no altera contratos existentes. Si la auditoría muestra que la ruta de comando no permite inyectar recursos de prueba sin una refactorización amplia, se limita la entrega a la frontera comprobable y documenta la cobertura pendiente en el PDD.

## 6. Seguridad y resiliencia

- Todo proceso helper tiene deadline de test y se recoge en cleanup; no dejar procesos huérfanos.
- Datos sintéticos y SQLite temporal solamente; no usar el DB real de Pandorx.
- No lanzar providers, modificar worktrees reales ni invocar comandos destructivos.
- No cerrar DB ni recursos prestados antes del retorno de sus owners.
- No convertir la expiración de gracia en estado durable de Job ni liberar/alterar leases por cuenta del supervisor.
- No declarar éxito de drain tras expiración o error de owner.
- No prometer terminación total dentro de `--shutdown-grace`: el grace no limita el tiempo de cleanup ni puede forzar un runner que ignora cancelación.

## 7. Archivos afectados

- `cmd/pandorx/worker_cmd_test.go` — integración de parada durante gracia, resultado durable y claims locales pendientes.
- `cmd/pandorx/worker_lease_integration_test.go` — expiración de gracia, espera del runner, acceso a SQLite y cleanup de temporales.
- `pdd/review/verify-runtime-shutdown-a31-6.md` — evidencia de implementación y verificaciones.
- No se modificó producción: la auditoría no encontró incumplimiento concreto de A31.2/A31.3.

## 8. Evidencia

Cada fila es un check individual. `passed`, `failed`, `not_run` e `inconclusive` son estados excluyentes; el enlace de salida se indica solo cuando hay un artefacto externo disponible.

| Specs | Required | Check | Comando exacto / CI job | Estado | Código / resultado y salida observada | Output |
|---|---:|---|---|---|---|---|
| S1–S6 | Sí | Obtener plan aprobado del board | `pandorx task show 'verify-runtime-shutdown-a31-6' --workspace '/tmp/pandorx-harness-verify-runtime-shutdown-a31-6' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness-verify-runtime-shutdown-a31-6-c2386e57/pandorx.db' --json` | passed | exit 0; devolvió `plan_markdown`, estado `progress` y specs S1–S6. | No hay URL de log disponible. |
| S1–S6 | Sí | Buscar decisiones del proyecto | `pandorx memory search 'A31.6 shutdown resource cleanup worker process test' --workspace '/tmp/pandorx-harness-verify-runtime-shutdown-a31-6' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness-verify-runtime-shutdown-a31-6-c2386e57/pandorx.db' --source memory` | passed | exit 0; `No matches found.` | No hay URL de log disponible. |
| S6 | Sí | Confirmar base y limpieza inicial | `git rev-parse --verify origin/develop && git rev-parse HEAD && git merge-base HEAD origin/develop && git status --porcelain=v1 && git diff --stat origin/develop...HEAD && git show -s --format='%H%n%P%n%s' HEAD` | passed | exit 0; `origin/develop`, `HEAD` y merge-base coinciden en `e6f76116f8ba69c79205bfc62f7b02fa562e291c`; el commit HEAD es el merge A31.3 (#150). El worktree estaba limpio. | No hay URL de log disponible. |
| S1–S4, S6 | Sí | Integración añadida en la ruta `runContinuously` | `go test ./cmd/pandorx -run 'TestRunContinuously(DrainsActiveJobBeforeShutdown|DeadlineWaitsForRunnerCleanup)' -count=1 -v` | passed | exit 0; ambos tests pasan. El caso dentro de gracia conserva el Job restante en cola; el caso expirado espera el provider, comprueba el estado y temporales antes/después del cleanup y exige el error/mensaje de expiración. | No hay URL de log disponible. |
| S1–S6 | Sí | Paquete pool completo, compatibilidad worker/lease y repetición determinista | `go test ./internal/orchestration/app/workerpool -count=1 && go test ./cmd/pandorx -run '^(TestWorker(ConfigFlagDefaults|ShutdownSignalContextInheritsParentCancellation|RunOnceContinuousDrain)|TestWorkerShutdownSignalContextReceivesSIGTERM|TestExecuteJob(LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|ExternalCancellationStopsProviderAndCleansUp|CancellationWaitsForProviderReturn)|TestRunContinuously(DrainsActiveJobBeforeShutdown|DeadlineWaitsForRunnerCleanup))$' -count=1 && go test ./cmd/pandorx -run '^TestRunContinuously(DrainsActiveJobBeforeShutdown|DeadlineWaitsForRunnerCleanup)$' -count=10` | passed | exit 0; pool `ok` 1.932s; cmd/compatibilidad `ok` 1.859s; tests nuevos `ok` 2.675s (10 repeticiones). | No hay URL de log disponible. |
| S1–S6 | Sí | Race detector | `go test -race ./internal/orchestration/app/workerpool ./cmd/pandorx -run 'Drain|Grace|Stop|Shutdown|DeadlineWaitsForRunnerCleanup|ExecuteJob(LeaseLossCancelsProviderAndPreservesNewOwner|HeartbeatFailureCancelsProvider|ExternalCancellationStopsProviderAndCleansUp|CancellationWaitsForProviderReturn)' -count=1` | passed | exit 0; workerpool `ok` 1.537s; cmd/pandorx `ok` 7.450s. | No hay URL de log disponible. |
| S1–S6 | Sí | Vet de paquetes afectados | `go vet ./internal/orchestration/app/workerpool ./cmd/pandorx` | passed | exit 0; sin salida ni diagnósticos. | No hay URL de log disponible. |
| S1–S6 | Sí | Formato, whitespace y tamaño de cambios de código | `gofmt -w cmd/pandorx/worker_cmd_test.go cmd/pandorx/worker_lease_integration_test.go && go test ./cmd/pandorx -run 'TestRunContinuously(DrainsActiveJobBeforeShutdown|DeadlineWaitsForRunnerCleanup)' -count=1 -v`; luego `git diff --check` | passed | exit 0; `gofmt` aplicado; `git diff --check` sin diagnósticos; diff Go: 135 líneas añadidas, 0 eliminadas. | No hay URL de log disponible. |
| S6 | No | Validación estructural PDD | `pandorx pdd validate plan pdd/review/verify-runtime-shutdown-a31-6.md --strict` | passed | exit 0; `Plan pdd/review/verify-runtime-shutdown-a31-6.md satisfies canonical PDD structure (7 sections present and ordered).` | No hay URL de log disponible. |
| S6 | No | Diagnóstico de tareas PDD obsoletas | `pandorx pdd doctor` | passed | exit 0; `No stale items found.` | No hay URL de log disponible. |
| S5 | Sí | Cross-compilación de ambos paquetes para Windows/macOS | `GOOS=windows GOARCH=amd64 go test -c -o "$JUNIE_TMPDIR/pandorx-a31-6-workerpool.test.exe" ./internal/orchestration/app/workerpool && GOOS=windows GOARCH=amd64 go test -c -o "$JUNIE_TMPDIR/pandorx-a31-6-cmd.test.exe" ./cmd/pandorx && GOOS=darwin GOARCH=arm64 go test -c -o "$JUNIE_TMPDIR/pandorx-a31-6-workerpool.test.darwin" ./internal/orchestration/app/workerpool && GOOS=darwin GOARCH=arm64 go test -c -o "$JUNIE_TMPDIR/pandorx-a31-6-cmd.test.darwin" ./cmd/pandorx && rm -f "$JUNIE_TMPDIR/pandorx-a31-6-workerpool.test.exe" "$JUNIE_TMPDIR/pandorx-a31-6-cmd.test.exe" "$JUNIE_TMPDIR/pandorx-a31-6-workerpool.test.darwin" "$JUNIE_TMPDIR/pandorx-a31-6-cmd.test.darwin"` | passed | exit 0; los cuatro paquetes de tests compilaron; los binarios temporales se eliminaron. | No hay URL de log disponible. |
| S5 | Sí | Ejecución nativa Windows/macOS | CI job nativo Windows y CI job nativo macOS; no estaban disponibles en esta sesión Linux. | not_run | No se ejecutaron tests nativos en Windows/macOS. `go env GOOS GOARCH` informó `linux` y `amd64`; la cross-compilación se registra por separado. | No hay job ni logs nativos disponibles. |
| S4 | Sí | Observar el cierre del sink de la composición Cobra tras retorno del pool | No ejecutado: la composición actual no expone una frontera de inyección para observar `closeSink`; agregarla sería una refactorización de producción solo para test. | not_run | La integración comprueba SQLite accesible mientras provider/cleanup siguen activos y cleanup antes del retorno de `runContinuously`; no observa directamente el callback externo de cierre. El orden restante se inspeccionó en `cmd/pandorx/worker_cmd.go` (defer `closeSink` antes de llamar `runContinuously`). | No hay salida de test disponible. |
| S1–S6 | No | Suite completa de `cmd/pandorx` | `go test ./cmd/pandorx -count=1` | not_run | Se omitió para mantener la verificación proporcional; se ejecutaron las pruebas dirigidas de worker, lease, shutdown y las suites indicadas por el plan. No se afirma que la suite completa haya pasado. | No hay salida de test disponible. |

Las pruebas usan SQLite temporal y providers sintéticos; no se modificaron datos de usuario ni se lanzaron providers reales. Las pruebas de helper hijo existentes se ejecutaron como parte de `go test ./internal/orchestration/app/workerpool -count=1` en Linux. No se ejecutó nativamente en Windows/macOS.

## 9. Memoria y decisiones

- `pandorx memory search "A31.6 shutdown resource cleanup worker process test"`: consultado; no apareció una decisión previa pertinente sobre A31.6.
- Base auditada: `origin/develop` en `e6f76116f8ba69c79205bfc62f7b02fa562e291c` (merge de A31.3, PR #150); checkout limpio antes de los cambios.
- Contratos revisados: `pdd/review/define-runtime-supervisor-drain-a31-2.md`, `pdd/review/implement-minimal-worker-drain-a31-3.md`; se conservan estados, fencing, leases y política de retry vigentes. Un runner que ignore cancelación puede extender la salida.
- A31.4 y A31.5 se difieren según la épica #65 verificada en GitHub el 2026-12-15; A31.6 depende directamente de A31.3.
- El plan aprobado se verificó en el board SQLite. La auditoría previa de tests fue por inspección de código; no se ejecutó una suite baseline antes de editar. Esta unidad añadió solo pruebas de integración y evidencia PDD. No se encontró incumplimiento que justifique un cambio de producción.
- Cobertura pendiente: aserción automatizada del cierre final del sink en la composición Cobra, y ejecución nativa de Windows/macOS. Se documentan como `not_run`; no se infiere su éxito de la integración de `runContinuously` ni de la cross-compilación.

### Revisión manual

Dictamen manual: sin hallazgos bloqueantes. Revisados los dos tests de integración nuevos y la evidencia asociada; el diff no modifica producción ni políticas de Job. Las limitaciones de cierre directo de `closeSink` y ejecución nativa en Windows/macOS quedan documentadas como not_run.