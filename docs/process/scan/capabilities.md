# Capacidades comparadas y modelo de consolidación

Proceso: qué significa **la misma cosa** en Claude Code, Codex y Antigravity; qué se
puede compartir tal cual, qué necesita traducción, y dónde debe vivir la copia
canónica cuando pandorx escribe.

Documentos relacionados:

- [`scan.md`](./scan.md) — detección de agentes instalados (mecanismos, registry, verificación)
- [`claude.md`](./claude.md) — Claude Code
- [`codex.md`](./codex.md) — Codex
- [`antigravity.md`](./antigravity.md) — Antigravity
- [`../apply/apply.md`](../apply/apply.md) — el proceso que decide **qué** se
  publica y **cómo** se referencia (este documento dice qué se puede; aquel
  decide qué se hace)

Todos los paths de este documento están verificados contra la documentación oficial
el **2026-10-19**. La columna "Verificado" de §9 dice de dónde sale cada dato.

---

## 1. Por qué existe este documento

Cada agente tiene su propio dialecto de configuración. La misma intención —"que este
proyecto use estos MCP servers", "que este agente aplique estas reglas"— se escribe de
forma distinta en cada lugar:

```text
Claude Code   →  .claude/settings.json      (JSON)
Codex         →  .codex/config.toml         (TOML)
Antigravity   →  settings.json              (JSON, sparse)
```

El costo no es escribir el archivo: es **mantenerlo**. Tres copias de la misma verdad
se desincronizan, y el que diverge primero es el que nadie recuerda.

Este documento responde dos preguntas:

1. **¿Qué es lo mismo?** (§3, §4, §5, §6, §7) — una matriz de equivalencias.
2. **¿Dónde vive la verdad y cómo la referencian los demás?** (§2) — el modelo de
   consolidación.

Lo que **no** hace: no decide todavía qué escribe pandorx. Eso es la slice de "apply"
(ver `scan.md` §4.4) y depende de estas decisiones.

---

## 2. El modelo de consolidación

### 2.1 Principio

> **Una sola fuente canónica. Los agentes la referencian; nadie la copia.**

Tres reglas que se derivan:

1. **El contenido canónico se escribe una vez**, en un directorio que pertenece a
   pandorx. Los directorios de cada agente son **destinos de referencia**, no de
   contenido.
2. **Una referencia es de un tipo o de otro**, y el tipo se elige por lo que el agente
   acepte, no por comodidad:
   - *Referencia por ruta* — el agente acepta un path arbitrario en su config.
   - *Symlink* — el agente exige una ubicación fija, pero el filesystem resuelve el
     enlace. Es lo que ya se hace a mano.
   - *Copia materializada* — el agente exige un formato propio que no puede apuntar a
     otro lado. Pandorx escribe la copia y la registra como derivada.
3. **Una capability que un agente no soporta se queda en el agente.** No se "traduce"
   a la fuerza. Si Codex no tiene reglas de instrucción, esa capability no existe
   para Codex, y la consolidación no la crea.

La regla 3 es la que evita el error clásico: construir un formato común que degrade
el formato bueno de cada agente.

### 2.2 Dónde vive lo canónico: dos capas, dos dueños

La línea de corte no es qué carpeta: es **quién escribe los bytes**.

> **`.agents/` = entrada.** Lo que escribe el usuario o el equipo.
> **`.pandorx/` = estado y derivados.** Lo que redacta pandorx.

Nada que pandorx redacta vive en `.agents/`. Nada que el usuario escribe vive en
`.pandorx/`.

**Por qué no todo en `.pandorx/`:**

1. `.pandorx/` va gitignored — contiene la base bbolt. Un symlink a un path
   gitignored, si se commitea, es **un symlink roto para todo el equipo**.
2. Codex y Antigravity leen `.agents/` de forma **nativa**. Con el canónico ahí,
   ninguno de los dos necesita un symlink: se ahorran 2 de 3.
3. Las skills escritas a mano viven hoy en `~/.claude/skills/`, `~/.codex/skills/`.
   Consolidarlas hacia `.pandorx/` obligaría a **mover contenido ajeno** dentro de
   pandorx: mal límite de producto.
4. Interoperabilidad: cualquier herramienta que adopte `.agents/` lo lee.

**Por qué no todo en `.agents/`:**

1. Los **hooks no son portables** (§4.3): el schema JSON difiere por agente. Su
   definición neutral tiene que vivir en un formato que controle pandorx.
2. **Codex no lee** `.agents/hooks.json` ni sabe leer `.agents/agents/<id>.md`
   (quiere TOML) → necesita render, y el render es de pandorx.
3. El catálogo, el manifest y el lineage son estado de pandorx, sin discusión.

**El único escenario donde `.pandorx/` gana entero:** que la dirección de producto
de pandorx sea *publicar y versionar su propia librería de skills*. Ahí pandorx es
autor y el canónico le pertenece. Es un registry, no un harness — otro producto.

**Layout:**

```text
.pandorx/                  ← estado de pandorx + derivados
├── pandorx.db             ← catálogo: MCP servers, perfiles, metadata de skills
├── config.json            ← governance
├── manifest.json          ← qué escribió pandorx, en qué path, referencia o copia
├── capabilities/          ← definiciones neutrales (hooks, MCP) que se renderizan
└── materialized/<agent>/  ← render por agente, cuando el formato difiere

.agents/                   ← entrada: config de agente compartida y portable
├── skills/<id>/SKILL.md   ← canónico en archivo
└── agents/<id>.md         ← canónico en archivo

.claude/  .codex/  ~/.gemini/  ← referencias (symlink) o renders
```

Hoy pandorx tiene dos de estas piezas, en lugares distintos:

| Pieza | Ubicación actual | Qué es |
|---|---|---|
| Catálogo | `.pandorx/pandorx.db` (bbolt) | Metadatos de skills, MCP servers y agent profiles. Buckets `skills`, `mcp_servers`, `agent_profiles`. |
| Render por agente | `.pandorx/materialized/<provider>/` | Copia en el formato del agente. **Solo existe para Claude.** |
| Marca de gestionado | `~/.pandorx/agents/manifest.json` | Qué agentes tienen config de pandorx aplicada. |

Falta la pieza de entrada: **el contenido canónico en disco**. El tipo `Skill`
guarda `ID`, `Version`, `Description` y `Source` — donde `Source` es una *etiqueta
de procedencia* (el test la usa como `Source: "catalog"`), no una ruta. No hay
campo para el cuerpo. Por eso el materializador de Claude sintetiza un stub:

```go
content := fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", skill.ID, skill.Description, skill.Source)
// internal/orchestration/adapters/providers/claude/materializer.go:43
```

Ver §10.4: ese stub **no es una skill válida** para ningún agente.

### 2.3 Los tres mecanismos de referencia

| Mecanismo | Cuándo aplica | Ejemplo verificado | Costo |
|---|---|---|---|
| **Referencia por ruta** | El agente acepta un path externo en su config | Codex: `path = "/path/to/skill/SKILL.md"` en la definición de la skill. Claude: `--add-dir`, `--mcp-config`, `--settings`. | Cero. Un solo archivo. |
| **Symlink** | El agente exige una ubicación fija | Codex + Antigravity: `.agents/skills/<id>/` → canónico. Claude: `.claude/skills/<id>/` → canónico. | Un enlace por skill y por agente. |
| **Copia materializada** | El agente exige un formato propio que no puede apuntar afuera | Codex `config.toml` (TOML), Antigravity `settings.json` (sparse), hooks JSON con schema distinto por agente. | Un archivo por agente. Es lo que ya hace el materializador de Claude. |

**Por qué el symlink es la costura natural entre Codex y Antigravity:** los dos leen
skills desde `.agents/skills/` — verificado en la doc oficial de cada uno (§3, fila
"Skill"). Codex escanea `.agents/skills` en cada directorio desde el cwd hasta la raíz
del repo; Antigravity usa `<workspace-root>/.agents/skills/`. Claude Code, en cambio,
usa `.claude/skills/` — pero sigue el mismo estándar abierto **Agent Skills**
(`agentskills.io`), o sea que el `SKILL.md` es el mismo archivo.

```text
.agents/skills/deploy/SKILL.md              ← canónico, una sola copia
      │
      ├── Codex        → lee .agents/skills nativo, cero symlinks
      ├── Antigravity  → lee .agents/skills nativo, cero symlinks
      └── Claude Code  → symlink .claude/skills/deploy → ../.agents/skills/deploy
```

Una escritura, tres agentes. Y con los mecanismos nativos de referencia (§2.6), el
symlink de Claude Code también se puede evitar: `--add-dir` o `--plugin-dir`.

### 2.4 Reglas y trampas del symlink

- **Nunca** enlazar una ubicación de kind `state` (`~/.claude.json`,
  `~/.codex/auth.json`, `~/.gemini/antigravity/mcp_oauth_tokens.json`). El invariante
  `TestRegistryNeverWritesStateLocations` no cubre symlinks: el test mira el
  `Writable` del registry, no el filesystem.
- **Un symlink roto es peor que un archivo ausente**: el agente no va a avisar, va a
  ignorar la capability en silencio. Por eso el manifest tiene que registrar el
  destino esperado, no solo "esto está aplicado".
- **Windows**: crear symlinks requiere privilegios o Developer Mode. El fallback es
  copia materializada + registro de "es una copia, hay que refrescar". El manifest
  tiene que distinguir *referencia* de *copia derivada*.
- **CWD relativo**: un symlink relativo se resuelve contra el directorio del propio
  enlace, no contra el cwd del proceso. Los symlinks hacia el home de pandorx
  deberían ser absolutos, o relativos al repo de forma explícita.
- **Ownership**: `.agents/` es un namespace **compartido** con el usuario y con otras
  herramientas. pandorx gestiona un subconjunto y lo declara en el manifest. Nunca
  sobrescribe una skill que no es suya, nunca borra una que no reconoce.
- **Colisión de nombres**: Codex **no mergea** skills con el mismo `name` — "both can
  appear in skill selectors". Si pandorx genera `deploy` y el usuario ya tiene
  `deploy`, aparecen dos. El registro tiene que detectar el choque y rehusar, o
  namespacear.
- **El symlink no puede apuntar a `.pandorx/`**: ese path va gitignored, así que un
  symlink a él commiteado llega roto al equipo. Los symlinks de un repo apuntan a
  paths commiteables (`.agents/`), y los de nivel usuario son absolutos.

### 2.5 Qué capability puede vivir en `.agents/` y cuál no

El canónico solo puede ser un archivo compartido **cuando los tres agentes leen los
mismos bytes**. Esa condición se cumple para skills y (con una salvedad) para MCP;
no se cumple para hooks, subagentes en Codex ni archivos de instrucciones.

| Capability | Canónico | Codex | Antigravity | Claude Code |
|---|---|---|---|---|
| **Skill** | `.agents/skills/<id>/SKILL.md` | ✅ nativo | ✅ nativo | symlink → `.claude/skills/<id>` |
| **Skill (user)** | `~/.agents/skills/<id>/` | ✅ nativo | índice `~/.gemini/config/skills.json` (§2.6) | symlink → `~/.claude/skills/<id>` |
| **Subagente** | `.agents/agents/<id>.md` | render TOML | ✅ nativo | symlink → `.claude/agents/<id>.md` |
| **MCP (stdio)** | `.pandorx/` (catálogo) → render | render `config.toml` | render `.agents/mcp_config.json` | render `.mcp.json` |
| **MCP (remoto)** | `.pandorx/` (catálogo) → render | render `config.toml` | render con `serverUrl` | render con `url` |
| **Hooks** | `.pandorx/capabilities/` (def. neutral) → render | render `.codex/hooks.json` | render `.agents/hooks.json` | render `.claude/settings.json` |
| **Instrucciones** | ❌ nombre por agente | `AGENTS.md` | `AGENTS.md` / `GEMINI.md` | `CLAUDE.md` |

Tres consecuencias:

1. **Las skills son el caso limpo**: un archivo, tres agentes, y Codex y Antigravity
   no necesitan ni un symlink.
2. **El MCP remoto no es symlinkeable**: Antigravity exige `serverUrl` y rechaza
   `url`; Claude usa `url`. El catálogo bbolt ya tiene `Transport`, `URL` y
   `Command` estructurados → de ahí sale el render por agente.
3. **Los hooks nunca son compartibles**: el schema difiere. De ahí la definición
   neutral en `.pandorx/capabilities/`.

### 2.6 Mecanismos nativos de referencia

El symlink no es la única forma de apuntar a otro lado, y **los binarios tienen
mecanismos que la doc oficial no siempre destaca**. Los tres verificados en los
binarios instalados.

**Antigravity — índice JSON.** Cada tipo de customization tiene un archivo de
configuración en su raíz (`.agents/` en el proyecto, `~/.gemini/config/` global):

| Tipo | Archivo |
|---|---|
| Skills | `skills.json` |
| Plugins | `plugins.json` |
| Rules | `rules.json` |
| Agents | `agents.json` |

El esquema es el mismo para todos:

```json
{
  "inherits": [
    { "path": "/path/to/shared/skills.json", "include_only": ["linter-skill"], "exclude": ["deprecated-skill"] }
  ],
  "entries": [
    { "path": "path/to/my/project/skills", "exclude": ["experimental-.*"] },
    { "path": "~/personal-skills" }
  ]
}
```

- `entries`: directorios que escanear, **un nivel de profundidad**.
- `inherits`: otros archivos de configuración; sus entries se fusionan en orden.
- `include_only` / `exclude`: patrones de nombres relativos al `path`.
- Un `path` relativo resuelve contra el directorio que contiene el dot-dir que lo
  declara; uno absoluto o `~` apunta a cualquier lado del disco.

Dentro de un proyecto estos archivos se respetan en **cada** `.agents/` entre el cwd
y la raíz del repo, así que uno en la raíz aplica desde cualquier subdirectorio.

> **Consecuencia directa:** Antigravity puede consumir un directorio compartido de
> skills —propio, del equipo o del home— **sin symlink**, declarándolo en un índice.
>
> **Lo que pandorx escribe** (`apply.md` §11): la entrada apunta a la **carpeta**
> canónica, `~/.agents/skills`, y lleva `include_only: ["<id>"]`. La carpeta es
> la que se escanea un nivel de profundidad, así que una entrada por skill no
> encontraría nada; y `include_only` es lo que evita que Antigravity reciba las
> skills que la persona ya tenía en esa carpeta.

**Codex — ruta por skill.** El binario declara sus capability roots como `skills`,
`agents/skills` y `plugins/cache`, y las skills se pueden declarar con una ruta
absoluta:

```toml
path = "/path/to/skill/SKILL.md"
```

Codex además trae su propio `skill-creator`, que dice: *"Respect a user-specified
location; otherwise create discoverable skills in `$CODEX_HOME/skills`, or
`~/.codex/skills` when `CODEX_HOME` is unset."* → **`$CODEX_HOME/skills` es un scope
de usuario real**, y `$CODEX_HOME` puede estar redefinido.

**Claude Code — directorios añadidos y plugins.**

- `--add-dir <dir>` carga `<dir>/.claude/skills/`, `<dir>/.claude/commands/` y
  `<dir>/.claude/agents/`.
- `--plugin-dir <dir>` carga un plugin desde cualquier ruta:
  `<dir>/.claude-plugin/plugin.json` y `<dir>/skills/`.

Claude Code **no tiene índice**: exige el prefijo `.claude/`. Es el único de los
tres que necesita un symlink — o un directorio con forma de plugin.

**El cuadro final de referencias:**

| Capability | Canonónico | Codex | Antigravity | Claude Code |
|---|---|---|---|---|
| Skill (proyecto) | `<repo>/.agents/skills/<id>/` | nativo | nativo | `--add-dir` con `.claude/skills/`, o symlink |
| Skill (usuario) | `~/.agents/skills/<id>/` | nativo | índice `~/.gemini/config/skills.json` | symlink a `~/.claude/skills/<id>` |
| Skill (ruta explícita) | cualquiera | `path = "/abs/SKILL.md"` | índice `entries` | `--plugin-dir` |

**El symlink queda como último recurso**, no como el mecanismo por defecto. Y cuando
se usa, tiene que ser un symlink *dentro* de la capa de entrada (`.agents/`,
`.claude/`), nunca hacia `.pandorx/`, que va gitignored.

---

## 3. Tabla maestra de equivalencias

Leyenda: ✅ soportado nativamente · ⚠️ soportado con otro significado · ❌ no existe.

| Concepto | Claude Code | Codex | Antigravity |
|---|---|---|---|
| **Instrucciones** | `CLAUDE.md` (raíz o `.claude/`), `~/.claude/CLAUDE.md` | `AGENTS.md` (raíz), `~/.codex/AGENTS.md` | `AGENTS.md` o `GEMINI.md` por directorio, `~/.gemini/config/AGENTS.md` |
| **Skill** | `.claude/skills/<id>/SKILL.md`<br>`~/.claude/skills/<id>/SKILL.md` | `.agents/skills/<id>/SKILL.md` (repo, cwd→raíz)<br>`~/.agents/skills/<id>/`<br>`/etc/codex/skills/<id>/` | `.agents/skills/<id>/SKILL.md`<br>`~/.gemini/antigravity-cli/skills/<id>/` (CLI)<br>`~/.gemini/config/skills/<id>/` (App) |
| **Slash command** | `.claude/commands/<id>.md` — *legacy, fusionado con skills* | ❌ (custom prompts deprecated) | ✅ derivado automáticamente de cada skill |
| **Subagente** | `.claude/agents/<id>.md` (frontmatter) | `.codex/agents/<id>.toml`, `~/.codex/agents/<id>.toml` | `.agents/agents/<id>.md`, `~/.gemini/config/agents/<id>.md` |
| **Hooks** | `settings.json` → `hooks` + `.claude/hooks/*.sh` | `~/.codex/hooks.json`, `.codex/hooks.json`, `[hooks]` en `config.toml`, `hooks/hooks.json` de plugin | `.agents/hooks.json`, `~/.gemini/config/hooks.json`, dentro de `settings.json`, `hooks.json` de plugin |
| **Reglas de instrucción** | `.claude/rules/` | ❌ (ver §6 — `.rules` es otra cosa) | `.agents/rules/*.md` con frontmatter `trigger` |
| **Plugin** | `.claude-plugin/plugin.json` + `skills/`, `agents/`, `hooks/`, `.mcp.json` | `plugin.json` en la raíz (portable); legacy `.codex-plugin/plugin.json` | `plugin.json` en la raíz + `mcp_config.json`, `hooks.json`, `skills/`, `agents/`, `rules/` |
| **Marketplace** | `.claude-plugin/marketplace.json` | `marketplaces.<n>.source` → git, o dir local con `.agents/plugins/marketplace.json` | `agy plugin install` (marketplace oficial) |
| **MCP servers** | `.mcp.json` (proyecto)<br>`~/.claude.json` (usuario — **state**) | `[mcp_servers.<id>]` en `config.toml` | `.agents/mcp_config.json` (proyecto)<br>`~/.gemini/config/mcp_config.json` (global) |
| **Memoria** | `.claude/agent-memory/`, `~/.claude/projects/` | `features.memories` (off por defecto) | `~/.gemini/antigravity-cli/brain/` |
| **Estilo de salida** | `.claude/output-styles/` | ❌ | ❌ (statusline propio del CLI) |
| **Temas** | `.claude/themes/` | ❌ | ❌ (tema del CLI/IDE) |
| **Keybindings** | ❌ | ❌ | `keybindings.json` |
| **Workflows** | `.claude/workflows/` | ❌ | ❌ (IDE workflows, solo App) |
| **Config principal** | `settings.json` (JSON) | `config.toml` (TOML) | `settings.json` (JSON, sparse) |

### 3.1 Lectura de la tabla

Tres cosas que la tabla deja claras y que no se ven mirando un agente solo:

1. **Los tres leen `SKILL.md`.** Es el único formato de archivo realmente compartido.
   El resto son contenedores de formatos distintos.
2. **El nombre del archivo de instrucciones no coincide**: `CLAUDE.md`, `AGENTS.md`,
   `GEMINI.md`. El contenido es Markdown plano en los tres casos, pero el nombre es
   lo que el agente busca. Un symlink resuelve esto sin traducción.
3. **Codex no tiene reglas de instrucción.** Es el único hueco grande de la matriz.

---

## 4. Hooks — el detalle

Es la capacidad que más se parece entre los tres y la que más difiere en los
detalles. La diferencia principal no es el formato: es el **vocabulario de eventos**.

### 4.1 Eventos

| Evento | Claude Code | Codex | Antigravity |
|---|---|---|---|
| `SessionStart` | ✅ | ✅ | ✅ |
| `SessionEnd` | ✅ | ✅ | ❌ |
| `PreToolUse` | ✅ | ✅ | ✅ |
| `PostToolUse` | ✅ | ✅ | ✅ |
| `PostToolUseFailure` | ✅ | ❌ | ❌ |
| `PermissionRequest` | ✅ | ✅ | ❌ |
| `UserPromptSubmit` | ✅ | ✅ | ⚠️ `PreInvocation` |
| `Stop` | ✅ | ✅ | ✅ |
| `SubagentStart` | ✅ | ✅ | ❌ |
| `SubagentStop` | ✅ | ✅ | ❌ |
| `Interrupt` | ❌ | ✅ | ❌ |
| `PreCompact` | ✅ | ✅ | ❌ |
| `PostCompact` | ❌ | ✅ | ❌ |
| `Notification` | ✅ | ❌ | ❌ |
| `TeammateIdle` | ✅ | ❌ | ❌ |
| `ConfigChange` | ✅ | ❌ | ❌ |
| `WorktreeCreate` / `WorktreeRemove` | ✅ | ❌ | ❌ |
| `PreInvocation` / `PostInvocation` | ❌ | ❌ | ✅ |

**Subconjunto común de los tres: `SessionStart`, `PreToolUse`, `PostToolUse`, `Stop`.**

Ese es el núcleo portable. `PreInvocation`/`PostInvocation` de Antigravity son el
equivalente funcional de `UserPromptSubmit` y del cierre de turno, pero con otro
nombre: no se pueden portar por copia, sí por traducción.

### 4.2 Dónde se declaran

| | Claude Code | Codex | Antigravity |
|---|---|---|---|
| Global | `~/.claude/settings.json` | `~/.codex/hooks.json`, `~/.codex/config.toml` | `~/.gemini/config/hooks.json`, o dentro de `~/.gemini/antigravity-cli/settings.json` |
| Proyecto | `{project}/.claude/settings.json` | `{project}/.codex/hooks.json`, `{project}/.codex/config.toml` | `{project}/.agents/hooks.json` |
| Plugin | `hooks/hooks.json` | `hooks/hooks.json` | `hooks.json` |

Los tres aceptan hooks de plugin. Los tres **acumulan**: si hay hooks en varias
capas, se ejecutan todos y la precedencia no reemplaza. Codex lo dice explícito:
*"Matching hooks from multiple files all run"*.

### 4.3 Formato

Los tres usan JSON, pero la **forma** del árbol es distinta:

```jsonc
// Claude Code — en settings.json, objeto por evento
{ "hooks": { "PreToolUse": [ { "matcher": "Bash", "hooks": [ … ] } ] } }

// Codex — hooks.json o [hooks] en config.toml, mismo shape que Claude
{ "PreToolUse": [ { "matcher": "Bash", "hooks": [ … ] } ] }

// Antigravity — objeto POR HOOK, con los eventos adentro
{ "my-linter": { "enabled": true, "PostToolUse": [ { "matcher": "run_command", … } ] } }
```

Antigravity envuelve en un nivel más: **la clave de primer nivel es el nombre del
hook**, y `enabled: false` lo apaga sin borrarlo. Claude y Codex no tienen ese
concepto de "hook con nombre" — la clave es el evento.

**Consecuencia para la consolidación:** el *contenido* de un hook (el comando, el
timeout, el matcher) sí es portable. El *envoltorio* no. Un hook de pandorx necesita
tres envoltorios, uno por agente, generated desde una sola definición.

### 4.4 Seguridad

Codex exige **trust review** para hooks no gestionados antes de ejecutarlos. Claude
Code tie hooks al modelo de permisos. Antigravity tiene el flag `enabled`. Los tres
tratan el hook como código arbitrario: es la capability de mayor riesgo de las tres.

---

## 5. MCP servers

| Aspecto | Claude Code | Codex | Antigravity |
|---|---|---|---|
| Ubicación global | `~/.claude.json` (**state**, no escribible) | `~/.codex/config.toml` | `~/.gemini/config/mcp_config.json` |
| Ubicación de proyecto | `{project}/.mcp.json` | `{project}/.codex/config.toml` | `{project}/.agents/mcp_config.json` |
| Archivo alterno | `--mcp-config <path>` | — | `mcp_config.json` de plugin |
| stdio | `command`, `args`, `env` | `command`, `args`, `env`, `env_vars`, `cwd` | `command`, `args`, `env`, `cwd` |
| HTTP | `url`, `headers` | `url`, `http_headers`, `bearer_token_env_var`, `oauth` | `url`, `headers` |
| Timeouts | `startup_timeout_sec`, `tool_timeout_sec` | `startup_timeout_sec`, `tool_timeout_sec` | — |
| Aislamiento de tools | `enabled_tools` / `disabled_tools` | `enabled_tools` / `disabled_tools` | — |
| Credenciales | archivo aparte | `mcp_oauth_credentials_store` | `~/.gemini/antigravity/mcp_oauth_tokens.json` |

**Portable 1:1 en el modelo de servidor** (`command`+`args`+`env` para stdio, `url`
para HTTP). **No portable en la clave**: `mcpServers` en Claude, `mcp_servers.<id>`
en Codex, `mcpServers` en Antigravity. Tampoco en el scoping: cada agente tiene un
mecanismo distinto para separar global de proyecto.

**Trampa de alcance ya documentada** (`antigravity.md` §6):
`~/.gemini/config/mcp_config.json` lo comparte con Gemini CLI. Un merge de pandorx
que lo tocara afecta a otra herramienta.

---

## 6. Rules — el falso gemelo

Esta fila de la tabla necesita su propia sección, porque **"rules" significa dos
cosas distintas** y confundirlas produce una capability rota:

| | Claude `.claude/rules/` | Antigravity `.agents/rules/*.md` | Codex `.codex/rules/*.rules` |
|---|---|---|---|
| Qué es | Instrucciones para el modelo | Instrucciones para el modelo | **Política de ejecución** |
| Formato | Markdown (+ frontmatter) | Markdown con frontmatter `trigger` obligatorio | `prefix_rule(pattern=[…], decision="prompt"\|"allow"\|"deny")` |
| Efecto | Guían la respuesta | Guían la respuesta | Decide si un comando corre **fuera del sandbox** |
| Cumulativo | — | ✅ explícitamente acumulativo | Por prefijo de comando |

Codex **no tiene** reglas de instrucción. Su `.rules` es exec-policy: el mecanismo
de `approval_policy` y `execpolicy`, no un lugar donde poner instrucciones.

Corolario: si pandorx quiere distribuir "reglas" a los tres agentes, para Codex eso
no existe como tal. La traducción posible es a `AGENTS.md` (instrucciones) o a
`developer_instructions` de un subagente — no a `.rules`.

---

## 7. Subagentes e instrucciones

### 7.1 Formato

| | Archivo | Formato | Campos mínimos |
|---|---|---|---|
| Claude Code | `.claude/agents/<id>.md` | Markdown + frontmatter | `name`, `description` |
| Antigravity | `.agents/agents/<id>.md` | Markdown + frontmatter YAML | metadata, capability limits, execution policies |
| Codex | `.codex/agents/<id>.toml` | TOML | `name`, `description`, `developer_instructions` |

Claude y Antigravity comparten formato → un `.md` con frontmatter sirve para los dos
si los nombres de campo coinciden. Codex usa TOML → necesita traducción, no symlink.

### 7.2 La costura que Codex sí ofrece

Codex separa el *rol* de su *capa de configuración*:

```toml
[agents.reviewer]
description = "…"
config_file = "/ruta/al/rol.toml"   # relativo resuelve contra el config que lo declara
```

Y las skills aceptan un path explícito:

```toml
path = "/path/to/skill/SKILL.md"
```

Son dos mecanismos de **referencia por ruta** nativos: no necesitan symlink ni copia.
Es la vía más limpia cuando el agente la soporta.

### 7.3 Instrucciones

| | Global | Proyecto | Por directorio |
|---|---|---|---|
| Claude Code | `~/.claude/CLAUDE.md` | `{project}/CLAUDE.md`, `{project}/.claude/CLAUDE.md` | — |
| Codex | `~/.codex/AGENTS.md` | `{project}/AGENTS.md` | — |
| Antigravity | `~/.gemini/config/AGENTS.md`, `~/.gemini/AGENTS.md` | `{project}/AGENTS.md` o `GEMINI.md` | ✅ `<dir>/AGENTS.md`, `<dir>/.agents/AGENTS.md` — se camina el árbol desde el archivo editado hasta la raíz del workspace |

Antigravity es el único con scoping por directorio. Y sus reglas son **acumulativas**
— se combinan todos los scopes en el prompt, no se reemplazan.

---

## 8. Plugins y marketplaces

Los tres tienen plugins con la misma idea: un directorio que empaqueta skills,
agents, hooks y MCP servers, y se instala como una unidad.

| | Manifest | Componentes | Marketplace |
|---|---|---|---|
| Claude Code | `.claude-plugin/plugin.json` | `skills/`, `agents/`, `hooks/`, `.mcp.json` | `.claude-plugin/marketplace.json` |
| Codex | `plugin.json` en la raíz (portable); legacy `.codex-plugin/plugin.json` | `skills/`, `mcp.json`, `.mcp.json`, `.app.json` | `marketplaces.<n>.source` → git, o dir con `.agents/plugins/marketplace.json` |
| Antigravity | `plugin.json` en la raíz | `skills/`, `agents/`, `rules/`, `hooks.json`, `mcp_config.json` | `agy plugin install` (oficial) |

**Antigravity y Codex comparten el nombre del manifest** (`plugin.json` en la raíz) y
Codex acepta el formato "portable Agent Plugins". Claude Code usa un subdirectorio
(`.claude-plugin/`). Un plugin portable de Codex no se instala tal cual en Claude
Code: hay que mover el manifest.

Un plugin es la unidad natural de **distribución** de una capability compartida. Un
plugin de skills es portable entre Codex y Antigravity; para Claude Code necesita el
manifest movido.

---

## 9. Veredicto de portabilidad

### 9.1 Portable tal cual (mismos bytes)

| Capability | Por qué |
|---|---|
| **Skill (`SKILL.md`)** | Los tres siguen el estándar abierto Agent Skills (`agentskills.io`). Mismo archivo, mismo frontmatter `name` + `description`. |
| **MCP server (modelo)** | `command`/`args`/`env` (stdio) y `url` (HTTP) existen en los tres. Solo cambia el nombre de la clave. |

### 9.2 Portable con traducción

| Capability | Traducción | Costo |
|---|---|---|
| Subagente | `.md` + frontmatter ↔ `.toml` | Media: frontmatter → TOML y de vuelta. |
| Hook | Wrapper JSON por agente + subconjunto común de 4 eventos | Media: un generador de wrapper por agente. |
| Instrucciones | Mismo Markdown, distinto nombre de archivo | Baja: symlink o copia. |
| Plugin | Mover el manifest | Baja. |
| Reglas | → `AGENTS.md` o `developer_instructions` (Codex no tiene reglas) | Media: cambia la semántica de la capability. |

### 9.3 No portable

| Capability | Por qué |
|---|---|
| Output styles, temas, keybindings, workflows | Existen en un solo agente. |
| Memoria | Mecanismos distintos: archivos vs `features.memories` vs `brain/`. |
| Codex `.rules` | Exec-policy, no instrucciones. No es la misma capability. |
| Marketplaces | Catálogos con formatos y orígenes distintos. |

### 9.4 Verificación de cada bloque

| Bloque | Fuente | Estado |
|---|---|---|
| Claude Code skills/hooks/plugins/marketplaces | `code.claude.com/docs/en/{skills,hooks,plugins,plugins/create,plugin-marketplaces}` | Verificado 2026-10-19 |
| Codex hooks | `developers.openai.com/codex/hooks` | Verificado 2026-10-19 |
| Codex skills | `learn.chatgpt.com/docs/build-skills` | Verificado 2026-10-19 |
| Codex subagents | `developers.openai.com/codex/agent-configuration/subagents` | Verificado 2026-10-19 |
| Codex config reference | `developers.openai.com/codex/config-file/config-reference` | Verificado 2026-10-19 |
| Codex plugins | `developers.openai.com/plugins/build/plugins` | Verificado 2026-10-19 |
| Antigravity hooks | `antigravity.google/docs/hooks` | Verificado 2026-10-19 |
| Antigravity skills | `antigravity.google/docs/skills` | Verificado 2026-10-19 |
| Antigravity rules | `antigravity.google/docs/rules` | Verificado 2026-10-19 |
| Antigravity subagents | `antigravity.google/docs/subagents` | Verificado 2026-10-19 |
| Antigravity plugins | `antigravity.google/docs/plugins` | Verificado 2026-10-19 |
| Antigravity MCP | `antigravity.google/docs/mcp` | Verificado 2026-10-19 |
| Antigravity settings | `antigravity.google/docs/settings` | Verificado 2026-10-19 |
| Mecanismos nativos de referencia: índice JSON de Antigravity, `path` por skill de Codex, `--add-dir` / `--plugin-dir` de Claude Code | Binarios instalados `agy` y `codex` (strings y doc embebida) + `code.claude.com/docs/en/skills` | Verificado 2026-10-19 |
| Output styles, themes, workflows de Claude | `claude.md` (doc oficial citada) | No re-verificado en esta pasada |
| Ubicaciones de Codex en la máquina de desarrollo | `codex.md` §5 | Observado, no contrastado contra la doc oficial |

---

## 10. Implicancias para pandorx

### 10.1 Lo que ya está

- Catálogo canónico de skills y MCP servers en bbolt, con perfiles que los componen
  (`AgentProfile`).
- Render por agente para Claude: `.pandorx/materialized/claude/`, entregado por
  `--add-dir` (skills) y `--mcp-config` (MCP).

### 10.2 Cambio de modelo: de autor a índice

Hoy pandorx **sintetiza** el cuerpo de una skill a partir de metadata. Con el
layout de §2.2, pandorx pasa a **indexar** skills que viven en `.agents/` y a
**referenciar** ese archivo.

Consecuencias:

1. `Skill` necesita un campo que apunte al cuerpo: `Path` (o `Content`).
   `Source` es procedencia —el test la usa como `Source: "catalog"`—, no ubicación.
2. Hace falta un paso de **descubrimiento**: escanear `.agents/skills/` (del cwd a la
   raíz del repo) y `~/.agents/skills/`, y registrar lo que se encuentre.
3. El materializador deja de sintetizar el body y pasa a **referenciar** el archivo
   real.
4. `AgentProfile` no cambia: sigue componiendo IDs. Lo que cambia es de dónde sale
   el cuerpo.

Esto es un cambio de **semántica del catálogo**, no solo de layout.

### 10.3 Lo que falta

1. **Materializadores para Codex y Antigravity.** Solo Claude tiene uno. Codex
   necesita `config.toml` (TOML) + paths; Antigravity necesita `settings.json`
   (sparse) + `mcp_config.json` + `hooks.json`.
2. **Estrategia por par (capability, agente)** — §2.3, §2.5 y §2.6 ya la resuelven:
   referencia por ruta cuando el agente la soporta (Codex `path =`; Claude
   `--add-dir` y `--plugin-dir`), índice JSON cuando existe (Antigravity
   `skills.json`), symlink solo cuando no queda otra (Claude Code, en `.claude/`).
3. **Un manifest que distinga referencia de copia.** El manifest actual
   (`~/.pandorx/agents/manifest.json`) solo dice "este agente tiene config de
   pandorx aplicada". Para consolidar hace falta saber *qué* se applique, *a qué
   path*, y *si es referencia o copia*.
4. **Detección de ownership en `.agents/`**: qué skills son del usuario y cuáles son
   de pandorx, para no pisar ni borrar lo ajeno.

### 10.4 Defecto detectado: el `SKILL.md` materializado no es una skill válida

`fmt.Sprintf("# %s\n\n%s\n\nSource: %s\n", ...)` produce Markdown **sin frontmatter**.
Los tres agentes lo exigen:

| Fuente | Requisito |
|---|---|
| Claude Code | "YAML frontmatter between `---` markers that tells Claude when to use the skill" |
| Antigravity | "Every `SKILL.md` file begins with YAML frontmatter defining its name and triggering criteria" |
| Codex | "The `SKILL.md` file must include `name` and `description`" |
| Spec Agent Skills | `name` + `description` obligatorios; el directorio debe llamarse igual que `name` |

Hoy la skill materializada **no la reconoce ningún agente**. Es un bug de la slice
actual, independiente del layout — pero hay que arreglarlo igual.

### 10.5 El caso de las skills, resuelto

Es la capability con mejor relación esfuerzo/beneficio:

```text
.agents/skills/<id>/SKILL.md            ← canónico, en el estándar
      │
      ├── Codex        → nativo, cero symlinks
      ├── Antigravity  → nativo, cero symlinks
      └── Claude Code  → symlink .claude/skills/<id> → ../../.agents/skills/<id>
```

Un archivo, tres agentes, un solo symlink. Y cuando un agente necesite una
configuración adicional —un hook, un MCP server, un subagente con su propio
formato— esa piece va en el directorio del agente, como en §2.1 regla 3.

---

## 11. Discrepancias detectadas contra el registry

Al contrastar esta matriz contra `internal/agents/adapters/host_registry.go` aparecen
huecos que la slice de detección (§4.4 de `scan.md`) debería corregir:

| # | Discrepancia | Detalle | Estado |
|---|---|---|---|
| 1 | **Codex skills: la ruta de usuario real** | El registry lista `~/.codex/skills`. La doc oficial lista `.agents/skills` (repo), `~/.agents/skills` (user) y `/etc/codex/skills` (admin). `~/.codex/skills` **no aparece** en la tabla de ubicaciones. Existe en la máquina de desarrollo, lo que sugiere una versión anterior o una convención no documentada — pero no es la que la doc describe. | **Parcial**: el binario instalado dice *"create discoverable skills in `$CODEX_HOME/skills`, or `~/.codex/skills` when `CODEX_HOME` is unset"*, así que `~/.codex/skills` **sí** es la ruta de usuario real. Se declararon las tres. |
| 2 | **Falta `.agents/skills` de Codex** | Es la ubicación de proyecto y la que Codex escanea con más prioridad. No está en el registry. | **Corregido**: `~/.agents/skills` y `{project}/.agents/skills` declarados. |
| 3 | **Antigravity no tiene directorios de extensión** | El registry de Antigravity solo lista `settings.json`, `keybindings.json`, `plugins`, los dos `mcp_config.json`, `history.jsonl` y `antigravity-ide`. Faltan `skills/`, `agents/`, `rules/`, `hooks.json` y los paths de workspace `.agents/*`. | **Corregido**: el binario de `agy` lee `.agents/{skills,agents,rules,hooks.json,plugins}` y `~/.gemini/config/{skills,plugins,hooks.json}`. Todos declarados. |
| 4 | **Antigravity global de skills** | El registry no lista ni `~/.gemini/antigravity-cli/skills/` (CLI) ni `~/.gemini/config/skills/` (App). | **Corregido**: `~/.gemini/config/skills` declarado. `~/.gemini/antigravity-cli/skills` existe en la máquina pero el binario no lo referencia como ruta de lectura propia: las extensiones del CLI se montan dentro de `plugins/<name>/`, que ya está declarado. |
| 5 | **Codex `rules` sin distinguir semántica** | El registry llama "rules" a `~/.codex/rules`, que es exec-policy. Un usuario que lo lea como "reglas de instrucción" va a meter la cosa equivocada. | **Corregido**: el propósito dice "exec-policy rules controlling commands run outside the sandbox". |
| 6 | **Codex hooks sin el path de proyecto** | El registry lista `~/.codex/hooks.json` pero no `{project}/.codex/hooks.json`, ni el `[hooks]` inline de `config.toml`. | **Corregido**: `{project}/.codex/hooks.json` declarado. El `[hooks]` inline vive dentro de `config.toml`, que ya está declarado. |

Las siete son de lectura, no de escritura: el registry marca dónde *mirar*, no qué
modificar. Ninguno rompe el invariante de `state`.
| 7 | **Antigravity sin scope de usuario para subagentes** | El registry declara `~/.gemini/config/skills`, `~/.gemini/config/plugins` y `~/.gemini/config/hooks.json`, pero **no** `~/.gemini/config/agents/`, que es donde Antigravity busca los subagentes globales. Sin él, la detección no puede reportar el lugar donde vive un subagente de usuario. | **Pendiente**: declarar `~/.gemini/config/agents`. La doc oficial lo lista como "Global Customizations — Machine-wide / All Projects". |

---

## 12. Riesgo

- **El riesgo de la consolidación es el de escribir dos veces.** Si pandorx escribe
  un archivo en el home del agente y además en su canónico, los dos divergen y el
  agente lee el que no debería. El manifest tiene que ser la única fuente de verdad
  sobre qué existe.
- **Symlinks hacia el home de pandorx** cruzan la frontera entre el estado gestionado
  y el estado del usuario. Si el usuario edita el archivo a través del symlink, edita
  el canónico: eso es lo correcto, y también significa que pandorx no debe
  sobrescribir un archivo que el usuario ya editó sin un merge explícito.
- **Hooks son ejecución arbitraria.** Consolidar hooks entre agentes multiplica la
  superficie: un hook en tres agentes corre tres veces por sesión. El timeout y el
  matcher son la única defensa.
- **`~/.gemini/config/` es territory compartido** con Gemini CLI (y el registry de
  Codex propone `~/.agents/` en el home, que también puede estar ocupado). El bloque
  propio de pandorx es la única forma segura de escribir ahí.
