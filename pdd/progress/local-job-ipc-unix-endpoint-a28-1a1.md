# Plan: A28.1a.1 — Socket Unix seguro e credenciales del peer

Status: progress

## 1. Descripción y alcance
A28.1a.1 — Socket Unix seguro e credenciales del peer

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Stacked PRs. PR1a.1 apunta a develop (objetivo ≤300 líneas; máximo 600). PR1a.2 integra este listener con el broker A25 y depende del merge.

## 2. Dependencias previas
- A24 (#50), A25 (#51) y A27 (#53) mergeadas.
- Base inmediata: origin/develop actualizada.

## 3. Specs numeradas
- **S1**: Listener Unix seguro — Implementar creación, verificación y cierre de un Unix domain socket con directorio/permisos restrictivos, validación de propietario, tratamiento seguro de endpoint obsoleto, rechazo de symlink/archivo arbitrario y protección de rutas ocupadas.
- **S2**: Credenciales Linux/macOS — Obtener y verificar UID del peer con SO_PEERCRED en Linux y LOCAL_PEERCRED/Xucred en Darwin. Cualquier error de identidad falla cerrado. La garantía es la cuenta del sistema operativo; no afirmar aislamiento entre procesos de esa cuenta.
- **S3**: Pruebas nativas de endpoint — Pruebas Linux/macOS de permisos y propietario, peer autorizado/no autorizado, socket ocupado/obsoleto, symlinks y limpieza segura usando únicamente recursos temporales.

## 4. Contrato de entrada
A24/A25 mantienen protocolo y semántica. El componente entrega un listener Unix autenticable por UID para el broker A28.1a.2; todavía no registra comando ni despacha métodos de Job.

## 5. Contrato de salida
Paquete/helper probado para escuchar en Unix socket de forma segura en Linux/macOS y obtener UID peer. No cambia CLI, dispatcher, DB, contrato A25 ni comportamiento STDIO.

## 6. Seguridad y resiliencia
Rechazar accesos o rutas que no se puedan validar. Nunca borrar archivos arbitrarios. Limitar permisos del directorio y socket y documentar el límite de procesos de la misma cuenta.
- Destructive Testing Plan:
  Usar sockets y directorios efímeros bajo t.TempDir con procesos/peers de prueba; no tocar sockets, directorios ni DB del usuario.

## 7. Archivos afectados
- `cmd/pandorx/job_unix_endpoint.go`
- `cmd/pandorx/job_unix_peer_linux.go`
- `cmd/pandorx/job_unix_peer_darwin.go`
- `cmd/pandorx/job_unix_endpoint_test.go`
- `pdd/progress/local-job-ipc-unix-endpoint-a28-1a1.md`

## 8. Verificación y evidencia
Cada fila registra specs, obligatoriedad, un único estado, comando exacto, resultado observado y enlace de salida cuando existe.
| Specs | Requerido | Estado | Comando o CI job exacto | Resultado / salida observada | Enlace |
|---|---|---|---|---|---|
| S1–S3 | sí | passed | `pandorx pdd move local-job-ipc-unix-endpoint-a28-1a1 progress && pandorx pdd read local-job-ipc-unix-endpoint-a28-1a1` | exit 0; se movió a `pdd/progress/` y `pandorx pdd read` informó `Status: progress` antes de editar producción. | no disponible; salida local |
| S1–S3 | sí | passed | `git rev-parse HEAD origin/develop && git merge-base HEAD origin/develop` | exit 0; los tres hashes fueron `ef2080e6ee5358469ae071932b5c5bf78926b737`; base coincidente. | no disponible; salida local |
| S1–S3 | no | failed | `go test ./cmd/pandorx -run '^Test(JobUnixEndpoint\|ListenJobUnixEndpoint)' -count=1 -timeout 3m` (probe TDD antes de implementar) | exit 1; falló la compilación por helpers aún inexistentes y `FileMode.IsSocket`; no llegó a ejecutar pruebas de comportamiento. Se corrigió el assertion. | no disponible; salida local |
| S1–S3 | no | failed | `gofmt -w cmd/pandorx/job_unix_endpoint.go cmd/pandorx/job_unix_peer_linux.go cmd/pandorx/job_unix_peer_darwin.go cmd/pandorx/job_unix_endpoint_test.go && go test ./cmd/pandorx -run '^Test(JobUnixEndpoint\|ListenJobUnixEndpoint)' -count=1 -timeout 3m` (primer run de implementación) | exit 1; las pruebas revelaron una ruta temporal demasiado larga para `sockaddr_un` y el directorio temporal del harness no tenía el modo exigido; el test se hizo robusto usando un directorio temporal corto. | no disponible; salida local |
| S1–S3 | no | failed | `TMPDIR=/tmp go test ./cmd/pandorx -run '^Test(JobUnixEndpoint\|ListenJobUnixEndpoint)' -count=1 -timeout 3m` | exit 1; el harness conservó su raíz temporal larga, por lo que persistieron los mismos fallos; el test usa ahora un fallback corto con limpieza explícita. | no disponible; salida local |
| S1–S3 | sí | passed | `go test ./cmd/pandorx -run JobUnixEndpoint -count=1 -timeout 3m` | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.008s` en Linux/amd64. Cubre permisos/UID, peer autorizado, UID distinto y nil, socket ocupado/obsoleto, symlink, archivo arbitrario y cierre seguro. | no disponible; salida local |
| S1–S3 | no | passed | `go test -race ./cmd/pandorx -run JobUnixEndpoint -count=1 -timeout 3m` | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 1.029s`. | no disponible; salida local |
| S2 | sí | passed | `GOOS=darwin GOARCH=amd64 go test -c -o /dev/null ./cmd/pandorx` | exit 0; compilación de pruebas Darwin/amd64 completada sin salida; esto no equivale a ejecución nativa macOS. | no disponible; salida local |
| S1–S3 | no | passed | `go vet ./cmd/pandorx` | exit 0; salida vacía. | no disponible; salida local |
| S1–S3 | sí | passed | `gofmt -w cmd/pandorx/job_unix_endpoint.go cmd/pandorx/job_unix_peer_linux.go cmd/pandorx/job_unix_peer_darwin.go cmd/pandorx/job_unix_endpoint_test.go && test -z "$(gofmt -l cmd/pandorx/job_unix_endpoint.go cmd/pandorx/job_unix_peer_linux.go cmd/pandorx/job_unix_peer_darwin.go cmd/pandorx/job_unix_endpoint_test.go)"` | exit 0; salida vacía, archivos Go formateados. | no disponible; salida local |
| S1–S3 | sí | passed | `git diff --check HEAD` | exit 0; salida vacía. | no disponible; salida local |
| S1–S3 | sí | passed | `git diff --numstat origin/develop \| awk '{added += $1; deleted += $2} END {total = added + deleted; print total, added, deleted; if (total > 600) exit 1}'` | exit 0; `562 562 0`; total 562/600 líneas (el objetivo ≤300 se excede, el máximo de 600 se cumple). | no disponible; salida local |
| S2–S3 | sí | not_run | Ejecución nativa macOS de `go test ./cmd/pandorx -run JobUnixEndpoint -count=1 -timeout 3m` | No hay runner macOS disponible en este worktree Linux; el cross-compile Darwin pasó, pero no sustituye la prueba nativa. | no disponible |
| S1–S3 | no | failed | `go test ./cmd/pandorx -run '^Test(JobUnixEndpoint\|ListenJobUnixEndpoint)' -count=1 -timeout 3m` (reproducción antes de la corrección) | exit 1; cuatro tests fallaron porque el padre temporal del socket tenía modo 0755, incluido stale socket (`unix socket parent must have mode 0700, got 0755`). | no disponible; salida local |
| S1–S3 | sí | passed | `go test ./cmd/pandorx -run JobUnixEndpoint -count=1 -timeout 3m` | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.007s`; incluye reemplazo de socket obsoleto. | no disponible; salida local |
| S1–S3 | sí | passed | `go test -race ./cmd/pandorx -run JobUnixEndpoint -count=1 -timeout 3m` | exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 1.030s`. | no disponible; salida local |
| S1–S3 | sí | passed | `go vet ./cmd/pandorx` | exit 0; salida vacía. | no disponible; salida local |
| S1–S3 | sí | passed | `gofmt -w cmd/pandorx/job_unix_endpoint_test.go && test -z "$(gofmt -l cmd/pandorx/job_unix_endpoint_test.go)"` | exit 0; salida vacía, test formateado. | no disponible; salida local |
| S1–S3 | sí | passed | `git diff --check HEAD` | exit 0; salida vacía sobre el diff final. | no disponible; salida local |
| S1–S3 | sí | passed | `git diff --numstat origin/develop \| awk '{added += $1; deleted += $2} END {total = added + deleted; print total, added, deleted; if (total > 600) exit 1}'` | exit 0; `572 572 0`; total 572/600 líneas (el objetivo ≤300 se excede, el máximo de 600 se cumple). | no disponible; salida local |
| S2–S3 | sí | not_run | `go test ./cmd/pandorx -run JobUnixEndpoint -count=1 -timeout 3m` en runner macOS nativo | No hay runner macOS disponible; no se afirma ejecución nativa. La ejecución Linux pasó y no sustituye macOS. | no disponible |

## 9. Memoria y alcance
`pandorx memory search "A28.1a.1 Unix endpoint listener UID validation socket"` se intentó antes de implementar; exit 1 porque la base del proyecto no está inicializada en este worktree. Se usaron el contexto proporcionado y el PDD A27 disponible. Decisión humana (2026-12-14): el usuario autorizó aceptar que no hay ejecución nativa macOS disponible. La fila S2–S3 permanece `not_run`; esto acepta la limitación de evidencia para este entorno, no afirma que LOCAL_PEERCRED/Xucred se haya ejecutado en macOS. La evidencia disponible es la suite Linux y el cross-compile Darwin registrado arriba. No se integró broker, CLI, dispatcher, cursor ni Windows; no se abrió PR. Pandorx reviewer automático (Antigravity gemini-4-neon-low), linaje `286a19bcb43c17bd`: rerun final aprobado, cinco lentes sin hallazgos nuevos. El linaje conserva la observación histórica sobre macOS, aceptada por decisión humana; la prueba nativa continúa `not_run`.
