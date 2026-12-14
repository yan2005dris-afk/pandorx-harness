# Plan: A28.1a.2 — Broker opt-in A25 sobre socket Unix

Status: progress

## 1. Descripción y alcance
A28.1a.2 — Broker opt-in A25 sobre socket Unix

Tamaño estimado: L/XL (alcance A28.1a.2 completo).
Estrategia: Stacked PRs; medir cada PR contra su base inmediata, con un objetivo de ≤400 líneas. El cliente persistente A28.1b depende de PR2.

| PR | Base y dependencia | Objetivo verificable | Estimación |
|---|---|---|---|
| PR1 | `develop` (incluye PR #131 y #132); primer commit de la pila | Añadir el comando opt-in y el broker Unix que despacha A25, con pruebas núcleo de conexión/dispatch/cursor y ejecución local satisfactoria. | ≤400 líneas |
| PR2 | Base: rama de PR1; depende de PR1 y se rebaseará sobre `develop` tras integrarse PR1 | Completar hardening y pruebas adversariales/restantes, ampliar filtros CI Linux/macOS, documentación de arquitectura y evidencia PDD, sin duplicar cambios de PR1. | ≤300 líneas |

## 2. Dependencias previas
- A28.1a.1 / PR #131 mergeado a `develop`; el listener autenticado por UID está en `cmd/pandorx/job_unix_endpoint.go`.
- A24 (#50), A25 (#51) y A27 (#53) cerradas.
- PR #132 mergeado; corrigió la URI SQLite read-only de Windows, que no forma parte de este alcance.

## 3. Specs numeradas
- **S1**: Broker explícito con despacho A25 — Añadir comando/servicio opt-in que atienda conexiones mediante el listener A28.1a.1 y reutilice el dispatcher A25. No iniciar daemon automático ni modificar STDIO, métodos, IDs, eventos, cursores o efectos de jobs/answer. Mantener workspace/DB fijo.
- **S2**: Límites y aislamiento — Limitar conexiones, frames y buffers con valores finitos. Un cliente lento no bloquea el accept loop ni otros clientes ni causa crecimiento sin límite; se cierra esa conexión. EOF/cierre no muta ni cancela Jobs. Mantener el cursor exclusivo A25 para que el cliente futuro pueda reanudar sin adelantar eventos.
- **S3**: Pruebas nativas de integración Linux/macOS — Probar el protocolo A25 a través del broker: conexión autorizada, orden/cursor del feed, EOF no mutante, frame sobredimensionado, límite de conexiones, cliente lento aislado y compatibilidad STDIO. La CI ya tiene runners Linux y macOS, pero su filtro actual solo ejecuta los tests STDIO; ampliar el comando `job-stdio` para incluir `TestJobUnixBroker`, `TestJobUnixEndpoint` y `TestListenJobUnixEndpoint` en ambos runners. No afirmar verificación nativa de macOS si su job no ejecuta esos tests.

## 4. Contrato de entrada
Interfaz segura del listener A28.1a.1 (`job_unix_endpoint.go`) y dispatcher/framing A25. No cambiar contratos versionados ni el schema SQLite.

## 5. Contrato de salida
Broker Unix local opt-in que atiende A25 con límites de recursos y permite múltiples conexiones aisladas. Se convierte en la base de A28.1b (cliente/cursor durable); named pipes Windows queda para A28.2.

## 6. Seguridad y resiliencia
No abrir endpoint si falla identidad/permisos; aplicar límites finitos; cierre y EOF no cambian estado del Job; identidad limitada a cuenta OS.
- Destructive Testing Plan:
  Usar DB/Jobs sintéticos, socket temporal y procesos de prueba bajo t.TempDir. No conectar ni modificar recursos reales.

## 7. Archivos afectados
- `cmd/pandorx/job_cmd.go`
- `cmd/pandorx/job_stdio.go`
- `cmd/pandorx/job_unix_broker.go`
- `cmd/pandorx/job_unix_broker_test.go`
- `cmd/pandorx/job_unix_unsupported.go`
- `.github/workflows/ci.yml` (ampliar el filtro de pruebas en los jobs nativos Linux/macOS; no añadir runner nuevo)
- `docs/architecture/job-subscription-local-ipc-v1.md`
- `pdd/progress/local-job-ipc-unix-broker-a28-1a2.md`

## 8. Verificación y evidencia

Las pruebas usaron únicamente DB/Jobs sintéticos y directorios temporales. `—` indica que la salida local no tiene URL persistente.

| Specs | Req. | Comando / job | Código / resultado y salida observada | Enlace | Estado |
|---|---|---|---|---|---|
| S1–S3 | Sí | `pandorx task show 'local-job-ipc-unix-broker-a28-1a2' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` | Exit 0; SQLite reportó `status=progress` y `plan_markdown` con las specs S1–S3. | — | passed |
| S1–S2 | No (contexto) | `pandorx memory search 'A28.1a.1 Unix endpoint UID permissions; A25 STDIO dispatcher framing and cursor semantics' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory` | Exit 0; 5 coincidencias; las decisiones principales confirman opt-in, dispatcher A25 y límite de cuenta OS. | — | passed |
| S1–S3 | Sí (intento previo) | Job Pandorx `job-1797265526133812810` (`pandorx status job-1797265526133812810 --json --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness'`) | Query exit 0; el job terminó `failed`, `result_code=diff_budget_exceeded`; salida: 528 líneas sobre el máximo 400 sin stack declarado. | — | failed |
| S1–S3 | Sí (intento previo) | `pandorx pdd pr-size --base origin/develop --head HEAD` (salida del job previo) | Reportó `+66 -0, 66/600`; sólo midió refs comprometidas y omitió cambios del worktree, por lo que no evidenciaba el tamaño real del borrador. | — | inconclusive |
| S1–S3 | Sí | `pandorx pdd pr-size --base origin/develop --head 6bb383d` | Exit 0; merge base `a8494cad01aafb407633d8ca160d8387e09e9e6e`; `+392 -1, 393/600` líneas contadas (≤400). | — | passed |
| S1–S3 | Sí | PR1 branch `feat/local-job-ipc-unix-broker-a28-1a2`: `go test ./cmd/pandorx -run '^(TestJobStdio\|TestJobAnswer\|TestEffectiveWorkerDBPathRejectsInvalidWorkspace\|TestJobUnixBroker\|TestJobUnixEndpoint\|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | Exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.927s` sobre el SHA PR1 `6bb383d4…`. | — | passed |
| S1–S3 | Sí | `pandorx pdd pr-size --base 6bb383d4a0cdac87051c23ac97ebb55f69456ea1 --head feat/local-job-ipc-unix-broker-a28-1a2-pr2` | Exit 0; base inmediata PR1 `6bb383d4…`; `+185 -6, 191/600` líneas contadas (≤300 estimadas y ≤400 requeridas). | — | passed |
| S1–S3 | Sí (intento corregido) | `go test ./cmd/pandorx -run '^(TestJobStdio\|TestJobAnswer\|TestEffectiveWorkerDBPathRejectsInvalidWorkspace\|TestJobUnixBroker\|TestJobUnixEndpoint\|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | Exit 1; `connection reset by peer` al leer la respuesta de fast: el helper de readiness consumía un slot antes de la prueba. Se cambió a esperar el socket seguro por `Lstat`. | — | failed |
| S1–S3 | Sí (intento corregido) | `go test ./cmd/pandorx -run '^(TestJobStdio\|TestJobAnswer\|TestEffectiveWorkerDBPathRejectsInvalidWorkspace\|TestJobUnixBroker\|TestJobUnixEndpoint\|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | Exit 1; `slow client read error = <nil>, want EOF`: la aserción leyó el newline terminal antes de EOF; se cambió a decodificar el stream. | — | failed |
| S1–S3 | Sí (intento corregido) | `go test ./cmd/pandorx -run '^TestJobUnixBrokerBoundsConnectionsAndIsolatesSlowClient$' -count=1 -timeout 3m` | Exit 1; apareció un segundo `-32700 parse_error` antes del cierre; el test ahora valida 1–2 errores de parseo y exige EOF dentro del deadline. | — | failed |
| S1–S3 | Sí | `go test ./cmd/pandorx -run '^(TestJobStdio\|TestJobAnswer\|TestEffectiveWorkerDBPathRejectsInvalidWorkspace\|TestJobUnixBroker\|TestJobUnixEndpoint\|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | Exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.016s`; pasó el filtro usado por `job-stdio` en Linux. | — | passed |
| S1–S3 | No (auxiliar) | `go test -race ./cmd/pandorx -run '^TestJobUnixBroker' -count=1 -timeout 3m` | Exit 0; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.812s`. | — | passed |
| S1–S3 | Sí | `go vet ./...` | Exit 0; sin salida. | — | passed |
| S1–S3 | No (auxiliar) | `GOOS=windows GOARCH=amd64 CGO_ENABLED=0 go build -o /tmp/pandorx-a28-windows.exe ./cmd/pandorx` | Exit 0; compilación cruzada Windows completada sin salida; no fue ejecución Windows nativa. | — | passed |
| S3 | No (auxiliar) | `GOOS=darwin GOARCH=arm64 CGO_ENABLED=0 go test -c -o /tmp/pandorx-a28-darwin.test ./cmd/pandorx` | Exit 0; compilación cruzada del test binary Darwin sin salida; los tests no se ejecutaron en macOS. | — | passed |
| S1–S3 | Sí | `files=$(gofmt -l cmd/pandorx/job_cmd.go cmd/pandorx/job_unix_broker.go cmd/pandorx/job_unix_broker_test.go cmd/pandorx/job_unix_broker_hardening_test.go cmd/pandorx/job_unix_unsupported.go); if [ -n "$files" ]; then printf '%s\n' "$files"; exit 1; fi; printf 'gofmt check clean\n'` | Exit 0; `gofmt check clean`. | — | passed |
| S1–S3 | Sí | `git diff --cached --check` | Exit 0; sin salida; pasó con el documento de evidencia PDD staged para el commit final de PR2. | — | passed |
| S1–S3 | Sí | `git diff --check` | Exit 0; sin salida; PDD y cambios tracked sin errores de whitespace. | — | passed |
| S1–S3 | Sí | `git merge-base --is-ancestor origin/develop 6bb383d && git merge-base --is-ancestor 6bb383d HEAD` | Exit 0; `origin/develop` es ancestro de PR1 y el SHA de PR1 es ancestro de HEAD de la rama PR2. | — | passed |
| S3 | Sí | CI `job-stdio (ubuntu-latest)` — `go test ./cmd/pandorx -run '^(TestJobStdio\|TestJobAnswer\|TestEffectiveWorkerDBPathRejectsInvalidWorkspace\|TestJobUnixBroker\|TestJobUnixEndpoint\|TestListenJobUnixEndpoint)' -count=1 -timeout 3m` | En el PR #133 el workflow CI figura `in_progress` al 2026-12-14; el resultado del job aún no está disponible. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S3 | Sí | CI `job-stdio (macos-latest)` — el mismo comando focalizado | En el PR #133 el workflow CI figura `in_progress`; resultado nativo macOS pendiente. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S3 | Sí | CI `job-stdio (windows-latest)` — el mismo comando focalizado | En el PR #133 el workflow CI figura `in_progress`; la compilación cruzada Windows pasó, pero no sustituye al job CI. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S3 | Sí | CI `test (ubuntu-latest)` — `go test ./... -count=1 -timeout 10m` con los skips configurados en `.github/workflows/ci.yml` | En el PR #133 el workflow CI figura `in_progress`; resultado pendiente. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S3 | Sí | CI `lint and vet (ubuntu-latest)` — `gofmt -l ./cmd ./internal` y `go vet ./...` | En el PR #133 el workflow CI figura `in_progress`; los equivalentes locales de formato y vet pasaron. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S1–S3 | Sí | CI `build (ubuntu-latest)` — `go build -o bin/pandorx ./cmd/pandorx` | En el PR #133 el workflow CI figura `in_progress`; resultado pendiente. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S1–S3 | Sí | CI `build (macos-latest)` — `go build -o bin/pandorx ./cmd/pandorx` | En el PR #133 el workflow CI figura `in_progress`; la compilación cruzada Darwin no sustituye al job nativo. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |
| S1–S3 | Sí | CI `build (windows-latest)` — `go build -o bin/pandorx.exe ./cmd/pandorx` | En el PR #133 el workflow CI figura `in_progress`; la compilación cruzada Windows no sustituye al job CI. | [PR #133](https://github.com/yan2005dris-afk/pandorx-harness/pull/133) | pending |

## 9. Revisión y checkpoint

Checkpoint humano pendiente. No se ejecutó reviewer automático ni se cerró #54. PR #133 está abierto contra `develop`; PR #134 está abierto contra la rama de #133 y depende de su integración. Los checks de #133 y la medición de tamaño de #134 seguían en ejecución al 2026-12-14; la consulta no mostró ejecución CI de pruebas para #134. Tras integrar #133, rebasear la rama de #134 sobre `develop` y actualizar su base de PR. El `plan_markdown` SQLite conserva el texto inicial de PR único; la entrega apilada se aprobó explícitamente y queda reflejada aquí, sin cambiar specs ni alcance.
