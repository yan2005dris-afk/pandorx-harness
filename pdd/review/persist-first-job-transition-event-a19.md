# Plan: Verificar evento durable junto a una transición de job (A19)

Status: review

## 1. Descripción y alcance
Verificar evento durable junto a una transición de job (A19)

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR de pruebas y evidencia PDD a develop, máximo 600 líneas frente a su base inmediata; no añadir producción ni esquema salvo que se demuestre una brecha y se apruebe el alcance actualizado.

## 2. Dependencias previas
- A18 (#44): PR #113 integrado y issue cerrada por el usuario antes de iniciar A19.

## 3. Specs numeradas
- **S1**: Confirmar mecanismo actual y seleccionar una transición — Revalidar en develop la escritura durable existente y elegir una transición ya soportada, preferentemente Complete running→done, que permita verificar estado, evento y payload no sensible sin crear un segundo journal.
- **S2**: Probar rollback ante caída antes del commit — Con SQLite temporal, demostrar que una terminación abrupta antes del commit no deja confirmado solo el estado o solo el evento. Investigar primero un mecanismo determinista de subprocess/failpoint sin seam de producción; si no es viable dentro de los archivos aprobados, detenerse y solicitar ajuste, sin rebajar el criterio a una prueba ordinaria de error.
- **S3**: Probar recuperación tras caída después del commit — Ejecutar la transición por el repositorio público en un proceso auxiliar, terminar el proceso después del commit antes de que el caller procese otra actividad y reabrir la DB temporal; comprobar estado terminal, un único evento correspondiente, cursor y metadatos, sin contenido privado.
- **S4**: Registrar evidencia y límites — Documentar comandos, resultados, semántica exacta de las simulaciones de caída y límites; pasar pruebas dirigidas, diff-check y límite de 600 líneas. No cerrar issues ni afirmar cobertura más amplia que la transición escogida.

## 4. Contrato de entrada
Base develop en a2b1367 tras PR #113; `delegate_job_events.go` y `mutateWithEvent` ya registran transiciones en una transacción SQLite; pruebas actuales de rollback por fallo de append.

## 5. Contrato de salida
Pruebas aisladas que verifican recuperación atómica antes y después del commit para una transición seleccionada, y evidencia PDD; no se introduce una segunda fuente de eventos ni se amplía el ciclo de vida fuera de alcance.

## 6. Seguridad y resiliencia
Usar únicamente bases SQLite, directorios y procesos hijos temporales en t.TempDir. No tocar la base real, jobs de usuario, esquema productivo ni datos persistentes.
- Destructive Testing Plan:
  La terminación forzada de procesos de prueba se limita a subprocesses propios y DB SQLite temporal; usar deadlines y cleanup fiable; descartar el directorio temporal después de verificar recuperación.

## 7. Archivos afectados
- `internal/project/adapters/sqlite/delegate_job_events_test.go`
- `pdd/tasks/persist-first-job-transition-event-a19.md`
- `pdd/progress/persist-first-job-transition-event-a19.md`

## 8. Evidencia verificable

### Aprobación y delegación
- Plan preparado en `plan/a19-durable-transition-event`, desde `develop` actualizado a `a2b1367`.
- Plan aprobado y delegado mediante Pandorx; el ticket pasó a review tras la revisión manual. Job `job-1797095066169354952`, linaje `fed13cdd4e61788f`, implementer real Junie `junie/junie-lite`. El reviewer automático no se ejecutó.
- A18 (#44) se cerró por autorización expresa después de integrar el PR #113; dependencia satisfecha.
- Política consultada con `pandorx delegation status`: `allowed=true`, ámbito `global`. Perfil efectivo: implementer `antigravity/gemini-3.8-flash-medium`; en A18 la asignación efectiva del CLI usó Junie por `role_assignments`, así que se registrará el proveedor/modelo real que informe el job A19.
- La auditoría A18 ya observó que `mutateWithEvent` escribe estado y evento en la misma transacción para numerosas transiciones. Por tanto el plan prioriza demostrar recuperación ante caída para una transición existente; no presupone que falte código de producción.
- Riesgo resuelto: la prueba de caída precommit registra una función SQL solo en el subprocess de prueba y usa un trigger temporal para detenerlo después del UPDATE y antes del append, sin seam de producción ni cambios fuera de Section 7.

### Resultados y límites
- **S1 — Required: yes; state: passed.** Command: `{ git log -1 --oneline develop; git show develop:internal/project/adapters/sqlite/delegate_job_events_sqlite.go | sed -n '26,49p'; git show develop:internal/project/adapters/sqlite/delegate_job_repository_sqlite.go | sed -n '432,451p'; }`; exit code: 0. Observed: `a2b1367 docs: audit group and job event contracts (A18) (#113)`; `mutateWithEvent` calls `BeginTx`, executes the transition, calls `appendJobEventTx`, then `Commit`; `Complete` changes running to done. Link: none (local output).
- **S2 — Required: yes; state: passed.** Command: `go test ./internal/project/adapters/sqlite -run '^TestJobTransitionCrashRecovery$' -count=1 -v`; exit code: 0. Observed: `termination_before_commit_rolls_back_state_and_event` and `termination_after_commit_preserves_one_complete_event` both `PASS`; package output `ok ... 0.061s`. Link: none (local output).
- **S3 — Required: yes; state: passed.** Command: `go test ./internal/project/adapters/sqlite -run '^TestJobTransitionCrashRecovery$' -count=1 -v`; exit code: 0. Observed: postcommit subprocess returned from public `Complete`, emitted its marker, was killed before other caller work, and the reopened DB held the done state and exactly one completion event with cursor and metadata. Link: none (local output).
- **S2/S3/S4 targeted suite — Required: yes; state: passed.** Command: `go test ./internal/project/adapters/sqlite -run '^(TestJobEventsAreOrderedAndExcludeJobContent|TestJobEventAppendFailureRollsBackTransition|TestJobTransitionCrashRecovery)$' -count=1`; exit code: 0. Observed: `ok github.com/yan2005dris-afk/pandorx/internal/project/adapters/sqlite 0.094s`. Link: none (local output).
- **S4 diff-check — Required: yes; state: passed.** Command: `git diff --check develop`; exit code: 0. Observed: no output (no whitespace errors). Link: none (local output).
- **S4 worktree size — Required: yes; state: passed.** Command: `git diff --numstat develop && git diff --shortstat develop`; exit code: 0. Observed: `234 0` test lines, `70 0` review-document lines and `30 0` task lines; `3 files changed, 334 insertions(+)`, below the 600-line limit after manual review. Link: none (local output).
- **S4 PR size — Required: yes; state: passed.** Command: `pandorx pdd pr-size --base develop --head HEAD`; rerun after the job checkpoint returned `PR diff develop...HEAD (merge base a2b136734162c1820ad129eaaedfe3a6eb4eda03): +334 -0, 334/600 lines`. This final measurement includes the committed test and PDD evidence. Link: none (local output).

### Límites de la simulación
- El test de precommit registra una función SQL solo en el subprocess de prueba; el trigger `BEFORE INSERT` emite el marcador tras ejecutarse el UPDATE y bloquea antes del append y del commit. El padre mata el proceso al recibir el marcador; al reabrir la DB temporal, el job sigue running y el cursor/eventos previos no cambian.
- El test postcommit mata el subprocess cuando el repositorio público retornó de `Complete` y emitió el marcador. Comprueba recuperación ante terminación de proceso tras el commit, no pérdida de energía ni fallo del almacenamiento; ambas pruebas se limitan a `Complete running→done`, DBs y procesos bajo `t.TempDir`.
- No se modificó producción ni esquema. No se creó PR ni se ejecutó reviewer automático; la revisión manual quedó registrada en la Section 9. La revisión manual terminó; el job Pandorx sigue en `awaiting_review_approval` porque no se autorizó el reviewer automático.

## 9. Revisión

### Memoria del proyecto
- Búsqueda: `pandorx memory search "A19 durable job transition event commit crash rollback SQLite"`.
- Recuperados como antecedentes de ejecuciones, no decisiones de arquitectura: `a991acfacfc4c8cc` (A13: identidad de intento separada de lease generation), `2f6c0f7e91e03a23` (A16: preservar atomicidad de eventos en cancelación), `d3e3b5549662ea3b` (A07: contrastar matriz de transiciones con código) y `3570b9297f69c9b3` (A18: auditoría integrada de eventos). Se contrastarán con `develop` y no sustituyen la evidencia actual.

### Veredicto manual

- Revisión manual de `internal/project/adapters/sqlite/delegate_job_events_test.go:280-489` y del diff completada. Sin hallazgos bloqueantes; solo se tocó el test autorizado y los dos documentos PDD de Section 7. La prueba de precommit registra el UDF únicamente en el subprocess de prueba y lo bloquea desde un trigger después del UPDATE y antes del append; la prueba postcommit mata al hijo después del retorno de `Complete`.
- Se verificó que al reabrir SQLite la primera ruta conserva el job en running y los dos eventos previos; la segunda conserva el estado done y un único evento de finalización con cursor/metadatos, y el feed no incluye los sentinels del prompt/output. La limitación de no simular pérdida de energía o fallo físico de almacenamiento está expresamente documentada.
- Los tests dirigidos reportados pasan; `git diff --check` pasa y `pandorx pdd pr-size` tras checkpoint y revisión confirmó `334/600` líneas. CI no ejecutado. Reviewer automático no ejecutado por decisión del usuario.
