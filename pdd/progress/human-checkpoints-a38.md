# Plan: [A38] Respuestas y checkpoints humanos: identidad y respuesta idempotente

Slug: human-checkpoints-a38
Status: progress
Fecha: 2026-12-18
Epic: [#72](https://github.com/yan2005dris-afk/pandorx-harness/issues/72)
Base: `origin/develop` `a711ff5` · Worktree: `.pandorx/worktrees/a38-human-checkpoints-audit` (`feat/a38-human-checkpoints-audit`)
Auditoría: `docs/architecture/human-checkpoints-a38.md`
ADR: `docs/decisions/0042-human-checkpoint-answers.md`

## 1. Descripción y alcance

Completar A38.2 sin duplicar lo que A35 (aprobaciones versionadas), A36 (run
autorizado) y A37 (conversaciones) ya entregaron: una respuesta humana a la
pregunta de un Job se liga a su checkpoint, se registra con identidad, se aplica
una sola vez y se distingue de una aprobación. El ADR 0042 fija el contrato.

Alcance: una sola ruta de respuesta con identidad de checkpoint; `command_id` y
replay/conflicto tipado; atribución de quien responde; reanudación sin repetir
trabajo sellado; migración aditiva y verificación de compatibilidad.

Fuera de alcance: implementar las WUs, redefinir el ledger de A35, la identidad
de quien aprueba (deuda A35), la superficie TUI del checkpoint (A38.3
propuesta), la propiedad de sesiones (A45), los DTO de Studio (A46), retención o
redacción del contenido, y cerrar la épica #72.

Tamaño estimado: L (~1,300-1,600 líneas con pruebas para las WUs; este PR documental es S).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU3), cada una ≤600 líneas contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `a711ff5`:

| Capacidad | Dónde existe hoy |
|---|---|
| Pausa durable del Job y del Lineage | `delegate_job_repository_sqlite.go:1199-1258`; `internal/shared/domain/state.go:52-111` |
| Pregunta tipada y opciones | `internal/shared/domain/input_question.go:9-59`; `worker_cmd.go:841-882` |
| Respuesta por CLI, TUI watch, IPC y servicio delegate | `job_answer.go:30-90`; `job_cmd.go:209-232`; `job_stdio.go:291-346`; `delegate/service.go:438-478` |
| Lote de hijos con ledger propio | `job_children.go:60-106`; `delegate_child_decisions.go:18-131` |
| Aprobación de plan/revisión idempotente | `internal/pdd/domain/approval.go:72-145`; `approval_store_sqlite.go:30-169`; `refinement/ledger.go:13-66` |
| Journal durable de eventos del Job | `schema_workspace.go:228-248`; `delegate_job_events_sqlite.go:14-106` |
| Estado y revisión de tarea (A34) | `schema_workspace.go:344-358`; `board/board.go:19-31`; `refinement/projection.go:126-157` |
| Reanudación del worker en su worktree | `worker_cmd.go:661-787`; `run_delegated.go:340-454` |

A38.1 queda cubierta por la auditoría. A20 (#46), A07 (#33), A35 y A37 están
integradas. Se requiere aprobación humana del plan antes de implementar.

## 3. Specs numeradas

- **S1 - Una ruta de respuesta.** `job answer`, `job watch`, `job stdio`/broker y el servicio de aplicación `delegate` aplican la respuesta por el mismo camino; el lote de hijos conserva su actor y su ledger.
- **S2 - Identidad de checkpoint.** `(job_id, step_id, hash canónico de la pregunta tipada)`; se fija al pausar, nunca se edita y una pausa nueva la reemplaza.
- **S3 - Respuesta ligada.** El CAS exige esa identidad; una respuesta que no coincide es conflicto tipado y no muta el Job.
- **S4 - Command ID.** Clave provista o derivada de `(checkpoint, digest de la respuesta)`; stdio usa `request_id`. Misma clave y checkpoint devuelven el resultado guardado; misma clave con otra respuesta es conflicto.
- **S5 - Atribución.** Se guardan `answered_by` (cuenta del sistema operativo y superficie), `answered_at` y el digest; el evento usa actor `human` y causa `human_answer`, y nunca copia el texto de la respuesta.
- **S6 - Reanudación.** La respuesta encola una vez; el worker reabre el checkpoint y no repite pasos sellados ni aprobaciones aplicadas; un reintento no encola otro run.
- **S7 - Migración aditiva.** v20 -> v21 con columnas nullable, backfill derivado y esquema fresco equivalente al migrado; Jobs pausados previos siguen respondibles.
- **S8 - Concurrencia.** Dos respuestas simultáneas: una gana; la otra recibe replay o conflicto, nunca dos `queued`.
- **S9 - Gobernanza.** Sin MCP nuevo; ningún código cierra issues; #72 sigue abierta.
- **S10 - Entrega documental.** Auditoría, ADR, ticket y plan validados; sin código de producción, push, PR ni cierre de issues.

## 4. Contrato de entrada

Épica #72 y sus unidades A38.1/A38.2; auditoría A38.1; A33-A37 integradas; A07 y
A20 cerradas. Base `origin/develop` `a711ff5`, worktree
`a38-human-checkpoints-audit`. Contratos vigentes: ADR 0032 (cuenta local),
0033 (revisión de tarea), 0039 (aprobaciones), 0040 (run autorizado), 0041
(conversación) y 0042 (este checkpoint). Se requiere aprobación humana del plan
PDD antes de implementar y un modo de ejecución acordado.

## 5. Contrato de salida

Este PR entrega la auditoría A38.1, el ADR 0042, el ticket y este plan. Las WUs
futuras entregan: una respuesta humana única, ligada a su checkpoint y atribuida;
command ID con replay/conflicto; y una verificación de migración y
compatibilidad con informe. No se promete exactly-once externo ni se cierra la
épica.

## 6. Seguridad y resiliencia

Este PR es documental: solo lectura. Las WUs tocan la base SQLite del workspace y
la ruta de respuesta, por eso el plan exige pruebas destructivas explícitas:

- **Destructive Testing Plan:** solo bases SQLite temporales (`t.TempDir`) y Jobs sintéticos. Probar la migración v20 -> v21 con copia y rollback, equivalencia fresco/migrado, dos respuestas concurrentes, replay de la misma clave, clave reutilizada con otra respuesta, checkpoint obsoleto tras una pausa nueva, y un fallo inyectado entre el update del Job y el evento para comprobar que no queda una respuesta parcial. Nunca se abren la base, los Jobs, los worktrees o los procesos reales del usuario; cada recurso se limpia incluso al fallar.
- La autorización no cambia: `requireParentOrchestrator` y la política de delegación (A40, ADR 0032) siguen siendo la frontera. La identidad de la respuesta atribuye, no autentica.
- Contenido sensible: la respuesta puede contener datos privados; se guarda en la fila del checkpoint y no se copia al journal de eventos.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/human-checkpoints-a38.md`
- `docs/decisions/0042-human-checkpoint-answers.md`
- `pdd/tasks/human-checkpoints-a38.md`
- `pdd/progress/human-checkpoints-a38.md`

WUs futuras (por contexto, sin tocar en este PR): `cmd/pandorx/{job_answer.go,job_cmd.go,job_stdio.go,job_children.go}`,
`internal/project/{domain,app/delegate_jobs,adapters/sqlite}/delegate_*`,
`internal/shared/platform/sqlite/{schema_workspace.go,engine.go}`,
`internal/orchestration/app/delegate/` y sus pruebas.

## 8. Unidades propuestas

### WU1 - Una sola respuesta, ligada al checkpoint y atribuida
- **Base:** `develop`. **Alcance:** S1, S2, S3, S5.
- **Diseño:** separar la respuesta humana del lote de hijos en
  `ResumeInputCheckpoint`: la humana usa actor `human_answer` y causa
  `human_answer`; el lote conserva `child_checkpoint` y su ledger. `job watch` y
  el servicio `delegate` dejan de llamar `ResumeWithAnswer` y pasan por el
  mismo camino, con CAS sobre `step_id` y la pregunta tipada (texto + detalles),
  no solo `state`. El evento guarda en `detail` la identidad del checkpoint, el
  autor (`answered_by`: cuenta OS y superficie) y el digest de la respuesta, sin
  el texto. Un checkpoint que ya no coincide es conflicto tipado sin mutación.
- **Pruebas:** misma pregunta responde una vez por cada superficie; pregunta
  sustituida rechaza en las cuatro rutas; el evento es `human/human_answer` y no
  contiene el texto; el lote de hijos sigue con su actor y su decisión.
- **Archivos y estimación:** `delegate_child_decisions.go`,
  `delegate_job_repository_sqlite.go`, `job_*.go`, `delegate/service.go` y
  pruebas; 450-550 líneas.

### WU2 - Command ID e idempotencia de la respuesta
- **Base:** WU1. **Alcance:** S4, S7, S8.
- **Diseño:** migración aditiva v21 en `delegation_jobs` para la pausa `needs_input`: `checkpoint_id`,
  `answer_command_id`, `answered_by`, `answered_at`. Al pausar se fija
  `checkpoint_id = H(job_id, step_id, canonical(InputQuestion))` y se limpian los
  campos de respuesta; al responder, el CAS exige `checkpoint_id` y
  `answer_command_id IS NULL OR = ?`. La clave se provee con `--command-id` o se
  deriva; stdio usa `request_id`; el servicio `delegate` usa su clave. Si el update no
  afecta filas, se relee: misma clave y checkpoint devuelve `already_answered`;
  otra clave o checkpoint devuelve `ErrCheckpointObsolete`; nunca dos `queued`.
  Un Job pausado legado deriva su `checkpoint_id` en la primera respuesta.
- **Pruebas:** replay de la misma clave; clave distinta tras responder; clave
  reutilizada con otra respuesta; checkpoint obsoleto tras pausa nueva; dos
  conexiones concurrentes con un solo ganador; migración v20 -> v21 y rollback.
- **Archivos y estimación:** `schema_workspace.go`, `engine.go`,
  `delegate_job_repository_sqlite.go`, `job_answer.go`, `job_stdio.go`,
  `delegate/*` y pruebas; 500-600 líneas.

### WU3 - Verificación de compatibilidad e informe
- **Base:** WU2. **Alcance:** S6, S7, S8, S9.
- **Diseño:** prueba de integración con un workspace v20 que contiene un Job
  pausado sin columnas nuevas y una respuesta previa: abrir con el binario nuevo,
  responder, comprobar que el evento no filtra la respuesta y que el worker
  reanuda sin repetir pasos. Verificación de solo lectura: checkpoint pausado sin
  identidad derivable, respuesta sin `command_id` y evento con actor inesperado
  se informan sin reparar. Documentar la deuda de identidad de aprobaciones y la
  superficie TUI ausente.
- **Pruebas:** fixture v20 real, doctor con y sin hallazgos, ausencia de
  escrituras durante el informe y reintento sin segundo run.
- **Archivos y estimación:** `internal/project/adapters/sqlite/`,
  `internal/shared/platform/sqlite/`, `internal/pdd/app/pdd_doctor/`,
  documentación; 350-450 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3, en Stacked PRs. Cada WU se mide contra su base inmediata con
`pdd pr-size` y no supera 600 líneas. Total estimado: 1,300-1,600 líneas con
pruebas. Esta entrega documental es un solo commit; no se hace push, no se abre
PR y no se cierra la épica.

## 10. Riesgos

- **R1 - Dos modelos de respuesta convivendo.** WU1 unifica las rutas; el lote de
  hijos conserva su ledger y se prueba aparte.
- **R2 - Respuestas viejas sin checkpoint.** Se deriva la identidad al responder;
  nunca se adivina una pregunta ya sobrescrita.
- **R3 - Migración v21 con binarios viejos.** Columnas nullable y lectura
  tolerante; la prueba de fixture v20 lo cubre.
- **R4 - Texto sensible en el journal.** Se guarda solo digest e identidad; una
  prueba lo afirma.
- **R5 - Doble encolado por carrera.** CAS único y prueba de dos conexiones.
- **R6 - Duplicar A35/A37.** La respuesta no reemplaza al ledger ni a la
  conversación; las fronteras están en la auditoría §4.
- **R7 - Identidad entendida como autenticación.** El ADR 0042 D6 la limita a la
  cuenta OS de ADR 0032.
- **R8 - Número de ADR ocupado.** 0042 está libre; si otra rama lo toma, se
  renumera al integrar.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0042 como contrato de A38.2.
- **D2:** Ligar la respuesta a la identidad del checkpoint (recomendada) frente al
  CAS de estado actual.
- **D3:** `command_id` derivado por defecto (recomendado) frente a exigirlo
  siempre al cliente.
- **D4:** Guardar la respuesta en la fila del checkpoint y solo digest en el
  journal (recomendado) frente a duplicar el texto en el evento.
- **D5:** Atribuir con la cuenta OS y la superficie, sin directorio de usuarios.
- **D6:** Diferir la superficie TUI del checkpoint (A38.3) a una unidad aparte.
- **D7:** No cerrar la épica #72 ni issues relacionados automáticamente.

## 12. Evidencia de exploración

En `feat/a38-human-checkpoints-audit` sobre `origin/develop` `a711ff5`:

- `gh issue view 72`, `33`, `46`, `79` y `80`.
- Lectura de las rutas y puertos citados en la auditoría; contraste con ADR 0032,
  0033, 0039, 0040 y 0041 y con las auditorías A33-A37.
- `go test ./internal/project/adapters/sqlite -run 'Resume|Pause|Child|Transition' -count=1`,
  `go test ./cmd/pandorx -run 'JobAnswer|JobStdio|JobChildren|StatusWatch|FollowJobCheckpoints|JobCancel' -count=1`,
  `go test ./internal/pdd/... -count=1` y
  `go test ./internal/orchestration/adapters/tui -run 'Chat|Planner|Pending|Requirement|Recovered' -count=1`:
  en verde.

## 13. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/human-checkpoints-a38.md` | passed |
| Whitespace | Sí | `git diff --cached --check` antes del commit | passed |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed 588/600 |
| Alcance del worktree | Sí | `git status --short --branch` | 4 archivos previstos |

## 14. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A38.1: matriz que distingue comentario, respuesta, aprobación y reanudación | Tabla de la auditoría §1.2 con autorización e idempotencia, sin repetir A35/A37 | Documental |
| A38.2: mismo command ID no reanuda dos veces | Replay de la misma clave devuelve el resultado y no encola | WU2 |
| A38.2: checkpoint obsoleto rechaza y no cambia estado | CAS por identidad con conflicto tipado tras una pausa nueva | WU1/WU2 |
| A38.2: migración y compatibilidad de workspaces existentes | `TestV20WorkspaceCheckpointCompatibility` (fixture v20 real: pausa, orden y datos conservados, identidad derivada al responder, replay sin segundo evento) y `TestCheckpointFindingsReadsV20` (sin migrar) | WU2/WU3 |
| A38.2: informe de solo lectura de lo no atribuible | `TestCheckpointFindings` (hash de la base sin cambios); R9 no es auto-corregible | WU3 |
| Épica: auditar, documentar con ADR, resolver unidades y preservar gobernanza | Auditoría, ADR 0042, §3 y esta tabla; #72 sigue abierta | Documental |

WU3 se mide contra WU2 con `go run ./cmd/pandorx pdd pr-size --base be4d30b --head HEAD`
(≤600 líneas) y se verifica con `go build ./...`, `go vet ./...` y
`go test -race ./internal/project/adapters/sqlite/... ./internal/shared/platform/sqlite/... ./internal/pdd/app/pdd_doctor/... ./cmd/pandorx/...`.

Queda pendiente, fuera de WU3, que un replay con `command_id` explícito tras una pausa incompatible puede responder `invalid_answer` antes que `obsoleto`.
