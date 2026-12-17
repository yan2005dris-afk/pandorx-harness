# Coordination — propuesta histórica de delegación y tablero

Proceso: **cómo un agente orquestador delega trabajo a otro agente sin encadenar
prompts, y cómo ese trabajo se modela como ticket con estado propio.**

Estado: **propuesta histórica, supersedida el 2026-12-04.** Este documento
describe un diseño previo y no el comportamiento actual. Pandorx retiró su
servidor MCP y su CLI ya ofrece delegación, estado y espera de trabajos. Los
MCP externos se configuran directamente en cada agente y no dependen de este
proceso. Las secciones sobre tools y `pandorx mcp` se conservan como historial;
no son instrucciones vigentes. Para el comportamiento actual, consulta
[`pdd/tasks/cli-only.md`](../../../pdd/tasks/cli-only.md) y el [README](../../../README.md#external-mcp-servers).

> **Nota de alcance.** "Agente" es un eje, no una cosa: el **runtime** (qué CLI
> corre: claude, codex, agy, pi) y el **rol** (qué instrucciones tiene:
> orchestrator, implementer, reviewer). El orquestador puede ser cualquiera de
> los runtimes; ver §3.5.

Documentos relacionados:

- [`../scan/scan.md`](../scan/scan.md) — detección de agentes instalados
- [`../scan/capabilities.md`](../scan/capabilities.md) — qué significa la misma
  capability en cada agente
- [`../apply/apply.md`](../apply/apply.md) — cómo pandorx coloca las
  configuraciones en los agentes
- [`../../../pdd/tasks/pandorx-agent-platform.md`](../../../pdd/tasks/pandorx-agent-platform.md)
  — la dirección de producto que esto implementa

---

## 1. Qué resuelve este proceso

Hoy pandorx encadena prompts: el motor de flow renderiza el prompt del step
siguiente **pegando el output del step anterior**, y así hasta el final.

Eso tiene tres problemas:

1. **El output viaja como string.** El contexto del implementador crece con el
   tamaño del plan, y el plan se pierde de forma lossy en el paso.
2. **El orquestador no puede delegar.** Hoy el orquestador es un step del flow,
   no un agente que puede llamar a otro agente. Si el orquestador es Claude y la
   implementación la quiere hacer Antigravity, no hay forma de decirlo: el flow
   lo decide por `provider_ref`.
3. **No hay unidad de trabajo.** El estado vive en la lineage, que es una corrida
   completa. No hay un ticket que pueda estar en `todo` mientras otro está en
   `code review`.

Este proceso propone el modelo que resuelve los tres: **el orquestador delega
por herramienta, el contexto se pasa por referencia, y el trabajo es un ticket
con estado propio.**

---

## 2. El modelo actual

Todo verificado en el código el **2026-10-19**.

### 2.1 La state machine ya existe

`internal/shared/domain/state.go:38`:

```go
StatePlanning           State = "planning"
StateAwaitingPlanApproval State = "awaiting_plan_approval"
StateImplementing       State = "implementing"
StateReviewing          State = "reviewing"
StateCorrectionRequired State = "correction_required"
StateApproved           State = "approved"
StateEscalated          State = "escalated"
StateInvalidated        State = "invalidated"
```

`AllowedTransition(from, to)` valida cada salto y falla cerrado ante cualquier
par desconocido. `Lineage.Transition(to)` la usa
(`internal/orchestration/domain/lineage.go:233`).

### 2.2 La lineage es el registro

`Lineage` (`internal/orchestration/domain/lineage.go:35`) es una cadena ordenada
de `StepRecord`. Cada `StepRecord` (`internal/orchestration/domain/receipt.go:69`)
es **inmutable** y lleva:

| Campo | Para qué |
|---|---|
| `StepID`, `ParentStepID`, `Sequence` | el árbol de steps y su orden |
| `Kind` | `orchestrator`, `implementer`, `lens`, `correction` |
| `Provider`, `Model` | quién ejecutó |
| `PromptHash`, `OutputHash` | la cadena de custodia |
| `Output` | el texto produced |
| `TokensIn/Out`, `CostUSD`, `DurationMs` | costo |
| `Findings` | solo en los steps de review |

`Finalize()` solo corre desde un estado terminal y produce el `Receipt`.

**La lineage hoy es una cadena, no un árbol.** `AppendStep` valida que el
`ParentStepID` sea el paso **anterior** y que el `Sequence` sea el siguiente:

```go
if s.ParentStepID != expectedParent { … }
if s.Sequence != expectedSeq { … }
```

O sea: **dos implementaciones en paralelo no se pueden representar hoy**. El
segundo branch tendría que esperar al primero. El modelo de tareas paralelas
(§4) necesita una de estas dos cosas:

- **Una lineage por rama**, con una lineage padre que las agrega. La lineage
  sigue siendo una cadena; la composición vive en otro lado.
- **Relajar `AppendStep`**: que el parent pueda ser cualquier step ya
  registrado y que el `Sequence` sea por rama.

La segunda es más fiel al modelo, y el `Kind` ya está preparado: `orchestrator`,
`implementer`, `lens`, `correction` son exactamente los roles que un árbol
dinámico produciría.

### 2.3 El prompt injection es el punto a atacar

`internal/orchestration/application/run_flow/run_flow.types.go:74`:

```go
type renderContext struct {
	Task           string
	PreviousOutput string   // ← el output del step anterior, pegado en el prompt
	Vars           map[string]string
	Lens           domain.Lens
}
```

`renderPrompt(step.PromptTemplate, rc.toMap())` arma el prompt con eso. Y
`runCorrection` además inyecta `reviewer_feedback` en el mismo contexto.

Ahí están los dos puntos de acoplamiento que este proceso quiere reemplazar.

### 2.4 El escenario real: un solo chat

El objetivo de pandorx no es un tablero con dispatcher. Es **un chat con Claude
como orquestador**, que lanza a otro agente a implementar. Bajo esa premisa, la
mayor parte de este documento sobra:

| Pieza | ¿Hace falta? | Por qué |
|---|---|---|
| **Servidor MCP con `delegate`** | ✅ **Sí** | Es el punto de integración: Claude necesita una tool para correr `agy` o `codex`. Y mantiene la provenance, porque pandorx sella el `StepRecord` |
| **Sellar el `StepRecord`** | ✅ **Sí** | Es el producto: receipt, costo, hashes |
| **Streaming de progreso** | ✅ Sí | `agy --output-format stream-json` → notifications MCP |
| **Artifact chaining** | ⚠️ Depende | En un solo chat el orquestador ya tiene el plan en su contexto. La referencia solo vale si el implementador puede leer el store |
| **Tablero + dispatcher** | ❌ **No, para delegar** | Claude **es** el dispatcher. El tablero no coordina la delegación |
| **`pandorx tick`** | ❌ No | Claude dispara |

**Pero el tablero vuelve por otro motivo**, y es el que impone la tesis: cuando
el trabajo se parte en **varias tareas en paralelo**, el **grafo de tareas es el
artefacto** —el plan explicable—, y un grafo necesita estar persistido, ser
consultable y tener estado por nodo.

> **El tablero no es una cola de trabajo: es el plan persistido.**

> **El chat corre en una sesión abierta.** La conversación con la persona no es
> un prompt suelto: corre en **una sesión por chat**, con el identificador
> persistido en el store del workspace (ADR 0013). El orquestador recuerda, el
> hilo sobrevive al cierre del chat y cada turno queda con su provenance
> (provider, modelo, tokens, costo).

### 2.5 Lo que no existe

| Falta | Estado |
|---|---|
| **Servidor MCP expuesto** | No existe. `pandorx capability mcp-server` solo *administra* configs de MCP; no hay `mcp serve` |
| **Entidad Task / Ticket** | No existe. `Lineage.Task` es un `string` |
| **Bucket de tareas** | No existe. Hoy: `lineages`, `skills`, `mcp_servers`, `agent_profiles` |
| **Dispatcher** | No existe. El orden lo fija `steps[].depends_on` del flow spec |
| **Adapters de provider** | Sí existen: `claude`, `antigravity`, `gemini`, `mock` |

---

## 3. Las tres decisiones

### 3.1 El orquestador delega **a través de** pandorx

**Decisión.** Pandorx expone un servidor MCP. El agente orquestador —Claude, o
cualquiera— llama una herramienta; pandorx despacha al provider correcto y
sella el `StepRecord`.

**La alternativa y por qué se descarta.** Si el orquestador llama al otro agente
por su cuenta —un MCP server que envuelva a `agy`—, el trabajo ocurre **fuera**
de pandorx. pandorx no puede sellar un `StepRecord` con su output, su costo y sus
hashes. La lineage queda con un hueco, y con ella el `Receipt`. Eso rompe la
garantía central del producto.

> **Regla: el orquestador pide una herramienta; no saltea a pandorx.**

El beneficio es doble: el orquestador deja de inyectar prompts (pide una
herramienta, no arma un string) **y** la provenance queda intacta porque el
trabajo sigue pasando por el motor que sabe sellar.

### 3.2 El contexto se pasa por referencia, no por contenido

**Decisión.** El prompt de un step lleva **direcciones** —un `parent_step_id`, un
path, un id de ticket—, no el contenido del paso anterior. El agente que
necesita el contenido lo lee del store por API.

Lo que hace falta ya está a medias:

- `StepRecord.ParentStepID` existe.
- `StepRecord.Output` se persiste.
- El `OutputHash` da la cadena de custodia.

Lo que hay que cambiar es el render: `renderContext.PreviousOutput` deja de
rellenarse con el texto y pasa a ser una referencia.

**Consecuencias:**

- El contexto del implementador deja de crecer con el tamaño del plan.
- El plan queda **en el store, versionado y auditable**, en vez de disuelto en un
  prompt.
- Un segundo agente puede leer el mismo artefacto sin que el primero lo "pase".

**El riesgo y su mitigación.** Si el implementador no recibe el contenido, tiene
que saber ir a buscarlo. Un prompt mínimo sin dirección es un implementador
perdido. Por eso el prompt mínimo tiene que llevar: **qué** leer (id), **dónde**
(store), **para qué** (el objetivo del step). La regla es: *direcciones siempre,
contenido nunca*.

### 3.3 El trabajo es un ticket — y ya hay una implementación en vuelo

**Lo que ya está construyéndose** (PRs #33, #34, #35, #36, #37, contexto
`internal/project/`):

| Concepto | Tipo | Qué es |
|---|---|---|
| **Bitácora de trabajo** | `WorkLogEntry` | Append-only. `ID`, `Seq` (monotónico, del contador del store — **nunca del reloj**), `Kind` (`task`, `decision`, `plan`, `change`, `blocker`, `note`), `Title`, `Body`, `Files`, `Tags`, `Status`, `CreatedAt` |
| **Estado del proyecto** | `ProjectState` | `Phase` (**texto libre**, "en las palabras del proyecto, no una enumeración fija"), `Summary`, `LastWorkSeq` (el puntero de reanudación), `OpenWorkIDs` |
| **Estados del trabajo** | `WorkStatus` | `open`, `in_progress`, `done`, `blocked` |
| **Las 8 etapas** | `project_memory/decisions/stage:01..08` | Siempre resueltas, con **procedencia** por etapa: `user`, `derived`, `confirmed` |
| **Inyección al orquestador** | `internal/project/application/profile/` | El perfil del proyecto entra en el primer prompt del orquestador, con espejo humano en `.pandorx/MEMORIES.md` |
| **Bloque gestionado** | `internal/project/adapters/mirror.go` | Escribe un bloque entre marcadores en `AGENTS.md`, lo reemplaza si ya está, y **deja intacto** un archivo sin los marcadores |

**Y hay una decisión de diseño que este proceso habíaProposed al revés.** El
`Phase` del proyecto es **texto libre**, no un enum. La separación que hace el
código es explícita en el propio comentario del tipo:

> *"It is not the state of a run: the execution states of a flow (planning,
> implementing, reviewing, approved) belong to the lineage, and they say where
> one run is. This says where the project is, across sessions."*

O sea: **los estados de corrida quedan en la lineage, y el proyecto habla en sus
propias palabras.** Es la misma separación que este documento proponía —el
registro es la lineage, la vista es el estado del proyecto— pero con el enum
**más chico**, que es mejor: un proyecto real no tiene siempre una fase que
encaje en una taxonomía fija.

> **Regla: el estado del proyecto es texto libre con un `WorkStatus` encima. La
> lineage sigue siendo el registro append-only con sus estados de corrida.**

**Lo que sigue verde y este proceso propone:**

| Falta | Por qué |
|---|---|
| **`Contract`** en la entrada de trabajo | Sin contrato no hay partición paralela: el orquestador no puede crear la task siguiente sin el resultado |
| **`DependsOn`** | El work log es plano y append-only; no hay grafo. Sin grafo no hay "vincular" esperando a "usuarios" y "empresas" |
| **`MaxCorrections`** | El tope de correcciones no está en la entrada de trabajo |

El `WorkKind` que ya existe (`task`, `decision`, `plan`, `change`, `blocker`,
`note`) es más rico que un `Task` con un estado: **la bitácora mezcla el
trabajo con las decisiones que lo justifican**, y esa mezcla es justo lo que
permite que una sesión retome donde la anterior paró.

### 3.4 El modelo de Pi: foreground, background y la autorización

`pi-subagents` —el paquete npm que extiende el CLI Pi— resuelve la delegación
con tres piezas que pandorx puede copiar. Verificado contra su README el
2026-10-19.

**Foreground vs background.** *"Pi is the parent session. A subagent is a focused
child Pi session with its own job."* Un hijo **foreground** corre como sesión
dentro del proceso padre y streamea la conversación; uno **background** corre en
un runner detached que sigue trabajando y **se consulta después**. Es el
bloqueante vs asíncrono, ya resuelto por la plataforma.

**La autorización para delegar.** Las sesiones frescas no exponen el schema
completo de la tool: exponen un loader chico (`subagents_enable`), y el schema
completo (`subagent`) queda disponible en el request siguiente del modelo. La
regla escrita en su documentación es:

> **Complexity alone does not authorize delegation.**

Delegar exige que el pedido o las instrucciones lo autoricen, y el costo de
contexto de la tool se paga solo cuando se va a usar. Eso es gobernanza, y es
el tipo de garantía que la tesis necesita.

**Los roles vienen con catálogo.** Siete roles built-in: `scout`, `researcher`,
`evidence-auditor`, `worker`, `reviewer`, `oracle`, `delegate`. Cada uno con un
trabajo definido. `worker` está definido como *"Implementation work. Edits
files, validates, escalates unapproved decisions instead of guessing"* — el
`escalated` del kanban, como comportamiento del rol y no como convención del
motor.

### 3.5 Pi separa dos ejes, y el rol es el que resuelve el runtime

| Eje | Qué varía | Ejemplos |
|---|---|---|
| **Runtime** | qué CLI corre | claude, codex, agy, pi |
| **Rol** | qué instrucciones tiene | orchestrator, implementer, reviewer, scout |

El subagente de Pi varía el **segundo** eje: es el mismo CLI con otro rol. La
delegación entre runtimes —un agente lanza a otro— varía el **primero**, y eso
**no es un subagente**: es **invocar otro proceso**. Por eso necesita un
transporte (MCP) y no una tool de subagente.

**Pero el modelo se arma como Pi: el llamador no elige el runtime.** La tool
recibe un **rol**, y el rol resuelve el runtime:

```text
delegate(role="implementer", task="…")
        │
        ├─ rol "implementer" → AgentProfile{Provider, Model, SkillIDs, MCPServerIDs}
        ├─ Provider  → el runtime (antigravity)
        ├─ Model     → el modelo
        ├─ SkillIDs  → la instrucción del rol + las capabilities
        └─ se materializa y se corre
```

**El rol de Pi es el `AgentProfile` de pandorx.** El tipo ya existe, con
`Provider`, `Model`, `ProviderDefaults`, `SkillIDs`, `MCPServerIDs` y
`ToolAllowlist`. Y la instrucción del rol —"hacé esto, delegá, revisá"— es una
**skill** del perfil: por eso publicar el orquestador como skill no era un
atajo, era el encaje natural.

El materializador que ya existe (`providers/claude/materializer.go`) hace
exactamente esto: toma un `CapabilityRecords{Profile, Skills, MCPServers}` y
produce el render para el provider. **La maquinaria del rol ya está
construida.**

Lo que cambia respecto de Pi: en Pi el rol corre en el mismo runtime del padre.
En pandorx el rol **declara** su runtime, y el padre puede ser cualquiera. En
un flow, el `provider_ref` del step **pisa** el default del rol — así la tesis
puede comparar tres modelos sobre la misma tarea.

**El catálogo de roles, como el de Pi.** Los siete built-in de `pi-subagents`
son un buen punto de partida, y tres de ellos ya existen en el estado machine
de pandorx:

| Rol de Pi | Equivalente en pandorx | Estado | Para qué |
|---|---|---|---|
| `worker` | `implementer` | **en el catálogo** | Implementar. *"escalates unapproved decisions instead of guessing"* → el estado `escalated` |
| `reviewer` | `reviewer` | **en el catálogo** | Revisar contra el task/plan, tests y casos límite |
| — (la sesión padre de Pi) | `orchestrator` | **en el catálogo** | Conversar con la persona, coordinar y delegar. En Pi el orquestador es la sesión padre; en pandorx es un rol más, porque el padre puede ser cualquiera |
| `planner` | `orchestrator` (consolidado) | **absorbido por el orchestrator** | Convertir el pedido acordado en un plan técnico verificable; el flow pausa para aprobación humana |
| `scout` | — | candidato | Reconocimiento rápido del código: archivos, entradas, flujo, riesgos |
| `oracle` | — | candidato | Segunda opinión antes de actuar; desafía supuestos sin editar |
| `evidence-auditor` | — | candidato | Verifica que los claims externos estén soportados por sus fuentes |
| `researcher` | — | candidato | Investigación web/docs con fuentes |
| `delegate` | — | descartado | El delegate de Pi se define *relativo a la sesión padre*, y un rol estático no puede expresar esa relación |

**Los tres perfiles del catálogo** (`orchestrator`, `implementer`,
`reviewer`) están soportados por el runtime. Los flows PDD ejecutan la fase
`plan` con el Orchestrator (que absorbió al Planner), persisten el plan en un checkpoint que espera una decisión humana y
solo entonces continúan con Implementer y Reviewer. El verificador determinista
del sandbox pertenece a la evaluación de la tesis: no es un perfil ni una
herramienta de delegación de Pandorx.

Los perfiles corresponden a las fases de la state machine y son los roles que
un step del flow puede declarar; un test ata ambas cosas. Los flows anteriores
sin paso de plan conservan su transición legacy hacia `implementing`.

Los roles exploratorios `scout` y `oracle` son candidatos adicionales, no parte
del conjunto base de tres roles PDD: **el primero evita que el orquestador
implemente sin entender, el segundo evita que actúe sin cuestionar.** Son
capacidades opcionales, distintas de la fase `plan`.

El `delegate` de Pi queda descartado a propósito: un rol es un contrato
estático —runtime, modelo, capabilities—, y el delegate de Pi se define
relativo a la sesión padre, una relación que un contrato estático no puede
expresar. Si alguna vez hace falta, es una tool, no un rol.

**Cómo se instalan.** Los roles que pandorx shippea se instalan en el catálogo
con una orden, y la orden nunca pisa un rol curado:

```bash
pandorx capability profile seed --global
```

El catálogo global es el piso de la máquina: un rol de proyecto le gana al
global, así que un rol curado en el proyecto manda sobre el que shippea
pandorx, sin tocar el catálogo de la máquina.

### 3.6 MCP Tasks: el primitivo estándar para lo asíncrono

El protocolo MCP tiene una primitiva de task: un tool call devuelve un id de
task y el estado se consulta con la API de Tasks. `pi-mcp-adapter` la soporta
—con `"protocolVersion": "auto"`—, y el MCP nativo de Pi no.

Si `delegate` se implementa como **MCP Task**, el "devuelve el ticket y sigue"
deja de ser una convención propia y pasa a ser el estándar:

```text
Claude → delegate(role, task)   → { task_id: "T-3" }     (inmediato)
Claude → tasks/get("T-3")       → { state: "in_progress" }
Claude → tasks/result("T-3")    → { output, usage, receipt }
```

Con el ticket persistido en bbolt como backing, el Task del protocolo y el
`Task` del dominio son la misma cosa con dos vistas.

---

## 4. El tablero

### 4.1 La entidad Task

**La task ES una entrada del work log.** El log es append-only y ya existe; el
tablero es ese log leído como tablero. No hay un bucket `tasks` al lado: una
entrada por task y un log por proyecto es una sola verdad, y el ticket nunca
reescribe la lineage.

```text
Entrada del work log
├── ID, Seq, Kind, Title, Body
├── Status          ← el estado del trabajo, no el de la corrida
├── Files, Tags
├── DependsOn       ← los IDs de las entradas que espera
├── Contract        ← la interfaz de entrada y salida (§4.2)
└── Role            ← el rol que debe hacer el trabajo
```

**El rol es del trabajo, no de la corrida.** Dice qué clase de trabajo es —y
por lo tanto qué clase de agente lo hace—, no qué runtime lo corrió. Es lo que
la delegación resuelve: `delegate(role="implementer")` busca el rol en el
catálogo y de ahí sale el runtime y el modelo. Por eso el rol vive en el
ticket y el provider asignado no.

**El estado de una corrida tampoco vive acá.** `Status` dice si el trabajo
sigue abierto; el estado de la corrida —planning, implementing, reviewing,
approved— es de la lineage, y la entrada no lo copia. El ticket es la vista y
la lineage es el registro.

Lo que la entrada todavía no tiene, y que no debería tener:

- `AssignedTo`: qué provider tomó el trabajo. Es de la corrida.
- `LineageID`: la corrida, una vez que arrancó. Es de la corrida.
- `Attempt`: los intentos de corrección. Son de la corrida.

El `MaxCorrections` es la excepción que §4.5 explica: ese presupuesto **se
hereda** al ticket, porque el trabajo que se hace en el tablero tiene que
traer su propio tope.

### 4.2 El contrato: lo que habilita el paralelismo

Una task declara **qué entra y qué sale**, antes de que corra nada. Es el
mecanismo del contrato OpenAPI de la tesis, y es lo que permite partir el
trabajo:

```text
usuarios   → entrada: CreateUsuarioRequest   salida: Usuario
empresas   → entrada: CreateEmpresaRequest   salida: Empresa
vincular   → entrada: (usuarioId, empresaId)  salida: Vinculo
            depende de: usuarios, empresas
```

Como los contratos existen antes de la ejecución, el orquestador puede **crear
las tres tasks de una vez** y lanzar las dos primeras en paralelo. La tercera
espera a las dos. El plan es explicable, y es un artefacto — no una
conversación que se pierde al cerrar el chat.

### 4.3 Bloquear o no: es una propiedad de la task, no del sistema

| | Qué decide |
|---|---|
| **La dependencia** (`DependsOn`) | Qué puede correr en paralelo |
| **El bloqueo** | Si el **orquestador** necesita el resultado ahora para decidir el siguiente paso |

Con contratos, la mayoría de las veces **no hace falta bloquear**: al
orquestador le alcanza el contrato para crear la task siguiente, y puede seguir
planificando mientras la implementación corre. Bloquear es la excepción — cuando
la siguiente decisión depende del *resultado* y no del *contrato*.

Es la distinction de la tesis: el plan se ejecuta contra contratos, no contra
prompts pegados.

### 4.4 Quién mueve el ticket: el dispatcher

Con chaining, pandorx sabe el orden porque lo declara el flow spec
(`steps[].depends_on`). Con un tablero, **si nadie despacha, nadie arranca**.

Hace falta un dispatcher, y son dos opciones:

| Opción | Cómo | Cuándo |
|---|---|---|
| **Proceso de pandorx** | `pandorx tick` recorre los tickets elegibles y despacha | Cuando el tablero es la fuente de trabajo |
| **Pull desde el orquestador** | herramienta MCP `next_task(role)` | Cuando el orquestador es quien empuja |

**Se eligió el pull.** El servidor MCP ya es la superficie de delegación y el
orquestador ya es un cliente de él; un proceso en background es un tipo de cosa
que pandorx no tiene. Y el orquestador es quien dice cómo avanzar: pide el
trabajo, lo delega, y el log registra la entrega.

La regla de elegibilidad queda entera, y las dos mitades viven en lugares
distintos: el trabajo abierto y las dependencias cumplidas se derivan del log
(son del tablero), y el rol que resuelve contra el catálogo con un provider
disponible es del despachador (que es quien sabe qué providers corre).

La regla de elegibilidad: el trabajo está abierto —la columna `todo`—, todas
las entradas que espera están `done`, y hay un rol para el que haya un provider
disponible. Las dos primeras se derivan del log; la tercera necesita el
catálogo de roles, y por eso es del despachador y no del tablero.

Nada de esto **bloquea** al sistema: bloquear es una decisión de quien
necesita el resultado ahora (§4.3).

### 4.5 El presupuesto se hereda, no se pierde

Este es el riesgo real de un tablero, y el motivo por el que la state machine
no se toca:

> **Un tablero mutable con agentes que leen y escriben puede iterar sin fin.**

Hoy el ciclo de corrección está acotado: `correction_required` → correction →
review, con un tope. `runCorrection` mide las líneas cambiadas contra el output
anterior. La definición unificada de "línea cambiada" (`CountChangedLines`) es el
costo de un parche: líneas añadidas más líneas eliminadas (diferencia simétrica
entre los conjuntos de líneas no vacías). Ese **budget tiene que pasar al ticket**
(`MaxCorrections`), y un ticket que lo agota pasa a `escalated` —que es un estado
terminal que ya existe.

Sin ese tope, el tablero es un loop con persistencia.

**Ya está.** El ticket lleva el tope de su ciclo de corrección, medido en
líneas cambiadas —la misma unidad que cuenta el motor—, y la lineage del
trabajo delegado registra el tope que estaba en vigor. `next_task` le entrega
el tope al orquestador junto con el trabajo: el trabajo viaja con su cota, no
sólo con su descripción.

Y el trabajo delegado **sí** tiene review detrás (§5.3): el rol `reviewer`
del catálogo revisa la salida del rol que hizo el trabajo, y las correcciones
que la review pide consumen el tope del ticket. Un ticket que agota su tope
termina en `escalated`, que es terminal.

---

## 5. Pandorx como servidor MCP

### 5.1 La superficie

| Tool | Qué hace |
|---|---|
| `next_task(role)` | devuelve el próximo ticket elegible para ese rol |
| `delegate(role, task)` | corre el perfil del rol con el task. El rol resuelve runtime, modelo y capabilities |
| `task_status(task_id)` | estado, findings, lineage |
| `task_update(task_id, state, note)` | el agente reporta una transición |

Cada invocación produce un `StepRecord` y, al cerrar, un `Receipt`.

**El workspace se resuelve de forma explícita.** El servidor MCP decide qué
catálogo de roles es la autoridad a partir del workspace, y el SDK de MCP no
le pasa el `cwd` al cliente: el workspace que ve pandorx es el del cliente MCP,
no el del proyecto donde la persona trabaja. Por eso el workspace se resuelve
antes de abrir nada, de tres capas y de mayor a menor:

| Capa | Origen | Valor |
|---|---|---|
| 1 | `flag` | `--workspace <dir>` |
| 2 | `env` | `PANDORX_WORKSPACE` |
| 3 | `cwd` | el directorio de trabajo del proceso |

Una capa que no declara nada deja pasar a la siguiente. El valor se resuelve a
una ruta absoluta con los symlinks evaluados, y un directorio declarado que no
existe —o que no es un directorio— es un **error**, no una degradación
silenciosa al CWD: si la persona declara un workspace, el servidor no delega en
silencio en otro.

Una sola resolución gobierna las tres cosas que dependen del workspace: la
ruta de la base del proyecto (`storage.ProjectDBPath(workspace)`), el
`WorkspaceDir` de la ejecución —donde se materializa el ticket— y la política
de delegación por proyecto (`<workspace>/.pandorx/delegation.json`). La
resolución se cachea: ninguna tool puede observar un catálogo resuelto desde el
workspace equivocado.

**El servidor lo dice.** Escribe en **stderr** una línea con el workspace
resuelto, su origen (`flag`, `env` o `cwd`), la ruta de la base del proyecto
que abrió y cuántos roles salieron de cada capa; cuando el workspace no
aporta ningún rol, la línea lo dice. `list_roles` informa además la capa de
cada rol: `"workspace"` o `"global"`. Los campos que ya existían no cambian
de nombre, de tipo ni de significado.

**El ámbito de proyecto es lo que arregla el `cwd`.** Con la entrada del
servidor en el archivo del proyecto —`.mcp.json` para mcode y Claude Code,
`.codex/config.toml` para Codex, `opencode.json` para opencode— el cliente lo
arranca con el `cwd` del proyecto, y pandorx resuelve el workspace por CWD.
La entrada es `pandorx mcp stdio`, sin ruta absoluta y sin secretos, así que
se puede compartir en git. En el ámbito de usuario el cliente arranca el
servidor con el `cwd` del home, y el workspace se resuelve mal.

### 5.2 El provider ya emite eventos: no hay que inventar un bus

Los dos providers tienen superficie de eventos **nativa**, y eso cambia el
diseño: pandorx no necesita fabricar un bus de eventos, consume el del provider.

**Antigravity** (`antigravity.google/docs/cli/headless`):

```bash
agy -p "..." --output-format json         # un objeto JSON al terminar
agy -p "..." --output-format stream-json  # NDJSON: progreso, tools, token usage
agy remote-control start                  # daemon headless siempre vivo
```

**Codex** tiene `codex exec` para una corrida no interactiva, `codex app-server`
(JSON-RPC sobre stdio, con notifications) y `codex remote-control` (experimental).

O sea: un step de pandorx puede **consumir el stream de eventos del provider
mientras corre**, y eso alimenta las notifications MCP del `delegate`.

### 5.3 El contrato de `delegate`

```json
{
  "name": "delegate",
  "description": "Delega trabajo a un rol del catálogo. El rol resuelve el runtime, el modelo y las capabilities.",
  "inputSchema": {
    "type": "object",
    "properties": {
      "role": { "type": "string", "description": "orchestrator | implementer | reviewer | scout | oracle | …" },
      "task": { "type": "string", "description": "El trabajo a realizar." }
    },
    "required": ["role", "task"]
  }
}
```

**Solo `role` y `task`.** El llamador no nombra el runtime, ni el modelo, ni
la lineage, ni un binario: el rol resuelve el runtime y el modelo, y el
servidor solo corre los providers que recibió. El SDK deduce
`additionalProperties: false`, así que un cliente que nombre algo más recibe un
`unexpected additional properties` en vez de que su nombre se ignore en
silencio.

El `contract` y el `mode` del contrato original llegan con el render por
referencia (T7) y con el trabajo asíncrono: una tool que anuncia un campo que
no hace nada miente sobre su superficie.

**La resolución del rol, paso a paso:**

```text
delegate(role="implementer", task="…")
  │
  ├─ 1. buscar el perfil del rol en el catálogo de PROYECTO
  │      <repo>/.pandorx/pandorx.db → bucket agent_profiles
  │
  ├─ 2. si no está, buscar en el catálogo GLOBAL
  │      ~/.pandorx/capabilities.db → bucket agent_profiles
  │      └─ si tampoco está → error tipado: "rol desconocido"
  │
  ├─ 3. fusionar con precedencia PROYECTO > GLOBAL
  │      - Provider, Model: los del proyecto si están
  │      - SkillIDs, MCPServerIDs: unión, proyecto primero
  │
  ├─ 4. materializar  (ya existe: materializeCapabilities)
  │
  └─ 5. ejecutar y sellar el StepRecord
```

**La lineage de la delegación.** Cada delegación abre su propia lineage: el
servidor no puede saber a qué flow pertenece el llamador, y un cliente que
nombrara una lineage estaría nombrando el registro en el que escribe. Cuando
la delegación falla, el step nunca se agrega —primero se sella— y la lineage
queda `invalidated`, sin estado a medias.

**La delegación tiene review detrás.** El trabajo delegado no es un step
suelto: es una corrida. El rol que hace el trabajo corre, y después el rol
`reviewer` del catálogo lo revisa con los cuatro lentes, un step sellado por
lente. Si la review pide correcciones, el rol que hizo el trabajo las hace —
un step `correction`, con sus líneas cambiadas medidas contra la salida
anterior— y la review vuelve a correr. El ciclo termina en `approved`, o en
`escalated` cuando la review encuentra algo crítico o cuando el tope del
ticket se agota.

La review no es opcional: sin ella, el tope del ticket viajaría a ninguna
parte y la delegación sería un step que nadie miró. Por eso un catálogo sin
rol `reviewer` **rechaza** la delegación en vez de entregarla sin revisar, y
por eso el rol que hace el trabajo no puede revisarse a sí mismo.

El trabajo viaja por referencia también en la review: la salida del rol se
materializa a un archivo (`<workspace>/.pandorx/outputs/<step>.md`) y el
prompt de la review dice **qué leer y dónde**, no pega el contenido. La
materialización es necesaria porque el store que guarda la lineage es un
archivo que el agente no puede leer mientras el servidor lo tiene abierto
(bbolt toma un lock exclusivo).

La misma maquinaria de review y de corrección que usa el flow —el paso por
lente, la decisión del estado terminal, el feedback agregado y la corrección
que lo responde— es la que usa la delegación. Lo que la delegación no tiene
es el orquestador: el plan del trabajo delegado es el ticket que dice qué
hacer, así que la corrida arranca en la implementación.

**El sello ata el input.** El `PromptHash` del step es el hash del trabajo que
recibió, no una constante: en un flow, el hash de la salida del step anterior;
en una delegación, el hash de la tarea. Un step sellado prueba qué trabajo
recibió, y no solamente que corrió un prompt.

> **Precedencia: proyecto > global.** El catálogo global es el piso; el del
> proyecto lo overridea. Un rol que existe en los dos es el del proyecto con las
> capabilities de ambos.

**Cada catálogo exige que sus propias referencias existan.** Un catálogo no
acepta un rol que referencie una capability que no tiene. Así, un rol de
proyecto referencia capabilities de proyecto y un rol global referencia
capabilities globales, y la fusión es lo que permite que ambos apliquen a la
vez. El `ToolAllowlist` es la excepción: es una restricción, así que el del
proyecto **reemplaza** al global en vez de ampliarlo.

**Por qué el orden de búsqueda empieza por el proyecto.** El catálogo de
proyecto ya existe (`agent_profiles` en bbolt). Con ese orden, `delegate` es
**usable antes de que el catálogo global exista**: los roles que el usuario
definió en su proyecto funcionan de una. El catálogo global es la capa que
después aporta los roles transversales, no un prerrequisito.

### 5.4 La autorización para delegar

Pi no expone la tool de delegación en sesiones frescas: expone un loader chico
(`subagents_enable`), y el schema completo queda para el request siguiente. La
regla escrita es *"Complexity alone does not authorize delegation"*.

MCP tiene el mecanismo equivalente: **`notifications/tools/list_changed`**. El
servidor puede agregar y quitar tools en caliente. Entonces:

- El servidor expone `delegate` **solo cuando la delegación está autorizada** —
  por las instrucciones del proyecto, por el perfil, o por un pedido explícito.
- Sin autorización, `delegate` no está en `tools/list`, y un modelo que no la
  tiene no la puede pedir.
- La autorización se persiste, para que la decisión de una sesión no se pierda
  en la siguiente.

**Cómo está implementado.** La autorización son dos archivos, no un registro del
catálogo de capabilities: el catálogo tiene su schema fijo por el ADR 0015, y
una decisión de confianza le pertenece a la persona que la tomó.

| Scope | Archivo | Qué decide |
|---|---|---|
| máquina | `~/.pandorx/delegation.json` | la confianza de la máquina, en todos sus proyectos |
| proyecto | `<proyecto>/.pandorx/delegation.json` | si este proyecto restringe la delegación |

```bash
pandorx delegation allow --global --reason "la máquina confía en este agente"
pandorx delegation status
```

**Una negativa gana.** La negativa de la máquina le gana a la permiso del
proyecto —la máquina es la confianza de la máquina y un proyecto no la levanta—
y la negativa del proyecto le gana al permiso de la máquina, porque el proyecto
es el scope más específico. **La política de proyecto nunca autoriza por sí
sola**: solo restringe sobre la política de máquina, así que un
`.pandorx/delegation.json` versionado en un repositorio no puede autorizar la
máquina. Una política ausente no autoriza nada: la delegación está denegada
hasta que alguien diga lo contrario.

**Saltarse la pausa de revisión también es una decisión de máquina.** El
checkpoint humano solo se omite con `pandorx delegation allow --global
--auto-review`; una política de proyecto no lo levanta.

**El server relee la decisión mientras corre**, y el SDK notifica
`notifications/tools/list_changed` a las sesiones conectadas: una decisión
tomada con el server arriba llega a los agentes que ya están hablando con él,
sin reconectar.

**Y el server falla cerrado**: una autorización que no se puede leer no es una
autorización, y una llamada a `delegate` sin autorización se rechaza igual,
aunque la tool estuviera en la lista.

Eso convierte la regla de Pi en un invariante del servidor, no en una
convención del prompt.

### 5.5 Seguridad: esto es una superficie de ejecución

**Un servidor MCP que lanza binarios de provider es ejecución de código
remota**, aunque el cliente sea local. Eso lo pone en `Risk: item 2 (security)` y
`item 5 (delivery/environment)`, y por lo tanto exige verificador independiente
antes de entregarse.

Controles mínimos:

- **Bind a localhost**, con una **IP literal**: un nombre no se acepta, porque
  "localhost" se confía que resuelve a una dirección de loopback y el servidor
  no puede probarlo. El guard del SDK contra DNS rebinding solo aplica cuando la
  dirección escuchada es de loopback.
- **El path anunciado es el único**: la comprobación del token va **antes** que la
  del path, así una petición rechazada nunca revela qué paths existen.
- **La configuración se valida antes de abrir nada**: un comando rechazado no deja
  bases vacías atrás.
- **Autenticación.** Token por instalación; el servidor MCP no es anónimo.
- **Autorización por workspace.** Un cliente no despacha tickets de otro
  workspace.
- **Superficie acotada.** El servidor lanza los binarios del registry, no un
  binario arbitrario que el cliente le pida. La lista de providers es cerrada,
  como el registry de agentes.
- **Auditoría.** Cada invocación queda en la lineage, con los hashes.
- **Budget por cliente.** Un cliente no puede abrir un loop de correcciones.

---

## 6. Qué no cambia

| No cambia | Por qué |
|---|---|
| La lineage es append-only e inmutable | Es el registro de custodia. El tablero es la vista |
| El `Receipt` sigue siendo el artefacto final | Es lo que se verifica contra gentle-ai |
| La state machine y `AllowedTransition` | Es el contrato; el tablero la usa, no la reemplaza |
| El registry de agentes y el proceso `apply` | Son ortogonales: config vs coordinación |
| Los adapters de provider | Ya están; el dispatcher los usa |

---

## 7. Migración: por fases, sin reemplazar

El chaining actual funciona y está testeado. La migración es **por fases**, y
cada fase es entregable por sí sola:

| Fase | Qué se agrega | Qué habilita |
|---|---|---|
| **1. Ticket** | Entidad `Task`, bucket, índice por estado, `pandorx task list/show` | Ver el trabajo como tablero. El chaining sigue igual |
| **2. Artifact chaining** | El prompt lleva `parent_step_id` en vez del contenido | Contexto acotado, plan auditable en el store |
| **3. MCP server** | `pandorx mcp serve` con las tools de §5.1 | Un agente externo delega a través de pandorx |
| **4. Dispatcher** | `pandorx tick` o `next_task(role)` | El tablero se mueve solo |

La fase 1 sola ya sirve: es el tablero visible, sin tocar el motor. La fase 3
es la que habilita la delegación entre agentes.

---

## 8. Relación con la dirección de producto

De `pdd/tasks/pandorx-agent-platform.md` S3, el binario tiene que "buscar qué
agentes tengo instalado y ponerle esta configuración que tenemos, tal como hace
gentle-ai". Eso es [`apply`](../apply/apply.md).

Este proceso cubre la otra mitad: **cómo los agentes se reparten el trabajo y
cómo ese trabajo es auditable**. En los términos de la tesis —"asistente
gobernado para la generación de componentes backend mediante planificación
explicable y agentes especializados"— el tablero hace la gobernanza **visible**:

- `code review` es el estado donde el humano ve los findings.
- `changed request` es la corrección acotada, con su tope.
- Cada transición queda en la lineage con su hash.

Eso es lo que el chaining no muestra: en el chaining, el estado es interno de
una corrida.

---

## 9. Riesgos

| Riesgo | Por qué importa | Mitigación |
|---|---|---|
| **Delegación libre** | Si el orquestador saltea a pandorx, la lineage tiene huecos | §3.1: toda delegación pasa por el servidor MCP |
| **Iteración infinita** | Un board mutable con agentes que leen y escriben | §4.3: `MaxCorrections` por ticket, tope heredado del ciclo actual |
| **Servidor MCP = ejecución remota** | Superficie de ejecución de código nueva | §5.2: bind local, token, autorización por workspace, binarios cerrados |
| **Dos fuentes de verdad** | El tablero y la lineage divergen | §3.3: el ticket deriva del estado de la lineage; la lineage no se edita |
| **Implementador sin contexto** | Si nadie lee el store, no sabe qué hacer | §3.2: el prompt mínimo lleva id, dónde y para qué |
| **Contexto growing** | El output del planificador infla el prompt del implementador | §3.2: referencias, no contenido |

---

## 10. Pendiente

- [ ] ADR en `docs/decisions/` — el siguiente número libre en `develop` es `0014`,
      pero el PR #35 ya usa ese número para
      `0014-adaptive-architecture-wizard-provenance.md`. Si ese PR merguea
      primero, el número libre pasa a `0015`.
- [ ] **Reconciliar con lo que está en vuelo**: los PRs #33–#37 ya construyen la
      bitácora, las 8 etapas, la memoria y la inyección del perfil. Este
      documento debe pasar de "propuesta" a "referencia" para esa parte (§3.3).
- [ ] `Contract` y `DependsOn` sobre `WorkLogEntry`: el contrato de entrada y
      salida, y el grafo de dependencias entre entradas.
- [ ] Decidir si la lineage se relaja a **árbol** (`AppendStep` hoy exige cadena)
      o si el paralelismo se modela con una lineage por rama (§2.2).
- [ ] Campo `Contract` en la entidad `Task` y el modelo del contrato: referencia
      al contrato OpenAPI de la task, con entrada y salida (§4.2).
- [ ] `delegate` con **bloqueo por task**: el modo depende de si el orquestador
      necesita el resultado o solo el contrato (§4.3).
- [ ] Definir cómo se encadena una implementación en paralelo con una revisión:
      si la review es un step de la misma lineage, la cadena no alcanza (§2.2).
- [ ] `pandorx work list` / `show` — la bitácora ya existe en el PR #37; falta
      exponerla como comando de consulta.
- [ ] Migración del render: `renderContext.PreviousOutput` pasa a referencia.
- [ ] `pandorx mcp serve` + las tools de §5.1, con auth y autorización por
      workspace.
- [ ] Dispatcher: `pandorx tick` y/o `next_task(role)`.
- [ ] `MaxCorrections` por ticket, con el tope heredado del ciclo actual.
- [ ] Test que verifique que toda delegación produce un `StepRecord` sellado.
- [ ] Test de autorización: un cliente no despacha tickets de otro workspace.

---

## 11. Verificación

Cómo se comprueba que el modelo funciona:

1. **El orquestador delega sin inyectar prompts.** Un `StepRecord` de
   implementación cuyo `PromptHash` no contiene el output del planificador, y
   cuyo `ParentStepID` sí lo apunta.
2. **La lineage no tiene huecos.** Cada invocación de la tool deja un
   `StepRecord`; `Finalize()` produce un `Receipt` verificable.
3. **El tablero refleja el estado real.** El estado de cada ticket coincide con
   el de su lineage, y `task list --state code_review` muestra exactamente los
   tickets con findings.
4. **El ciclo sigue acotado.** Un ticket que agota sus correcciones termina en
   `escalated`, nunca en un loop.
5. **El aislamiento se sostiene.** Un cliente autenticado de otro workspace no
   puede leer ni despachar un ticket ajeno.

## Guard de cambio vacío en `delegate`

Una delegación no puede terminar `approved` si el worker dejó el workspace como lo encontró.
El composition root monta un `WorkspaceObserver` (`adapters/fs.WorkspaceObserverFS`): huella del árbol
(ruta, tamaño y mtime; ignora `.git` y `.pandorx`) tomada antes del worker y de nuevo al aprobar.
Si son iguales, el estado es `escalated` y `delegate` responde `escalation_reason: "empty-change"`.
El criterio es el workspace, no `changed_lines` (que solo mide el coste de las correcciones).
El guard es opt-in: sin `Observer` manda solo el veredicto de la revisión.
