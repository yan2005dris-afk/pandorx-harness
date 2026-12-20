# Contratos Task, Run y conversación para Studio (A46)

Issue: [#80](https://github.com/yan2005dris-afk/pandorx-harness/issues/80)
Base: `origin/develop` `60d6514`
Fixtures: [`fixtures/studio-contracts/`](fixtures/studio-contracts/)
Consumidor: A47 (#81), que validará los mismos fixtures en Go y TypeScript.

## 1. Alcance y principios

Studio es un cliente externo: no importa paquetes Go del harness ni abre SQLite. Lee Tasks, Runs y conversaciones, y muta checkpoints y revisiones a través de contratos versionados.

- **Envelope versionado.** Todo payload lleva `schema` con la forma `pandorx.studio.<tipo>/v<n>`. Un cliente que no conoce una versión mayor la rechaza; los campos nuevos son aditivos y opcionales dentro de la misma versión (S1).
- **Proyección, no structs internos.** Cada DTO es explícito; nunca se serializa un struct de dominio tal cual (S2). Lo que no se expone está en §6.
- **Errores estables.** Un envelope de error con un conjunto cerrado de códigos (S3, §3).
- **Command id y versión esperada.** Toda mutación es idempotente por `command_id` y exige la versión que el cliente leyó (S4, S5).
- **Aceptación no es confirmación.** La respuesta separa `accepted` de `transition.confirmed` (S6).
- **Autorización declarada.** Quién puede mutar y qué error devuelve el resto (S7).

## 2. Modelo común

### 2.1 Envelope

Cada respuesta es un objeto JSON con `schema` en la raíz. Las listas llevan su propio tipo (`task_list/v1`) y los errores también (`error/v1`).

### 2.2 Error (S3)

```json
{"schema": "pandorx.studio.error/v1",
 "error": {"code": "stale_version", "message": "the task revision moved",
           "retryable": false, "details": {"expected": 3, "current": 4}}}
```

Códigos cerrados:

| Código | Cuándo | `retryable` |
|---|---|---|
| `invalid_request` | Payload inválido, `schema` desconocido o command id reusado con otro payload | false |
| `unauthorized` | Rol delegado o sin autorización (ADR 0032) | false |
| `not_found` | El Task, Run, checkpoint o conversación no existe | false |
| `stale_version` | La revisión/generación esperada no es la actual; `details` lleva `expected` y `current` | false (releer y reintentar) |
| `invalid_state` | La transición no es válida en el estado actual; `details.state` | false |
| `duplicate_command` | Reservado para un command id ya usado con otro payload | false |
| `unavailable` | Fallo transitorio (base ocupada, worker caído) | true |

Un error nunca incluye rutas del workspace, handles completos ni contenido de otra conversación. `details` solo lleva datos del objeto que el cliente ya puede leer.

### 2.3 Mutaciones (S4, S5, S6)

Toda petición de mutación lleva `schema`, `command_id` (opaco, acuñado por el cliente) y la versión esperada del objeto. Repetir el mismo `command_id` con el mismo payload devuelve el mismo cuerpo otra vez sin mutar dos veces; con otro payload es `invalid_request`.

La respuesta distingue:

- `accepted`: el comando quedó registrado y no se perderá.
- `transition`: el estado durable observado. `confirmed: false` significa que la transición aún no se observó (el Job sigue en pausa, el Task sigue en la revisión anterior); el cliente no puede presentar una aceptación como transición hecha.

## 3. A46.1: lectura

### 3.1 Task (S2)

`schema: pandorx.studio.task/v1` (detalle) y `pandorx.studio.task_summary/v1` (lista). Proyecta `internal/pdd/app/board/board.go:49-83`.

| Campo | Tipo | Nota |
|---|---|---|
| `id`, `slug`, `title` | string | Identidad estable |
| `status` | `plan`\|`progress`\|`review`\|`done` | Estado canónico del tablero |
| `revision` | int64 | CAS: el cliente la devuelve en cada mutación |
| `chat_session_id`, `lineage_id` | string, opcional | Referencias, no contenido |
| `review_verdict` | string, opcional | Último veredicto registrado |
| `created_at`, `updated_at` | RFC 3339 UTC | |
| `subtasks` | array, solo detalle | `id`, `seq`, `title`, `description`, `role`, `status` (`pending`\|`in_progress`\|`done`\|`failed`\|`skipped`), `job_id`, `step_id`, `evidence`, fechas |
| `plan_markdown` | string, solo detalle | Texto opaco del plan; nunca se interpreta en el cliente |

No se expone `ExpectedRevision` (precondición interna, `json:"-"`).

### 3.2 Run

`schema: pandorx.studio.run/v1`. Proyecta `internal/project/domain/execution_run.go:90-101`, que no tiene tags JSON.

| Campo | Tipo |
|---|---|
| `id` | `run_...` |
| `task` | `{slug, representation, revision, status, plan_hash}` |
| `authorization` | `{basis, approval_id, scope, source, reason}` |
| `references` | `{lineage_id, step_id}` |
| `state` | `authorized`\|`dispatched`\|`running`\|`paused`\|`succeeded`\|`failed`\|`cancelled`\|`expired`\|`indeterminate` |
| `generation` | int64 |
| `created_at`, `updated_at` | RFC 3339 UTC |

No se exponen `idempotency_key` ni `request_hash`: son deduplicación interna.

### 3.3 Conversación

`schema: pandorx.studio.conversation/v1` y `pandorx.studio.message/v1`. Proyecta `internal/chat/domain/chat.go` (ADR 0041).

Conversación: `id`, `task_id`, `lineage_id`, `updated_at`, `message_count`. **No** se expone `workspace_dir`.

Mensaje: `id`, `conversation_id`, `role` (`user`\|`assistant`\|`system`\|`tool`), `content`, `formal`, `task_id`, `lineage_id`, `provider`, `model`, `tokens_in`, `tokens_out`, `cost_usd`, `duration_ms`, `compaction` (`replaces`, `source_hashes`, `tokens_before`, `tokens_after`, `budget`, `threshold`), `created_at`.

## 4. A46.2: mutaciones

### 4.1 Respuesta a checkpoint (S6, S7)

`schema: pandorx.studio.checkpoint_answer/v1`

```json
{"schema": "pandorx.studio.checkpoint_answer/v1",
 "command_id": "cmd_7f3a…",
 "job_id": "job-1797…",
 "checkpoint_id": "9c1e…",
 "expected_generation": 2,
 "answer": "Sí, aplica el cambio"}
```

- `checkpoint_id` es la clave opaca durable (`InputCheckpointIdentity.CheckpointID()`, `delegate_checkpoint.go:24-34`); el cliente no la deriva.
- `expected_generation` es la generación del lease del Job que el cliente leyó.
- Autorización: solo el orquestador raíz (misma guarda que `job answer`, `requireParentOrchestrator`). Un rol delegado recibe `unauthorized`.

Resultado `pandorx.studio.checkpoint_answer_result/v1`:

```json
{"schema": "pandorx.studio.checkpoint_answer_result/v1",
 "command_id": "cmd_7f3a…",
 "accepted": true,
 "transition": {"confirmed": false, "job_state": "needs_input",
                "reason": "the answer is recorded and the worker will resume the job"}}
```

`confirmed: true` solo cuando la fila del Job ya salió del checkpoint (con `job_state` y la nueva generación). Una respuesta repetida devuelve el mismo cuerpo.

Errores: `unauthorized`, `not_found` (checkpoint inexistente), `stale_version` (`expected_generation`), `invalid_state` (el Job no está pausado en ese checkpoint), `unavailable`.

### 4.2 Decisión de revisión (S6, S7)

`schema: pandorx.studio.review_decision/v1`

```json
{"schema": "pandorx.studio.review_decision/v1",
 "command_id": "cmd_9b21…",
 "task_slug": "studio-contracts-a46",
 "expected_revision": 4,
 "decision": "approve",
 "feedback": ""}
```

`decision` es `approve` o `request_changes`. Se apoya en el ledger de aprobaciones PDD (`internal/pdd/domain/approval.go:74-78`) y en la autorización de A40: la decisión es de un humano mediante el orquestador raíz.

Resultado `pandorx.studio.review_decision_result/v1`:

```json
{"schema": "pandorx.studio.review_decision_result/v1",
 "command_id": "cmd_9b21…",
 "accepted": true,
 "transition": {"confirmed": true, "task_status": "progress", "revision": 5,
                "approval_id": "apr_…"}}
```

Aceptación (`accepted`) registra la decisión; confirmación (`transition.confirmed`) es que el tablero y la aprobación ya la reflejan. Con `request_changes`, `task_status` vuelve a `progress` y el feedback viaja en la aprobación.

Errores: `unauthorized`, `not_found`, `stale_version` (revisión del Task), `invalid_state` (no está en `review`), `invalid_request` (decisión desconocida).

## 5. Mapa criterio -> fixture

| Criterio de la issue | Fixture |
|---|---|
| A46.1: DTO de lectura Task/Run | `task-read-v1.json`, `run-read-v1.json` |
| A46.1: conversación | `conversation-read-v1.json` |
| A46.2: checkpoint con command id y generación | `checkpoint-answer-request-v1.json`, `checkpoint-answer-result-v1.json` |
| A46.2: revisión con versión y aceptación vs confirmación | `review-decision-request-v1.json`, `review-decision-result-v1.json` |
| Errores estables | `error-stale-version-v1.json`, `error-unauthorized-v1.json` |

Cada fixture declara su `schema`; A47 los valida en ambos lados con una versión desconocida y campos opcionales ausentes.

## 6. Qué nunca se expone

- Rutas del workspace (`workspace_dir`), rutas de worktrees y de la base.
- `claimed_by`, `lease_expires_at`, `lease_generation` interno salvo la generación que el cliente debe devolver.
- Handles completos del proveedor (ADR 0013).
- `idempotency_key`, `request_hash` y cualquier campo de deduplicación interna.
- Contenido de conversaciones o Tasks ajenos: un error de autorización no filtra el dueño.

## 7. Compatibilidad y gobernanza

Los contratos no añaden reglas de gobernanza: citan A38 (checkpoints), A40 (autorización) y ADR 0032/0041. El destino del repositorio de Studio no se decide aquí; A47 consumirá los fixtures. No se cierra #80 ni issues relacionados.
