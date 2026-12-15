# Plan: Implement minimal graceful drain for continuous worker (A31.3)

Status: review

## 1. Descripción y alcance

Implementar el primer uso del contrato A31.2 en el modo continuo de `pandorx worker`. Al recibir una cancelación del contexto padre o una señal admitida, el proceso detiene sus propios loops de claim, deja que los Jobs ya reclamados terminen durante un grace period y, si vence, cancela los contextos de ejecución activos. Espera a que los runners y su cleanup actual terminen antes de devolver el control y cerrar la composición.

Decisiones propuestas para esta primera unidad: solo `worker` continuo participa; `worker --once` mantiene su semántica actual. Exponer `--shutdown-grace` con default `30s` para hacer verificable y ajustable el plazo. En Linux/macOS, traducir SIGINT y SIGTERM; en Windows, Ctrl-C/Ctrl-Break mediante `os.Interrupt`. No interceptar eventos de cierre/logoff de Windows en esta unidad. La duración es un grace period para el trabajo activo; después puede sumar el cleanup actual de hasta 30s y cualquier espera necesaria para que un runner responda. No es una cota absoluta de salida del proceso.

Cuando el grace expire, la ejecución usa su flujo actual de cancelación: si conserva su lease, el runner persiste el resultado bajo su política vigente (hoy la cancelación externa puede terminar en `failed`) y preserva el worktree conforme al cleanup actual. No introducir estado `cancelled`, cambiar fencing, liberar un lease por decisión del supervisor ni alterar la persistencia de Jobs. Si la cancelación no logra que un owner termine, el pool espera y no reporta drain exitoso; no cerrar DB mientras el owner puede usarla. La selección de una terminación forzada del proceso queda fuera de esta unidad según A31.2.

Fuera de alcance: coordinar otros procesos worker; detener workers detached desde el proceso solicitante; supervisor global/daemon; cambiar `worker --once`; endpoints/eventos/esquema; estado durable de cancelación de Job; hard-kill general o garantía de salida absoluta; nueva política de retry/recovery.

Tamaño estimado: M (~250-450 líneas de código, tests y PDD).
Estrategia de entrega: Un PR a `develop`, máximo 600 líneas incluyendo PDD. Medir contra la base inmediata; detenerse y proponer otro corte si excede el límite.

## 2. Dependencias previas

- A31.2 integrada en PR #149: [`docs/architecture/runtime-supervisor-drain-contract-a31.md`](../../docs/architecture/runtime-supervisor-drain-contract-a31.md).
- A10 #36 cerrada: frontera de pool/runner compartida para concurrencia 1 y N.
- A15 #41 cerrada: conservar semántica existente y no confundir parada del worker con cancelación durable de Job.
- No requiere A31.4 ni introducir una composición global de runtime.

## 3. Specs numeradas

- **S1 — Barrera local de claims:** al iniciar el drain, el pool deja de iniciar claims desde sus propios loops. Un claim que comenzó antes del barrier y devuelve Job después queda contabilizado como activo y no se abandona. Otros procesos worker continúan bajo su propia política.
- **S2 — Separación de contextos:** el stop cancela el contexto de claim/poll pero mantiene vivo el contexto de ejecución durante `--shutdown-grace`. Al vencer el plazo cancela los runners activos; espera su retorno y cleanup antes de que el comando cierre DB u otros recursos prestados.
- **S3 — Resultado observable:** si todos los owners terminan durante la gracia, el comando concluye normalmente. Si el plazo vence, cancela activos y devuelve un error reconocible de drain expirado tras completar su cleanup; nunca registra ese cierre como `drained` exitoso. No promete límite total si un owner no responde.
- **S4 — Señales y compatibilidad:** integrar la cancelación portable del comando padre y señales acordadas para modo continuo: SIGINT/SIGTERM en Unix y os.Interrupt (Ctrl-C/Ctrl-Break) en Windows. Liberar la suscripción al terminar. Dejar `--once` y el resto de comandos sin cambios.
- **S5 — Persistencia y recursos:** preservar Attempt/lease-generation fencing y el camino actual de `executeJob` ante cancelación. No cerrar DB mientras pool, heartbeat, provider o cleanup la usan; no añadir estado durable de Job.
- **S6 — Pruebas con procesos controlados:** cubrir claims en carrera, runners que terminan dentro del plazo, cancelación al vencer, error/retorno del runner y proceso hijo controlado cancelable en plataformas CI. Mantener pruebas temporales y evitar efectos externos reales.

## 4. Contrato de entrada

El pool recibe una señal de parada por el contexto de servicio, un grace period positivo y componentes de claim/admission/runner inyectados. El comando continuo crea el contexto combinando el padre de Cobra con señales del SO. `--shutdown-grace` configura solo el tiempo para completar trabajo activo antes de pedir cancelación; no limita el tiempo posterior de cleanup.

## 5. Contrato de salida

- El proceso local no inicia más claims después del barrier; otros procesos no son afectados.
- Los claims en curso se resuelven y cualquier Job ganado se ejecuta/limpia bajo ownership del runner.
- El trabajo activo tiene oportunidad de terminar sin recibir cancelación durante la gracia.
- Expirar el grace solicita cancelación y espera el cleanup actual. Un expirado reconocido devuelve error al caller después de que los owners terminen; no se presenta como éxito limpio.
- `worker --once`, estados de Job, lease/fencing y política de recuperación conservan comportamiento previo.
- Tests cubren los escenarios de pool y proceso indicados en S6, con SQLite/procesos sintéticos cuando se necesiten.

## 6. Seguridad y resiliencia

- No mutar Jobs fuera de los writers actuales ni añadir un estado durable de cancelación.
- No cancelar el contexto de los runners al mismo instante que se detienen los claims; eso destruiría el grace period.
- Atender la carrera de claim: ningún Job reclamado queda fuera del wait group ni de cleanup.
- No cerrar DB/composición antes de que pool y cleanup hayan devuelto.
- No prometer detener otros workers, descendientes detached, operaciones remotas o tener salida total dentro de `--shutdown-grace`.
- Las pruebas de procesos usan binarios/helper controlados y temporales; no lanzan providers reales ni usan DB del usuario.
- **Destructive Testing Plan:** no se harán pruebas destructivas contra datos reales. Cualquier prueba que requiera SQLite usará una base efímera bajo `t.TempDir()`; pruebas de contención/race usan datos sintéticos y nunca acceden al DB del usuario. El proceso hijo controlado se cancela y recoge dentro del test.

## 7. Archivos afectados

- `internal/orchestration/app/workerpool/pool.go` y `pool_test.go` — separar parada de claim y cancelación de runner; escenarios de drain.
- `cmd/pandorx/worker_cmd.go` y `worker_cmd_test.go` — opt-in del worker continuo, flag `--shutdown-grace`, resultado de timeout y tests de integración.
- Helpers de señales portables/plataforma en `cmd/pandorx/worker_shutdown_signals_*.go` y tests pertinentes, si la implementación requiere build constraints.
- `pdd/tasks/implement-minimal-worker-drain-a31-3.md` y este plan vivo.
- No tocar `internal/project/domain`, adaptadores SQLite, providers fuera del test helper ni otros comandos.

## 8. Evidencia

| Spec | Comando | Resultado |
|---|---|---|
| S1–S6 | `go test ./internal/orchestration/app/workerpool -count=1` | passed; barrera, claim en carrera, concurrencia 1/3, expiración y proceso hijo controlado. |
| S2–S5 | `go test ./cmd/pandorx -run 'TestWorker|TestWorkerShutdown' -count=1` | passed; worker, flag default, contexto padre y SIGTERM Unix. |
| S5 | `go test ./cmd/pandorx -run '^TestExecuteJob(ExternalCancellationStopsProviderAndCleansUp|CancellationWaitsForProviderReturn)$' -count=1` | passed; se conserva cancelación y cleanup existentes. |
| S1–S6 | `go test -race ./internal/orchestration/app/workerpool -count=1` | passed. |
| S1–S6 | `go vet ./internal/orchestration/app/workerpool ./cmd/pandorx` | passed. |
| S4–S6 | `env GOOS=windows GOARCH=amd64 go test -c -o /tmp/pandorx-workerpool-a31-3.test.exe ./internal/orchestration/app/workerpool`; mismo comando con `-o /tmp/pandorx-cmd-a31-3.test.exe ./cmd/pandorx`; repetidos con `GOOS=darwin GOARCH=arm64` y `.test.darwin` | passed; cross-compile, tests no ejecutados nativamente en esos SO. |
| S1–S6 | `go test ./cmd/pandorx -count=1` | interrumpido tras más de 60s sin salida; resultado inconcluso, no se cuenta como passed. Los tests worker dirigidos sí pasaron. |
| PDD | `pandorx pdd validate plan pdd/progress/implement-minimal-worker-drain-a31-3.md --strict`; `pandorx pdd doctor`; `git diff --cached --check`; `pandorx pdd pr-size --base origin/develop --head HEAD` | passed; PDD válido, sin stale items ni errores de whitespace; 587/600 líneas. Pandorx recomienda dividir sobre 400. |

La prueba SIGTERM se ejecutó en Linux. Windows y macOS tuvieron compilación cruzada; su ejecución nativa queda pendiente en CI. Los procesos de prueba son helpers controlados; no se usaron providers reales ni DB del usuario.

## 9. Memoria y decisiones

- `pandorx memory search "A31.3 worker drain supervisor active job deadline"`: ejecutado desde el checkout del proyecto; no encontró una decisión previa específica de A31.3.
- Evidencia de código consultada: `Pool.Serve` usa actualmente el mismo contexto para claim y runner (`internal/orchestration/app/workerpool/pool.go:168-215`); `runContinuously` lo delega sin wrapper de señal (`cmd/pandorx/worker_cmd.go:174-176`); `worker --once` llama `Pool.Drain` y queda fuera del cambio (`worker_cmd.go:108-123,166-172`).
- Fuente oficial de señal Go consultada: [`os/signal`](https://go.dev/src/os/signal/doc.go). El contrato de `os.Interrupt` es portable; Windows limita las señales que pueden registrarse y sus eventos de cierre no equivalen a una señal Unix normal. El módulo fija Go `1.27.0`.
- Implementado según plan: solo worker continuo registra señales; grace default `30s`; al expirar se cancelan runners y se espera cleanup. El resultado es error explícito; no se introduce estado durable de cancelación.

### Revisión manual

**Dictamen: sin hallazgos bloqueantes.** La revisión confirmó que `Serve` conserva su comportamiento, el nuevo método separa claim/run contexts, cuenta claims exitosos en carrera y no permite cerrar recursos antes del retorno de runners. Los tests cubren cancelación temprana, deadline y proceso hijo. Límite conocido: un runner que ignore cancelación puede extender la salida; no hay hard-kill ni cota total en A31.3.
