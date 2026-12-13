# Plan: Recuperación y clientes lentos de eventos de Jobs (A23)

Status: progress

## 1. Descripción y alcance
Recuperación y clientes lentos de eventos de Jobs (A23)

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR a develop, objetivo ≤400 líneas y límite absoluto de 600 líneas frente a develop; si el contrato requiere más, detenerse y proponer división antes de ampliar.

## 2. Dependencias previas
- Issue relacionada: [#49](https://github.com/yan2005dris-afk/pandorx-harness/issues/49).
- A20 (#46) y A21 (#47) integradas; contrato durable existente de A18/A19/A22.

## 3. Specs numeradas
- **S1**: Caracterizar entrega actual — Trazar productor durable, cursor, notificaciones wake, consumidor status --watch, escritura al cliente y comportamiento durante checkpoints. Separar hechos observados de huecos; la base durable y el cursor son autoridad, no el canal de wake.
- **S2**: Definir recuperación de consumidor lento — Acordar límite de memoria y comportamiento ante salida lenta, desconexión, error de escritura y reconexión. No descartar silenciosamente eventos durables; reanudar desde el último cursor confirmado y preservar orden sin duplicados.
- **S3**: Detectar límites de retención sin inventar una política — Contrastar el requisito de señalizar cursores fuera de retención con la política existente de retención indefinida. Emitir una señal explícita solo si la fuente puede demostrar una brecha; no agregar TTL, pruning ni un segundo journal. Si la aceptación requiere una política nueva de retención, detenerse y pedir ajuste de alcance.
- **S4**: Verificar lentitud, reconexión y checkpoints — Con repositorios y clientes controlados, comprobar uso acotado de memoria, que un cliente bloqueado no pierda eventos, reanudación por cursor tras desconectar, orden, ausencia de duplicados, cancelación y estados terminales. Usar SQLite y datos sintéticos temporales.
- **S5**: Registrar evidencia y límites — Actualizar el PDD con comandos/salidas, referencias de código, resultados, límite de retención, diff-check y tamaño frente a develop.

## 4. Contrato de entrada
Eventos de ciclo de vida ya persistidos y consultables por cursor; consumidor individual de `pandorx status --watch` y canal de wake como notificación efímera.

## 5. Contrato de salida
Entrega ordenada y reanudable de los eventos durables existentes, recursos acotados para consumidores lentos, cancelación/error observables y ninguna pérdida silenciosa; sin cambiar el contrato público salvo necesidad aprobada.

## 6. Seguridad y resiliencia
No leer bases de runtime ni registrar prompts, outputs, errores sensibles o secretos. No crear retención ni modificar eventos durables fuera del alcance aprobado.
- Destructive Testing Plan:
  Todas las pruebas de concurrencia y brechas usan SQLite temporal, eventos sintéticos, escritores/clientes controlados y contextos cancelables; no borrar ni alterar datos reales.

## 7. Archivos afectados
- `cmd/pandorx/status_watch.go`
- `cmd/pandorx/status_cmd.go`
- `cmd/pandorx/status_watch_test.go`
- `cmd/pandorx/status_cmd_test.go`
- Cambios en el adaptador SQLite solo si la caracterización demuestra que el contrato de cursor no permite detectar una brecha; no se alterará retención.
- `pdd/tasks/recover-slow-job-event-clients-a23.md`
- `pdd/progress/recover-slow-job-event-clients-a23.md`

## 8. Verificación prevista
- Confirmar con pruebas controladas que el writer lento no bloquea al worker productor, que el wake acotado puede coalescer notificaciones sin perder eventos durables y que el seguimiento consulta páginas por cursor después de cada wake o tick.
- Probar reconexión desde el último cursor emitido, orden ascendente, ausencia de duplicados, salida de writer, cancelación y checkpoints usando SQLite y eventos sintéticos en directorios temporales.
- Si no existe retención ni una fuente confiable del límite retenido, documentar que “cursor fuera de retención” no es un estado observable bajo la política vigente y no introducir expiración o borrado para fabricar ese caso.
- Ejecutar las pruebas Go dirigidas, `gofmt`, `git diff --check` y `pandorx pdd pr-size --base develop --head HEAD`; objetivo ≤400 líneas, máximo 600.

### Resultados observados
- `statusWatchWakeups` usa un canal de capacidad 1 y envía sin bloquear; las notificaciones solo despiertan al lector. `followJobCheckpoints` consulta hasta `jobEventPageSize` (1000) eventos con cursor exclusivo, emite sin una cola intermedia y avanza el cursor después de que `emit` retorna sin error (`cmd/pandorx/status_cmd.go:292-315`, `cmd/pandorx/status_watch.go:84,116-141`).
- El lector SQLite obtiene `cursor > afterCursor ORDER BY cursor LIMIT ?`, cierra filas, retorna el resultado materializado y cierra la DB read-only antes de que el watcher escriba al cliente (`internal/project/adapters/sqlite/delegate_job_events_sqlite.go:63-92`, `cmd/pandorx/job_events.go:47-54`, `cmd/pandorx/status_cmd.go:265-275`). Por tanto, un writer lento bloquea su proceso CLI síncrono, pero no mantiene una transacción/handle de lectura que impida al worker productor independiente confirmar en la DB.
- La reproducción mostró la única brecha observada: cancelar durante un `emit` exitoso no detenía el recorrido de los eventos restantes de la página. El watcher ahora revisa el contexto antes de cada evento. La prueba temporal confirma commit concurrente del productor, coalescencia del wake acotado, cancelación en el último cursor emitido y reanudación ordenada sin duplicados.
- El cursor antiguo sigue consultable tras reabrir SQLite en la prueba A20 existente; la retención del journal sigue indefinida. No se modificó el adaptador, esquema, retención ni formato público; no se introdujo broker, cola asíncrona, segundo journal ni `cursor_expired` artificial.

### Informe de checks
Cada fila tiene exactamente un estado. No hay enlaces persistentes para salidas locales.

| Spec IDs | Required | Comando exacto / CI job | Exit code / resultado | Salida observada | Enlace de salida | Estado |
|---|---:|---|---|---|---|---|
| S1,S2,S4 | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^(TestFollowJobCheckpoints|TestStatusWatch|TestWatchTaskStatus)' -count=1 -v` | 0 | Todos los tests de status/checkpoint, incluidos polling, cancelación, terminales y slow-client, PASS; `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.058s`. | No disponible; salida terminal local. | passed |
| S4 | No (reproducción TDD pre-fix) | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestFollowJobCheckpointsSlowClientDoesNotBlockProducerAndCanResume$' -count=1 -v` | 1 | Reproducción esperada de la brecha: tras cancelar durante el primer `emit`, observó `queued` y `running`, no solo el evento confirmado. El commit concurrente del productor sí terminó; se corrigió el recorrido de página. | No disponible; salida terminal local. | failed |
| S4 | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestFollowJobCheckpointsSlowClientDoesNotBlockProducerAndCanResume$' -count=1 -v` | 0 | Test nuevo PASS; writer SQLite confirmó `done` mientras la salida estaba bloqueada, y la reconexión desde el cursor emitido entregó `running`,`done` en orden, sin duplicados. | No disponible; salida terminal local. | passed |
| S1,S2,S4 | Sí | `env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run '^(TestFollowJobCheckpoints|TestStatusWatch|TestWatchTaskStatus)' -count=3` | 0 | `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 1.885s`. | No disponible; salida terminal local. | passed |
| S1,S4 | Sí | `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx -run '^TestJobEventsCommandPaginatesJSONWithoutJobContent$' -count=1 -v` | 0 | `TestJobEventsCommandPaginatesJSONWithoutJobContent` PASS; salida CLI posterior al cierre de la lectura. | No disponible; salida terminal local. | passed |
| S3,S4 | Sí | `env -u PANDORX_DELEGATED_ROLE go test -race ./internal/project/adapters/sqlite -run '^TestJobEventPaginationResumesAfterReopenAndFiltersByJob$' -count=1 -v` | 0 | `TestJobEventPaginationResumesAfterReopenAndFiltersByJob` PASS; evento/cursor antiguo retenido tras reabrir SQLite. | No disponible; salida terminal local. | passed |
| S5 | Sí | `gofmt -d cmd/pandorx/status_watch.go cmd/pandorx/status_watch_test.go` | 0 | Salida vacía; sin diferencias de formato. | No disponible; salida terminal local. | passed |
| S5 | Sí | `git diff --check develop` | 0 | Salida vacía; sin errores de whitespace en archivos rastreados. | No disponible; salida terminal local. | passed |
| S5 | Sí | `pandorx pdd read recover-slow-job-event-clients-a23 --workspace /home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness` | 0 | La lectura del checkout orquestador devolvió el plan aprobado; comprobación manual confirma que la copia conserva las secciones 1–9 y `Status: progress`. | No disponible; salida CLI local. | passed |
| S5 | Sí | `output=$(git diff --no-index --check /dev/null pdd/progress/recover-slow-job-event-clients-a23.md 2>&1); rc=$?; if [ "$rc" -eq 1 ] && [ -z "$output" ]; then printf 'no whitespace diagnostics\n'; exit 0; fi; printf '%s\n' "$output"; exit "$rc"` | 0 | `no whitespace diagnostics`; PDD añadido sin errores de whitespace. | No disponible; salida terminal local. | passed |
| S5 | Sí | `pandorx pdd pr-size --base develop --head HEAD` | 0 | `PR diff develop...HEAD (merge base 64315a48aa78f7e2ea522fc38699862c66c2e4c6): +0 -0, 0/600 counted lines`; el comando mide commits y no incluye cambios sin commit del worktree. | No disponible; salida CLI local. | inconclusive |
| S5 | Sí | `tracked=$(git diff --numstat develop --); untracked=$(git diff --no-index --numstat /dev/null pdd/progress/recover-slow-job-event-clients-a23.md); rc=$?; if [ "$rc" -ne 1 ]; then printf '%s\n' "$untracked"; exit "$rc"; fi; printf '%s\n%s\n' "$tracked" "$untracked" | awk 'NF {added += $1; removed += $2; files++} END {total = added + removed; printf "files=%d added=%d deleted=%d total=%d limit=600\n", files, added, removed, total; if (total > 600) exit 1}'` | 0 | `files=3 added=213 deleted=0 total=213 limit=600`; objetivo ≤400 y máximo 600 cumplidos. | No disponible; salida terminal local. | passed |
| S5 | No (PR no autorizado por el alcance) | CI | No iniciado | No se abrió PR ni se inició CI, conforme a la instrucción. | No disponible. | not_run |

## 9. Memoria del proyecto
- Revisión manual del orquestador: sin hallazgos bloqueantes en cursor durable, wake coalescing, cancelación entre eventos, reanudación ni alcance de retención. El diff se midió en la rama aislada tras checkpoint y queda dentro del límite de 600 líneas.
- La decisión aprobada `Journal durable de transiciones de Jobs` fija cursor global compartido y retención inicial indefinida; A23 debe conservar ambos.
- La búsqueda `pandorx memory search "A23 recovery slow subscribers bounded buffer cursor reconnect retention"` no encontró una decisión A23 previa. Los contratos base se verifican en los PRs integrados A20/A21 y A22.
- No se registra una decisión nueva antes de caracterizar si el comportamiento actual ya cumple los criterios.