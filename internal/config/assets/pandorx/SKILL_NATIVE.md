---
name: pandorx
description: Usar pandorx en modo subagentes nativos de un único proveedor para implementar y revisar siguiendo PDD. Úsala para orquestar subagentes del proveedor anfitrión ejecutando las 5 lentes de revisión, especificaciones S1..Sn y commits atómicos por unidad de trabajo.
---

# pandorx (Modo Subagentes Nativos)

pandorx está configurado en **modo subagentes nativos de un único proveedor**
(`multi_provider_delegation: false`). En este modo no se realizan saltos entre diferentes proveedores de CLI externos.

El orquestador (`orchestrator`) delega el trabajo invocando subagentes nativos
del entorno anfitrión activo (por ejemplo, `invoke_subagent` en Antigravity, subagentes
de tarea en Claude Code, subagentes definidos en Codex u OpenCode) para los roles de
`implementer` y `reviewer`.

## Preguntas al usuario

Usa la herramienta de preguntas que exponga el cliente. Si falta, presenta las
mismas opciones en el chat y espera la respuesta explícita.

| Checkpoint | Acción |
|---|---|
| Antes de `pandorx pdd scaffold` | Si queda una ambigüedad que cambia el alcance, explica el efecto de cada opción y pregunta cuál aplicar. |
| Plan y delegación | Ofrece aprobar o ajustar el plan. Pide por separado la autorización de delegación y de revisión automática cuando falten. |
| `awaiting_review_approval` | Muestra el linaje. Aprobar inicia el reviewer. Para solicitar cambios recoge el feedback. Rechazar finaliza la revisión. |
| `needs_input` | Presenta la pregunta literal y las opciones disponibles. Si es abierta, recoge texto libre. Reanuda con `target_id` del job y `selected_options` o `answer`. |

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
  `pandorx memory search` y `pandorx knowledge search`. Usa
  `pandorx memory remember` para decisiones locales o
  `pandorx knowledge remember` para hallazgos técnicos. Incluye `source_url`,
  anota la versión de la herramienta y excluye secretos.

En modo nativo, usa operaciones de memoria solo si el entorno las expone. Cuando falten, apóyate en las fuentes disponibles y comunica qué quedó sin guardar.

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

### Exploración y seguimiento en modo nativo

Con un nombre de símbolo, busca su declaración. Con un archivo, consulta
su esquema o lee las declaraciones. Con la posición de un identificador,
sigue definiciones, referencias o implementaciones con la navegación del
anfitrión si está disponible. Amplía con búsqueda textual y lectura de
archivos cuando la navegación sea parcial.

Usa las herramientas de seguimiento del cliente nativo hasta poder comunicar
el resultado, salvo que el usuario solo pida iniciar el trabajo. Presenta al
usuario la evidencia del implementador antes de invocar al revisor, salvo
autorización explícita de revisión automática.

## Invariantes PDD Preservados en Modo Nativo

Toda tarea y flujo ejecutado a través de subagentes nativos debe cumplir con las
invariantes estrictas de Plan-Driven Development (PDD):

1. **Especificación previa (S1..Sn)**:
   - Todo trabajo debe contar con especificaciones numeradas `S1..Sn` en `pdd/tasks/<feature>.md`
     y un plan aprobado en `pdd/active/<slug>.md`.
2. **Implementación por Unidad de Trabajo (Work Unit)**:
   - El subagente `implementer` implementa en ciclos TDD (rojo -> verde mínimo -> refactor).
   - Genera commits atómicos y descriptivos incluyendo la línea obligatoria `Risk: item N (razón)` o `Risk: none`.
   - Genera evidencia verificable de comandos y salidas en `pdd/active/<slug>.md`.
3. **Revisión Adversarial Nativa (Las 5 Lentes)**:
   - El subagente `reviewer` evalúa el trabajo del implementador bajo las 5 lentes obligatorias:
     1. **Riesgo**: impacto en producción, límites y dependencias.
     2. **Resiliencia**: manejo de errores, fallos de red/E/S y fall-soft.
     3. **Legibilidad**: claridad de código, convenciones de arquitectura y mantenibilidad.
     4. **Fiabilidad**: cobertura de tests, casos extremos y reproducibilidad.
     5. **Invariantes de Negocio**: cumplimiento estricto de las especificaciones `S1..Sn`.
   - Registra sus hallazgos citando archivo y línea en `pdd/active/<slug>.md`.
4. **Separación de Roles**:
   - Un rol no revisa su propio trabajo. El orquestador invoca al subagente revisor
     después de presentar la evidencia y obtener la decisión humana aplicable.

## Capturar procedimientos comprobados

Si una operación repetida o una mejora comprobada aporta un procedimiento útil para próximas tareas, consulta `pandorx memory search` y el catálogo con `pandorx capability skill list`. Reutiliza la skill existente cuando cubra el caso. Para registrar una nueva o proponer una mejora local, usa `pandorx capability skill learn --from-json -` con `id`, `version`, `description`, `procedure`, `rationale`, `evidence` y `source_url`. Indica `replace_version` para mejorar la versión existente y `draft: true` si falta evidencia de uso. Los hallazgos técnicos puntuales se registran en memoria con su fuente.

## Detectar planificación inicial

Cuando la conversación plantea construir un proyecto desde cero o definir un prototipo que todavía carece de acuerdos de arquitectura y contratos, anuncia la fase de planificación y explica el indicio que la activó. Si el alcance es ambiguo, pregunta qué se debe definir antes de empezar. Un repositorio pequeño puede contener un diseño aprobado. Consulta el contexto y el tablero antes de cambiar la fase de un encargo existente.

En planificación, el entregable consiste en Markdown bajo `docs/plan/`. Presenta el diseño al humano y espera su aprobación antes de iniciar las tareas PDD derivadas. En una conversación directa puedes conducir las preguntas y el diseño. Si necesitas ejecutar el flujo gobernado en segundo plano, usa `pandorx delegate --role orchestrator --phase planning --background` con el mandato autorizado.
