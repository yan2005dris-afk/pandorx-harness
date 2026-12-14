# Plan: Endurecer identidad y límites del STDIO local (A27 / #53)
Status: progress
## 1. Descripción y alcance
Implementar A27 sobre el transporte STDIO existente de A25, de acuerdo con ADR 0032: la sesión usa los pipes heredados del proceso hijo y confía en la frontera de cuenta del sistema operativo; procesos de la misma cuenta están dentro del límite de confianza. Fijar el workspace y la ruta efectiva de SQLite al iniciar la sesión, para que todas las lecturas, respuestas y reanudaciones usen el mismo proyecto. Codificar con pruebas los límites y el aislamiento por una sola suscripción/Job. No crear broker, socket, named pipe, daemon, token ni autenticación de aplicación; ese transporte separado es A28 (#54). No afirmar que la política A aísla procesos hostiles de la misma cuenta.

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Mantener el cambio propio, incluido este PDD, en un máximo de 400 líneas; no abrir PR según el encargo actual.
## 2. Dependencias previas
- A24 (#50) protocolo versionado, A25 (#51) STDIO integrado, ADR 0032 aceptado en PR #129
## 3. Specs numeradas
- **S1**: Fijar contexto del proyecto por sesión — Resolver el workspace y la ruta efectiva de DB una sola vez al arrancar `pandorx job stdio`; pasar ambos al servicio y reutilizarlos en polling, subscribe, checkpoint, answer y runner. Honrar `PANDORX_DB` como override inicial existente, sin permitir que el destino cambie durante la sesión.
- **S2**: Hacer explícito el límite de autorización — Mantener STDIO como canal por pipes heredados entregados por el host confiable; aplicar una sola suscripción por proceso y exigir el mismo Job en checkpoint/answer/close. `jobs/answer` conserva la validación de estado/entrada humana. El límite de cuenta A está aprobado; no añadir token ni afirmar aislamiento same-user.
- **S3**: Conservar y verificar límites de recursos — Codificar los topes actuales de 1 MiB por frame, una trama en cola, despacho secuencial, una suscripción y batches durables limitados a 1000 eventos por poll de 100 ms. La escritura es síncrona y no acumula una cola de salida sin límite; registrar que no se introduce un tope global de procesos porque STDIO no tiene listener.
- **S4**: Cubrir aislamiento y abuso en pruebas — Usar únicamente SQLite/Jobs sintéticos en `t.TempDir`; probar DB fijada aun si cambia `PANDORX_DB`, acceso a Job distinto, segunda suscripción, answer inválido/estado no respondable, límite de frame y desconexión/cancelación sin mutación no autorizada.
- **S5**: Validar el STDIO en sistemas soportados — Añadir una suite CI enfocada en `cmd/pandorx` para Ubuntu, macOS y Windows si las pruebas de proceso existentes son portables; registrar resultados nativos. Mantener el límite de 400 líneas y dejar autenticación/ACL del broker para A28.
## 4. Contrato de entrada
Issue #53 y sus criterios; ADR 0032 (same-account trust); A24 `docs/architecture/job-subscription-protocol-v1.md`; A25 `docs/architecture/job-subscription-stdio-v1.md` y `cmd/pandorx/job_stdio.go`; proposal de A27. El STDIO actual no es un listener. `PANDORX_DB` es un override inicial deliberado, no una identidad del cliente.
## 5. Contrato de salida
Cambios mínimos a `cmd/pandorx/job_stdio.go`/`job_events.go`, pruebas `cmd/pandorx/job_stdio_test.go`, matriz enfocada en `.github/workflows/ci.yml` y actualización de la documentación A25 si cambia el contrato. PDD con evidencia S1-S5 y medición del diff. No implementar socket/named pipe, daemon, token ni cerrar #53/#54.
## 6. Seguridad y resiliencia
No incluir identidad de aplicación ni protección same-user que ADR 0032 excluye. Rechazar fallos al fijar el contexto del proyecto; nunca continuar con workspace/DB distintos durante la sesión. No ampliar datos expuestos por evento/checkpoint ni cambiar la validación de answer.
- Destructive Testing Plan:
  Ejecutar pruebas destructivas solo con bases SQLite y Jobs sintéticos bajo t.TempDir(); verificar aislamiento y estado final; nunca apuntar tests a ~/.pandorx ni a Jobs reales.
## 7. Archivos afectados
- `cmd/pandorx/job_stdio.go`, `cmd/pandorx/job_events.go`, `cmd/pandorx/worker_cmd.go`
- `cmd/pandorx/job_stdio_test.go`
- `.github/workflows/ci.yml`, `docs/architecture/job-subscription-stdio-v1.md`
- `pdd/tasks/implement-local-ipc-auth-bounds-a27.md`, `pdd/progress/implement-local-ipc-auth-bounds-a27.md`
## 8. Verificación y evidencia
- **S1 | Requerido: sí | Estado: failed — Reproducción TDD antes de fijar las lecturas de sesión.**
  - Comando exacto: `go test ./cmd/pandorx -run '^TestJobStdioPinsDatabaseOverrideForSession$' -count=1 -timeout 3m`.
  - Resultado observado: código 1; el checkpoint cambió a la base redirigida cuando se simuló la búsqueda anterior por petición.
  - Salida observada: `checkpoint after PANDORX_DB changed = ... "question":"Redirected database question" ..., want initial database question`.
  - Enlace de salida: no disponible; resultado histórico local sin URL persistente.
- **S1–S5 | Requerido: sí | Estado: passed — Suite enfocada, ejecución nativa Linux.**
  - Comando exacto: `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPath)' -count=1 -timeout 3m`.
  - Resultado observado: código 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.733s`.
  - Salida observada: cobertura de override absoluto fijado aunque cambie `PANDORX_DB`, answer/poll/runner sobre la DB capturada, Job distinto y segunda suscripción sin mutación, límite de 1000 eventos/cursor; las pruebas existentes cubren answer inválido/no respondible, frame y desconexión/cancelación. La revisión de `job_stdio.go`/docs confirma cola de una trama, despacho secuencial, polling de 100 ms y ausencia de cap global de procesos porque STDIO no tiene listener.
  - Enlace de salida: no disponible; salida local de terminal sin URL persistente.
- **S1–S4 | Requerido: sí | Estado: passed — `go vet`.**
  - Comando exacto: `go vet ./cmd/pandorx`.
  - Resultado observado: código 0, sin salida (ejecución actual).
  - Enlace de salida: no disponible; salida local de terminal sin URL persistente.
- **S1–S4 | Requerido: sí | Estado: passed — Formato Go.**
  - Comando exacto: `gofmt -l cmd/pandorx/job_stdio.go cmd/pandorx/job_events.go cmd/pandorx/worker_cmd.go cmd/pandorx/job_stdio_test.go`.
  - Resultado observado: código 0, salida vacía (sin archivos pendientes de formatear; ejecución actual).
  - Enlace de salida: no disponible; salida local de terminal sin URL persistente.
- **S1–S5 | Requerido: sí | Estado: passed — Higiene del diff rastreado y del PDD.**
  - Comando exacto: `git diff --check && awk '/[ \t]+$/{print NR ": trailing whitespace"; bad=1} END{exit bad}' pdd/progress/implement-local-ipc-auth-bounds-a27.md`.
  - Resultado observado: código 0, sin salida.
  - Enlace de salida: no disponible; salida local de terminal sin URL persistente.
- **S1–S5 | Requerido: sí | Estado: passed — Tamaño del diff.**
  - Comando exacto: `pdd_lines=$(wc -l < pdd/progress/implement-local-ipc-auth-bounds-a27.md); git diff --numstat | awk -v pdd="$pdd_lines" '{added += $1; deleted += $2} END {total = added + deleted + pdd; printf "tracked=%d; pdd=%d; total=%d/400\n", added + deleted, pdd, total; if (total > 400) exit 1}'`.
  - Resultado observado: código 0; `tracked=322; pdd=74; total=396/400`, reducción de 44 respecto de las 440 iniciales.
  - Enlace de salida: no disponible; salida local de terminal sin URL persistente.
- **S1–S5 | Requerido: no | Estado: failed — Suite completa del paquete (comprobación ampliada).**
  - Comando exacto: `go test ./cmd/pandorx -count=1 -timeout 10m`.
  - Resultado observado: código 1; las pruebas que ejecutan `pandorx delegate` fueron rechazadas por la restricción del rol implementer (`delegated role "implementer" cannot run this command; send any request for additional work to the parent orchestrator`). No se eliminó ni omitió ninguna prueba; la suite enfocada requerida pasó.
  - Enlace de salida: no disponible; resultado local histórico sin URL persistente.
- **S5 | Requerido: sí | Estado: not_run — CI Ubuntu.**
  - Job y comando exactos: `job stdio (ubuntu-latest)` en `.github/workflows/ci.yml`; `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPath)' -count=1 -timeout 3m`.
  - Resultado observado: el job CI no se ejecutó; el comando Linux local separado sí pasó, pero no sustituye evidencia del job. Sin enlace o logs CI; no se inició CI ni se abrió PR.
- **S5 | Requerido: sí | Estado: not_run — CI macOS.**
  - Job y comando exactos: `job stdio (macos-latest)` en `.github/workflows/ci.yml`; `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPath)' -count=1 -timeout 3m`.
  - Resultado observado: pendiente de runner macOS; el job CI no fue lanzado. Sin enlace o logs CI; requiere evidencia nativa posterior.
- **S5 | Requerido: sí | Estado: not_run — CI Windows.**
  - Job y comando exactos: `job stdio (windows-latest)` en `.github/workflows/ci.yml`; `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPath)' -count=1 -timeout 3m`.
  - Resultado observado: pendiente de runner Windows; el job CI no fue lanzado. Sin enlace o logs CI; requiere evidencia nativa posterior.

## 9. Memoria y procedencia
- El ticket y `plan_markdown` se leyeron con `pandorx task show 'implement-local-ipc-auth-bounds-a27' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/pandorx-harness/a27-implementation-plan' --db '/home/yan2005dris-afk/.pandorx/projects/a27-implementation-plan-a4ea1882/pandorx.db' --json`; estado SQLite: `progress`.
- `pandorx memory search 'local IPC authentication bounds captured database SQLite session event limit PDD S1 S5' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/pandorx-harness/a27-implementation-plan' --db '/home/yan2005dris-afk/.pandorx/projects/a27-implementation-plan-a4ea1882/pandorx.db' --source memory` devolvió `No matches found`.
- ADR 0032 revisado: `docs/decisions/0032-local-ipc-account-trust-boundary.md`; mantiene STDIO A25 y no promete aislamiento same-user. La auditoría opcional `docs/architecture/local-job-stdio-security-a27.md` no existe en el workspace de origen indicado.
- No se añadió broker, socket, named pipe, daemon, token ni auth de aplicación; no se cerraron issues, no se abrió PR y no se ejecutó reviewer automático.
- El worktree existente y sus cambios parciales se conservaron. No se lanzó otra delegación con `--resume-ticket` desde este rol implementer: el harness reserva ese control al orquestador, y la suite amplia registra el rechazo del rol al ejecutar `pandorx delegate`.