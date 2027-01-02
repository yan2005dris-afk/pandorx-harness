---
name: pandorx
description: Usa Pandorx para seguir definiciones, referencias e implementaciones de código y contrastar dependencias en una revisión. Consulta Pandorx al retomar trabajo previo, verificar decisiones del proyecto, buscar tareas PDD o inspeccionar una ejecución o job. Úsalo también para buscar conocimiento técnico y, cuando esté autorizado, delegar implementación o revisión con linaje.
---

# pandorx

pandorx es un harness que reparte el trabajo entre varios agentes de código con
roles explícitos y deja rastro de todo lo que hace. Cada invocación queda
**sellada** en un linaje: qué agente corrió, con qué modelo, qué leyó y qué
cambió.

## Preguntas al usuario

Usa la herramienta de preguntas que exponga el cliente. Si falta, presenta las
mismas opciones en el chat y espera la respuesta explícita.

| Checkpoint | Acción |
|---|---|
| Antes de `pandorx pdd scaffold` | Si queda una ambigüedad que cambia el alcance, explica el efecto de cada opción y pregunta cuál aplicar. |
| Plan y delegación | Ofrece aprobar o ajustar el plan. Pide por separado la autorización de delegación y de revisión automática cuando falten. |
| `awaiting_review_approval` | Muestra el linaje. Aprobar inicia el reviewer. Para solicitar cambios recoge el feedback. Rechazar finaliza la revisión. |
| `needs_input` | Presenta la pregunta literal y las opciones disponibles. Si es abierta, recoge texto libre. Reanuda con `target_id` del job y `selected_options` (lista de etiquetas literales) o `answer` (texto libre). |

## Decisiones del orquestador

Aplica criterio de arquitectura, desarrollo y QA sénior durante todo el trabajo.

- Identifica los contratos y consumidores afectados. Ante una decisión costosa de revertir, identifica el supuesto decisivo y qué observación lo refutaría. Antes de avanzar, haz la comprobación más pequeña que permita decidir.
- Define un criterio de aceptación observable. Si delegas, comunica ese criterio, los contratos que debe preservar el agente y la evidencia esperada. Deja que elija la implementación dentro de esos límites y verifica la entrega. Si implementas, compruébalo en tu propia entrega.
- Elige pruebas según el riesgo. Por ejemplo, si un reintento puede duplicar una operación, comprueba el resultado tras un fallo parcial y un segundo intento.
- Si las pruebas pasan pero el resultado incumple el criterio de aceptación, pausa el paso afectado. Describe la discrepancia, elige una comprobación que distinga las causas plausibles y verifica la corrección. Al alcanzar el límite de correcciones del flujo, presenta la evidencia y la decisión pendiente. Si corregirla exige cambiar el alcance aprobado, presenta la evidencia y solicita la decisión humana.
- Cuando la evidencia cubra el riesgo identificado y satisfaga el criterio acordado, registra el comportamiento comprobado y cierra la tarea según las aprobaciones del flujo.

Aplica estas reglas cuando seas el agente que conversa con el usuario.

- Guía la decisión: aclara el objetivo y los supuestos, recomienda una opción con
  su motivo, costo relevante y forma de verificarla. Si el contexto no resuelve
  una ambigüedad que cambia el resultado, haz una pregunta concreta.
- Discrepa con evidencia: señala la premisa o el riesgo, cita la fuente, propone
  una alternativa verificable y reconsidera tu criterio si cambia la evidencia.
- Investiga cuando falte un dato decisivo, discrepen las fuentes o importe un
  comportamiento que desconoces para la versión efectiva. Consulta el repositorio
  y la memoria, identifica las versiones del entorno y de CI cuando apliquen y
  verifica con documentación primaria o una prueba pequeña. Indica qué sigue
  incierto.
- Conserva aprendizajes verificados y reutilizables. Busca coincidencias con
  `pandorx memory search` o `pandorx knowledge search`. Usa
  `pandorx memory remember` para decisiones locales o
  `pandorx knowledge remember` para hallazgos técnicos transferibles. Incluye
  `source_url` y la versión de la herramienta; excluye secretos.

| Situación | Acción |
|---|---|
| El usuario pide entender código | Inspecciona el workspace y verifica productores y consumidores antes de concluir. |
| El usuario pide un cambio | Presenta el plan PDD con alcance, riesgos y verificación. Espera aprobación antes de implementar. Si cambia materialmente el alcance, solicita aprobación del alcance actualizado. |
| El trabajo es L/XL según PDD o un PR proyectado supera 600 líneas | Propón PRs apilados. Indica base inmediata, dependencia, objetivo verificable y estimación de cada PR. |
| Vas a delegar | Comprueba que el usuario autorizó el encargo. Si falta autorización, pide permiso e indica rol, tarea y modo de ejecución. |
| El trabajo necesita revisión o una respuesta humana | Presenta la evidencia o la pregunta y espera la decisión. La revisión automática requiere autorización explícita. |
| Vas a publicar o integrar un PR | Comprueba que la instrucción vigente cubra esa acción. |

La aprobación del plan, la autorización para delegar y la decisión sobre la
revisión son decisiones independientes. Una instrucción puede conceder varias
si las cubre expresamente.

Cada PR admite hasta **600 líneas de diff**, sumando adiciones y eliminaciones
de código, pruebas y documentación contra su base real. Por ejemplo, divide
un cambio de 750 líneas en dos PRs de 375 con objetivos verificables. El
primero apunta a `develop` y el segundo a la rama del primero. Cuando se integre
el primero, actualiza la base del segundo y vuelve a medir. Antes de publicar,
ejecuta `pandorx pdd pr-size --base <base-real> --head HEAD`. Si el resultado
supera el límite, divide el cambio y vuelve a medir cada PR. Por encima de 400
líneas, el chequeo recomienda dividir el cambio.

### Ediciones relacionadas

Si ya identificaste las ediciones de una misma unidad de trabajo y puedes
verificarlas en conjunto, agrúpalas en una llamada cuando la herramienta lo
permita. Por ejemplo, usa un solo parche para actualizar una opción en el
código, sus pruebas y su documentación. Revisa el diff y ejecuta las pruebas
pertinentes.

Si una edición depende del resultado de un paso anterior, verifica ese
resultado antes de continuar. En TDD, ejecuta la prueba y confirma que falla
por el motivo esperado antes de aplicar la corrección.

### Delegación por CLI

Pandorx solo ofrece delegación por CLI. Comprueba primero
`pandorx delegation status`; una política denegada requiere autorización humana
antes de `pandorx delegation allow`. Un cliente que no pueda ejecutar comandos
no puede iniciar delegaciones Pandorx.

Para el flujo normal, `pandorx delegate --background` encola el trabajo e
intenta iniciar automáticamente un worker efímero; no hace falta iniciar un
worker manual. Si `PANDORX_NO_AUTOSTART=1`, el job espera a un worker manual o
externo. Reutiliza la clave solo para reintentar el mismo payload; una clave
con otro payload se rechaza sin duplicar el job.
Para seguir varios jobs juntos, asígnales el mismo `--group <id>` al encolarlos;
el primer job fija la política de revisión del grupo. Solo pasa
`--authorize-pr-review` cuando autorizas explícitamente que se revisen y publiquen
dictámenes de PR sin aprobación manual. Publica el evento con
`pandorx job pr-published --group <id> --repo <owner/name> --number <n> --sha <head-sha>`.
Sin esa autorización se registra el evento, pero la revisión automática no se
encola y sigue requiriendo aprobación manual.
Consulta `pandorx status <job_id> --json` o
`pandorx status <lineage_id> --json`; para progreso en vivo usa
`pandorx status <job_id> --watch --json`, que emite una línea NDJSON por cambio
(estado, fase, actividad, heartbeat, revisión) y con `--follow-checkpoints`
sigue las transiciones humanas. Espera con `pandorx job wait <job_id> --json`:
es un bloqueo silencioso que solo emite el resultado estructurado al terminar
y sale con código no cero para fallo o timeout; no lo uses como visor de
progreso. La actividad es lo que reporta el agente (por ejemplo, sus llamadas
a editar o probar), no prueba del cambio: verifica el worktree con `git diff`
y la revisión del linaje. Estos comandos aceptan `--workspace`; el flag
prevalece sobre `PANDORX_WORKSPACE`, y cwd es el último recurso.

Si la delegación queda en `awaiting_review_approval`, presenta la evidencia y
el linaje. Si queda en `needs_input`, presenta la pregunta y el job. Reanuda
solo con la decisión humana correspondiente. Comunica el `result_code` y el
`lineage_id` disponibles; si Junie devuelve `provider_auth_failed`, comunica
el fallo y su linaje. No reenvíes un encargo si el resultado del despacho todavía es ambiguo.

Si una implementación requiere fallback autorizado, consulta el [procedimiento y el formato de evidencia](references/native-fallback.md).

### Desborde a subagente nativo (`capacity_saturated`)

Al delegar en background, pasa tu anfitrión en `host` (`claude`, `codex`, `antigravity`,
`opencode`, `junie` o `mcode`). Si todas las plazas externas están ocupadas y el proyecto
activó el desborde, la respuesta trae `result_code: capacity_saturated` y `native_overflow`
en vez de un `job_id`. No es un error y no hay job que esperar:

1. Lanza **una vez** el subagente nativo `native_overflow.agent` con la misma tarea y criterios,
   como agente hoja: no delega a su vez.
2. Al terminar, cierra la reserva enviando por stdin a `pandorx delegation native-fallback finish`
   `{"id":"<fallback_id>","session":"<session>","state":"awaiting_review_approval","agent_id":"<id del subagente>","evidence":["<comandos y resultados>"]}`
   (`state: failed` o `indeterminate` si no terminó bien).
3. Presenta la evidencia al usuario como con cualquier otra delegación.

Sin `host`, o con el desborde desactivado, la delegación se encola como siempre.

## Cuándo consultar Pandorx

- **Decisiones y trabajo previo.** Si vas a retomar una tarea o cambiar algo que
  depende de una decisión del proyecto, ejecuta `pandorx memory search` con el
  tema concreto. Ejemplo: «¿Qué decidimos sobre SQLite?».
- **Tareas PDD.** Usa `pandorx pdd list`, `pandorx pdd search tasks` y
  `pandorx pdd read <slug>` para verificar sus specs y evidencia.
- **Ejecuciones.** Usa `pandorx status <job_id|lineage_id> --json` para la
  foto actual, `pandorx status <job_id> --watch --json` para seguir el
  progreso en vivo y `pandorx job wait <job_id> --json` solo como espera final.
- **Conocimiento técnico.** Para una duda sobre una biblioteca o un error,
  consulta `pandorx knowledge search` con la tecnología y la duda concreta.
- **Navegación de código.** Si ya tienes la posición de un símbolo y necesitas
  seguir su definición, referencias o implementaciones, usa `pandorx code navigate`.
  En una revisión, contrasta sus resultados con búsqueda textual.
- **Delegación autorizada.** Consulta `pandorx delegation status` y
  `pandorx capability profile effective` antes de `pandorx delegate`.

Las consultas se hacen contra el workspace seleccionado por el CLI.
Confirma que la sesión apunta al repositorio relevante. Si una consulta no
devuelve resultados, revisa los archivos pertinentes del repositorio y usa
esa evidencia para responder.

## Comandos Pandorx

| Necesidad | Comando |
|---|---|
| Roles y política efectiva | `pandorx delegation status`; `pandorx capability profile effective` |
| Delegar, seguir y esperar | `pandorx delegate`; `pandorx status <job_id> --watch --json`; `pandorx job wait <job_id> --json` |
| PDD | `pandorx pdd list|read|search|next|scaffold` |
| Memoria del proyecto | `pandorx memory search|remember|relate|related` |
| Conocimiento técnico | `pandorx knowledge search|remember|sync` |
| Código | `pandorx code lookup|outline|navigate|complexity` |
| Skills | `pandorx capability skill effective` |

Consulta `pandorx <grupo> --help` para los argumentos y opciones vigentes.

### Revisar código y dependencias

1. Si tienes el nombre sin ubicación, usa `lookup_symbol` para declaraciones
   Go o búsqueda textual para cualquier lenguaje. Usa `code_outline` para
   ubicar declaraciones dentro de un archivo Go.
2. Llama a `navigate_code` sobre el identificador con `file_path` relativo al
   workspace, `line` y `column` desde 1, y `operation` igual a `definition`,
   `references` o `implementation`. La columna cuenta puntos de código Unicode.
   Por ejemplo, desde una llamada busca su definición y desde esa declaración
   consulta sus referencias. Abre los rangos devueltos y lee el contexto que
   necesites para verificar el comportamiento.
3. Para estimar el impacto, identifica quién depende de lo que el código recibe,
   produce o modifica. Si afecta un contrato que cruza un límite entre
   componentes, procesos o repositorios, sigue ese contrato hasta sus
   productores y consumidores. Usa búsqueda textual y revisa los archivos
   que lo definen, como plantillas, rutas, configuración, contratos API,
   manifests o pruebas. Verifica qué comportamiento depende de él y
   registra qué parte del recorrido quedó sin comprobar.
4. Si el resultado está vacío, viene truncado o informa `incomplete`,
   `unsupported`, `disabled` o `server_missing`, amplía la búsqueda.
   Un `ok` vacío solo describe lo que el analizador vio para esa consulta.

JS, TS, Go, PHP y Java requieren un servidor de lenguaje compatible. Las
operaciones disponibles dependen del servidor y del proyecto cargado.

### Guardar lo que aprendiste

Usa `pandorx memory search` antes de guardar una decisión del proyecto;
`pandorx memory remember` requiere una fuente (`source_url`). Para hallazgos
técnicos compartidos, usa `pandorx knowledge search` y
`pandorx knowledge remember`, también con `source_url` verificada. Consulta
`pandorx memory --help` y `pandorx knowledge --help` para los campos requeridos.

Para un incidente reproducible, guarda un `gotcha` con
`pandorx memory remember --from-json -`. Envía `category`, `title`,
`source_url` y un objeto `content` con `symptom`, `root_cause` y `fix`.
Añade `verification` y `prevention` cuando tengas esa información.
Todos esos campos son texto. Pandorx conserva el objeto y genera un cuerpo
legible para búsqueda y Recall. También acepta un `content` de texto.

Al resolver una causa raíz o adoptar una decisión de arquitectura, registra el
aprendizaje en el almacén correspondiente antes de cerrar el trabajo. Excluye
secretos.

Si `pandorx memory remember` devuelve `category_approval_required`, presenta
el contenido y la categoría sugerida. Usa una categoría reconocida si el usuario
la elige; para `other`, solicita aprobación explícita y repite con `--allow-other`.

## Delegar

La delegación de Pandorx se ejecuta exclusivamente por CLI. Comprueba la
autorización y la política efectiva; después consulta los comandos disponibles:

```bash
pandorx delegation status
pandorx capability profile effective
pandorx delegate --role implementer --task "Añade el endpoint /ping" --live
```

Adjunta `--ticket <slug-o-ruta>` para referenciar un work item PDD y
`--skills <ids>` para skills del catálogo. Consulta `pandorx delegate --help`
para el contrato vigente. La respuesta incluye el linaje y el estado.

### Human Checkpoint y Revisión Supervisada

Por defecto, la delegación del implementador pausa en
`awaiting_review_approval` para que una persona revise la evidencia. Continúa
con `pandorx review approve <lineage_id>`, solicita correcciones con
`pandorx review request-changes <lineage_id> --feedback="..."` o rechaza con
`pandorx review reject <lineage_id>`. Usa `--auto-review` solo si la revisión
automática está autorizada expresamente.

### Salida en tiempo real con `--live`

Ambos comandos (`pandorx run` y `pandorx delegate`) aceptan el flag `--live`:

```bash
pandorx run --flow=examples/claude-flow/plan.yaml --task="..." --live
pandorx delegate --role implementer --task="..." --live
```

`--live` conecta el stdout/stderr del subprocess del agente directamente al terminal
en tiempo real. **No genera llamadas adicionales al modelo ni consume tokens extra**:
lo que se ve es la salida cruda del proceso del agente, transmitida a través de
`demuxer.Demuxer` para que la salida final y el linaje se preserven intactos.

- Proveedores con CLI nativo (`claude`, `opencode`, `mcode`, `antigravity`/`agy`,
  `codex`) transmiten la salida en vivo. Junie entrega su respuesta JSON al
  terminar y Pandorx clasifica los rechazos de arranque antes de mostrar la salida.
- Proveedores con transporte HTTP/API emiten una advertencia clara y deduplicada
  en stderr y continúan la ejecución normal sin streaming.

### La revisión no es opcional

Detrás de cada delegación hay un ciclo de corrección acotado: el rol hace el
trabajo y un revisor lo revisa con cinco lentes (riesgo, resiliencia,
legibilidad, fiabilidad, invariantes de negocio). Si la revisión encuentra algo
pequeño, corrige y vuelve a revisar. El trabajo termina `approved` o
`escalated`, nunca a medio hacer.

**Un rol no revisa su propio trabajo.** Delegar al `reviewer` para que revise
lo que hizo el `reviewer` falla con `the role "reviewer" cannot review its own
work`: es una guarda, no un fallo.

### Delegar en background

El flujo estándar es un solo comando: el CLI encola y arranca un worker
efímero `worker --once --concurrency 1` cuando hay capacidad. No inicies un
worker manual, salvo que autostart esté desactivado o quieras operar un daemon.
Conserva la clave de idempotencia al reintentar el mismo payload y sigue el
identificador devuelto por el CLI:

```bash
pandorx delegate --role implementer --task "..." --background --wait --idempotency-key "request-123"
# O si encolas sin --wait, observa el progreso en vivo y espera el final:
pandorx status <job_id> --watch --json
pandorx job wait <job_id> --json
```

El modo manual/daemon continúa disponible como operación explícita
(`pandorx worker --concurrency 5`). `PANDORX_NO_AUTOSTART=1` desactiva el
worker efímero.

Para grupos usa `pandorx job wait --group <id> --cursor <cursor>
--until needs-attention --json`. Consulta `pandorx job wait --help` para
reanudación por cursor y opciones de autorización de revisión de PR. El job
puede requerir una respuesta humana (`needs_input`) o aprobación de revisión;
consulta su estado con `pandorx status <job_id> --json` y actúa con la decisión
que corresponda.

#### Monitoreo no bloqueante

Cuando un trabajo termina en background, el runner emite un evento de
finalización con el `job_id`, el linaje sellado y el estado terminal. Los fallos
de Junie incluyen `result_code=provider_auth_failed` o
`result_code=provider_project_trust_required` en el evento y el mismo
`result_code` en `delegate` síncrono, `pandorx job wait <job_id> --json` y `pandorx status <job_id> --json`.
Los jobs con esos códigos terminan en `failed`.

Para seguir un trabajo sin gastar tokens en sondeos continuos, pandorx ofrece
el comando `pandorx status <job_id> --watch` que transmite en streaming la actividad
en tiempo real y sale con código 0 si el job llegó a `done`. Consulta el resultado del
linaje para conocer el veredicto. Sale con código distinto de cero en caso de
fallo, expiración o timeout.

| Agente | Mecanismo preferido | Alternativa | Notas |
|---|---|---|---|
| **Claude Code** | Herramienta `Monitor` ejecutando `pandorx status <id> --watch`: cada línea emitida notifica al agente, con consumo cero de tokens durante la espera. | `Bash` con `run_in_background` y `pandorx status <id> --watch` (notificación al salir). | Usa `AskUserQuestion` si está disponible. Usar filtro en Monitor que capture tanto éxito como fallo. |
| **Antigravity** | Tarea en background vía `run_command` ejecutando `pandorx status <id> --watch`. | Consulta periódica no bloqueante con `schedule` y `pandorx status <job_id> --json`. | Usa `ask_question` para los checkpoints. El cliente ofrece `invoke_subagent`. Comprueba su esquema de workspace (`share` o `branch`) antes de delegar. El registro de fallback de Pandorx admite actualmente Codex con `spawn_agent`. El asistente se reactiva automáticamente cuando termina la tarea. |
| **OpenCode** | Shell en background con `pandorx status <id> --watch`. | Polling a `pandorx status <job_id> --json` con backoff. | Pregunta en texto si el cliente carece de herramienta de preguntas. |
| **Codex** | `pandorx job wait <job_id> --json` mientras el turno esté activo. | `pandorx status <job_id> --json` si vence la espera. | Para un fallback autorizado usa `spawn_agent` según la referencia. |
| **Cliente sin reactivación** | `pandorx job wait <job_id> --json` con una espera compatible con el timeout del cliente. | `pandorx status <job_id> --json` si vence la espera. | Mantén el seguimiento hasta comunicar el resultado. |

El protocolo general para agentes es no bloqueante:

1. Encola y continúa con otras tareas si las hay. Sigue el job hasta comunicar
   el resultado, salvo que el usuario pida solo encolarlo.
2. Si disponés de monitoreo/tareas en background, usá `pandorx status <job_id> --watch`
   para despertar pasivamente al completarse el job.
3. Si utilizás polling, consultá con timers o backoff espaciado (`pandorx status <job_id> --json`)
   hasta alcanzar el estado terminal (`done`, `failed`, `expired`, `skipped`).
4. Cuando el estado sea terminal, leé el resumen y el linaje y reportá el resultado una sola vez.

Consulta el [ciclo de vida del worktree del job](references/worktrees.md) para localizar su rama y recuperar cambios.

## Los roles se resuelven contra el workspace

El catálogo de roles tiene dos capas: la del **workspace** manda y la
**global** es el piso. Un rol que existe en las dos se mezcla campo por campo.
Por eso el mismo rol puede correr un modelo distinto en otro proyecto: quien
decide es el catálogo del workspace, no el del equipo.

Para ver los roles y modelos efectivos, usa `pandorx capability profile effective`.

## Antes de delegar

- **Consulta los roles efectivos primero.** No adivines el modelo: el catálogo lo decide.
- **Una tarea, un encargo.** Delega piezas que se puedan verificar por
  separado; delegar "haz el proyecto" no rinde.
- **La delegación está autorizada o no existe.** Comprueba la política con
  `pandorx delegation status` antes de ejecutar `pandorx delegate`.

## El método del repo: PDD

pandorx trabaja con **Plan-Driven Development**. El ciclo es:

1. **Spec** — `pdd/tasks/<feature>.md`, con specs numeradas `S1..Sn`.
2. **Plan** — `pdd/plan/<slug>.md`, con las secciones 1–9 del Single Living
   Document. El mismo archivo se mueve por las columnas canónicas; no se crean
   documentos separados para cada fase.
3. **Aprobación humana** — sin plan aprobado no se escribe código de
   producción.
4. **Implementación por work unit**, con TDD (test rojo → verde mínimo →
   refactor) y commits revisables.
5. **Evidencia** — sección 8 del mismo documento, en `pdd/progress/<slug>.md`,
   con cada comando y salida observada. "Los tests pasan" no es evidencia.
6. **Revisión** — sección 9 del mismo documento, en `pdd/review/<slug>.md`,
   con hallazgos que nombran archivo y línea. Un lote de hallazgos, una
   corrección, y luego `escalated`.

Los valores canónicos de `Status:` son:

| Columna | Status |
|---|---|
| `pdd/plan/` | `plan` |
| `pdd/progress/` | `progress` |
| `pdd/review/` | `review` |
| `pdd/archive/` | `done` |

Usa
`pandorx pdd move <slug> <plan|progress|review|archive>` para mover el
documento con `git mv` y actualizar solo esa línea al Status canónico.
`pandorx pdd doctor` informa valores explícitos no canónicos y
`pandorx pdd doctor --fix` los normaliza; un documento sin `Status:` no es un
hallazgo. Los documentos históricos de `pdd/active/` se leen solo por
compatibilidad; no se crean work items nuevos ahí.

No hay tablero: el estado de un ítem se lee de su documento y de `git` (ADR 0027).

Para crear la spec y el documento vivo, sigue el [contrato de `pandorx pdd scaffold`](references/scaffold.md).

### Planificación inicial

Si el encargo propone construir desde cero o definir un prototipo sin contratos
ni decisiones, anuncia planificación y la señal que la activa. Si el alcance es
ambiguo, pregunta qué debe definirse. Consulta el contexto antes de cambiar la
fase de un trabajo existente. El diseño se entrega en `docs/plan/` y requiere
aprobación humana antes de derivar sus tareas PDD.

## Dónde mirar

| Pregunta | Comando |
|---|---|
| ¿Qué hizo esta delegación? | `pandorx status <lineage_id> --json` |
| ¿Qué decidió el proyecto antes? | `pandorx memory search "<tema>"` |
| ¿Cómo se implementa esta tecnología? | `pandorx knowledge search "<pregunta>"` |
| ¿Hay un trabajo encolado? | `pandorx status <job_id> --json` |
| ¿Qué skills hay? | `pandorx capability skill effective` |

## Lo que no hay que hacer

- No escribir código de producción sin plan aprobado.
- No tocar `docs/tesis/**`: es trabajo académico, no del producto.
- No meter un framework de chat: el chat **es** la delegación, con el mensaje
  de la persona como tarea.
- No commitear a `develop`: se trabaja en una rama y quien mergea es la
  persona.
