# Apply — cómo pandorx coloca las configuraciones

Proceso: **qué escribe pandorx en cada agente, en qué scope, con qué mecanismo de
referencia, y con qué reglas de seguridad.**

Estado: **decisión tomada, implementación pendiente.** Este documento fija las
decisiones; la slice que las implementa todavía no existe.

Documentos relacionados:

- [`../scan/scan.md`](../scan/scan.md) — detección: qué agentes hay instalados y
  dónde guarda cada uno su configuración
- [`../scan/capabilities.md`](../scan/capabilities.md) — qué significa la misma
  capacidad en cada agente, y qué es portable
- [`../../../pdd/tasks/agent-registry-detection.md`](../../../pdd/tasks/agent-registry-detection.md)
  — L4: la decisión que este proceso cierra
- [`../coordination/coordination.md`](../coordination/coordination.md) — el proceso
  que decide **cómo se reparten el trabajo** los agentes (este decide **qué** se
  les pone encima)

---

## 1. Qué resuelve este proceso

Los dos procesos son complementarios y no se pisan:

| | Pregunta que responde | Estado |
|---|---|---|
| [`scan`](../scan/scan.md) | ¿Qué agentes hay instalados y dónde guarda cada uno su configuración? | cerrado |
| **`apply` (este)** | ¿Qué le pone pandorx encima, cómo lo referencia y cómo no rompe lo que el usuario ya tenía? | decidido, sin implementar |

La detección da la evidencia: cada agente declara sus ubicaciones con un kind
(`config`, `state`, `directory`). Este proceso decide **qué se hace con cada una**.

La regla que gobierna todo el documento:

> **pandorx nunca reescribe la configuración de un agente. Publica una capa propia y
> la referencia.**

Es la diferencia entre "pandorx administra las capacidades que el usuario le
encomienda" y "pandorx edita el archivo del agente". La segunda es una bomba de
reloj: el próximo `settings.json` del usuario se come el bloque de pandorx, o al
revés.

---

## 2. Las tres decisiones

### 2.1 Qué se escribe

Solo las capabilities que pandorx entiende de punta a punta. Del catálogo
(`internal/governance/domain/capability.go`) salen tres:

| Capability | Unidad | Formato |
|---|---|---|
| `Skill` | un `SKILL.md` | Markdown con frontmatter |
| `MCPServer` | un endpoint | stdio o HTTP |
| `AgentProfile` | una composición | la unión de las dos anteriores |

Y de esas, **solo se publican las que el agente destino puede consumir**:

| Capability | ¿Se publica? | Por qué |
|---|---|---|
| Skill | ✅ | Formato estándar Agent Skills, los tres lo leen |
| MCP server | ✅ | Los tres lo consumen, con nombres de clave distintos |
| Hook | ✅ (origen pendiente) | Solo 4 eventos son comunes a los tres — ver `capabilities.md` §4.1 |
| Subagente | ✅ (origen pendiente) | `.md` para Claude y Antigravity, TOML para Codex |
| Instrucciones | ❌ | El nombre del archivo lo define el agente (`CLAUDE.md`, `AGENTS.md`, `GEMINI.md`) |
| Output styles, temas, keybindings, workflows | ❌ | existen en un solo agente |
| `state` de cualquier agente | ❌ **nunca** | credenciales y sesión |

### 2.2 En qué scope: **dos capas**

Hay dos clases de configuración, y no se publican igual.

| Capa | Qué es | Dónde vive el catálogo | Dónde se publica |
|---|---|---|---|
| **Global** | El agente orquestador y las capabilities de la máquina: MCP servers, skills transversales | `~/.pandorx/` — **no existe todavía, y ningún PR lo cubre** | `~/.agents/`, `~/.claude/`, `~/.codex/`, `~/.gemini/config/` |
| **Proyecto** | El conocimiento del negocio —el dominio, las 8 etapas— que cambia en cada repo | `<repo>/.pandorx/pandorx.db`, buckets `project_memory/*` — **en vuelo**, PRs #33–#36 | `<repo>/.agents/`, `<repo>/.claude/`, `<repo>/.codex/` |

La capa global se aplica a **todos los agentes detectados y a todos los
proyectos**. La capa de proyecto se aplica **solo a ese repo**.

**Por qué dos catálogos y no uno.** El catálogo de proyecto ya existe. El global
no, y hace falta: el agente orquestador es el mismo en todos los repos, pero si
viviera en el catálogo del workspace habría que redefinirlo en cada repo. Que
exista un catálogo de usuario es lo que hace que "global" sea global de verdad.

**Por qué la capa global no puede salir del catálogo del workspace.** El perfil
`reviewer` del repo A, publicado en el home, se filtraría al repo B, donde el
catálogo no lo tiene. El aislamiento del workspace ya restringe eso; la capa
global es justamente la excepción deliberada, y por eso necesita su propio
catálogo, donde el usuario declara **qué** es global.

**Cómo se compone el conocimiento del negocio: como decisiones con procedencia,
inyectadas en el primer prompt — no como skill, no como `CLAUDE.md`.**

Este proceso había propuesto una skill de proyecto. La implementación que está en
vuelo (PRs #33–#36, contexto `internal/project/`) hace algo mejor, y por dos
motivos:

1. **Una skill carga solo cuando el agente la invoca.** Las 8 etapas son el
   contexto del proyecto: siempre tienen que estar presentes, o el orquestador
   planifica sin saber la arquitectura que el usuario ya decidió.
2. **Una skill no tiene procedencia.** Las 8 etapas se guardan como decisiones
   con procedencia por etapa: `user` (el humano lo respondió), `derived` (se leyó
   de evidencia del repo, con los archivos citados), `confirmed` (la herramienta
   propuso y el humano confirmó). El orquestador razona distinto sobre cada una:
   una respuesta `user` es una decisión tomada, una `derived` es lo que el
   código muestra. **Eso es "planificación explicable" con evidencia, no una
   skill más.**

El mecanismo de entrega es un **bloque gestionado**: se escribe un bloque entre
marcadores en el `AGENTS.md` del proyecto, se reemplaza si ya está, y **un archivo
sin los marcadores se deja exactamente como está**. El `AGENTS.md` le pertenece
al humano.

> **Regla: lo que pandorx escribe en el `AGENTS.md` del usuario va siempre
> delimitado por marcadores, y lo que está fuera de los marcadores no se toca
> nunca.

### 2.3 Los roles y los modelos: dos cosas distintas

"Qué modelo lo hace" son **dos preguntas diferentes**, y confundirlas rompe el
control experimental de la tesis:

| | Dónde vive | Por qué |
|---|---|---|
| **Qué provider + modelo corre cada step** | flow spec: `providers:` + `steps[].provider_ref` | La tesis compara **tres modelos sobre la misma tarea**. Si la asignación fuera global, el modelo dejaría de ser variable y el benchmark no mediría nada |
| **Qué modelo usa el agente cuando lo corrés vos** | config del agente: `~/.claude/settings.json`, `~/.codex/config.toml` | Eso sí es una config global del agente, y es material de `apply` |

**Los roles (`orchestrator`, `implementer`, `reviewer`) se definen una sola vez**,
en el catálogo global de capabilities, y el flow spec los resuelve:

```yaml
steps:
  - name: plan
    role: orchestrator      # ← resuelve a la capability global "orchestrator"
    provider_ref: claude-planner
```

Así la definición del rol tiene **una sola fuente**: es la capability que pandorx
inyecta en el prompt del step **y** la que se publica en los agentes. Si el rol
viviera en los dos lados —en el flow spec y en el skill global—, podrían divergir
y you'd end up con dos orquestadores distintos.

**El rol es un `AgentProfile`.** El tipo ya existe:

```go
type AgentProfile struct {
	ID, Version, Description, Source string
	Provider         string            // el runtime
	Model            string            // el modelo
	ProviderDefaults map[string]string
	SkillIDs         []string          // la instrucción del rol + las capabilities
	MCPServerIDs     []string
	ToolAllowlist    []string
}
```

Un perfil **es** un rol: tiene runtime, modelo, capabilities, y su instrucción
vive en una de sus skills. Eso unifica las dos capas — el **catálogo global**
guarda los roles globales (`orchestrator`, `implementer`, `reviewer`) como
perfiles, y el **catálogo de proyecto** guarda los del proyecto. La capa global
no es "otro tipo de objeto": es el mismo tipo, en otro scope.

El `Provider` del perfil es el **default del rol**. En un flow, el
`provider_ref` del step lo pisa — así la tesis puede comparar tres modelos
sobre la misma tarea sin tocar el catálogo.

### 2.4 Qué se publica, en cada capa

| Capability | Capa global | Capa de proyecto |
|---|---|---|
| `Agent` — el orquestador | ✅ **publicado como skill** (§10.2) | ❌ |
| `Skill` — transversal | ✅ | ✅ |
| `MCPServer` | ✅ | opcional |
| Conocimiento del negocio (skill) | ❌ | ✅ |
| `state` de cualquier agente | ❌ **nunca** | ❌ **nunca** |

### 2.4 Con qué mecanismo: **el más fuerte que el agente soporte**

Ver [`../scan/capabilities.md`](../scan/capabilities.md) §2.6 para el detalle de cada mecanismo. El orden de
preferencia:

1. **Directorio nativo** — el agente escanea el path y listo. Codex y Antigravity
   leen `.agents/skills/` sin ayuda de nadie.
2. **Índice nativo** — el agente tiene un archivo que apunta a otro lado.
   Antigravity: `.agents/skills.json` con `{entries:[{path, include_only, exclude}]}`.
3. **Referencia por ruta** — el agente acepta un path en su config. Codex:
   `path = "/abs/SKILL.md"`. Claude Code: `--add-dir`, `--plugin-dir`.
4. **Symlink** — último recurso. Solo Claude Code lo necesita, porque exige el
   prefijo `.claude/` y no tiene índice.
5. **Copia materializada** — cuando el formato es innegociable (TOML de Codex,
   `settings.json` de Claude). Es un **derivado**, se regenera, no es canónico.

El symlink va **dentro de la capa de entrada** (`.agents/`, `.claude/`), nunca
hacia `.pandorx/`, que va gitignored: un symlink a un path gitignored, commiteado,
llega roto a todo el equipo.

---

## 3. El modelo de dos capas

La decisión de §2.1 y §2.2 sale de una regla de propiedad:

> **`.agents/` = entrada.** Lo que escribe el usuario o el equipo.
> **`.pandorx/` = estado y derivados.** Lo que redacta pandorx.

Nada que pandorx redacta vive en `.agents/`. Nada que el usuario escribe vive en
`.pandorx/`.

```text
<repo>/                             ← capa de PROYECTO
├── .agents/                       ← entrada (compartida, formato estándar)
│   ├── skills/<id>/SKILL.md       ← archivo canónico
│   ├── agents/<id>.md             ← archivo canónico
│   └── skills.json                ← índice de Antigravity, si hace falta
│
├── .claude/                       ← referencias (symlink) o renders
├── .codex/                        ← renders (TOML)
└── .pandorx/                      ← estado de pandorx + derivados
    ├── pandorx.db                 ← catálogo de proyecto
    ├── config.json                ← governance
    ├── manifest.json              ← qué se publicó, dónde y cómo
    ├── capabilities/              ← definiciones neutrales que se renderizan
    │   ├── hooks/<id>.json
    │   └── mcp/<id>.json
    └── materialized/<agent>/      ← render por agente
```

La capa **global** replica la misma forma en el home:

```text
~/
├── .agents/                       ← entrada global
│   ├── skills/<id>/SKILL.md
│   ├── agents/<id>.md             ← el orquestador
│   ├── skills.json                ← índice de Antigravity
│   └── agents.json
│
├── .claude/                       ← symlink a ~/.agents/agents/<id>.md
├── .codex/                        ← render TOML
├── .gemini/config/                ← symlink a ~/.agents/agents/<id>.md
└── .pandorx/                      ← estado global + derivados
    ├── capabilities.db            ← catálogo global (aún no existe)
    └── manifest.json              ← qué se publicó globalmente
```

**El catálogo es la fuente canónica de los datos estructurados.** MCP servers y
perfiles ya viven estructurados en bbolt (`Transport`, `Command`, `URL`,
`EnvRefs`), así que de ahí sale el render por agente. Un symlink de un `.json` a
otro `.json` sería la excepción — y para MCP remoto no funciona igual: Antigravity
exige `serverUrl` y rechaza `url`, Claude Code usa `url`.

**Los archivos son la fuente canónica de las skills y de los subagentes.** Un
`SKILL.md` y un `.md` de subagente son archivos con bytes, y los tres agentes leen
el mismo formato (Codex para subagentes quiere TOML: ese es el único que se
renderiza). Ahí sí aplica el canónico compartido.

**El orquestador es el caso que mejor resuelve el modelo:** un solo
`~/.agents/agents/orchestrator.md`, un symlink en `~/.claude/agents/` y otro en
`~/.gemini/config/agents/`, y un render TOML en `~/.codex/agents/`.

---

## 4. Procedimiento

### 4.1 Resolver el perfil

El `AgentProfile` compuesto es la unidad de publicación: una lista de skills y una
lista de MCP servers. Un perfil se publica **entero**; no hay publicación parcial
ni por capability.

En la capa global hay una unidad más: el **agente orquestador** —el que planifica
y delega o implementa según el scope de la tarea—. Se publica siempre y para
todos los agentes, y es la misma definición en los tres.

Hoy `AgentProfile` no tiene campo para subagentes: define `SkillIDs` y
`MCPServerIDs`, pero no `AgentIDs`. O el perfil gana ese campo, o el orquestador
vive como entidad propia en el catálogo global. Es una decisión abierta (§9).

### 4.2 Resolver las rutas

Cada agente puede mover su root: `CLAUDE_CONFIG_DIR` y `CODEX_HOME`. Antes de
escribir hay que resolver el root **real**, no asumir el default. La detección ya
expone esa resolución (`host_registry.go`, `RootSpec.EnvVar`), y la slice de apply
tiene que reutilizarla en vez de recalcularla.

Regla de frontera: un archivo **hermano** del root no se mueve con él.
`~/.claude.json` sigue en el home aunque `~/.claude` se mueva. El match es por
frontera de path, no por prefijo de string.

### 4.3 Elegir el destino por capability y agente

**Capa de proyecto:**

| Capability | Canónico | Claude Code | Codex | Antigravity |
|---|---|---|---|---|
| **Skill** | `<repo>/.agents/skills/<id>/SKILL.md` | symlink `.claude/skills/<id>` | **nativo** | **nativo** |
| **MCP (stdio)** | catálogo → render | render `<repo>/.mcp.json` | render `<repo>/.codex/config.toml` | render `<repo>/.agents/mcp_config.json` |
| **MCP (remoto)** | catálogo → render | render (`url`) | render (`[mcp_servers]`) | render (`serverUrl`) |
| **Hook** | `.pandorx/capabilities/hooks/<id>.json` → render | render `.claude/settings.json` | render `<repo>/.codex/hooks.json` | render `<repo>/.agents/hooks.json` |
| **Subagente** | `<repo>/.agents/agents/<id>.md` | symlink `.claude/agents/<id>.md` | render `<repo>/.codex/agents/<id>.toml` | **nativo** |
| **Instrucciones** | ❌ | `CLAUDE.md` | `AGENTS.md` | `AGENTS.md` / `GEMINI.md` |

**Capa global:**

| Capability | Canónico | Claude Code | Codex | Antigravity |
|---|---|---|---|---|
| **Orquestador** ✅ *decidido* | `~/.agents/skills/<id>/SKILL.md` | symlink `~/.claude/skills/<id>` | **nativo** (`~/.agents/skills`) | symlink `~/.gemini/config/skills/<id>` |
| _Orquestador como subagente_ | `~/.agents/agents/<id>.md` | symlink `~/.claude/agents/<id>.md` | render `~/.codex/agents/<id>.toml` | symlink `~/.gemini/config/agents/<id>.md` |
| **Skill** | `~/.agents/skills/<id>/SKILL.md` | symlink `~/.claude/skills/<id>` | **nativo** (`~/.agents/skills`) | índice `~/.gemini/config/skills.json` |
| **MCP (stdio)** | catálogo global → render | ⚠️ `claude mcp add-json --scope user` | render `~/.codex/config.toml` | render `~/.gemini/config/mcp_config.json` |
| **MCP (remoto)** | catálogo global → render | ⚠️ `claude mcp add-json --scope user` | render `~/.codex/config.toml` | render `~/.gemini/config/mcp_config.json` |
| **Hook** | `~/.pandorx/capabilities/hooks/<id>.json` → render | render `~/.claude/settings.json` | render `~/.codex/hooks.json` | render `~/.gemini/config/hooks.json` |

La columna "nativo" significa: pandorx escribe el archivo una vez y el agente lo
encuentra por su cuenta. Las de "render" significan: pandorx escribe un archivo
distinto para cada agente, generado desde el catálogo.

**El config de MCP es el mismo dato en los tres agentes**, y hay precedente de
importarlo entre ellos: `pi-mcp-adapter` tiene `/mcp-adapter setup`, que importa
los MCP servers ya configurados en **Cursor, Claude Code, Codex o VS Code** y
los agrega como presets. La forma es `mcpServers` en Claude y Antigravity,
`[mcp_servers.<id>]` en Codex — el mismo modelo con distinto nombre de clave. El
apply de pandorx es la generalización de ese import: publicar el mismo catálogo
de MCP servers en los tres agentes.

### 4.3.1 El MCP de usuario en Claude Code es un caso aparte

El scope de usuario de Claude Code vive en `~/.claude.json`, y ese archivo es
kind `state`: contiene `primaryApiKey` y `oauthAccount`. **pandorx no lo edita.**

Claude Code expone la vía sancionada:

```bash
claude mcp add-json <name> '<json>' --scope user
```

Eso escribe en `~/.claude.json` **a través del propio CLI del agente**, que es
una API soportada, no una edición de un archivo de credenciales. La distinción
importa: la regla de §5.1 prohíbe que pandorx *escriba* un archivo de state, no
que *use* el comando que el agente ofrece para configurarse.

Queda una pregunta abierta: `claude mcp add-json` toma un JSON literal, y
pandorx modela las variables de entorno como referencias (`EnvRefs`), no como
valores. El scope de proyecto resuelve esto —Claude Code expande `${VAR}` en
`.mcp.json`—, pero hay que confirmar que el camino de scope de usuario conserva
la referencia y no la resuelve a un valor. Si la resuelve, el MCP de usuario en
Claude Code no puede llevar secretos sin pasar por la variable de entorno del
proceso.

### 4.4 Escribir y referenciar

En orden, porque cada paso depende del anterior:

1. **Escribir el canónico.** `SKILL.md` en `.agents/skills/<id>/`, con frontmatter
   `name` + `description` válidos (§6.3).
2. **Crear la referencia.** Symlink en `.claude/skills/<id>` → `../../.agents/skills/<id>`.
   Relativo, para que sobreviva a un clone en otra máquina.
3. **Renderizar los derivados.** MCP, hooks y subagentes TOML, desde el catálogo.
4. **Registrar en el manifest.** Qué se publicó, en qué path, con qué mecanismo.

### 4.5 Registrar en el manifest

El manifest actual (`~/.pandorx/agents/manifest.json`) tiene la forma:

```json
{ "agents": { "claude": true, "codex": false } }
```

Eso alcanza para **detectar** si pandorx ya tocó un agente. No alcanza para
**aplicar**, por dos razones:

1. **Es home-scoped y no distingue scope.** Un booleano por agente no sabe si lo
   que se publicó fue global o de proyecto, ni cuál de los dos workspaces lo
   pidió. Con el manifest actual, aplicar el perfil del workspace B parecería
   "ya aplicado" por lo que se hizo en A.
2. **No distingue referencia de copia.** Un symlink y un archivo materializado se
   revocan distinto: al symlink se le borra el enlace; a la copia hay que
   regenerarla y después borrar la anterior.

El manifest que necesita la slice de apply, con un bucket global y uno por
workspace:

```json
{
  "version": 1,
  "global": {
    "agents": {
      "claude": {
        "agents": [
          { "id": "orchestrator", "target": "~/.claude/agents/orchestrator.md", "kind": "symlink", "source": "~/.agents/agents/orchestrator.md" }
        ]
      },
      "codex": {
        "agents": [
          { "id": "orchestrator", "target": "~/.codex/agents/orchestrator.toml", "kind": "render", "source": "~/.agents/agents/orchestrator.md" }
        ]
      }
    }
  },
  "workspaces": {
    "/home/user/proyecto": {
      "agents": {
        "claude": {
          "skills": [
            { "id": "review", "target": ".claude/skills/review", "kind": "symlink", "source": ".agents/skills/review" }
          ],
          "mcp": [
            { "id": "codegraph", "target": ".mcp.json", "kind": "render", "digest": "sha256:…" }
          ]
        }
      }
    }
  }
}
```

`kind` distingue `symlink` de `render`, y `digest` permite detectar que un
derivado fue editado por fuera y hay que regenerarlo en vez de pisarlo. El bucket
`global` se revoca entero cuando se deja de aplicar; el de cada workspace, solo.

#### 4.5.1 La forma que quedó implementada (v2)

La slice de skills publicó **solo skills**, en la capa global, y el manifest
quedó con tres bolsas en vez de dos:

```json
{
  "version": 2,
  "global": {
    "targets": {
      "agents": ["claude", "codex", "antigravity", "mcode"],
      "roles": ["implementer", "reviewer"],
      "skills": ["rtk"]
    },
    "published": {
      "claude": {
        "skills": [
          { "id": "rtk", "target": "~/.claude/skills/rtk", "kind": "symlink", "source": "~/.agents/skills/rtk/SKILL.md", "digest": "sha256:…", "created": true }
        ]
      },
      "antigravity": {
        "skills": [
          { "id": "rtk", "target": "~/.gemini/config/skills.json", "kind": "index", "source": "~/.agents/skills/rtk/SKILL.md", "digest": "sha256:…" }
        ],
        "index": {
          "path": "~/.gemini/config/skills.json",
          "created": true,
          "entries": [{ "path": "~/.agents/skills", "include_only": ["rtk"] }]
        }
      }
    },
    "canonical": [
      { "id": "rtk", "path": "~/.agents/skills/rtk/SKILL.md", "source": "~/.agents/skills/rtk/SKILL.md", "digest": "sha256:…", "created": false }
    ]
  }
}
```

Tres diferencias con el diseño de arriba, y las tres son deliberadas:

1. **El canónico va en su propia bolsa.** No es por agente: lo leen los agentes
   que lo escanean de forma nativa, y se revoca aparte — un cuerpo que ningún
   agente apunta ya se va, uno que otro agente todavía apunta se queda.
2. **`created` decide qué se borra.** Un cuerpo que ya estaba en la capa
   compartida (`created: false`) es de la persona y la reversa no lo borra. Un
   enlace que escribió pandorx (`created: true`), sí.
3. **El índice tiene su propio registro.** El archivo lo comparten todas las
   skills del agente: deshacer una skill no deshace el archivo.

El manifest v1 (`{"agents": {"claude": true}}`) **se sigue leyendo**: los
agentes que marca pasan a `published` con un registro vacío, porque esa
versión no sabía qué se había escrito. La forma v2 está en
`internal/agents/domain/manifest.go` y el ADR es el
[0018](../../decisions/0018-skills-canonical-body-and-reference.md).

---

## 5. Reglas de escritura

### 5.1 Nunca una ubicación de kind `state`

`~/.claude.json` contiene `primaryApiKey` y `oauthAccount`. `~/.codex/auth.json`
contiene tokens. `~/.gemini/antigravity/mcp_oauth_tokens.json` contiene OAuth de
MCP. Ninguno es destino de escritura, ni por render ni por symlink.

**Una salvedad, y es una distinción importante:** la regla prohíbe que pandorx
*escriba* un archivo de state. No prohíbe que pandorx *use el comando que el
propio agente ofrece para configurarse*. El MCP de usuario de Claude Code vive en
`~/.claude.json`, y se agrega con `claude mcp add-json --scope user` (§4.3.1): eso
es una API soportada del agente, no una edición de un archivo de credenciales.

El invariante ya existe: `TestRegistryNeverWritesStateLocations` falla el build si
alguna ubicación de kind `state` aparece como writable. **Cubre el registry, no el
symlink**: el test mira el campo `Writable` del descriptor, no el filesystem. Un
symlink a `~/.claude.json` no lo atrapa. La slice de apply necesita su propio
test sobre el manifest.

### 5.2 Nunca pisar lo ajeno

`.agents/` es un namespace compartido con el usuario y con otras herramientas.
Reglas:

- pandorx publica **solo** lo que está en su catálogo.
- Si el path destino ya existe y **no** figura en el manifest como suyo, no se
  toca: se reporta conflicto y se sigue.
- El manifest es la única fuente de verdad sobre qué es de pandorx. Un archivo
  que pandorx no creó nunca se borra.
- **Colisión de nombres**: Codex no mergea skills con el mismo `name` — "both can
  appear in skill selectors". Si el `name` del frontmatter choca con una skill
  existente, se reporta y no se publica.

### 5.3 Merge por formato

Cada formato tiene su propia regla de merge, y equivocarse rompe cosas:

| Formato | Regla | Qué se rompe si se ignora |
|---|---|---|
| `settings.json` (Claude) | Las **listas se mergean, no se reemplazan** | `permissions.allow` de `settings.local.json` se pierde |
| `settings.json` (Antigravity) | El archivo es **sparse**: solo valores que difieren del default | Un merge que reconstruya el archivo graba defaults que el usuario nunca eligió |
| `config.toml` (Codex) | Preservar **orden de claves**; no duplicar tablas `[mcp_servers.*]` | Un TOML con orden raro o tablas repetidas no lo parsea el runtime |
| `hooks.json` (Codex) | Las capas **se acumulan**, no se reemplazan | Se pierde un hook de otra capa |
| `SKILL.md` | Frontmatter `name` + `description` **obligatorios**; el directorio debe llamarse igual que `name` | El agente no reconoce la skill |

**El caso del system prompt tiene una respuesta mejor que "mergear": delimitar.**
gentle-ai lo resuelve con `StrategyMarkdownSections`: inyecta secciones en el
archivo del usuario usando marcadores `<!-- gentle-ai:ID -->`, **sin pisar el
contenido que no es de gentle-ai**. Eso evita el problema de merge entero: no
hay que entender la semántica de `permissions.allow` ni del TOML, porque cada
bloque tiene su propio delimitador. El resto de las estrategias de gentle-ai
(reemplazar el archivo, append, archivo de instrucciones aparte, módulos Jinja,
steering file) son las variantes para los agentes donde no hay un archivo del
usuario que delimitar.

Ese último caso no es teórico: el materializador actual escribe

```go
content := fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", skill.ID, skill.Description, skill.Source)
// internal/orchestration/adapters/providers/claude/materializer.go:43
```

Markdown sin frontmatter. **Ninguno de los tres agentes reconoce esa skill.**
Hay que arreglarlo antes de que la slice de apply se apoye en ese materializador.

### 5.4 Archivos compartidos con otras herramientas

Dos paths no son de pandorx y no de un solo agente:

- `~/.gemini/config/mcp_config.json` — lo comparte con **Gemini CLI**.
- `~/.codex/config.toml` — puede estar administrado por MDM o por la nube.

En un archivo compartido, pandorx escribe **un bloque propio y delimitado**, y
nunca reconstruye el archivo entero. Si el archivo no tiene un lugar donde
insertar ese bloque, **no se escribe**: se reporta.

---

## 6. Fallo parcial

Publicar un perfil toca varios archivos. Si falla a mitad:

- **Cada escritura es idempotente.** Reintentar produce el mismo resultado.
- **El manifest se actualiza al final**, no durante. Un manifest que registra
  "aplicado" antes de terminar miente.
- **Un render fallido no invalida los demás.** Si el render de Codex falla, las
  skills ya publicadas siguen válidas para Claude y Antigravity. El estado
  queda en "parcial" y el comando lo dice.
- **Reversar es borrar lo que el manifest dice que es de pandorx**, nada más.
  Un archivo que pandorx no creó no se toca al revertir.

---

## 7. Verificación

Cómo se comprueba que la publicación quedó bien:

1. **Estructural**: el manifest lista exactamente los paths que existen, y cada
   symlink apunta a un destino existente.
2. **Por agente**: `pandorx agent detect` vuelve a reportar las ubicaciones
   esperadas. Como el registry ya conoce dónde busca cada agente, un apply
   exitoso cambia lo que la detección reporta.
3. **Contenido**: el `SKILL.md` publicado parsea con frontmatter válido, y el
   `name` coincide con el nombre del directorio.
4. **No intrusión**: ningún path de kind `state` aparece como escrito, y ningún
   archivo ajeno cambió de contenido — se compara contra el digest previo.

La comprobación 4 es la que protege la promesa de §1: si un archivo que no era de
pandorx cambió, el apply está mal, aunque "funcione".

---

## 8. Riesgos

| Riesgo | Por qué importa | Mitigación |
|---|---|---|
| **Doble fuente de verdad** | El mismo `SKILL.md` en `.agents/skills/` y en `~/.claude/skills/` diverge | El manifest declara la relación; el canónico es uno solo |
| **Scope equivocado** | Una capability de proyecto publicada en el home se filtra a todos los repos | §2.2: dos catálogos, dos scopes |
| **Symlink roto** | Un symlink a `.pandorx/` commiteado llega roto al equipo | Symlinks solo dentro de la capa de entrada |
| **Pisado de config ajena** | Reconstruir `settings.json` o `config.toml` borra lo del usuario | §5.3: merge por formato, nunca reemplazo |
| **Colisión de nombres** | Dos skills con el mismo `name` conviven sin fusionarse | §5.2: detectar y rehusar |
| **Hooks ejecutados 3 veces** | Un hook compartido corre en los tres agentes | Publicar hooks solo donde se pidió; documentar el efecto |
| **Manifest incompleto** | Un manifest que no sabe qué es suyo no puede revertir ni detectar Drift | §4.5: schema con `kind`, `source` y `digest` |

---

## 9. Pendiente

Lo que esta slice (**skills en el home**) resolvió:

- [x] `Skill` gana un campo que apunte al cuerpo (`Path`).
- [x] Schema del manifest nuevo (§4.5) y su test de no-intrusión.
- [x] Publicación real de skills: escribir `.agents/skills/<id>/SKILL.md` y el
      symlink de Claude Code.
- [x] Test que cubra que ningún symlink apunta a una ubicación de kind `state`.
- [x] **Catálogo global**: `~/.pandorx/capabilities.db`, con el mismo schema que
      el de proyecto.

Lo que sigue abierto:

- [ ] Descubrimiento de `.agents/skills/` y `~/.agents/skills/` para poblar el
      catálogo desde el disco, en vez de solo desde la DB.
- [ ] Render de MCP y hooks para Codex y Antigravity.
- [ ] Render de subagentes en TOML para Codex.
- [ ] Fix del frontmatter en el materializador de Claude (§5.3). **Ya no bloquea
      al apply**: el apply del home escribe el cuerpo real y valida el
      frontmatter por su cuenta, así que el materializador solo afecta a la capa
      de proyecto.
- [ ] La **capa de proyecto**: el canónico `.agents/skills/<id>/SKILL.md` está
      en el `.gitignore` de los repos que ignoran `.pandorx/`, y un symlink
      hacia un directorio ignorado llega roto al equipo. La próxima slice tiene
      que decidir si la capa de proyecto es una copia, un enlace o un índice.
- [ ] Decisión: ¿el orquestador entra como `AgentIDs` en `AgentProfile`, o como
      entidad propia del catálogo global? (§4.1)
- [ ] Publicación del orquestador global: `~/.agents/agents/<id>.md` + symlink en
      `~/.claude/agents/` y `~/.gemini/config/agents/` + render TOML en
      `~/.codex/agents/`.
- [ ] Confirmar si `claude mcp add-json --scope user` conserva las referencias
      `${VAR}` de `EnvRefs` o las resuelve a un valor (§4.3.1).
- [ ] Declarar `~/.gemini/config/agents` en el registry: es el scope de usuario de
      los subagentes de Antigravity y hoy no está (ver `../scan/capabilities.md` §11).

---

## 10. Referencia: cómo lo hace gentle-ai

gentle-ai es el harness del que pandorx toma el patrón de detección. En la parte
de **aplicar** también hay modelo que copiar, y resuelve dos problemas que
este proceso tenía abiertos. Verificado contra el working tree local
`~/Documentos/GitHub/gentle-ai` en `v2.6.0-170` (`main`, `4e4470b3`).

> El tag `v4.2.0` citado en [`../scan/scan.md`](../scan/scan.md) §7 es el del
> **binario instalado**, no el de este checkout: el repo local llega a `v2.6.0`.

### 10.1 No hay perfil de capabilities

La única `Profile` en todo el código es `system.PlatformProfile`, que describe
la plataforma del sistema operativo para instalar. **No existe una composición
de capabilities por perfil.** El modelo es de otro tipo:

| Concepto gentle-ai | Dónde | Qué es |
|---|---|---|
| **Entidad** | `internal/agentbuilder/types.go` | `GeneratedAgent{Name, Title, Description, Trigger, Content}` y `RegistryEntry{…, InstalledAgents []model.AgentID}` en un `Registry{Version, Agents []RegistryEntry}` plano |
| **Config global por agente** | `internal/agents/interface.go` | `SkillsDir`, `SubAgentsDir`, `OutputStyleDir`, `CommandsDir`, `MCPConfigPath` — todos en `~/.claude/`, `~/.codex/`, etc. |
| **Estrategia de inyección** | `internal/model/types.go` | `SystemPromptStrategy` y `MCPStrategy`: **cómo** escribir, no **dónde** |

`InstalledAgents` es la pieza que responde a nuestra pregunta: cada entidad
declara **en qué agentes está instalada**. Es exactamente el modelo "entidad
global" — no una referencia desde un perfil.

### 10.2 El agente custom se instala como SKILL.md, no como subagente

```go
// Install writes the SKILL.md for agent into each adapter's skills directory.
// On any write failure all previously written files are rolled back (deleted).
func Install(agent *GeneratedAgent, adapters []AgentInfo, _ string) ([]InstallResult, error) {
    for _, adapter := range adapters {
        skillDir := filepath.Join(adapter.SkillsDir, agent.Name)
        skillFile := filepath.Join(skillDir, "SKILL.md")
        …
```

**El motivo está en los adapters**: `SubAgentsDir` devuelve `""` en Codex y en
Antigravity. Solo Claude Code tiene `~/.claude/agents`. El **subagente nativo no
es portable** —Codex quiere TOML, Antigravity quiere un `.md` con su propio
frontmatter—, pero la **skill sí**. Escribir el orquestador como `SKILL.md` lo
publica en los tres agentes con **un solo archivo y cero renders**.

**Decisión: el orquestador se publica como skill.** Es la vía portable, es la que
copia gentle-ai, y deja el subagente nativo como opción para el futuro, cuando
algún agente necesite que el orquestador sea un hilo delegable con contexto
propio.

El instalador además es **atómico con rollback**: si un write falla, borra los ya
escritos (`rollback(written)`) y marca los resultados como fallidos.

### 10.3 El system prompt se delimita, no se mergea

`StrategyMarkdownSections` inyecta secciones con marcadores
`<!-- gentle-ai:ID -->` en el archivo del usuario, **sin pisar su contenido**. El
resto de estrategias son variantes para agentes sin archivo del usuario que
delimitar: reemplazar el archivo entero (OpenCode `AGENTS.md`), append, archivo
de instrucciones aparte, módulos Jinja (Kimi), steering file (Kiro).

MCP tiene su propio juego de 5 estrategias: un archivo por servidor, merge en
`settings.json`, archivo de config dedicado, TOML, merge en YAML.

**Para pandorx esto significa que el problema de merge de §5.3 tiene una salida
mejor que "mergear bien": delimitar.** No hace falta entender la semántica de
`permissions.allow` ni del orden de claves del TOML si cada bloque tiene su
propio delimitador.

### 10.4 Qué copiamos y qué no

| Decisión | gentle-ai | pandorx |
|---|---|---|
| El orquestador es una | Entidad en un registry plano | **Entidad en el catálogo global** ✅ |
| Cómo se publica | `SKILL.md` en el `SkillsDir` de cada agente | Pendiente de decidir: skill o subagente (§2.3) |
| Inyección del system prompt | Marcadores `<!-- gentle-ai:ID -->` | **Delimitar, no mergear** (§5.3) |
| MCP por agente | 5 estrategias | Igual: una estrategia por agente |
| Atomicidad | Rollback de los archivos ya escritos | Adoptar el patrón |
| Config por request | **No existe**: todo se instala una vez | El perfil sí se materializa por invocación |

La última fila es la diferencia real entre los dos harnesses: **gentle-ai instala
config global y nada más**; **pandorx además materializa un perfil por
invocación** (el `--add-dir` + `--mcp-config` que ya existe). Las dos cosas
conviven: lo global se instala una vez, lo del perfil se arma en cada run.

---

## 11. Dónde vive la implementación

| Pieza | Dónde |
|---|---|
| El servicio del apply | `internal/orchestration/application/apply_skills/` |
| El comando | `internal/orchestration/adapters/cli_apply.go` (`pandorx apply [--revert] [--dry-run] [--verify]`) |
| La tabla de mecanismos | `internal/orchestration/application/apply_skills/apply_skills.mechanisms.go` |
| El manifest | `internal/agents/domain/manifest.go` y `internal/agents/adapters/manifest.go` |
| El registro que decide qué se puede escribir | `internal/agents/adapters/host_registry.go` |
| La resolución del root, compartida con la detección | `internal/agents/application/detect/service.go` (`ResolveRoot`, `ResolveLocations`) |
| La pantalla que dice qué se escribió | `internal/orchestration/adapters/tui/applying.go` |

Los **mecanismos que quedaron** (verificados contra los binarios instalados, no
contra la documentación):

| Agente | Mecanismo | Destino |
|---|---|---|
| Codex | nativo | el archivo canónico |
| MiniMax Code | nativo | el archivo canónico |
| Claude Code | symlink relativo | `~/.claude/skills/<id>` → `../../.agents/skills/<id>` |
| Antigravity | índice | entrada en `~/.gemini/config/skills.json` |

La entrada del índice de Antigravity apunta a la **carpeta** canónica y lleva
`include_only: ["<id>"]`: Antigravity escanea un nivel de profundidad, así que
una entrada por skill no encontraría nada, y una entrada sin `include_only` le
entregaría a Antigravity las skills que la persona ya tenía en esa carpeta.

`pandorx apply --verify` es la **verificación** de la §7: lee el manifest y el
disco, y responde con las cuatro comprobaciones —`structural`, `agent`,
`content`, `intact`— sin escribir nada. Una máquina que se desvió es una
decisión de la persona, no algo que se arregle a sus espaldas.

Las **reglas que el apply sostiene** (cada una con una prueba que la rompe para
comprobar que muerde):

- Lo que ya está y no es de pandorx se reporta y se deja intacto.
- Lo que se escribió en la corrida que falló se deshace; el manifest se escribe
  al final.
- Solo se borra lo que el manifest dice que es de pandorx, y solo lo que
  pandorx creó.
- Ningún destino está dentro de una ubicación de `kind: state`, y el registro
  decide qué se puede escribir, no la tabla de mecanismos.
