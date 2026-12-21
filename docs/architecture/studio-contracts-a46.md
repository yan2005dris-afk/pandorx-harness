# Contratos Task, Run y conversación para Studio (A46)

Issue: [#80](https://github.com/yan2005dris-afk/pandorx-harness/issues/80)
Base: `origin/develop` `60d6514`
Fixtures: [`fixtures/studio-contracts/`](fixtures/studio-contracts/)
Consumidor: A47 (#81), que validará los mismos fixtures en Go y TypeScript.

## 1. Alcance y principios

Studio es un cliente externo: no importa paquetes Go del harness ni abre SQLite. Lee Tasks, Runs y conversaciones, y muta checkpoints y revisiones a través de contratos versionados.

- **Envelope versionado.** Las lecturas usan `schema` con la forma `pandorx.studio.<tipo>/v<n>`: un cliente que no conoce una versión mayor la rechaza y los campos nuevos son aditivos y opcionales dentro de la misma versión (S1). Las mutaciones no tienen envelope propio: viajan como peticiones JSON-RPC `jobs/answer` y `jobs/review` del protocolo `pandorx.job-subscription` v1 (`protocol`, `version`, `type`, `request_id`, `job_id`), como está implementado (§4).
- **Proyección, no structs internos.** Cada DTO es explícito; nunca se serializa un struct de dominio tal cual (S2). Lo que no se expone está en §6.
- **Errores estables.** Los errores del protocolo llevan un código de aplicación estable en `data.error.code`, con `details` solo cuando aporta contexto (S3, §2.2).
- **Idempotencia y versión esperada.** La revisión acepta `command_id` y `expected_review_revision`; la respuesta a un checkpoint usa el `request_id` del frame como command id y no lleva generación esperada (S4, S5).
- **Aceptación no es confirmación.** La respuesta a un checkpoint solo devuelve aceptación (`answer_accepted`); la revisión devuelve `accepted` y `transition.confirmed` por separado (S6).
- **Autorización declarada.** La revisión exige orquestador raíz; la respuesta viaja por una suscripción viva y la superficie que el broker declara (S7).

## 2. Modelo común

### 2.1 Envelope

Las lecturas son objetos JSON con `schema` en la raíz; las listas llevan su propio tipo (`task_list/v1`). Las mutaciones son peticiones JSON-RPC del protocolo `pandorx.job-subscription` v1 y los errores viajan en el `data` de un error JSON-RPC (§2.2).

### 2.2 Error (S3)

Un fallo del protocolo es un error JSON-RPC `{code, message, data}`. `data` es el envelope que comparten cliente y broker:

```json
{"protocol": "pandorx.job-subscription", "version": 1, "type": "error",
 "request_id": "review-1797000000000000002",
 "error": {"code": "stale_version", "details": {"expected": 3, "current": 4}}}
```

`message` vive en el error JSON-RPC, no dentro de `error`; no hay campo `retryable` ni un `schema` `pandorx.studio.error/v1`. Códigos de aplicación observados en las mutaciones:

| Código | RPC | Cuándo |
|---|---:|---|
| `invalid_params` | -32602 | Payload inválido, decisión desconocida, feedback faltante o `answer` y `selections` juntos |
| `unauthorized` | -32003 | Rol delegado en una revisión |
| `subscription_not_found` | -32602 | No hay suscripción viva para ese `job_id` |
| `job_not_found` | -32004 | Se intentó suscribir a un Job inexistente |
| `lineage_not_found` | -32004 | La revisión no tiene lineage |
| `invalid_state` | -32002 | El lineage no espera revisión o el Job no es respondable |
| `not_respondable` | -32001 | Checkpoint obsoleto o batch hijo |
| `invalid_answer` | -32602 | Respuesta inválida o command id en conflicto con otra respuesta |
| `duplicate_command` | -32006 | El `command_id` de revisión ya se usó con otro payload |
| `stale_version` | -32005 | `expected_review_revision` no es la actual; `details` lleva `expected` y `current` |
| `internal_error` | -32000 | Fallo transitorio (base ocupada, worker caído) |

El framing añade `parse_error`, `invalid_request`, `unsupported_version`, `invalid_cursor`, `subscription_exists` y `method_not_found`. Un error nunca incluye rutas del workspace, handles completos ni contenido de otra conversación; `details` solo lleva datos del objeto que el cliente ya puede leer. Los fixtures `error-*` son el objeto `data`, no el error JSON-RPC completo.

### 2.3 Mutaciones (S4, S5, S6)

Ambas mutaciones exigen una suscripción `jobs/subscribe` aceptada y viajan como peticiones JSON-RPC sobre ella:

- `jobs/answer` con `type: "answer"`: `job_id`, `answer` y/o `selections`. El `request_id` del frame es el command id que el broker registra en la respuesta durable; no hay un campo `command_id` separado.
- `jobs/review` con `type: "review"`: `job_id`, `decision`, `feedback`, `command_id` opcional y `expected_review_revision` opcional (0 o ausente = sin CAS).

La identidad del checkpoint (`checkpoint_id`) la deriva el broker de `step_id + question` (`InputCheckpointIdentity.CheckpointID()`) y la guarda en el detalle de la respuesta; el cliente no la envía. No existe `expected_generation` en el wire.

La respuesta a un checkpoint solo confirma la aceptación: `answer_accepted` no tiene transición. Una respuesta repetida se acepta con `already_answered`. La revisión sí separa `accepted` de `transition.confirmed`: `confirmed: false` significa que la decisión quedó registrada pero la transición durable aún no se observó, y el cliente no puede presentarla como hecha.

## 3. A46.1: lectura

### 3.1 Task (S2)

`schema: pandorx.studio.task/v1` (detalle) y `pandorx.studio.task_summary/v1` (lista). Proyecta `internal/pdd/app/board/board.go:49-83`.

| Campo | Tipo | Nota |
|---|---|---|
| `id`, `slug`, `title` | string | Identidad estable |
| `status` | `plan`\|`progress`\|`review`\|`done` | Estado canónico del tablero |
| `revision` | int64 | CAS: el cliente la compara con la que leyó; la decisión de revisión usa `expected_review_revision` |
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

Petición `jobs/answer` (fixture `checkpoint-answer-request-v1.json`):

```json
{"protocol": "pandorx.job-subscription", "version": 1, "type": "answer",
 "request_id": "answer-1797000000000000001", "job_id": "job-1797000000000000001",
 "after_cursor": null, "answer": "Sí, aplica el cambio", "selections": null}
```

`ProtocolParams` serializa siempre `after_cursor`, `answer` y `selections`; los campos no usados van vacíos o en `null`. `checkpoint_id` y `expected_generation` no forman parte del contrato del cliente: la identidad la deriva el broker (`InputCheckpointIdentity.CheckpointID()`, `delegate_checkpoint.go:24-34`) y no hay generación esperada en el wire.

Resultado (fixture `checkpoint-answer-result-v1.json`):

```json
{"protocol": "pandorx.job-subscription", "version": 1, "type": "answer_accepted",
 "request_id": "answer-1797000000000000001", "job_id": "job-1797000000000000001"}
```

Campos opcionales: `already_answered` (respuesta repetida) y `job_state`/`runner_status` solo cuando el runner no pudo arrancar tras aceptar la respuesta. El cliente observa la transición por los eventos de la suscripción, no por este resultado.

Autorización: suscripción viva al mismo `job_id` y superficie declarada por el broker (`AnswerSurface`: stdio/broker); la frontera real es la cuenta del SO (ADR 0032).

Errores: `subscription_not_found`, `invalid_params`, `invalid_answer`, `not_respondable`, `internal_error`.

### 4.2 Decisión de revisión (S6, S7)

Petición `jobs/review` (fixture `review-decision-request-v1.json`):

```json
{"protocol": "pandorx.job-subscription", "version": 1, "type": "review",
 "request_id": "review-1797000000000000002", "job_id": "job-1797000000000000001",
 "after_cursor": null, "answer": "", "selections": null,
 "decision": "approve", "command_id": "cmd_9b21d4f6a8c0e235", "expected_review_revision": 4}
```

`decision` es `approve`, `reject` o `request_changes`; `request_changes` exige `feedback`. `expected_review_revision` es la revisión de revisión que el cliente leyó y es opcional (0 o ausente = sin CAS). Se apoya en el ledger de aprobaciones PDD (`internal/pdd/domain/approval.go:74-78`) y en la autorización de A40.

Resultado (fixture `review-decision-result-v1.json`):

```json
{"schema": "pandorx.studio.review_decision_result/v1",
 "command_id": "cmd_9b21d4f6a8c0e235", "accepted": true,
 "transition": {"confirmed": true, "lineage_id": "6f1c2a9e4b7d8031",
   "lineage_state": "approved", "job_state": "succeeded",
   "approval_id": "apr_01HQ0000000000000000000008", "task_slug": "example-feature",
   "task_status": "progress", "task_revision": 5}}
```

`accepted` es que la aprobación quedó registrada; `transition.confirmed` es que la aprobación se aplicó y el lineage salió del checkpoint (o avanzó a otra revisión). `task_revision` (no `revision`) es la revisión de la tarea leída tras decidir.

Autorización: `delegation.RequireParentOrchestrator("review")`; un rol delegado recibe `unauthorized`.

Errores: `unauthorized`, `lineage_not_found`, `invalid_state`, `duplicate_command`, `stale_version`, `invalid_params`, `internal_error`.

### 4.3 Propuesto, no implementado

El borrador anterior describía un envelope propio de Studio para mutaciones (`pandorx.studio.checkpoint_answer/v1`, `pandorx.studio.review_decision/v1`) con `checkpoint_id` y `expected_generation`. No está implementado: si se retoma, será un contrato nuevo con su propia versión y pruebas, no una descripción del wire actual.

## 5. Mapa criterio -> fixture

| Criterio de la issue | Fixture |
|---|---|
| A46.1: DTO de lectura Task/Run | `task-read-v1.json`, `run-read-v1.json` |
| A46.1: conversación | `conversation-read-v1.json` |
| A46.2: respuesta a checkpoint | `checkpoint-answer-request-v1.json`, `checkpoint-answer-result-v1.json` |
| A46.2: revisión con command id y revisión esperada | `review-decision-request-v1.json`, `review-decision-result-v1.json` |
| Errores estables | `error-stale-version-v1.json`, `error-unauthorized-v1.json` |

Los fixtures de lectura declaran su `schema`; los de mutación son el objeto `params` o `result` y los de error el objeto `data` del protocolo `pandorx.job-subscription` v1. A47 los valida en ambos lados con una versión desconocida y campos opcionales ausentes.

## 6. Qué nunca se expone

- Rutas del workspace (`workspace_dir`), rutas de worktrees y de la base.
- `claimed_by`, `lease_expires_at`, `lease_generation` interno salvo la generación que el cliente debe devolver.
- Handles completos del proveedor (ADR 0013).
- `idempotency_key`, `request_hash` y cualquier campo de deduplicación interna.
- Contenido de conversaciones o Tasks ajenos: un error de autorización no filtra el dueño.

## 7. Compatibilidad y gobernanza

Los contratos no añaden reglas de gobernanza: citan A38 (checkpoints), A40 (autorización) y ADR 0032/0041. Esta revisión reconcilia el documento con el wire de `pkg/ipc` como fuente de verdad y no cambia código de producción. El destino del repositorio de Studio no se decide aquí; A47 consumirá los fixtures. No se cierra #80 ni issues relacionados.

## 8. Validación de compatibilidad (A47.1)

- **Go:** `pkg/ipc/studio_contract_fixtures_test.go` recorre cada fixture del directorio compartido y lo deserializa en su DTO (`TaskDetail`, `Run`, `Conversation`, `ProtocolParams`, `AnswerAccepted`, `ReviewDecisionResult`, envelope de error local). Falla si aparece un fixture sin caso, si un `schema` versionado no es el esperado o si un `schema` desconocido se acepta por el cliente.
- **TypeScript:** `studio/frontend/src/studio/contract-fixtures.test.ts` importa los mismos JSON y los valida con `satisfies` contra los tipos de `binding.ts` y `review-decision.ts` (o tipos locales para el protocolo de mutación). En runtime comprueba que una versión mayor desconocida se rechaza, que los campos opcionales pueden faltar y que los errores conservan su forma.
- **Límite:** la validación TS es de tipos más aserciones mínimas; no hay un validador de schema en runtime en producción. Los fixtures `error-*` no tienen DTO de producción y se validan con un envelope local.
