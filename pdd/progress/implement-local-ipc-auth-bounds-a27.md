# Plan: Endurecer identidad y límites del STDIO local (A27 / #53)
Status: progress

## 1. Descripción y alcance
Implementar A27 sobre el STDIO de A25 según ADR 0032: pipes heredados y confianza en la cuenta del sistema; fijar workspace y DB por sesión, y cubrir los límites de recursos y la suscripción/Job. No añadir broker/socket/named pipe/daemon/token/auth de aplicación ni prometer aislamiento same-user (eso corresponde a A28). Mantener este cambio bajo 400 líneas y no abrir PR.
Dependencias: A24 (#50), A25 (#51), ADR 0032 aceptado en PR #129.

## 2. Dependencias previas
A24 (#50) protocolo versionado; A25 (#51) STDIO integrado; ADR 0032.

## 3. Specs numeradas
- **S1**: Fijar contexto del proyecto por sesión — Resolver el workspace y la ruta efectiva de DB una sola vez al arrancar `pandorx job stdio`; pasar ambos al servicio y reutilizarlos en polling, subscribe, checkpoint, answer y runner. Honrar `PANDORX_DB` como override inicial existente, sin permitir que el destino cambie durante la sesión.
- **S2**: Hacer explícito el límite de autorización — Mantener STDIO como canal por pipes heredados entregados por el host confiable; aplicar una sola suscripción por proceso y exigir el mismo Job en checkpoint/answer/close. `jobs/answer` conserva la validación de estado/entrada humana. El límite de cuenta A está aprobado; no añadir token ni afirmar aislamiento same-user.
- **S3**: Conservar y verificar límites de recursos — Codificar los topes actuales de 1 MiB por frame, una trama en cola, despacho secuencial, una suscripción y batches durables limitados a 1000 eventos por poll de 100 ms. La escritura es síncrona y no acumula una cola de salida sin límite; registrar que no se introduce un tope global de procesos porque STDIO no tiene listener.
- **S4**: Cubrir aislamiento y abuso en pruebas — Usar únicamente SQLite/Jobs sintéticos en `t.TempDir`; probar DB fijada aun si cambia `PANDORX_DB`, acceso a Job distinto, segunda suscripción, answer inválido/estado no respondable, límite de frame y desconexión/cancelación sin mutación no autorizada.
- **S5**: Validar el STDIO en sistemas soportados — Añadir una suite CI enfocada en `cmd/pandorx` para Ubuntu, macOS y Windows si las pruebas de proceso existentes son portables; registrar resultados nativos. Mantener el límite de 400 líneas y dejar autenticación/ACL del broker para A28.

## 4. Contrato de entrada
Issue #53; ADR 0032 (same-account trust); A24 `docs/architecture/job-subscription-protocol-v1.md`; A25 `docs/architecture/job-subscription-stdio-v1.md` y `cmd/pandorx/job_stdio.go`. `PANDORX_DB` es un override inicial, no una identidad.

## 5. Contrato de salida
Cambios en `cmd/pandorx/job_stdio.go`, `job_events.go`, `worker_cmd.go`, `job_stdio_test.go`, `.github/workflows/ci.yml` y docs A25. Sin cerrar #53/#54.

## 6. Seguridad y resiliencia
No alterar validación de answer ni datos expuestos; fallar al resolver el contexto y reutilizar DB fijada. Pruebas destructivas solo con SQLite/Jobs sintéticos en `t.TempDir`; nunca usar `~/.pandorx` ni Jobs reales.

## 7. Archivos afectados
`cmd/pandorx/{job_stdio.go,job_events.go,worker_cmd.go,job_stdio_test.go}`, `.github/workflows/ci.yml`, `docs/architecture/job-subscription-stdio-v1.md`, `pdd/progress/implement-local-ipc-auth-bounds-a27.md`.

## 8. Verificación y evidencia
Cada fila indica specs, obligatoriedad, único estado, comando/job exacto, resultado/salida y enlace (no disponible para salidas locales).
| Specs | Requerido | Estado | Comando o job exacto | Resultado / salida observada | Enlace |
|---|---|---|---|---|---|
| S1 | sí | passed | `go test ./cmd/pandorx -run '^TestEffectiveWorkerDBPathRejectsInvalidWorkspace$' -count=1 -timeout 3m` (antes del fix) | exit 1; reprodujo `effectiveWorkerDBPath accepted an invalid workspace`, como se esperaba antes de corregir. | no disponible |
| S1 | sí | passed | `go test ./cmd/pandorx -run '^TestEffectiveWorkerDBPathRejectsInvalidWorkspace$' -count=1 -timeout 3m` (después del fix) | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.006s`. | no disponible |
| S1–S5 | sí | passed | `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 1.688s`. | no disponible |
| S1–S5 | sí | passed | `go vet ./...` | exit 0; salida vacía. | no disponible |
| S1–S5 | sí | passed | `gofmt -w cmd/pandorx/worker_cmd.go cmd/pandorx/job_stdio_test.go && test -z "$(gofmt -l ./cmd ./internal)"` | exit 0; salida vacía, sin archivos pendientes. | no disponible |
| S1–S5 | sí | passed | `git diff --check` | exit 0; salida vacía tras actualizar el PDD. | no disponible |
| S1–S5 | sí | passed | `git diff --numstat origin/develop | awk '{added += $1; deleted += $2} END {total = added + deleted; printf "effective=%d/400 lines (added=%d deleted=%d)\n", total, added, deleted; if (total > 400) exit 1}'` | exit 0; `effective=389/400 lines (added=374 deleted=15)`. | no disponible |
| S1–S5 | no | failed | `go test ./cmd/pandorx -count=1 -timeout 10m` (ejecución histórica ampliada) | exit 1; la restricción del rol implementer rechazó pruebas que ejecutan `pandorx delegate`; no se omitió ni eliminó ninguna prueba. | no disponible |
| S5 | sí | not_run | `job stdio (ubuntu-latest)`; `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | CI no lanzado para no abrir PR; el test local pasó, no sustituye runner/logs CI. | no disponible |
| S5 | sí | not_run | `job stdio (macos-latest)`; `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | CI no lanzado; falta salida nativa macOS. | no disponible |
| S5 | sí | not_run | `job stdio (windows-latest)`; `go test ./cmd/pandorx -run '^(TestJobStdio|TestJobAnswer|TestEffectiveWorkerDBPathRejectsInvalidWorkspace)' -count=1 -timeout 3m` | CI no lanzado; falta salida nativa Windows. | no disponible |

## 9. Memoria y procedencia
Plan leído con `pandorx task show 'implement-local-ipc-auth-bounds-a27' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/pandorx-harness/a27-implementation-plan' --db '/home/yan2005dris-afk/.pandorx/projects/a27-implementation-plan-a4ea1882/pandorx.db' --json` (SQLite: `progress`).
`pandorx memory search 'worker effective database path invalid workspace resolution CI filter tests S1 S5 PDD evidence' --workspace '/home/yan2005dris-afk/.pandorx/worktrees/pandorx-harness/a27-implementation-plan' --db '/home/yan2005dris-afk/.pandorx/projects/a27-implementation-plan-a4ea1882/pandorx.db' --source memory`: `No matches found`.
Se conservó el trabajo existente; no se abrió PR, no se cerraron issues y no se ejecutó reviewer automático. No se lanzaron jobs CI; falta su evidencia S5 nativa.