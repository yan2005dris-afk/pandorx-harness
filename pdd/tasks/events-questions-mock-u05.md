# Task: Vista de eventos y preguntas con mock (U05)

Slug: events-questions-mock-u05
Status: active
Date: 2026-12-16

## Context

Vista de eventos y preguntas con mock (U05). Plan aprobado en `pdd/progress/events-questions-mock-u05.md`.

## Specs

S1. Frontera de la capacidad Events: crear `events/` con dominio, port declarado junto a su consumidor, aplicación, adapter mock y UI. React es adaptador de entrada; los datos mock, de salida. Sin importar SQLite, Wails, red ni procesos. Reutilizar `shared/ui` y tokens existentes.
S2. Feed de eventos durable: modelar `DelegateJobEvent` con sus campos JSON reales y solo los kinds `job_state` y `pr_published`. Cursor global ascendente, `after_cursor` exclusivo, huecos normales al filtrar. El evento no transporta pregunta, heartbeat, actividad, logs, output, error, task ni spans.
S3. Conexiones de suscripción: envelope v1 de A24 (`protocol`, `version`, `type`, `request_id`, `subscription_id`, `job_id`, `after_cursor`) con estados pendiente/aceptada/error/cerrada. Errores reales etiquetados por procedencia (v1 documentados vs observados en `job stdio`). No inventar `cursor_expired`.
S4. Preguntas y respuestas: la pregunta es estado actual del Job en `needs_input`, ligada temporalmente al evento que la hizo visible. Estados pendiente/aceptada/error. Una respuesta aceptada se muestra con `answer_accepted` y, sin runner, `job_state: "queued"` + `runner_status: "unavailable"`. Nada simula reanudación.
S5. Estados y accesibilidad: escenarios `sample`/`loading`/`empty`/`error`, etiqueta permanente de datos ficticios, teclado, foco, `aria-live`, semántica de listas/tablas, viewport 390 px y `prefers-reduced-motion`.
S6. Evidencia y límites: `pnpm run build` sin conservar lockfile, comprobación manual en navegador, `git diff --check`, medición de tamaño con `pandorx pdd pr-size` y registro de resultados/limitaciones. No añadir test runner si el proyecto sigue sin uno.

## Tasks

- [x] T1: U1 - capacidad `events/` con dominio, port, aplicación, mock, feed durable y conexiones; sección en el shell; CSS base.
- [x] T2: U2 - preguntas, respuestas y estados pendiente/aceptado/error; accesibilidad y escenarios.
- [ ] T3: Verificar teclado, escenarios, viewport y ausencia de reanudación; registrar evidencia.
- [ ] T4: Medir el diff contra develop y registrar tamaño, diff-check y limitaciones.

## Log

- L1: Task creado desde el plan aprobado el 2026-12-16.
- L2: T1 completada (U1): capacidad `events/` con dominio/port/aplicación/mock agnósticos a React, feed durable y conexiones, sección "Eventos" en el shell y CSS base. `pnpm run build` OK, `git diff --check` OK, 399 líneas de código en 10 archivos.
- L3: T2 completada (U2): `QuestionPanel` con la pregunta como estado actual del Job en `needs_input` ligada al evento del cursor 68; respuestas locales pendiente/aceptada/error (`not_respondable`, `invalid_answer`) y `answer_accepted` con `job_state: queued` + `runner_status: unavailable`, sin pasar a `running` ni añadir eventos. Foco gestionado, `aria-live`, teclado nativo, 390 px y `prefers-reduced-motion`. `pnpm run build` OK, `git diff --check` OK, script de comprobación del mock OK (estados, feed intacto, aislamiento), 266 líneas netas de código en 7 archivos.
