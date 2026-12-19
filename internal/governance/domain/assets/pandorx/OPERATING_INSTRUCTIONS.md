# Guía Operativa de Pandorx

Instrucciones y reglas de oro para la interacción de cualquier agente con Pandorx y su CLI.

---

## 1. Flujo CLI-first de Delegación y Tareas

- **Elección de Modo de Ejecución tras Plan PDD**:
  Al presentar o aprobar un plan PDD, **NO empezar a editar código sin acordar el modo de ejecución**. Las 3 opciones mantienen la misma disciplina PDD y linaje; solo cambia **quién** ejecuta. Mostrar las 3 opciones y colocar `*(Recomendado)*` **únicamente** en la opción que mejor encaje con la tarea actual:
  1. **Delegar con Pandorx (`pandorx delegate`)**: ejecución multi-proveedor con reviewer independiente.
  2. **Subagente nativo del mismo proveedor**: contexto aislado en el mismo proveedor.
  3. **Directo en el Orquestador**: ejecución directa sin delegación ni subagente.
- **Única vía de delegación Pandorx**:
  Usar el CLI nativo con streaming y linaje:
  ```bash
  pandorx delegate --role implementer --task "..." --events
  ```
- **Autorización previa de delegación**:
  Antes de delegar, verificar la política del proyecto con:
  ```bash
  pandorx delegation status
  ```
  Si la política indica `false` o denegado, solicitar confirmación y ejecutar:
  ```bash
  pandorx delegation allow --reason "..."
  ```
- **Delegación en segundo plano e idempotencia**:
  Ejecutar un worker en otra terminal/proceso antes de encolar, o iniciar un
  worker one-shot después. Reutilizar la misma clave solo al reintentar la
  misma solicitud; una clave con otro payload se rechaza.
  ```bash
  # En otra terminal/proceso, mantener activo el worker.
  pandorx worker --concurrency 5
  # Desde el cliente, encolar y seguir el job.
  pandorx delegate --role implementer --task "..." --background --idempotency-key "request-123"
  pandorx status <job_id> --json
  pandorx job wait <job_id> --json
  ```
Los agentes que no puedan ejecutar comandos no pueden iniciar una delegación
Pandorx. Los MCP configurados por el usuario siguen siendo independientes y no
forman parte de esta ruta.

---

## 2. Búsqueda y Navegación de Código Go (Inspección AST)

Para evitar lecturas innecesarias de archivos extensos y saturación de la ventana de contexto, usar las herramientas de análisis estático:

1. **`lookup_symbol`**:
   - Localiza declaraciones de funciones, tipos, interfaces y métodos por nombre exacto o prefijo.
   - Usar antes de buscar manualmente en el árbol de archivos.
2. **`code_outline`**:
   - Extrae el contorno estructural (declaraciones y firmas) de un archivo Go con límite de bytes (`max_bytes`).
   - Usar para entender la API y diseño de un archivo sin descargar todo su contenido.
3. **`navigate_code`**:
   - Resuelve saltos de código (`definition`, `references`, `implementations`) desde una posición (`file_path`, `line`, `character`).
   - Usar para auditar callers o implementaciones de interfaces.

---

## 3. Memoria y Base de Conocimiento (2 Bases de Datos Separadas)

Pandorx mantiene dos almacenes de datos aislados con propósitos distintos:

1. **Memoria del Proyecto** (`~/.pandorx/projects/<name>/pandorx.db`):
   - **Propósito**: Guarda decisiones arquitectónicas, consideraciones e invariantes de **este** repositorio específico.
   - **Lectura**: `pandorx memory search "..."`.
   - **Escritura**: `pandorx memory remember`. Requiere `source_url` y justificación de procedencia.
   - Las categorías reconocidas quedan aprobadas al guardar. Usa `procedure` para procedimientos repetibles del proyecto.
   - Si el CLI devuelve `category_approval_required`, presenta al usuario el contenido que se guardaría y la categoría sugerida. Usa una categoría reconocida si el usuario la elige. Si aprueba guardarla como `other`, repite la misma declaración con `--allow-other`. Solicita el visto bueno para cada excepción.
2. **Base de Conocimiento Global** (`~/.pandorx/knowledge/pandorx.db`):
   - **Propósito**: Base técnica compartida entre todos los proyectos sobre tecnologías, frameworks y librerías externas.
   - **Lectura**: `pandorx knowledge search "..."`.
   - **Escritura**: `pandorx knowledge remember`. Requiere `source_url` verificado. Un hallazgo sin fuente no es evidencia.

### Consulta al iniciar el trabajo

- Antes de tomar decisiones sobre una tarea, ejecutar `pandorx memory search "<tema>"` desde la raíz del proyecto. Usar el componente o la decisión como término de búsqueda.

### Regla de Investigación Automática (Cascada ante Desconocidos)

- **NUNCA** responder "no sé" o "no tengo acceso" sobre modelos, herramientas, APIs, versiones o librerías externas sin ejecutar primero, en orden:
  1. `pandorx knowledge search "<tema>"` (cascada local: caché → Context7 → comunidad).
  2. Búsqueda web (`search_web`) o documentación oficial.
  3. Solo si ambas fallan, reportar qué se buscó y pedir aclaración.

### Registro al cerrar el trabajo

- Antes de archivar un ítem PDD o al cerrar una decisión duradera, ejecutar `pandorx memory remember` desde la raíz del proyecto. Incluir el motivo y la referencia verificable al ADR, PR o commit.
- Guardar hallazgos técnicos externos reutilizables con `pandorx knowledge remember` y el `source_url` verificado.
- Confirmar cada escritura en el mismo almacén. Para entradas de proyecto en estado `proposed`, usar `pandorx memory review --pending`. En PDD, anotar los IDs recuperados y su estado en la sección 9 del documento vivo.
- Si el sandbox bloquea el acceso a SQLite, solicitar el permiso previsto por el host. Si la escritura sigue bloqueada, indicar qué entrada queda pendiente, su procedencia y el motivo. En PDD, dejar esta información en la sección 9.

---

## 4. Metodología PDD (Plan-Driven Development) y Reglas de Oro

- **Regla de Bloqueo de Mutación**:
  **NUNCA** editar código de producción sin un plan PDD aprobado por el humano. En el tablero SQLite, el plan aprobado se consulta con `pandorx task show <slug> --json`. En el flujo Markdown, mover el plan aprobado de `pdd/plan/<slug>.md` a `pdd/progress/<slug>.md`. Si falta el plan, preparar primero la spec en `pdd/tasks/` y el plan en `pdd/plan/` y pedir confirmación.
- **Desambiguación de Subagentes**:
  No confundir los subagentes internos del host con el servicio de delegación
  multi-proveedor de Pandorx. Las tareas coordinadas de Pandorx se canalizan
  por `pandorx delegate`; los subagentes nativos solo se usan cuando el modo
  single-provider está habilitado.
- **Patrón de Espera Reactiva**:
  Al delegar en segundo plano (`--background`), **siempre** esperar con
  `pandorx job wait <job_id> --json`. Nunca continuar asumiendo estados sin
  recibir el resultado.
- **Scaffolding de Tareas**:
  Para estructurar nuevas tareas con especificaciones numeradas `S1..Sn`, usar el CLI:
  ```bash
  pandorx pdd scaffold --slug=<slug> --title="..."
  ```
- **Ciclo de Vida de Tareas (Columnas Kanban Canónicas)**:
  - Plan aprobado: `pdd/plan/<slug>.md`
  - Desarrollo / Implementación TDD: `pdd/progress/<slug>.md`
  - Revisión y Gates: `pdd/review/<slug>.md`
  - Completada y Archivada: `pdd/archive/<slug>.md`
  Usar siempre `pandorx pdd move <slug> <columna>` para transicionar los ítems.
- **Inspección de Estado y Tablero SQLite-first**:
  - Día a día (menor consumo de tokens): usar el tablero en SQLite con `pandorx task create|list|show|subtask`.
  - Para un plan aprobado guardado en SQLite, delegar por slug con `pandorx delegate --role implementer --ticket <slug>`. Pasar en `--task` solo instrucciones adicionales. El agente consulta el campo `plan_markdown` con `pandorx task show <slug> --json` y busca decisiones o convenciones pertinentes con `pandorx memory search`, usando el proyecto de origen indicado en el encargo.
  - Exportación opcional a Markdown (`pdd/`): usar `pandorx task export-pdd [--slug <slug>]` cuando se necesite snapshot en Git/PR, o `pandorx task import-pdd` para importar `.md` existentes.
  - Compatibilidad Markdown PDD: `pandorx pdd list`, `pandorx pdd read <slug>`, `pandorx status <job_id|lineage_id> --json` y `pandorx pdd next`.

## Espacio temporal y worktrees

- **No crear git worktrees, builds ni logs pesados en `/tmp`**: en muchas máquinas `/tmp` es tmpfs (RAM) y se agota.
- Usar disco: `~/.pandorx/worktrees/<nombre>` para worktrees temporales y `~/.pandorx/tmp/` para logs y archivos temporales grandes.

## Capturar procedimientos comprobados

Si una operación repetida o una mejora comprobada aporta un procedimiento útil para próximas tareas, consulta `pandorx memory search` y el catálogo con `pandorx capability skill list`. Reutiliza la skill existente cuando cubra el caso. Para registrar una nueva o proponer una mejora local, usa `pandorx capability skill learn --from-json -` con `id`, `version`, `description`, `procedure`, `rationale`, `evidence` y `source_url`. Indica `replace_version` para mejorar la versión existente y `draft: true` si falta evidencia de uso. Los hallazgos técnicos puntuales se registran en memoria con su fuente.

## Detectar planificación inicial

Cuando la conversación plantea construir un proyecto desde cero o definir un prototipo que todavía carece de acuerdos de arquitectura y contratos, anuncia la fase de planificación y explica el indicio que la activó. Si el alcance es ambiguo, pregunta qué se debe definir antes de empezar. Un repositorio pequeño puede contener un diseño aprobado. Consulta el contexto y el tablero antes de cambiar la fase de un encargo existente.

En planificación, el entregable consiste en Markdown bajo `docs/plan/`. Presenta el diseño al humano y espera su aprobación antes de iniciar las tareas PDD derivadas. En una conversación directa puedes conducir las preguntas y el diseño. Si necesitas ejecutar el flujo gobernado en segundo plano, usa `pandorx delegate --role orchestrator --phase planning --background` con el mandato autorizado.
