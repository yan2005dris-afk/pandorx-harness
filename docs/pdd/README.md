# PDD — Plan-Driven Development

Proceso: **cómo un pedido se convierte en código trazable en pandorx.** La regla que
lo define entera, y de la que salen todas las demás: *ningún código de producción
se escribe sin un plan que el humano aprobó.*

Estado: **referencia.** Este documento fija el método. Lo que el harness necesita
para ejecutarlo vive en [`../process/`](../process/README.md).

---

## 1. Por qué existe

Un agente que recibe un pedido y escribe código directamente produce tres cosas que
no se pueden auditar después: **qué** se decidió, **por qué**, y **contra qué** se
mide el resultado. El plan es la respuesta a las tres, y el humano lo aprueba antes
de que exista una línea de código.

El nombre es literal: el plan es el artefacto que gobierna el ciclo, no un
comentario que acompaña a la implementación.

> **PDD es el método. pandorx es el harness que lo implementa.**
> Un método sobrevive a su herramienta; por eso la sigla nombra el plan y no el
> binario.

### Lo que PDD no es

| No es | Por qué |
|---|---|
| Contract-Driven Development | El contrato (entrada/salida de una task) es **una** de las siete secciones del plan, no el método entero. Un plan vague es inútil aunque su OpenAPI sea perfecto |
| ODD (Organic Driven Development) | Ese es el método de gentle-ai. pandorx ya no documenta el suyo con ese nombre |
| Un tablero | El tablero es la vista del trabajo. El plan es lo que se aprueba ([`../process/coordination/coordination.md`](../process/coordination/coordination.md) §4) |

---

## 2. Las tres fases

Nombre de archivo, no nombre de comando: la fase y el artefacto que produce son la
misma cosa.

| Fase | Rol | Produce | Aprueba |
|---|---|---|---|
| **plan** | Orchestrator | `pdd/tasks/<feature>.md` si falta, más `pdd/plan/<slug>.md` (Secciones 1-7) | El **humano**, siempre |
| **apply** | Implementer | código + tests + el mismo documento en `pdd/progress/<slug>.md` (`## 8. Evidencia (TDD)`) | Su propio test en verde |
| **review** | Reviewer | el mismo documento en `pdd/review/<slug>.md` (`## 9. Veredicto y Cierre`) | El bound de correcciones, o `escalated` |

Detalle en [`flujo.md`](flujo.md). Los roles en [`roles/`](roles/).

---

## 3. El árbol de artefactos

Un solo esquema bajo el modelo **Single Living Document** (ADR 0030):

> un archivo por work item, en exactamente una columna: `pdd/plan/`, `pdd/progress/`, `pdd/review/` o `pdd/archive/`. El documento viaja entre columnas; sus secciones 1–9 no se dividen.

```text
pdd/
├── tasks/<feature>.md              # la spec del trabajo, aprobada antes de codear
├── context/                        # el contexto vivo de KDD (project-context.md + ADRs)
├── plan/<slug>.md                  # Kanban: Ready to Start (plan aprobado)
├── progress/<slug>.md              # Kanban: In Development (evidencia TDD)
├── review/<slug>.md                # Kanban: Code Review & Gates
└── archive/<slug>.md               # work items completados / mergeados
```

Los valores canónicos de `Status:` son `plan` para `pdd/plan/`, `progress` para `pdd/progress/`, `review` para `pdd/review/` y `done` para `pdd/archive/`. `pandorx pdd move <slug> <plan|progress|review|archive>` mueve el documento con `git mv` y actualiza esa línea al valor canónico. `pandorx pdd doctor` informa valores explícitos no canónicos y `--fix` los normaliza; la ausencia de `Status:` no es un hallazgo. Los documentos históricos de `pdd/active/` se leen solo por compatibilidad; no se crean nuevos items ahí.

### `tasks/` vs `<work-item>/`

Son dos cosas distintas y por eso son dos espacios de nombres:

- `tasks/<feature>.md` es **la spec**: el alcance, los criterios, el log. Vive
  mientras dura la feature y sobrevive a todos sus work items.
- `plan|progress|review|archive/<slug>.md` es **el documento vivo**: el plan,
  la evidencia TDD y el veredicto permanecen juntos mientras el documento
  cambia de columna. Un work item pertenece a una feature.

### Aprobaciones de refinamiento y los tres contadores

Un **refinamiento** es una propuesta numerada sobre un checkpoint existente:
`<lineage>/plan@<n>` o `<lineage>/review@<n>`. Solo un comando explícito decide
(`/planner approve|changes|reject`, `pandorx run --plan-decision --plan-revision`
o `pandorx review approve|reject|request-changes`); un mensaje, comentario o
frase natural no aprueba nada (ADR 0039 D2).

Cada decisión se guarda como una fila durable de `refinement_approvals` en la
base del workspace. La clave de idempotencia es única: reintentar el mismo
comando devuelve la fila guardada sin re-ejecutar el trabajo, y la misma clave
con otro request es un conflicto tipado. Una aprobación se aplica como máximo
una vez; si el proceso muere a mitad queda `pending` y un reintento la
reconcilia (ADR 0039 D3/D4).

Hay tres contadores con nombres parecidos y **no se comparan entre sí**
(ADR 0033 D3, ADR 0039 D5):

| Contador | Dónde vive | Qué identifica |
|---|---|---|
| Revisión de propuesta | `PlanRevision.Revision`, `ReviewRevision` | La propuesta inmutable que se decide (`plan@2`) |
| Revisión del documento | `Revision:` en `pdd/<columna>/<slug>.md` | El estado del work item en markdown (autoritativo, lock + CAS) |
| Revisión del espejo | `tasks.revision` en SQLite | El token CAS de la fila del board (espejo reconstruible) |

`refinement_approvals.task_revision` guarda la revisión **del documento** que
produjo la aprobación, no la del espejo. Para verlas:

- `pandorx task show <slug>` imprime los vínculos (`lineage`, `verdict`, `chat`)
  y la aprobación más reciente con su decisión, clave y revisión de tarea.
- `pandorx pdd approvals [slug] [--state pending|applied] [--json]` lista el
  ledger completo, de la más reciente a la más antigua.
- `pandorx pdd doctor` añade **R6**: aprobación pendiente cuya propuesta ya se
  decidió, espejo que no refleja la aprobación aplicada y aprobación aplicada
  sin `lineage_id`. R6 es de solo lectura y nunca migra la base.

Para reconciliar: reintenta el comando que decidió (la clave idempotente lo
hace seguro) y usa `pandorx task import-pdd` para reconstruir el espejo.

### Ejecuciones autorizadas (ExecutionRun)

Un **ExecutionRun** es la ejecución autorizada de una revisión de tarea
congelada (ADR 0040): referencia Job, intento y lineage como valores opacos y
sobrevive a sus reintentos. Se consulta en solo lectura, sin migrar la base:

- `pandorx run show <run-id> [--json]` muestra un run; `pandorx run list
  [--task <slug>] [--json]` los lista, el más reciente primero; `pandorx task
  show <slug>` imprime el último run de la tarea.
- `pandorx pdd doctor` añade **R7**: aprobación aplicada sin run, run despachado
  sin Job, run con revisión congelada distinta de la actual y run terminal con
  Job vivo. R7 es de solo lectura, nunca migra la base y no se corrige con
  `--fix`.

Un run no promete exactamente-una-vez para efectos externos: lo incierto queda
`indeterminate` y se reconcilia leyendo el estado durable.

### Conversaciones de chat

Cada conversación se identifica por `(workspace, alcance)`: el hilo general del
workspace o el de una tarea (`ADR 0041`). Los mensajes llevan identidad de tarea
y lineage opcionales y una secuencia por sesión asignada por el store; la
identidad ausente es un estado legítimo, no un error.

- `pandorx pdd doctor` añade **R8**: sesión con payload de schema no soportado,
  mensaje de una conversación de tarea sin identidad de tarea, tarea cuyo
  `chat_session_id` no existe, handle de proveedor sin mensaje persistido y
  mensaje sin secuencia en un workspace v20. R8 es de solo lectura, nunca migra
  la base y no se corrige con `--fix`.
- El lifecycle del handle del proveedor pertenece a A45.1 y la retención o
  redacción del contenido del chat no se resuelve en A37.

### Checkpoints humanos

La respuesta a la pregunta de un Job es un comando durable ligado a su
checkpoint (`(job, step, hash de la pregunta tipada)`), con `command_id`, digest
y atribución a la cuenta OS. La misma clave devuelve el resultado guardado sin
reanudar dos veces; otra clave o un checkpoint sustituido es conflicto tipado.

- `pandorx pdd doctor` añade **R9**: pausa sin pregunta o sin `checkpoint_id` (o
  con uno que no coincide con su pregunta y paso), pausa que conserva una
  respuesta, columnas a medias y journal con actor o comando distinto de la
  fila. R9 es de solo lectura, nunca migra la base y no se corrige con `--fix`.

### Plantillas de flujo versionadas

Un `FlowSpec` declara `schema: pandorx.flow/v1` y `version`. Una versión
publicada es inmutable: para cambiarla se **copia** el archivo y se edita la
copia con una versión nueva, nunca el original. El lineage fija
`(schema, version, hash)` al crearse y reanudar exige la coincidencia exacta: una
instancia en curso conserva su versión aunque el archivo ya esté en la
siguiente, y una versión fijada que ya no está disponible falla con un error que
nombra la identidad fijada (no hay salto silencioso ni auto-upgrade).

- El manifiesto dorado de los fixtures versionados vive en
  `internal/orchestration/app/run_flow/testdata/flows/manifest.golden.json`; si
  un hash no coincide, el test dice qué versión cambió y pide publicar una nueva
  copia en lugar de editar la existente.
- Aprobar el plan de `v1` no autoriza `v2`: una versión nueva es un lineage nuevo
  y vuelve a pasar por el checkpoint humano (ADR 0043 D6, coherente con A35).
- En la reanudación delegada la plantilla se reconstruye del request, no del
  lineage (solo se guarda el pin). El caller debe conservar los campos
  originales (prompts, lentes, roles y modelos) mientras la instancia viva; el
  pin detecta la deriva pero no puede restaurar una plantilla perdida.

### Task Sizing & Delivery (S / M / L)

La Sección 1 de cada `plan.md` declara `Tamaño estimado:` y
`Estrategia de entrega:` según esta taxonomía:

- **Trivial (S)** — < 100 líneas, ejecución inline por el Orchestrator, commit atómico.
- **Estándar (M)** — 100–400 líneas, una delegación al Implementer, un Pull Request.
- **Grande (L/XL)** — > 400 líneas, descomposición en Work Units, Stacked PRs
  (`gh-stack` / chained PRs).

Un plan L/XL sin `Stacked PRs` declarado falla `pandorx plan validate`.
Por defecto (modo no estricto) las líneas ausentes se toleran por
retrocompatibilidad; con `--strict` se exigen ambas líneas.
Ver `roles/planner.md` §4 para el detalle y
`internal/orchestration/pdd_plan_validator.go` para la regla ejecutable.

Cada PR admite hasta **600 líneas de diff real**. El chequeo avisa
al superar las 400 líneas. Suma adiciones y
eliminaciones de código, pruebas y documentación desde el ancestro común
de la base y el head. Los binarios se identifican para revisión sin sumar
líneas. El umbral de planificación L/XL sigue siendo 400 líneas.

Para un stack, indica por PR la base inmediata, el objetivo, la dependencia
y la estimación. Revisa e integra en orden. Cambia la base del siguiente PR
después de integrar el anterior y vuelve a calcular su tamaño. Antes de
publicar, ejecuta `pandorx pdd pr-size --base <base-real> --head HEAD`.
El hook de publicación también aplica el chequeo si se indica
`PANDORX_PR_BASE`. En GitHub, CI toma la base real de cada PR, incluidas
las ramas intermedias.

Aprobar el plan autoriza el alcance aprobado. Antes de delegar, verifica
también la autorización humana para el encargo y la política efectiva si
usas Pandorx en modo MCP. En el checkpoint de revisión, presenta la
evidencia y espera la decisión humana correspondiente.

### Pre-flight Reality Audit (§2) & Destructive Testing Plan (§6)

Dos disciplinas de resiliencia completan el plan canónico (ver
`roles/planner.md` §4):

- La Sección 2 (`Dependencias previas`) exige una **Auditoría de Realidad
  Previa (Pre-flight Reality Audit)**: antes de planificar, el Orchestrator
  verifica las discrepancias entre el estado de tarea asumido y el codebase
  real (tipos, firmas, tablas, esquemas, cambios sin commitear en el
  working tree). Nunca asume un tipo, firma, tabla o módulo que no leyó
  en el código actual.
- La Sección 6 (`Seguridad y resiliencia`) exige un **Plan de Pruebas
  Destructivas (Destructive Testing Plan)** explícito cuando la Sección 7
  toca bases de datos, almacenamiento, máquinas de estado o concurrencia
  (archivos que matcheen `sqlite`, `bbolt`, `migration`, `schema` o
  `state.go`): validación en **sandbox efímero**, pruebas de **rollback**,
  discos en modo **read-only** y pruebas de **contención de locks** /
  **stress / concurrencia**. Con `--strict`, `pandorx plan validate`
  rechaza un plan de alto riesgo cuya Sección 6 no declare una estrategia
  concreta (`sandbox`, `ephemeral`, `destructive`, `rollback`, `stress`,
  `concurrency`, `read-only`); en modo no estricto los planes de archivo
  legacy se toleran por retrocompatibilidad.

---

## 4. Los tres roles

| Rol | Eje | Qué NO hace |
|---|---|---|
| [Orchestrator](roles/orchestrator.md) | Conversa con la persona, planifica y coordina las fases | No implementa ni aprueba su propio trabajo |
| [Implementer](roles/implementer.md) | Ejecuta el plan con TDD: RED, GREEN y refactor | No cambia contratos ni alcance sin autorización |
| [Reviewer](roles/reviewer.md) | Revisa el trabajo contra el plan y añade casos adversariales | No sustituye las pruebas automáticas ni escribe el test de aceptación |

**El Verifier de la tesis no es un quinto rol de Pandorx.** Es un evaluador
externo que ejecuta comprobaciones deterministas del código generado —por
ejemplo, en un sandbox con análisis estático y pruebas— y entrega evidencia para
el benchmark académico. No pertenece al catálogo ni al runtime del producto.
Los tres roles de producto son Orchestrator, Implementer y Reviewer. El Planner fue
un cuarto rol y se consolidó en el Orchestrator; su especificación de la fase
`plan` vive en [`roles/planner.md`](roles/planner.md).
La spec de feature vive en `pdd/tasks/<feature>.md`; el plan técnico que aprueba
la persona inicia en `pdd/plan/<work-item>.md` y continúa en el mismo documento
al moverse por las columnas canónicas. No son salidas alternativas del mismo
artefacto.
El runtime soporta estos tres perfiles. Un flow PDD persiste la salida de la
fase `plan` y pausa en `awaiting_plan_approval` antes de invocar al Implementer.
El chat expone el flujo formal con `REQ-XX: <pedido>` y con
`/planner <tarea>`, que pide el plan y corre hasta la compuerta
humana; las decisiones sobre el plan pendiente son `/planner approve`,
`/planner changes <comentarios>` y `/planner reject`;
cada acción queda vinculada a la revisión persistida vigente del lineage.
Los nombres de las fases —`/plan`, `/apply`, `/review`— no son comandos: el
comando nombra al rol, que es el que ejecuta
([`roles/orchestrator.md`](roles/orchestrator.md) §2).

El **rol es del trabajo, no de la corrida** — qué clase de tarea es, no qué CLI la
corrió. La resolución rol → runtime es del harness
([`coordination.md`](../process/coordination/coordination.md) §3.5).

### Skills y MCP por rol: mínimo necesario

Cada perfil de rol (`AgentProfile`) define explícitamente sus `SkillIDs`,
`MCPServerIDs` y, cuando se aplique, `ToolAllowlist`. No se deben asignar skills
o MCPs por acumulación: cada capability tiene que justificar qué responsabilidad
del rol habilita. El objetivo es contexto enfocado y permisos mínimos, no una
colección amplia de herramientas disponibles.

- **Orchestrator:** solo instrucciones de conversación, planificación y
  delegación necesarias para interactuar con la persona y Pandorx. MCPs solo
  para herramientas de coordinación que el flujo use; no herramientas generales
  de edición/build si no implementa código.
- **Implementer:** instrucciones de ejecución del plan y verificación del
  proyecto, más las herramientas de desarrollo requeridas por el repo. No
  incorporar skills de planificación o investigación ajenas al work item.
- **Reviewer:** instrucciones de revisión contra el plan y criterios de
  aceptación. Acceso de lectura y herramientas de pruebas/revisión; no conceder
  escritura o ejecución con efectos amplios salvo que una tarea aprobada lo
  requiera explícitamente.

Estas asignaciones son el criterio de diseño para los perfiles, no una afirmación
de enforcement completo: el modelo ya tiene los campos de IDs y allowlist, pero
la decisión sobre semántica y enforcement de allowlists vacías sigue pendiente
en [ADR 0015](../decisions/0015-delegation-mcp-server-and-global-catalog.md).
Hasta que el enforcement esté definido y comprobado, una lista vacía no debe
interpretarse como garantía de acceso denegado.

> **Nota de vocabulario.** El rol implementador se llama `Implementer`, no `Apply`.
> `apply` está tomado por el proceso que materializa configuraciones en cada agente
> ([`../process/apply/apply.md`](../process/apply/apply.md)). Son ortogonales a
> propósito.

### Modo single-provider (subagentes nativos)

`pandorx setup` ofrece la decisión de modo desde el menú de configuración, sin
mezclarla con el flujo de instalación. La decisión se persiste como
`multi_provider_delegation` (ausente equivale a habilitado). El flag
`--multi-provider=auto|yes|no` nunca pregunta: `auto` conserva el valor
guardado, mientras `yes` y `no` lo sobrescriben explícitamente.

- **Habilitado.** Se publica el servidor MCP de pandorx y el skill
  `pandorx:delegate` con su cuerpo MCP.
- **Deshabilitado.** No se publica el servidor MCP de pandorx —una entrada que
  ya existía no se borra— y `pandorx:delegate` se publica con el cuerpo de
  subagentes nativos del mismo proveedor.

El modo también decide qué ofrecen las pantallas del setup: en single-provider
el servidor MCP de pandorx no aparece en la lista de MCPs, la línea del skill de
delegación describe el cuerpo nativo, y la pantalla de delegación explica qué
hace cada opción en ese modo. Una fila que el publicador va a descartar es una
fila que miente sobre lo que el setup hace.

La autorización de delegación (`DelegationPolicy`) es una decisión distinta y
se configura desde su propia pantalla: denegarla deja la máquina sin
delegación, con los MCP y las skills elegidos publicados igual. Ninguna de las
dos pantallas de configuración publica artefactos. El flujo de instalación
guarda los destinos elegidos antes de aplicar cambios; la sincronización respeta
el modo guardado para evitar volver a publicar el MCP de pandorx en modo
single-provider.

---

## 5. El ciclo acotado

Un ciclo de corrección sin tope es un loop con persistencia. PDD hereda el tope del
motor: cada work item lleva `MaxCorrections`, medido en líneas cambiadas contra su
salida anterior, y un trabajo que lo agota termina en **`escalated`**, que es
terminal.

Los estados de corrida ya existen y son el contrato
([`internal/shared/domain/state.go`](../../internal/shared/domain/state.go)):

```text
planning → awaiting_plan_approval → implementing → reviewing → approved
                 ↑              │
                 └── correction_required ──(tope agotado)──▶ escalated
```

Los flows legacy sin Planner conservan el salto directo
`planning → implementing`. `AllowedTransition` valida cada salto y **falla
cerrado** ante cualquier par desconocido. Un flow PDD puede volver desde
`awaiting_plan_approval` a `planning` únicamente para producir una revisión
solicitada; esa revisión debe aprobarse antes de implementar.

---

## 6. De qué depende PDD

PDD no implementa capacidades. Las **usa**, y cada una tiene su propio proceso:

| Capacidad | Dónde | Qué le da a PDD |
|---|---|---|
| **Scan** | [`../process/scan/scan.md`](../process/scan/scan.md) | Qué agentes hay instalados y con qué configs |
| **Apply** | [`../process/apply/apply.md`](../process/apply/apply.md) | Materializar los roles en cada CLI |
| **Coordination** | [`../process/coordination/coordination.md`](../process/coordination/coordination.md) | Tickets, contratos, delegación, bound |

La dirección es una sola: `docs/process/` describe **cómo el harness hace X**.
`docs/pdd/` describe **en qué orden y con qué reglas se hace el trabajo**. Un
documento de proceso nunca redefine una regla de PDD, y PDD nunca describe un
mecanismo de proceso.

---

## 7. Los invariantes

Cinco reglas que ningún rol puede romper, y que cualquier documento nuevo tiene que
respetar:

1. **Nada de código sin plan aprobado.** Si el plan no existe, la respuesta es
   `plan`, no `apply`.
2. **El plan lo aprueba el humano.** El orquestador puede editarlo; no puede
   auto-aprobarlo.
3. **El contexto viaja por referencia.** Un rol recibe un path o un id, nunca el
   contenido pegado de otro rol.
4. **El ciclo tiene tope.** Sin `MaxCorrections` no hay corrección, hay loop.
5. **Una sola ruta de artefactos.** `pdd/`. Cualquier otro esquema que aparezca en
   un documento nuevo es un error de ese documento.

---

## 8. Cómo se comprueba que PDD se está usando

No es fe. Son señales observables:

1. Existe `pdd/tasks/<feature>.md` **antes** del primer commit de código.
2. Cada work item tiene un único documento en exactamente una columna; `Status:` coincide con ella.
3. La sección 8 cita los tests que corrieron; la sección 9 tiene findings con archivo y línea, no adjetivos.
4. Ningún ciclo superó su `MaxCorrections`: si lo hizo, el trabajo está `escalated`
   y alguien lo decidió.
5. El estado de cada ítem se lee de su propio documento y de `git`; no existe un índice derivado (ADR 0027).

## Compuertas determinísticas

La compuerta de alcance y la compuerta de presupuesto de diff son
determinísticas: la primera rechaza cualquier archivo modificado fuera de la
Sección 7 del plan (directorios y globs incluidos, con sus prefijos
ignorados), y la segunda rechaza cambios por encima de 400 líneas cuando no
hay una estrategia de entrega apilada declarada. Ambas miden el working tree
con `git` y nunca el texto del modelo, y fallan cerrado antes de la revisión.
La compuerta de presupuesto ignora los artefactos de pandorx (`pdd/plan`,
`pdd/progress`, `pdd/review`, `pdd/archive`, `pdd/tasks`, `.pandorx/`); un working tree que
ya estaba sucio antes de la corrida sigue contando hacia el presupuesto
(limitación conocida). La síntesis de `apply.md` reporta solo evidencia
observada: no inventa
comandos de prueba ni marca una especificación como cubierta a menos que el
implementador la declare explícitamente como hecha.

## Archivado de work items

Antes de archivar, guarda las decisiones e invariantes reutilizables con
`pandorx memory remember` desde la raíz del proyecto. Incluye el motivo y
una referencia verificable al ADR, PR o commit. Si el trabajo produjo un
hallazgo técnico aplicable a otros proyectos, guárdalo con
`pandorx knowledge remember` y la URL de la fuente verificada.

Consulta el almacén correspondiente para confirmar cada escritura y apunta
el ID y su estado en la sección 9. Para entradas de proyecto en estado
`proposed`, usa `pandorx memory review --pending`. Si el sandbox impide el acceso, solicita el permiso
previsto por el host. Si la escritura sigue bloqueada, registra en la
sección 9 qué entrada falta sincronizar, su fuente y el motivo.

El item se mueve entre columnas con `pandorx pdd move <slug> <columna>`. Antes
de integrar, el último commit del PR deja el documento en `pdd/archive/<slug>.md`
con `Status: done` y la sección 9 (`Veredicto y Cierre`) rellena. La transición
registra el movimiento con `git mv` y mantiene un único documento.

Antes de abrir el PR, ejecuta `pandorx pdd doctor` para verificar que no quedan
items obsoletos ni estados incompatibles con su columna. Con `pandorx pdd doctor
--fix` se corrigen los casos inequívocos (duplicados R2, items legacy finalizados
R3 y `Status:` incoherente R4).

El guard `pre-push` integra esta verificación: si la rama toca una columna PDD
o el legacy `pdd/active/` y el doctor reporta hallazgos, el push se bloquea. Si
la rama no toca `pdd/`, solo avisa sin bloquear.
