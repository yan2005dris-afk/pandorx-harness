# Cómo pandorx prescribe la estructura de los proyectos que guía

Fecha: 2026-10-30 · Estado: propuesta para discusión (no aprobada) · Ámbito: el comportamiento del harness frente a un proyecto externo

> **Nota (2026-11-07):** donde este documento dice «Planner» se refiere a la fase
> `plan`, que hoy ejecuta el Orchestrator (el rol Planner se consolidó en él).

## La pregunta

Cuando pandorx guía la construcción de un proyecto (el que la persona le pide, no el repo de pandorx), ¿qué estructura de carpetas debe proponer el Planner?

## Veredicto

El Planner debe **respetar la estructura existente** si el proyecto ya tiene una, y **recomendar la nuestra** si el proyecto es nuevo. Esa regla ya está escrita (`docs/pdd/arquetipos.md:114`), pero **nada en el runtime la aplica**. El mecanismo falta entero.

La forma que lo resuelve:

1. La guía de estructura se escribe en un **`.md` generado por pandorx**, dentro del proyecto, en el bloque gestionado de `AGENTS.md`.
2. El Planner la recibe como contexto, junto con la inspección del proyecto.
3. La inspección distingue **"el proyecto ya tiene estructura"** de **"el proyecto está vacío"**, y de qué estructura se trata.

## El diagnóstico: por qué hoy no funciona

### 1. El Planner no recibe el perfil del proyecto

Los prompts del flow PDD (`cmd/pandorx/setup_flow.go:116-121`):

| Paso | PromptTemplate | ¿Recibe el perfil? |
|---|---|---|
| `coordinate` | `Request: {{task}}\nProject context: {{project_profile}}` | **sí** |
| `plan` | `Produce a concrete, reviewable implementation plan. Request: {{task}}\nContext: {{previous_output}}\nRequested revisions: {{plan_feedback}}` | **no** |
| `implement` | `Implement only the currently approved plan. Request: {{task}}\nApproved plan: {{previous_output}}` | sí (por el prefijo) |
| `review` | `Review the implementation through lens {{lens}}...` | sí (por el prefijo) |

El Planner es el único rol que **no** recibe `{{project_profile}}`. Es justo el rol que decide dónde van los archivos.

### 2. El inspector no ve estructura

`internal/project/adapters/workspace_inspector.go` detecta 42 señales, todas de **stack**: `go.mod`, `package.json`, `deploy.kubernetes`, `test.ci`, `entrypoint.cli`, `observability.otel`… **Ninguna de estructura de carpetas**. Su contrato lo dice:

> *"answers 'what is in this directory', never 'what should the project be'."*
> — `internal/project/application/inspect/inspect.port.go:12`

### 3. La guía existe, pero es un documento humano

`docs/pdd/arquetipos.md` contiene la regla, con los dos arquetipos y el caso de Go. El grep de `arquetipos|0013|folder structure|estructura` en `internal/` y `cmd/` **devuelve cero**: el runtime nunca lee ese archivo. Es una instrucción para humanos, no para el Planner.

### 4. El canal de transporte ya existe y está probado

`internal/project/adapters/mirror.go` implementa exactamente lo que hace falta:

```go
const (
	MirrorPath = ".pandorx/MEMORIES.md"
	AgentsPath = "AGENTS.md"
	ManagedBlockStart = "<!-- pandorx:profile:start -->"
	ManagedBlockEnd   = "<!-- pandorx:profile:end -->"
)
```

`WriteAgentsBlock` escribe **sólo** entre los marcadores y **se niega a tocar** un archivo sin ellos: *"the instructions of a project belong to the human who owns the project, and pandorx does not overwrite what it does not own."*

**Pero nadie lo invoca.** `MirrorWriter` no se instancia en ningún sitio fuera de sus propios tests (`mirror_test.go`). Es código muerto en producción.

### 5. El ADR ya lo exigía

`docs/decisions/0007-native-embedded-project-memory-bbolt.md:35`:

> *"Human-readable mirror automatically written to `.pandorx/MEMORIES.md` and referenced inside `AGENTS.md` for git tracking and developer review."*

El ADR dice **"automatically written"**. No lo está. Esto no es una feature nueva: es una decisión tomada que nunca se implementó.

### 6. El concepto de "convención aprendida" ya existe

`internal/project/domain/decision.go:20`:

```go
// CategoryPattern is a coding convention learned in the project.
CategoryPattern Category = "pattern"
```

Y `Provenance` ya distingue `user` / `derived` / `confirmed` (`decision.go:33-42`), que es exactamente la distinción entre "esto lo decidió la persona" y "esto se dedujo del repo".

**La estructura de carpetas es un `CategoryPattern` más.** No hace falta un concepto nuevo.

## El diseño

### La regla, en una frase

> **Si el proyecto tiene estructura, el Planner propone archivos dentro de ella. Si no la tiene, el Planner propone la estructura que pandorx recomienda para ese lenguaje.**

### El transporte: el bloque gestionado de `AGENTS.md`

El `AGENTS.md` del proyecto es el lugar, por tres razones:

- Pandorx **ya sabe escribirlo**, con la semántica de bloque gestionado (`mirror.go:46-81`).
- Es el archivo que los agentes leen **en cada sesión** (`host_registry.go:52-53, 89-90, 152`), así que la guía llega al Implementer aunque el prompt no la mencione.
- Es **legible y versionable por la persona**: el repositorio muestra la convención en el `git diff`.

El bloque gestionado llevaría la convención de estructura. Fuera de los marcadores queda lo que escriba la persona — y pandorx no lo toca.

### El contenido del bloque

```markdown
<!-- pandorx:profile:start -->
## Estructura de carpetas

Esta proyecto usa: **Go — estructura por feature**.

Regla: el Planner propone archivos dentro de la estructura que el proyecto ya
usa. Migrar la estructura es una decisión propia, con su plan y su work item;
nunca un efecto colateral de implementar una feature.

- Un feature = un directorio: `internal/<feature>/`
- `service.go` — el caso de uso y sus tipos
- `port.go` — las interfaces que el caso necesita
- `<tecnología>/` — las implementaciones, en subpaquete sólo si hay más de una
- El directorio y el nombre del paquete coinciden

Fuente: inspección del repositorio (2026-10-30) — proyecto nuevo, sin estructura previa.
<!-- pandorx:profile:end -->
```

### La decisión: cómo se determina "estructura" vs "proyecto nuevo"

El inspector necesita responder **una** pregunta que hoy no responde: *¿hay una organización de carpetas ya montada, y cuál es?*

| Señal nueva | Qué dice |
|---|---|
| `structure.none` | No hay `src/`, `internal/`, `pkg/`, `lib/` ni una jerarquía de paquetes → proyecto nuevo |
| `structure.go.feature` | Hay directorios por feature (Go: `internal/<x>/` con `go.mod` dentro y varios paquetes) |
| `structure.go.layered` | Go con `internal/<x>/{domain,application,adapters}` |
| `structure.go.flat` | Go con muchos archivos en la raíz o un solo paquete |
| `structure.src` | Hay `src/` → estilo Python/TS/Java |
| `structure.pkg` | Hay `pkg/` → estilo Go "publicable" |
| `structure.layered` | Hay `src/{domain,application,infrastructure}` → estilo Clean Architecture |

La decisión que produce el bloque:

| inspección | convención que se escribe |
|---|---|
| `structure.none` | la que pandorx recomienda para el lenguaje detectado |
| `structure.go.feature` | `Go — estructura por feature` |
| `structure.go.layered` | `Go — por capas` (se respeta tal cual) |
| `structure.go.flat` | `Go — estructura por feature` (con nota: *"proponer la división por feature, no migrarla"*) |
| `structure.src` | `estructura bajo src/` (se respeta tal cual) |

**Cada convención detectada lleva su procedencia** (`ProvenanceDerived`), porque fue deducida del repo, no declarada por la persona. Y el bloque se regenera cuando la inspección cambia.

### El default por lenguaje (proyecto nuevo)

Éste es el contenido que pandorx recomienda cuando no hay estructura:

| Lenguaje | Estructura propuesta |
|---|---|
| Go | Por feature: `internal/<feature>/` con `service.go`, `port.go`, `<tecnología>/`. El directorio y el paquete coinciden. |
| Python | `src/<paquete>/` con `pyproject.toml`; tests en `tests/`. |
| TypeScript / Node | `src/features/<feature>/` con `index.ts`, `types.ts`, `<tech>/`. |
| Java / Kotlin | Paquetes por feature bajo `src/main/java/<org>/<feature>/`. |
| Rust | Un crate por feature bajo `crates/`, o módulos si el proyecto es pequeño. |

Éste es el **default**, no una imposición: en cuanto el proyecto tenga estructura, manda la del proyecto.

## Los work units

| WU | Alcance | Riesgo |
|---|---|---|
| W1 | **Conectar el mirror.** `MirrorWriter` se instancia en el composition root; `/init` y el wizard escriben el bloque. Cierra el ADR 0007, que lo exige desde 2026-10-19 y nunca se hizo. | item 2 |
| W2 | **El Planner recibe el perfil.** `{{project_profile}}` al paso `plan`. | item 1 |
| W3 | **Señales de estructura en el inspector.** Las 7 de la tabla, más el nombre del lenguaje detectado. | item 2 |
| W4 | **La guía de estructura por lenguaje.** El catálogo de defaults, versionado con el harness. | none |
| W5 | **El Planner aplica la regla.** El prompt del plan dice explícitamente qué hacer en cada caso. | item 1 |
| W6 | **Verificación.** Un test que comprueba que el plan propuesto respeta la estructura detectada. | item 3 |

**W1 va primero** porque es un bug: el ADR 0007 dice "automatically written" y no lo está. Es también el que habilita todo lo demás, porque el bloque gestionado es el vehículo.

**W2 antes que W3** a propósito: con W2 solo, el Planner ya recibe el contexto del proyecto, y se puede **medir** si la estructura que adivina coincide con la del repo. W3 llega después, guided by esa medición, no al revés.

## Lo que queda sin verificar

- **Cuántos proyectos externos reales** tienen estructura que el inspector no detecta hoy. Sin ese dato, W3 podría estar sobre-diseñado. Es la medición que propuse hacer antes de W2.
- Si **`AGENTS.md` es el vehículo correcto** para todos los agentes. El `host_registry.go` lista `{project}/AGENTS.md` para Codex y `{project}/CLAUDE.md` para Claude, más `~/.codex/AGENTS.md` y `~/.claude/CLAUDE.md` globales. Si un proyecto usa Claude Code, la convención necesita llegar a `CLAUDE.md`, no sólo a `AGENTS.md`. **No verificado.**
- Si el **perfil del proyecto** (`project_profile`) es el canal correcto para la convención, o si la convención debe viajar por una variable propia (`{{structure_convention}}`) en vez depigarse en el texto del perfil. Hoy `project_profile` es texto libre compuesto por `AgentContext` + el work log; meterle la convención lo mezcla con las decisiones.
- Qué pasa con **proyectos que no son Go** — si la regla "la estructura existente gana" aplica igual, o si hay lenguajes donde la convención del harness es mejor que la del proyecto.
