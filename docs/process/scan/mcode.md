# MiniMax Code (mcode) — detección

Proceso: dónde guarda su configuración MiniMax Code, qué rutas son escribibles
por pandorx y qué rutas son solo lectura. La evidencia viene de la instalación
real de la máquina de desarrollo (`mcode 0.6.13`, release `0.6.13`, paquete
`@minimax-ai/code`) y del bundle instalado.

---

## 1. Raíz de configuración

MiniMax Code llama *data dir* al directorio donde guarda su configuración. El
default es `~/.minimax`, y la variable `MINIMAX_DATA_DIR` lo relocaliza por
completo.

| Dato | Evidencia |
|---|---|
| Default `~/.minimax` | el bundle resuelve `dataDir \|\| "~/.minimax"` |
| Relocalización | el README documenta `$MINIMAX_DATA_DIR/config.yaml` y `MINIMAX_DATA_DIR=/tmp/... mcode` |
| Binario | `mcode` en el `PATH` (`~/.minimax-code/bin/mcode`) |
| Versión | `mcode --version` → `0.6.13` |

La instalación del binario (`~/.minimax-code/`) y el directorio de datos
(`~/.minimax/`) son **dos cosas distintas**. Solo el segundo se relocaliza con
`MINIMAX_DATA_DIR`, y la relocalización mueve lo que vive **bajo** el root
por frontera de path: `~/.minimax/skills` se mueve, `~/.minimax-code/` se
queda.

---

## 2. Ubicaciones a detectar

### 2.1 Configuración (escribible)

| Ruta | Qué es | Evidencia |
|---|---|---|
| `~/.agents/skills` | skills de usuario en el scope compartido | el bundle declara el scope `user-agents` |
| `~/.minimax/mcp.json` | servidores MCP de usuario | el bundle resuelve el archivo como `<dataDir>/mcp.json`, con la clave `mcpServers` |
| `~/.minimax/skills` | skills de usuario | el bundle resuelve `rootPath: <dataDir>/skills` |
| `~/.minimax/agents` | subagentes definidos por el usuario | existe `<dataDir>/agents`, con `.builtin/` adentro |
| `~/.minimax/plugins` | plugins (skills, agentes, reglas, hooks, MCP) | existe `<dataDir>/plugins`; un plugin declara `mcp.json` y `SKILL.md` |
| `{project}/.mcp.json` | servidores MCP de proyecto | el README documenta la carga automática de `.mcp.json` del directorio de trabajo |
| `{project}/.minimax/skills` | skills de proyecto, scope de mcode | el bundle resuelve `workspace-minimax` → `<ws>/.minimax/skills` |
| `{project}/.agents/skills` | skills de proyecto, scope compartido | el bundle resuelve `workspace-agents` → `<ws>/.agents/skills` |
| `{project}/AGENTS.md` | instrucciones del proyecto | `mcode init` genera `AGENTS.md` y el runtime lo carga en cada sesión |

### 2.2 Estado y credenciales (nunca escribible)

| Ruta | Qué es |
|---|---|
| `~/.minimax/config.yaml` | configuración principal: modelo por defecto, providers, **`apiKey`** y `baseURL` |
| `~/.minimax/auth` | credenciales y tokens de la cuenta |
| `~/.minimax/v2` | sesiones, SQLite, drafts, cache de plugins |
| `~/.minimax/background-tasks` | registros de tareas en background |
| `~/.minimax/cache` | catálogo de modelos cacheado |

### 2.3 Configuración que pandorx no toca

| Ruta | Qué es | Por qué no se escribe |
|---|---|---|
| `~/.minimax/permission.json` | política de permisos del agente (`allow`, `deny`, `ask`) | cambiar los permisos de un agente es una decisión de la persona, no de pandorx |
| `~/.minimax/preferences/mcode-region.json` | región de la cuenta | no es un destino de escritura de pandorx |
| `~/.minimax/integrations` | conectores (apps) de la cuenta | los conectores los configura la persona desde su cuenta |
| `~/.minimax/.builtin-skills` | skills que trae el propio mcode | son del agente, no de pandorx |

### 2.4 El caso que cuesta: `config.yaml`

Los otros agentes supported separan configuración y credenciales en archivos
distintos: `~/.claude.json` y `~/.codex/auth.json`. MiniMax Code no: **el
archivo que guarda el modelo por defecto guarda también la `apiKey` del
provider**, bajo `provider.<id>.apiKey`.

La regla del repo dice que un archivo que lleva credenciales no es destino de
escritura, así que `~/.minimax/config.yaml` se declara `state` y nunca
escribible. El costo es real: MiniMax Code se queda **sin destino de
escritura para sus preferencias globales** (`promptSuggestion.enabled`,
`contextManagement.compactionTriggerAt`). La alternativa —declararlo
escribible y confiar en que el merge nunca toque la rama `provider.*`— es
justo lo que este repo no hace: el invariante está protegido por un test que
falla el build.

Si la slice de apply necesita escribir ahí, tiene que **revisar la regla con
su propia evidencia y su propio ADR**, no relajar el flag en silencio.

---

## 3. Precedencia de configuración

| Scope | Dónde | Prioridad |
|---|---|---|
| Flags del CLI | `--model`, `--mode`, `--config` | gana |
| Configuración del usuario | `<dataDir>/config.yaml` | sobre defaults |
| Workspace | `<ws>/.minimax/skills`, `<ws>/.mcp.json` | skills y MCP del proyecto |
| Instrucciones del proyecto | `<ws>/AGENTS.md` | cargadas en cada sesión |
| Defaults del runtime | los del binario | el piso |

El bundle declara los scopes de skills con una prioridad por scope, y esos
valores se pueden cambiar en la configuración. Los que trae el runtime:

| Scope | Ruta | Prioridad por defecto |
|---|---|---|
| `workspace-minimax` | `<ws>/.minimax/skills` | 65 |
| `workspace-cc` | `<ws>/.claude/skills` | 60 |
| `workspace-agents` | `<ws>/.agents/skills` | 55 |
| `user-cc` | `~/.claude/skills` | 40 |
| `user-codex` | `~/.codex/skills` | 35 |
| `user-agents` | `~/.agents/skills` | 30 |

Aparte, `<dataDir>/skills` es el scope global del usuario (`user-global`) y
`<dataDir>/.builtin-skills` es el scope builtin. Entre los workspaces gana el
más cercano al directorio de trabajo, y los scopes compartidos son los que
hacen portable una capability entre agentes.

---

## 4. Verificación en la máquina de desarrollo

```bash
# el agente y su versión
go run ./cmd/pandorx agent detect mcode
```

Resultado observado el 2026-10-25:

```text
mcode — MiniMax Code
  status:     installed
  executable: /home/yan2005dris-afk/.minimax-code/bin/mcode
  version:    0.6.13
  managed:    no
  locations:
    [ ] /home/yan2005dris-afk/.minimax/mcp.json  (config, writable) user scope MCP server definitions
    ...
    [x] /home/yan2005dris-afk/.minimax/config.yaml  (state, read only) user configuration: default model, providers and API keys (read only)
```

Y con el root reubicado:

```bash
MINIMAX_DATA_DIR=/tmp/demo-mcode go run ./cmd/pandorx agent detect mcode
```

Las rutas de usuario se inspeccionan bajo `/tmp/demo-mcode`; las de proyecto
**se quedan** en el workspace, porque la relocalización es por frontera de
path y el scope de proyecto no vive bajo el root.

---

## 5. Estado en el registry de pandorx

- Id: `mcode` — es parte del contrato CLI (`pandorx agent detect mcode`) y del
  formato del manifest de gestionados.
- Display name: `MiniMax Code`.
- Binario: `mcode`.
- Root: `~/.minimax`, relocalizable con `MINIMAX_DATA_DIR`.
- Ubicaciones: 18 (9 escribibles, 9 de solo lectura).

El registro es una lista cerrada: un agente entra con su contrato real de
configuración, verificado contra su propia documentación y contra una
instalación real. Ver
[`scan.md`](./scan.md) para el método y [`../../app/surface.md`](../../app/surface.md)
para la superficie CLI.

---

## 6. Riesgo

| Riesgo | Mitigación |
|---|---|
| Escribir en un archivo con credenciales | `config.yaml` es `state`; el invariante `state ⇒ no escribible` falla el build |
| Confundir la instalación del binario con el directorio de datos | el root declarado es `~/.minimax`, no `~/.minimax-code`; la relocalización se prueba con `MINIMAX_DATA_DIR` |
| Reportar "ausente" en una máquina con el root movido | el root declara su variable; hay un test que falla si el agente falta del registro |
| Creer que elegir un agente escribe en su home | elegir registra la intención; escribir es la slice de apply, que no existe todavía |
