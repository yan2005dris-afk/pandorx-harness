# Claude Code — detección

Fuente: [code.claude.com/docs/en/claude-directory](https://code.claude.com/docs/en/claude-directory)
y [code.claude.com/docs/en/settings](https://code.claude.com/docs/en/settings).

Binario: `claude`. Verificado en la máquina de desarrollo: `2.1.238 (Claude Code)`.

---

## 1. Raíz de configuración

| Ámbito | Ruta |
|---|---|
| Usuario | `~/.claude/` |
| Proyecto | `{project}/.claude/` |
| Override | `CLAUDE_CONFIG_DIR` reemplaza `~/.claude` por completo |

`CLAUDE_CONFIG_DIR` mueve **settings, historial de sesión y plugins** juntos.
No es solo `settings.json`. En la máquina de desarrollo está sin definir.

## 2. Ubicaciones a detectar

### 2.1 Configuración (escribible)

| Ruta | Kind | Propósito |
|---|---|---|
| `~/.claude/settings.json` | `config` | permisos, hooks, modelo, env vars — alcance global |
| `{project}/.claude/settings.json` | `config` | equipo; se commitea al repo |
| `{project}/.claude/settings.local.json` | `config` | overrides personales del proyecto; gitignored |

`settings.local.json` es la de mayor precedencia entre las editables por el
usuario. Claude Code la escribe la primera vez que aprobás un permiso en
permanencia, y la agrega sola a los global git excludes.

### 2.2 Estado y credenciales (nunca escribible)

| Ruta | Kind | Contenido |
|---|---|---|
| `~/.claude.json` | `state` | sesión OAuth, decisiones de trust por proyecto, MCP servers de scope usuario, preferencias globales |
| `~/.claude/projects/` | `state` | auto-memory por proyecto (Claude escribe) |

`~/.claude.json` contiene `primaryApiKey` y `oauthAccount`. **Nunca** es
destino de escritura de pandorx.

### 2.3 Extensiones (directorios)

| Ruta | Kind | Propósito |
|---|---|---|
| `~/.claude/skills/` | `directory` | skills personales |
| `~/.claude/agents/` | `directory` | subagentes (`.md` con frontmatter) |
| `~/.claude/commands/` | `directory` | slash commands de una línea |
| `~/.claude/hooks/` | `directory` | scripts de hooks |
| `~/.claude/plugins/` | `directory` | plugins |
| `~/.claude/rules/` | `directory` | reglas con scope de path |
| `~/.claude/output-styles/` | `directory` | estilos de output |
| `~/.claude/themes/` | `directory` | temas de color |
| `~/.claude/workflows/` | `directory` | workflows dinámicos (`.js`) |
| `~/.claude/agent-memory/` | `directory` | memoria persistente de subagentes |

### 2.4 Archivos raíz del proyecto (fuera de `.claude/`)

| Ruta | Kind | Propósito |
|---|---|---|
| `{project}/CLAUDE.md` | `config` | instrucciones del proyecto |
| `{project}/.mcp.json` | `config` | MCP servers del proyecto, compartidos con el equipo |
| `{project}/.claude/CLAUDE.md` | `config` | alternativa a `CLAUDE.md` en la raíz |
| `~/.claude/CLAUDE.md` | `config` | instrucciones globales |

`.mcp.json` vive en la **raíz del proyecto**, no dentro de `.claude/`. Los MCP
de scope personal van en `~/.claude.json`; los de scope local, en
`.claude/settings.local.json`.

## 3. Precedencia de configuración

De mayor a menor:

1. **Managed settings** — `managed-settings.json`, MDM, consola de claude.ai
2. **Línea de comandos** — `claude --settings <archivo|json>`
3. **`settings.local.json`** (proyecto local)
4. **`settings.json`** (proyecto compartido)
5. **`~/.claude/settings.json`** (usuario)

Dos matices que importan para una futura slice de "apply":

- Las variables de entorno **no** son un nivel. Para cada par (variable, key),
  la doc define cuál gana; no hay una regla general.
- Las **listas se mergean, no se sobreescriben**. `permissions.allow` de
  `settings.local.json` se **agrega** al de `settings.json`. Un merge ingenuo
  que reemplace la lista rompería permisos ya concedidos.

## 4. Verificación en la máquina de desarrollo

```
EXISTS ~/.claude/settings.json
EXISTS ~/.claude/settings.local.json
EXISTS ~/.claude/CLAUDE.md
EXISTS ~/.claude.json
EXISTS ~/.claude/{agents,commands,hooks,plugins,projects,output-styles,themes}
--     ~/.claude/{rules,workflows}
--     ~/.claude/keybindings.json
```

`rules/` y `workflows/` no existen porque no se usaron; su ausencia es
correcta, no un fallo de detección.

## 5. Estado en el registry de pandorx

**Objetivo de este slice**:

- `Root: {Default: "~/.claude", EnvVar: "CLAUDE_CONFIG_DIR"}`.
- Configuración: `~/.claude/settings.json`, `{project}/.claude/settings.json`,
  `{project}/.claude/settings.local.json`, `{project}/.mcp.json`,
  `{project}/CLAUDE.md`, `{project}/.claude/CLAUDE.md`, `~/.claude/CLAUDE.md`,
  `~/.claude/keybindings.json`.
- Extensiones de usuario: `skills/`, `agents/`, `commands/`, `hooks/`,
  `plugins/`, `rules/`, `output-styles/`, `themes/`, `workflows/`,
  `agent-memory/`.
- Extensiones de proyecto: `{project}/.claude/{skills,agents,commands,rules,output-styles,workflows,agent-memory}`.
- Estado (no escribible): `~/.claude.json`, `~/.claude/.credentials.json`,
  `~/.claude/projects/`.

Con `CLAUDE_CONFIG_DIR` seteado, `~/.claude/**` se inspecciona bajo la ruta
nueva y `~/.claude.json` queda en el home: el match es por frontera de path,
no por prefijo de string.

## 6. Riesgo

`~/.claude.json`, `~/.claude/.credentials.json` y `~/.claude/projects/`
contienen credenciales y sesión. Kind `state`, no escribible. El test
`TestRegistryNeverWritesStateLocations` protege el invariante.
