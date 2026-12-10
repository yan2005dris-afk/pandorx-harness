# Antigravity — detección

Fuente: [antigravity.google/docs/cli-settings](https://antigravity.google/docs/cli-settings),
[antigravity.google/docs/cli/using](https://www.antigravity.google/docs/cli/using),
[antigravity.google/docs/mcp](https://antigravity.google/docs/mcp),
[antigravity.google/docs/cli/features](https://antigravity.google/docs/cli/features).

Binario: `agy`. Verificado en la máquina de desarrollo: `1.4.2`, en
`~/.local/bin/agy`.

> **Ojo con el nombre del binario.** El ejecutable se llama `agy`, no
> `antigravity`. Buscar `antigravity` en el PATH da un falso negativo. El
> registry actual de pandorx ya usa `agy` — correcto.

---

## 1. Tres roots posibles

Antigravity tiene tresDirectorios raíz y la resolución depende del layout
instalado:

| Root | Superficie |
|---|---|
| `~/.gemini/config/` | Gemini CLI / layout migrado (marker `.migrated`) |
| `~/.gemini/antigravity/` | Antigravity 2.0 |
| `~/.gemini/antigravity-cli/` | Antigravity CLI (1.x) |
| `~/.gemini/antigravity-ide/` | Antigravity IDE — datos locales de la IDE |

La precedence que usa gentle-ai (`internal/agents/antigravity/adapter.go`):

```go
func (a *Adapter) GlobalConfigDir(homeDir string) string {
	if stat := a.statPath(a.migratedMarker(homeDir)); stat.err == nil {
		return filepath.Join(homeDir, ".gemini", "config")   // marker .migrated
	}
	if stat := a.statPath(a.antigravityRoot(homeDir)); stat.err == nil {
		return a.antigravityRoot(homeDir)                     // ~/.gemini/antigravity
	}
	if stat := a.statPath(a.antigravityVariantDir(homeDir)); stat.err == nil {
		return a.antigravityVariantDir(homeDir)               // ~/.gemini/antigravity-cli
	}
	return a.antigravityRoot(homeDir)
}
```

El marker de migración es `~/.gemini/config/.migrated`.

**Verificado en la máquina de desarrollo:** existe `~/.gemini/config/.migrated`,
y `~/.gemini/antigravity/` **no** existe. O sea: la config activa del
Antigravity CLI vive en `~/.gemini/antigravity-cli/`, pero el layout migrado de
Gemini CLI ya está activo en `~/.gemini/config/`. Ambos coexisten.

## 2. Ubicaciones a detectar

### 2.1 Configuración (escribible)

| Ruta | Kind | Propósito |
|---|---|---|
| `~/.gemini/antigravity-cli/settings.json` | `config` | preferencias persistentes del CLI |
| `~/.gemini/antigravity-cli/keybindings.json` | `config` | atajos de teclado del CLI |
| `~/.gemini/config/mcp_config.json` | `config` | MCP servers **globales** |
| `~/.gemini/antigravity-cli/plugins/<name>/` | `directory` | plugins desplegados |
| `~/.gemini/config/skills/` | `directory` | skills |

**Persistencia sparse:** el CLI escribe en `settings.json` **solo los valores
que difieren de los defaults**. Un archivo de settings de Antigravity va a
estar incompleto a propósito. Un merge que asumiera "el archivo tiene todo"
va a pisar defaults.

### 2.2 Estado (nunca escribible)

| Ruta | Kind | Contenido |
|---|---|---|
| `~/.gemini/antigravity-cli/history.jsonl` | `state` | historial de prompts |
| `~/.gemini/antigravity-cli/conversations/` | `state` | conversaciones |
| `~/.gemini/antigravity-cli/brain/` | `state` | estado interno del agente |
| `~/.gemini/antigravity/mcp_oauth_tokens.json` | `state` | tokens OAuth de MCP |
| `~/.gemini/antigravity-ide/` | `state` | datos locales de la IDE |

### 2.3 MCP — la parte que hay que corregir

Según la documentación oficial:

| Scope | Ruta |
|---|---|
| Global | `~/.gemini/config/mcp_config.json` |
| Workspace | `{project}/.agents/mcp_config.json` |

**El registry actual de pandorx tiene la ruta de proyecto equivocada.** Dice:

```go
{Path: "{project}/.antigravitycli/mcp_config.json", ...}   // ← no existe
```

La doc oficial dice `.agents/mcp_config.json`. Verificado: en el workspace de
pandorx **no existe** ni `.antigravitycli/` ni `.agents/`.

Además, el global correcto (`~/.gemini/config/mcp_config.json`) **no está en el
registry**, que solo lista el `mcp_config.json` del root de la CLI.

Verificado en la máquina de desarrollo — los dos archivos existen y contienen
MCP servers **distintos**:

```
~/.gemini/config/mcp_config.json          → codegraph, codebase-memory-mcp
~/.gemini/antigravity-cli/mcp_config.json → context7
```

Los dos existen y el segundo no está en la doc oficial de MCP. Se reportan
ambos: el primero es el global documentado, el segundo es donde la CLI real
guarda sus servers.

### 2.4 Plugins

`~/.gemini/antigravity-cli/plugins/<plugin_name>/` contiene un bundle
namespaced:

```text
plugins/<plugin_name>/
├── plugin.json        # marker requerido
├── mcp_config.json    # opcional
├── hooks.json         # opcional
├── skills/            # opcional
├── agents/            # opcional
└── rules/             # opcional
```

En `~/.gemini/antigravity-cli/` hay además un `import_manifest.json` de
tracking a nivel de root.

## 3. Precedencia de configuración

Antigravity no tiene una pila de settings como Claude o Codex. Son:

1. `settings.json` (global, sparse)
2. Overrides por flag de CLI (`--sandbox`, `--dangerously-skip-permissions`,
   `--model=...`)

El `/config` del CLI muestra un indicador de **de dónde** viene cada override.

## 4. Verificación en la máquina de desarrollo

```
EXISTS ~/.gemini/antigravity-cli/settings.json
EXISTS ~/.gemini/config/mcp_config.json
EXISTS ~/.gemini/config/.migrated
EXISTS ~/.gemini/antigravity-ide/
EXISTS ~/.gemini/config/skills/
--     ~/.gemini/antigravity-cli/keybindings.json
--     ~/.gemini/antigravity/          (no existe → layout 2.0 no instalado)
--     {project}/.agents/              (no existe)
--     {project}/.antigravitycli/      (no existe)
```

## 5. Estado en el registry de pandorx

**Objetivo de este slice**:

| Cambio | Motivo |
|---|---|
| `{project}/.antigravitycli/mcp_config.json` → `{project}/.agents/mcp_config.json` | Ruta documentada; la anterior no existe |
| Agregar `~/.gemini/config/mcp_config.json` | MCP global documentado, faltaba en el registry |
| Agregar `~/.gemini/antigravity-cli/mcp_config.json` | Donde la CLI real guarda sus servers |
| Agregar `~/.gemini/antigravity-cli/keybindings.json` | Config documentada, faltaba |
| Agregar `~/.gemini/antigravity-cli/history.jsonl` como `state` | Historial fuera de alcance de escritura |
| Agregar `~/.gemini/antigravity-ide` como `state` | Datos locales de la IDE |
| Agregar `~/.gemini/antigravity/mcp_oauth_tokens.json` como `state` | Tokens OAuth de MCP |
| `Root: {Default: "~/.gemini/antigravity-cli"}` | Antigravity CLI no documenta variable de relocation |

Sobre el root: la doc oficial de CLI settings confirma que
`~/.gemini/antigravity-cli/settings.json` es el path de settings del CLI, así
que se mantiene para settings.json y las variantes se agregan como
ubicaciones adicionales, en lugar de replaces.

## 6. Riesgo

El global de MCP (`~/.gemini/config/mcp_config.json`) lo comparte con Gemini
CLI. Un merge de pandorx que lo tocara afectaría a otra herramienta. La
preferencia segura: escribir solo dentro de un bloque propio de pandorx, o
no escribir MCP global en esta slice.

`~/.gemini/antigravity-cli/settings.json` es sparse: un merge que reconstruya
el archivo desde cero **borra** los defaults implícitos y el archivo queda con
valores que el usuario nunca eligió explícitamente.
