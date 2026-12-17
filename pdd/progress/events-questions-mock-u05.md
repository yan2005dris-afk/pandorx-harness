# Plan: Vista de eventos y preguntas con mock (U05)

Slug: events-questions-mock-u05
Status: approved (validado por el humano el 2026-12-16)
Issue: [#61 — [U05] Vista de eventos y preguntas con mock](https://github.com/yan2005dris-afk/pandorx-harness/issues/61)
Base caracterizada: `origin/develop` en `986d8d9` (worktree `u05-events-questions-mock`).

## 1. Descripción y alcance

Extender el shell navegable de Studio (U03) con una capacidad `events/` que muestre, con datos ficticios y localizados:

1. **Eventos durables** de Jobs con la forma real de `DelegateJobEvent`: cursor global, orden ascendente, `after_cursor` exclusivo, kinds `job_state` y `pr_published`, actores y cause codes existentes.
2. **Conexiones de suscripción** con la identidad del protocolo versionado A24 (`protocol`, `version`, `type`, `request_id`, `subscription_id`, `job_id`, `after_cursor`) y estados pendiente/aceptada/error/cerrada.
3. **Preguntas de checkpoint** tal como las expone el estado actual del Job en `needs_input` (`question`, `options`, `multi_select`) y sus **respuestas** (`answer_accepted` o error), con estados pendiente/aceptada/error.

Regla dura de esta unidad: **nada simula reanudación**. Aceptar una respuesta en el mock no transiciona el Job a `running`, no emite eventos nuevos, no arranca runner y no representa trabajo ejecutado. El caso realista que sí puede mostrarse es el de `job stdio` cuando no hay runner: `answer_accepted` con `job_state: "queued"` y `runner_status: "unavailable"`, acompañado de una nota explícita de que el Job no se ejecuta en esta demostración.

Fuera de alcance: IPC real, bindings Wails, SQLite, red, reconexión real (U06 #62), logs/output/spans, replay de actividad, aprobaciones efectivas, cambios en código Go de producción.

Tamaño estimado: **M**. Objetivo recomendado ≤400 líneas; máximo absoluto 600 por PR frente a su base inmediata. Por la estimación de la sección 7 se propone dividir en una unidad documental y dos PRs de frontend apilados.

**Condición de destino:** el repositorio y la tecnología definitivos de Studio no están decididos (contexto de #61). ADR 0003 declaró Wails superseded por TUI/CLI, pero U01–U04 continúan en `experiments/studio-wails-poc`. Este plan implementa en ese PoC **solo si el humano confirma ese destino**; dominio, port y mock se mantienen agnósticos a React para abaratar una migración.

## 2. Dependencias previas

- **U03 (#59, cerrada):** shell navegable, sidebar, `shared/ui`, escenarios de mock, tokens de `App.css`. Integrado en `develop` (`f37ce79`).
- **U04 (#60, cerrada):** patrón de capacidad `tasks/` con `domain/`, `ports/`, `application/`, `adapters/mock/` y `ui/`. Integrado en `develop` (`ddd09e3`).
- **A24 (#50, cerrada):** contrato versionado `docs/architecture/job-subscription-protocol-v1.md` y fixtures `docs/architecture/fixtures/job-subscription/v1/`.
- **A22 (#48, cerrada):** separación eventos / actividad / logs en `docs/architecture/job-event-activity-log-contract.md`.
- **A21 (#47, cerrada):** preguntas de checkpoint desde estado actual.
- **A20 (#46, cerrada):** cursor global exclusivo y paginación.
- **Issue #61 abierta.** U06 (#62) depende de U05 y consumirá el contrato que esta vista fije.

## 3. Specs numeradas

- **S1 — Frontera de la capacidad Events:** crear `events/` con dominio, port declarado junto a su consumidor, aplicación, adapter mock y UI. React es adaptador de entrada; los datos mock, de salida. No importar SQLite, Wails, red ni procesos. Reutilizar `shared/ui` y los tokens de `App.css`; no duplicar componentes genéricos.
- **S2 — Feed de eventos durable:** modelar el evento con los campos JSON reales de `DelegateJobEvent` (`cursor`, `group_id?`, `kind`, `job_id?`, `ticket_id?`, `from_state?`, `state?`, `lineage_id?`, `actor?`, `cause_code?`, `lease_generation?`, `repository?`, `pr_number?`, `pr_sha?`, `pr_url?`, `created_at`) y solo los kinds `job_state` y `pr_published`. Mostrar orden ascendente, huecos de cursor normales al filtrar por Job, `after_cursor` exclusivo y último cursor realmente recibido como estado de reanudación del cliente. No inventar campos de pregunta, heartbeat, actividad, logs, output, error, task ni spans dentro del evento.
- **S3 — Conexiones de suscripción:** representar sesiones con el envelope v1 (`protocol: "pandorx.job-subscription"`, `version: 1`, `type`, `request_id`, `subscription_id`, `job_id`, `after_cursor`) y estados pendiente/aceptada/error/cerrada. Los errores usan códigos reales y se distingue su procedencia: documentados en el contrato v1 (`unsupported_version`, `invalid_cursor`) frente a observados en `job stdio` (`parse_error`, `invalid_request`, `invalid_params`, `subscription_exists`, `job_not_found`, `internal_error`, `subscription_not_found`, `not_respondable`, `invalid_answer`, `method_not_found`). No inventar `cursor_expired`: el feed no tiene pruning.
- **S4 — Preguntas y respuestas:** una pregunta existe solo como estado actual del Job en un checkpoint `needs_input`, ligada de forma observada al cursor del evento `needs_input` que la hizo visible (la unión es temporal, no payload del evento). Estados: pendiente (sin responder), aceptada (respuesta registrada) y error (`not_respondable`, `invalid_answer`). Una respuesta aceptada se muestra con `answer_accepted` y, sin runner, `job_state: "queued"` + `runner_status: "unavailable"`. La vista no transiciona el Job a `running`, no añade eventos al feed y no oculta el estado real del Job.
- **S5 — Estados y accesibilidad:** escenarios `sample`/`loading`/`empty`/`error` como U03/U04, etiqueta permanente de datos ficticios, navegación por teclado, foco gestionado al abrir/cerrar detalle, anuncios `aria-live`, tablas/listas semánticas, viewport estrecho (390 px) y `prefers-reduced-motion`.
- **S6 — Evidencia y límites:** `pnpm run build` sin conservar lockfile generado, comprobación manual en navegador (teclado, estados, viewport, ausencia de reanudación), `git diff --check`, tamaño con `pandorx pdd pr-size` y medición del worktree, y registro de resultados/limitaciones en PDD. No añadir test runner si el proyecto sigue sin uno.

## 4. Contrato de entrada y estado actual encontrado

Fuentes reales que el mock debe espejar (sin importar tipos Go):

- `internal/project/domain/delegate_group.go`: `DelegateJobEvent` y constantes `GroupEventJobState`, `GroupEventPRPublished`, actores (`system`, `worker`, `human`, `child_checkpoint`, `admin`, `legacy`) y cause codes (`created`, `claimed`, `needs_input`, `human_answer`, `completed`, entre otros).
- `internal/project/domain/delegate_job.go`: estados `queued`, `running`, `cancelling`, `cancelled`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired`, `skipped`; campos `Question`, `Options`, `MultiSelect`, `UserAnswer`.
- `internal/shared/domain/input_question.go`: `QuestionOption { label, recommended? }`, `multi_select`.
- `cmd/pandorx/job_events.go`: `pandorx job events <job_id> --after <cursor> --limit <n> --json`.
- `cmd/pandorx/job_stdio.go`: métodos `jobs/subscribe`, `jobs/checkpoint`, `jobs/answer`, `jobs/close`; respuestas `accepted`, `checkpoint`, `answer_accepted`, `closed`; notificación `jobs/event`; envelope de error con `protocol/version/type/error.code`.
- `cmd/pandorx/job_subscription_client.go`: envelope `job_event`, validación de `subscription_id`, cursor estrictamente creciente y persistencia del cursor tras entregar.
- `cmd/pandorx/job_answer.go`: `--answer` y `--select`, errores `not_respondable` e `invalid_answer`.
- `docs/architecture/job-subscription-protocol-v1.md` + fixtures v1: `subscribe`, `accepted`, `job_event`, `error`, `cursor`.
- `docs/architecture/job-event-activity-log-contract.md`: la pregunta es estado actual, no contenido del evento durable.

Estado del frontend en `develop`:

- El shell (`StudioShell.tsx`) ya tiene las secciones `overview`, `tasks`, `providers`, `capabilities`, `settings`; **no existe** una sección de eventos, preguntas ni conexiones de suscripción.
- La capacidad `tasks/` demuestra el patrón hexagonal y los escenarios, pero **no** modela Jobs ni eventos de delegación: U05 introduce ese vocabulario por primera vez en el frontend.
- Existen `Button`, `Surface` y `Field` en `shared/ui/components.tsx`, tokens Aurora en `App.css` y un selector de escenarios por capacidad.
- No hay test runner de frontend; la verificación de U03/U04 fue build + comprobación manual BiDi.

## 5. Contrato de salida

Una sección navegable de Studio ("Eventos") que permita elegir entre 2–3 Jobs ficticios y observe, para cada uno:

- Una tarjeta de **conexión** con `request_id`, `subscription_id`, `job_id`, `after_cursor`, estado (pendiente/aceptada/error/cerrada) y, si aplica, código de error.
- El **feed durable** de ese Job, con cursor global visible, transición `from_state → state`, actor, cause code, lease generation y timestamp; `pr_published` cuando corresponda.
- El **checkpoint actual**: pregunta, opciones (y `recommended`/multiselect), estado del Job y estado de la respuesta.
- El **historial de respuestas** del mock con resultado aceptado o error, sin promesa de reanudación.

Todos los datos son ficticios, viven en memoria y se restauran al recargar.

## 6. Seguridad y resiliencia

- Solo datos ficticios locales; no se conecta Wails IPC, API, SQLite, worker, provider ni proceso alguno.
- El evento durable nunca transporta task, output, error, logs, spans, prompt ni texto de pregunta.
- Sin persistencia: recargar restaura el escenario mock.
- No se simula reanudación, aprobación efectiva, cancelación ni ejecución de Job.
- Se preservan los contratos existentes: el mock copia formas JSON, no redefine la semántica del cursor ni del protocolo.

### Destructive Testing Plan

No se planean pruebas destructivas. Toda verificación ocurre en navegador contra un preview local de Vite con datos en memoria; no se abren bases SQLite de runtime, Jobs reales ni archivos de usuario.

## 7. Archivos afectados y unidades de entrega

Frontend base: `experiments/studio-wails-poc/frontend/src/`.

| Archivo | Unidad | Líneas aprox. |
|---|---|---|
| `app/StudioShell.tsx` (nueva sección `events`) | U1 | +4 |
| `app/App.tsx` (composición del mock) | U1/U2 | +18 |
| `events/domain/event-console.ts` (evento, conexión, pregunta, respuesta, etiquetas) | U1 | 70–90 |
| `events/ports/event-console-reader.ts` | U1 | 20–30 |
| `events/application/event-console.ts` | U1 | 20–30 |
| `events/adapters/mock/mock-event-console.ts` (fixtures realistas y reglas de respuesta) | U1/U2 | 110–150 |
| `events/ui/EventConsole.tsx` (contenedor y escenarios) | U1 | 70–90 |
| `events/ui/EventFeed.tsx` | U1 | 50–70 |
| `events/ui/ConnectionPanel.tsx` | U1 | 40–55 |
| `events/ui/QuestionPanel.tsx` | U2 | 90–120 |
| `events/ui/events.css` | U1/U2 | 70–100 |
| `docs/plan/events-questions-mock-u05.md` (este plan) | U0 | ~220 |
| `pdd/tasks/events-questions-mock-u05.md` + `pdd/progress/events-questions-mock-u05.md` (tras aprobación) | U0 | 180–220 |

Secuencia propuesta:

- **U0 (documental, depende de #61):** plan PDD aprobado. Si el humano prefiere la convención del repo, se mueve a `pdd/tasks/` + `pdd/progress/` con `pandorx pdd move`.
- **U1 (base, depende de U0, U03, U04, A24):** capacidad `events/` con dominio, port, aplicación, mock, feed durable y conexiones; sección en el shell; CSS base. Objetivo 380–520 líneas.
- **U2 (apilado sobre U1, depende de U1):** preguntas, respuestas y estados pendiente/aceptado/error; refinamientos de accesibilidad, escenarios y evidencia. Objetivo 220–320 líneas.
- Alternativa: un único PR de código si la medición conjunta queda ≤600; el objetivo blando sigue siendo ≤400.

## 8. Verificación y evidencia (planificada)

### Caracterización ya realizada (solo lectura, revalidable)

| Specs | Check | Estado observado |
|---|---|---|
| S2 | `grep -n "type DelegateJobEvent" -A 20 internal/project/domain/delegate_group.go` | `passed`: 16 campos JSON, sin pregunta/log/output/task. |
| S3, S4 | `grep -n "case \"jobs/" cmd/pandorx/job_stdio.go` | `passed`: `jobs/subscribe`, `jobs/checkpoint`, `jobs/answer`, `jobs/close`. |
| S3 | `ls docs/architecture/fixtures/job-subscription/v1/` | `passed`: `subscribe.json`, `accepted.json`, `job-event.json`, `error.json`, `cursor.json`. |
| S1 | `git log --oneline -1 -- experiments/studio-wails-poc/frontend/src/tasks` | `passed`: U04 integrado en `develop` (`ddd09e3`); el shell U03 también (`f37ce79`). |

### Checks a ejecutar durante la implementación

| Specs | Requerido | Comando / check | Estado |
|---|---|---|---|
| S2, S3, S4 | Sí | Script Node de deriva de contrato: extraer los JSON tags de `DelegateJobEvent` de `delegate_group.go` y compararlos con la lista de campos del mock TS; afirmar que `job_event` no contiene `question`, `options`, `heartbeat`, `activity`, `logs`, `output`, `task` ni `spans`; afirmar que cada código de error del mock aparece en el contrato v1 o en las llamadas `rpcError(...)` de `job_stdio.go`. | pending |
| S6 | Sí | `cd experiments/studio-wails-poc/frontend && pnpm install --lockfile=false && pnpm run build && rm -f pnpm-lock.yaml` | pending |
| S5 | Sí | Firefox WebDriver BiDi: Tab/Enter/Arrow en sidebar, feed, conexiones y pregunta; escenarios loading/empty/error anunciados; viewport 390×844 sin overflow; comprobar que ninguna acción muestra el Job en `running` ni añade eventos. | pending |
| S6 | Sí | `git diff --check` | pending |
| S6 | Sí | `pandorx pdd pr-size --base <base-real> --head HEAD` + `git diff --numstat <base>` + `wc -l` de archivos nuevos (el CLI no mide cambios sin commit). | pending |
| S6 | No | `pnpm test` | not_run: no hay test runner; se omite según S6. |
| S1 | No | `pandorx memory search "U05 Studio eventos preguntas mock suscripción"` | pending: en este worktree no hay `pandorx.db` inicializada; si falla, se registra como inconclusive. |

No se ejecutó CI ni reviewer automático. No se afirma ningún resultado de implementación: este plan no modifica código.

## 9. Memoria y procedencia

- Planes y evidencias leídos: `pdd/progress/navigable-studio-shell-u03.md`, `pdd/tasks/navigable-studio-shell-u03.md`, `pdd/progress/task-board-detail-mock-u04.md` (vía rama U04), `pdd/tasks/query-job-events-by-cursor-a20.md`, `pdd/tasks/define-event-activity-log-contract-a22.md`, `pdd/progress/define-versioned-job-subscription-contract-a24.md`, `pdd/progress/follow-job-through-checkpoints-a21.md`.
- Contratos leídos: `docs/architecture/job-event-activity-log-contract.md`, `docs/architecture/job-subscription-protocol-v1.md` y fixtures v1.
- ADRs consultados como antecedente de destino, no como decisión vigente de Studio: ADR 0003 (Wails superseded), ADR 0010 (desktop studio propuesto), ADR 0020 (paquetes por capacidad, aplica a `internal/` Go).
- Issue #61 leída completa; dependencias #59 y #50 cerradas, #60 cerrada, #62 abierta y dependiente de U05.
- No se registra una nueva decisión arquitectónica: U05 es una vista mock sobre contratos existentes. Si el humano confirma el destino de Studio o el contrato del mock se consolida, podría requerir ADR o memoria de proyecto.

## 10. Decisiones resueltas (aprobación humana 2026-12-16)

1. **Destino de Studio:** Plan aprobado. La implementación se hace en `experiments/studio-wails-poc` manteniendo `domain/`, `ports/` y el mock agnósticos a React/Wails para abaratar una migración si cambia la tecnología.
2. **Significado de "conexiones":** sesiones de suscripción de Jobs (envelope A24). Las conexiones de proveedores siguen en su placeholder "Proveedores".
3. **Interacción del mock:** la vista permite responder localmente, como U04 permite crear/editar, siempre sin reanudar.
4. **Respuesta aceptada:** se muestra `answer_accepted` con `job_state: "queued"` + `runner_status: "unavailable"` y nota explícita de que el Job no se ejecuta.
5. **Códigos de error:** los documentados en v1 y los observados en `job stdio`, etiquetados por procedencia. No se inventa `cursor_expired`.
6. **Alcance del feed:** `job_state` y `pr_published`.
7. **Ubicación en el shell:** sección propia "Eventos" en el sidebar.
8. **Ruta del PDD:** se migra a `pdd/tasks/events-questions-mock-u05.md` + `pdd/progress/events-questions-mock-u05.md` al aprobarse.
9. **Estrategia de entrega:** U1 + U2 apilados; si la medición conjunta final queda ≤600 se puede consolidar en un único PR.
