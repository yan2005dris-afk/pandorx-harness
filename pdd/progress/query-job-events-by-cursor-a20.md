# Plan: Establecer el contrato de consulta individual por cursor (A20)

Status: progress

## 1. Descripción y alcance

Establecer y verificar el contrato de consulta individual por cursor (A20). La implementación se limita a pruebas y evidencia PDD: no se modifican código de producción, esquema, CLI ni retención.

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega aprobada: un PR de pruebas y evidencia PDD a develop, máximo 600 líneas frente a su base inmediata. No se abrió PR en este trabajo.

## 2. Dependencias previas

- A19 (#45): PR #114 integrado e issue #45 cerrada; dependencia desbloqueada.
- Base acordada: `develop` en `671f1f48341a0c2dc5eb8d116edf6005d91097dc`; `HEAD` y `develop` coincidían al iniciar.
- Plan aprobado en el board SQLite el 2026-12-12; estado observado: `progress`.
- Modo acordado: delegación Pandorx, rol `implementer`; revisión manual posterior. No hay autorización para reviewer automático.

## 3. Specs numeradas

- **S1**: Caracterizar el contrato de consulta actual: `ListJobEvents` filtra por Job, usa cursor exclusivo ascendente y límite acotado; el cursor pertenece al feed global compartido. Reutilizar `pandorx job events`.
- **S2**: Garantizar paginación y reconexión sin duplicados. Con SQLite temporal, leer páginas consecutivas, cerrar/reabrir la DB y reanudar desde el último cursor; comprobar orden, ausencia de duplicados y aislamiento por Job, conservando el JSON actual.
- **S3**: Evitar transacciones abiertas al escribir al cliente. Una prueba CLI con writer controlado demuestra que la consulta terminó de iterar y cerró sus filas antes de emitir la respuesta.
- **S4**: Alinear retención y cursor antiguo con la política acordada: retención indefinida. Probar que el evento/cursor antiguo sigue consultable tras reabrir SQLite. No añadir TTL, pruning ni `cursor_expired`.
- **S5**: Registrar pruebas, resultados, cursor global, semántica de reconexión y límites; medir `diff-check` y el máximo de 600 líneas.

## 4. Contrato de entrada

`ListJobEvents` y `pandorx job events <job_id> [--after N] [--limit N] [--json]` existen desde A19. La consulta reutiliza `delegation_group_events`, cuyo cursor es compartido con el feed de grupos y eventos PR. Solo se usan DBs y datos sintéticos temporales.

## 5. Contrato de salida

Pruebas reproducibles del filtrado, paginación ascendente exclusiva, reanudación tras reconexión sin duplicados, validez de cursores antiguos y cierre de lectura antes de escribir JSON. No se cambia el contrato JSON ni se exponen task, prompt, output, error u otros contenidos privados del Job.

## 6. Seguridad y resiliencia

- La prueba de paginación crea y reabre una DB bajo `t.TempDir`; todos los Jobs y eventos son sintéticos.
- La prueba CLI usa otra DB bajo `t.TempDir`, cambia solo esa DB de prueba a journal `DELETE` para que una lectura abierta bloquee el commit de un escritor concurrente, y crea una tabla probe temporal.
- No se consultó ni modificó una DB de runtime. No se añadieron TTL, pruning, cursor expirado ni un segundo journal.
- Límite: el probe valida que el escritor pueda confirmar un cambio durante la emisión de la respuesta en la configuración SQLite temporal elegida; no representa todos los modos de journal o sistemas de archivos.

## 7. Archivos afectados

- `internal/project/adapters/sqlite/delegate_job_events_test.go`
- `cmd/pandorx/job_events_test.go`
- `pdd/tasks/query-job-events-by-cursor-a20.md`
- `pdd/progress/query-job-events-by-cursor-a20.md`

## 8. Evidencia y verificación

### Resultados observados

- **S1**: La consulta SQL existente filtra `job_id`, usa `cursor > afterCursor`, ordena `ORDER BY cursor` y limita el resultado a un máximo de 10 000 (valor predeterminado 1 000). La prueba nueva intercala eventos de dos Jobs y exige un hueco de cursor en los resultados del Job consultado, confirmando que el cursor es global; el JSON se sigue verificando sin contenido privado.
- **S2/S4**: La prueba `TestJobEventPaginationResumesAfterReopenAndFiltersByJob` pagina los eventos de un Job, cierra/reabre SQLite, confirma que el evento antiguo sigue disponible desde el inicio y reanuda desde el último cursor. Exige orden ascendente, solo eventos del Job, y continuidad exacta sin duplicados ni saltos.
- **S3**: La prueba CLI `TestJobEventsCommandPaginatesJSONWithoutJobContent` escribe la respuesta a un writer controlado. En la primera escritura, el writer abre una conexión separada e intenta insertar/confirmar en la DB temporal con journal `DELETE`; el comando solo puede completar si la consulta ya liberó la lectura.
- No se modificó código de producción ni esquema. No se implementó expiración; la retención indefinida se preserva.

### Informe de checks

Cada fila tiene exactamente un estado: `passed`, `failed`, `not_run` o `inconclusive`. Cuando no existe artefacto de salida persistente, el resultado se conserva inline aquí y no se inventa un enlace.

| Spec IDs | Check | Required | Comando exacto / CI job | Exit code / resultado | Salida observada | Enlace de salida | Estado |
|---|---|---:|---|---|---|---|---|
| S1-S5 | Recuperar plan aprobado del board | Sí | `pandorx task show 'query-job-events-by-cursor-a20' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --json` | 0 | Devolvió la tarea, `plan_markdown` y `status=progress`; confirmó base, specs S1-S5 y política de retención indefinida. | Sin enlace persistente; salida CLI. | passed |
| S4 | Consultar decisión de retención del proyecto | Sí | `pandorx memory search 'journal durable de transiciones de Jobs retención indefinida cursor global sin borrado automático' --workspace '/home/yan2005dris-afk/Documentos/GitHub/pandorx-projects/pandorx-harness' --db '/home/yan2005dris-afk/.pandorx/projects/pandorx-harness/pandorx.db' --source memory --json` | 0 | 5 resultados; `journal-durable-de-transiciones-de-jobs` está `approved` y declara cursor global compartido y retención inicial indefinida. | Sin enlace persistente; salida CLI. | passed |
| S4 | Verificar la fuente histórica de retención | Sí | `sed -n '21p;62,67p' pdd/archive/job-transition-event-audit.md` | 0 | Las líneas citadas fijan retención indefinida sin borrado automático y prohíben tarea de limpieza en esa unidad. | `pdd/archive/job-transition-event-audit.md:21,62-67` | passed |
| S1,S3 | Inspeccionar implementación de consulta y emisión CLI | Sí | `sed -n '63,92p' internal/project/adapters/sqlite/delegate_job_events_sqlite.go && sed -n '18,40p' cmd/pandorx/job_events.go` | 0 | La salida confirma filtro `job_id`, cursor exclusivo `>`, orden `ORDER BY cursor`, límites 1 000/10 000, `defer rows.Close()` y que `writeJSON` ocurre después de `ListJobEvents`. | `internal/project/adapters/sqlite/delegate_job_events_sqlite.go:63-92`; `cmd/pandorx/job_events.go:18-40` | passed |
| S1-S2 | Baseline de tests antes de editar | No | Ninguno; no se ejecutó antes de los primeros cambios de tests. | No ejecutado | No hay evidencia de baseline pre-cambio; los tests existentes sí se ejecutaron en el check dirigido final. | No disponible. | not_run |
| S1-S4 | Tests dirigidos finales | Sí | `go test ./internal/project/adapters/sqlite ./cmd/pandorx -run '^(TestJobEventsAreOrderedAndExcludeJobContent|TestJobEventPaginationResumesAfterReopenAndFiltersByJob|TestJobEventsCommandPaginatesJSONWithoutJobContent)$' -count=1 -v` | 0 | Los tres tests `PASS`; paquetes `ok` (`0.054s` y `0.034s`). Incluye reconexión, filtro, retención antigua y escritura CLI controlada. | Sin enlace persistente; salida terminal. | passed |
| S1-S4 | Suite completa del adaptador SQLite | Sí | `go test ./internal/project/adapters/sqlite -count=1` | 0 | `ok github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite 4.390s` | Sin enlace persistente; salida terminal. | passed |
| S1-S5 | Suite completa de los dos paquetes afectados (exploratoria, no requerida) | No | `go test ./internal/project/adapters/sqlite ./cmd/pandorx -count=1` | 1 | El paquete SQLite pasó (`ok ... 4.134s`); fallaron tests ajenos a A20 de `cmd/pandorx` que ejecutan `delegate`, porque `PANDORX_DELEGATED_ROLE=implementer` activa `requireParentOrchestrator` (`delegated_guard.go:10-14`). No se eliminó ni se anuló esa guarda. | Sin enlace persistente; salida terminal. | failed |
| S5 | `diff-check` tracked y PDD untracked | Sí | `git diff --check develop && for file in pdd/tasks/query-job-events-by-cursor-a20.md pdd/progress/query-job-events-by-cursor-a20.md; do output=$(git diff --no-index --check /dev/null "$file" 2>&1); rc=$?; if [ "$rc" -eq 1 ] && [ -z "$output" ]; then continue; fi; if [ "$rc" -ne 0 ]; then printf '%s\n' "$output"; exit "$rc"; fi; done; printf 'no whitespace diagnostics\n'` | 0 | `no whitespace diagnostics` | Sin enlace persistente; salida terminal. | passed |
| S5 | Tamaño total frente a `develop` (≤600 líneas) | Sí | `awk '{a+=$1; d+=$2; n++} END {total=a+d; printf "files=%d added=%d deleted=%d total=%d limit=600\n", n, a, d, total; if (total > 600) exit 1}' < <(git diff --numstat develop --; git diff --no-index --numstat /dev/null pdd/tasks/query-job-events-by-cursor-a20.md || test $? -eq 1; git diff --no-index --numstat /dev/null pdd/progress/query-job-events-by-cursor-a20.md || test $? -eq 1)` | 0 | `files=4 added=248 deleted=6 total=254 limit=600` | Sin enlace persistente; salida terminal. | passed |
| S5 | Alcance del worktree | Sí | `git status --short --branch` | 0 | `## feat/query-job-events-by-cursor-a20`; modificados solo los dos tests listados y añadidos los dos documentos PDD listados. | Sin enlace persistente; salida terminal. | passed |
| S5 | CI | No; no solicitado ni iniciado | Ninguno; no se inició CI. | No ejecutado | No hay job ni logs. | No disponible. | not_run |
| S5 | Reviewer automático | No; prohibido por instrucción | Ninguno; no se inició reviewer automático. | No ejecutado | No se ejecutó revisión automática; el resultado queda para revisión manual. | No disponible. | not_run |

## 9. Revisión y memoria

- Memoria consultada: `journal-durable-de-transiciones-de-jobs`, estado `approved`; la retención también se verificó en `pdd/archive/job-transition-event-audit.md:21,62-67`. No se registró una decisión nueva.
- Las consultas de board/memoria y la verificación del archivo histórico se completaron después de los primeros cambios de tests; se reconciliaron con el alcance aprobado antes de las validaciones finales y no revelaron contradicciones.
- Revisión manual del orquestador completada el 2026-12-12 contra el diff de `develop`: sin hallazgos bloqueantes. Se revisaron paginación/cursor global, continuidad tras reconexión y el probe CLI con writer controlado; el alcance permanece en tests y PDD, con datos temporales.
- El job Pandorx permanece en `awaiting_review_approval`; no se inició el reviewer automático. El PR #115 está abierto y CI sigue pendiente/en curso.
- La issue #46 permanece abierta para cierre humano después de integrar. No se cerró issue ni se hizo merge.