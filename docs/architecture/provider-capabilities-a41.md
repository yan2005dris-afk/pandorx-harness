# Capacidades de proveedores (A41.1)

- **Estado:** Propuesta de auditoría (sin código de producción; el contrato se propone en [ADR 0044](../decisions/0044-provider-capabilities.md))
- **Fecha:** 2026-12-18
- **Base observada:** `origin/develop` en `1ca7f57` (worktree `.pandorx/worktrees/a41-provider-capabilities-audit`, rama `feat/a41-provider-capabilities-audit`)
- **Épica:** [#75 - A41 Capacidades de proveedores](https://github.com/yan2005dris-afk/pandorx-harness/issues/75)
- **Entradas:** auditorías [A42](context-package-a42.md), [A40](authorization-boundaries-a40.md); épica [A45 #79](https://github.com/yan2005dris-afk/pandorx-harness/issues/79), [A17 #43](https://github.com/yan2005dris-afk/pandorx-harness/issues/43), [A01 #27](https://github.com/yan2005dris-afk/pandorx-harness/issues/27); ADR 0002, 0003, 0012, 0015, 0034, 0035, 0040, 0043
- **Plan y evidencia:** [`pdd/progress/provider-capabilities-a41.md`](../../pdd/progress/provider-capabilities-a41.md)

A41 pide caracterizar las **capacidades declaradas por adaptador** (A41.1) y
**consumir una capacidad para elegir un camino seguro** (A41.2). "Capacidad" no
es un tipo único: hay tres vocabularios separados y varios chequeos puntuales, y
no existe una tabla documentada hasta este documento.

## Resumen

- La mecánica de A41.1 ya existe a medias: `ProviderCapabilitySet` con tres
  banderas, reporter opcional por adaptador, lista cerrada de nombres,
  normalización, validación, persistencia en el Job y `FrozenConfig`, y un test
  tabular (`internal/orchestration/app/run_flow/port.go:139-164`;
  `capability_requirements.go:11-86`).
- Lo que no existe es la **verdad ni la prueba de la declaración**: cuatro
  adaptadores declaran distinto de lo que hacen (Antigravity, Ollama, Gemini,
  MiniMax) y el test tabular fija esos errores en vez de detectarlos
  (`provider_capabilities_test.go:19-42`).
- Hay **dos fuentes de verdad** sobre si un proveedor puede ejecutar
  (`RuntimeHasAdapter` frente a `ProviderDescriptor.HasFlowAdapter`), y se
  contradicen para Codex (`catalog.go:190-203`; `provider_registry.go:102-109`).
- El **catálogo de modelos no declara capacidades por modelo**: solo identidad,
  precio, contexto máximo y roles recomendados (`config.go:47-63`); el contexto
  máximo solo lo consume una ruta no cableada (A42).
- **A41.1 se confirma** acotada a veracidad, conformidad, desconocido y
  extensión aditiva (2 WUs). **A41.2 se confirma** en reanudación y exposición
  del requisito (1 WU); el rechazo y el fallback explícito ya los entregó JOB-10
  WU6 (`2cb808f`).

## 1. Lo que ya existe

### 1.1 Tres vocabularios de "capacidad"

| Vocabulario | Dónde | Qué declara | Quién lo consume |
|---|---|---|---|
| `ProviderCapabilitySet{LiveOutput, SessionContinuity, CapabilityRecords}` | `port.go:139-164` | comportamiento opcional del adaptador | validación de requisitos, failover, aviso de `--live` |
| `ProviderDescriptor{CLIBinary, CanRunAPI, TakesCredential, HasTransportAlt, HasCredentialKey, HasFlowAdapter}` | `provider_registry.go:6-23,45-148` | hechos estáticos del proveedor | TUI, ayuda del CLI, scheduling, pantallas de credenciales |
| Chequeos ad-hoc | `port.go:118-137` (`WorkspaceReader`); `native_fallback/service.go:32-34` (`spawn_agent`); `modelcatalog.go:143-161` (fuente de modelos) | una capacidad puntual por booleano o `switch` | prompts de revisión/delegación; overflow nativo; lista de modelos |

Los tres responden a la misma pregunta ("qué puede hacer este proveedor") con
representaciones distintas y sin una tabla común.

### 1.2 Declaración por adaptador

| Adaptador | LiveOutput | SessionContinuity | CapabilityRecords | Evidencia de la declaración | Comportamiento observado |
|---|---:|---:|---:|---|---|
| Claude | sí | sí | sí | `claude/capabilities.go:7-13` | consistente |
| Codex | sí | sí | sí | `codex/capabilities.go:7-13` | consistente |
| Antigravity | sí | **no** | sí | `antigravity/capabilities.go:7-12` | **resume sesión** (`antigravity_session_test.go:14-65`) |
| MiniMax Code | sí | sí | sí | `mcode/capabilities.go:7-9` | consistente (`mcode.go:100-101,142-143`) |
| OpenCode | sí | sí | sí | `opencode/capabilities.go:7-13` | consistente (`opencode.go:301,399`) |
| Junie | sí | sí | sí | `junie/capabilities.go:8-14` | consistente (`junie/stream.go:68`) |
| Devin | sí | sí | sí | `devin/capabilities.go:13-18` | consistente (`devin.go:130,167`) |
| Ollama | **sí** | no | sí | `ollama/capabilities.go:7-9` | **nunca escribe `req.LiveWriter`**; pide `"stream": false` (`ollama.go:205,242`) |
| Gemini API | no | no | **sí** | `gemini/capabilities.go:7-9` | **materializer no-op documentado** (`gemini/materializer.go:11-30`) |
| MiniMax API | no | no | **sí** | `minimax/capabilities.go:7-9` | **materializer no-op documentado** (`minimax/materializer.go:11-30`) |

El test tabular (`provider_capabilities_test.go:19-42`) compara con literales,
no con comportamiento: espera Antigravity sin sesión y Gemini/MiniMax con
registros. Un cambio de declaración obliga a cambiar el test, que es lo
contrario de una prueba de conformidad.

### 1.3 Descubrimiento

- Es **estático y en proceso**: `CapabilitiesOf` hace una aserción de interfaz
  (`port.go:159-164`); no se consulta al proveedor ni se sondea el CLI. Los
  wrappers reenvían la declaración (`cli_run.go:753-772`;
  `worker_cmd.go:929-931`) y el proveedor `mock` no la implementa: declara cero.
  El **descubrimiento de modelos** es otra cosa: un `switch` sobre siete agentes
  (`modelcatalog.go:143-161`) y `MergeOffers`, que conserva la entrada del
  catálogo y añade modelos vivos desconocidos sin precio (`catalog.go:225-253`).

### 1.4 Validación contra el uso real

Lo que sí se valida:

- Un nombre desconocido se rechaza al normalizar
  (`capability_requirements.go:24-42`); `provider_capability_unavailable` es el
  código saneado que persiste el worker (`capability_requirements.go:44-56`;
  `provider_failure.go:16-18`).
- En delegación se valida al encolar y al ejecutar
  (`delegate/service.go:1717-1725`; `run_delegated.go:986`), el requisito viaja
  en el Job y en `FrozenConfig` (`delegate_job.go:103-106`;
  `frozen_config.go:19,39`) y lo aporta `--require-capability`
  (`delegate_cmd.go:149`).
- El fallback explícito valida cada candidato declarado antes de usarlo
  (`explicit_failover_strategy.go:20-57`) y la cadena se valida al guardar
  (`scheduling.go:103-129`); `--live` avisa si falta salida en vivo
  (`cli_run.go:132-137,774-787`).

Lo que no se valida:

- **La declaración contra el comportamiento.** No hay prueba de conformidad;
  los desajustes de §1.2 viven en verde.
- **`SessionContinuity` no se consume** para elegir reanudar o reenviar
  historial: el servicio pasa siempre `SessionID` y `History` y cada proveedor
  decide (`port.go:193-200`).
- **`CapabilityRecords` no decide nada**: los registros se pasan siempre que
  haya perfil resuelto (`service.go:1298,1387`; `run_delegated.go:687`) y el
  adaptador decide ignorarlos. Las skills, los MCP y el `ToolAllowlist` se
  materializan en siete adaptadores y se descartan en silencio en Gemini,
  MiniMax y Antigravity (`materializer.go` de cada uno).

### 1.5 Qué consume el catálogo de modelos

`ModelCatalogEntry` es identidad, precio, `MaxContextTokens` y
`RecommendedRoles` (`config.go:47-63`): no hay streaming, tool use, imágenes ni
razonamiento. `MaxContextTokens` solo lo lee la compactación de chat en
`send_message` (`send_message/service.go:140-163`), ruta que A42 declara no
cableada; `RecommendedRoles` solo lo imprime `config list-models`
(`config_cmd.go:130`).

El proveedor de un modelo se resuelve por **ID exacto** contra el catálogo
combinado (`delegation_composition.go:103-127`) y se aplica al rol
(`delegate/service.go:1085-1107`). Los comentarios que dicen que el prefijo
`junie/` enruta (`catalog.go:648-649,700-701`) no están respaldados: el prefijo
de alias del CLI usa `junie:` (`cli_run.go:356-370`).

### 1.6 Dos fuentes de verdad sobre "puede ejecutar"

`RuntimeHasAdapter` (`catalog.go:190-203`) mantiene un mapa propio que dice que
Codex no tiene adaptador; `ProviderDescriptor.HasFlowAdapter` dice que sí
(`provider_registry.go:102-109`) y `cli_run.go:372-386` registra proveedores a
partir de él. El scheduling acepta `codex/gpt-5` como candidato de fallback
(`scheduling.go:122-125`; `scheduling_test.go:66`). `RuntimeHasAdapter` lo
consumen `setup_flow.go:53`, `setup_chat.go:47`, `tui/chat_roles.go:130` y
`tui/models_view.go:317`: la TUI oculta modelos que el motor sabe ejecutar.
`CredentialFor` (`catalog.go:140-153`) repite la pregunta de
`TakesCredential`/`HasCredentialKey` (`provider_registry.go`) con respuestas
distintas para OpenCode y Junie.

## 2. Brechas

| ID | Brecha | Evidencia | Impacto | Dueño |
|---|---|---|---|---|
| G1 | La declaración no se contrasta con el comportamiento; 4 desajustes | §1.2 | El requisito rechaza una capacidad real o acepta una ficticia | A41.1 |
| G2 | El test tabular fija literales, no conformidad | `provider_capabilities_test.go:19-42` | Un desajuste no puede fallar | A41.1 |
| G3 | Cero valor = "ninguna", no "desconocida"; no hay estado explícito | `port.go:157-164` | Un adaptador nuevo parece no soportar nada sin distinguir "no lo sé" | A41.1 |
| G4 | La lista de nombres está triplicada: campo, constante y mapa | `port.go:144-148`; `capability_requirements.go:11-21,67-71` | Añadir una capacidad toca tres archivos y todos los adaptadores | A41.1 |
| G5 | Ejes fuera del conjunto: lectura de workspace, lista de modelos, MCP, transporte | `port.go:118-137`; `modelcatalog.go:143-161`; `provider_registry.go:6-23` | No se pueden exigir ni validar en fallback | A41.1/A41.2 |
| G6-G7 | Dos fuentes de verdad de disponibilidad y credencial que se contradicen | `catalog.go:140-153,190-203`; `provider_registry.go:102-109` | La TUI oculta Codex aunque se ejecuta; dos pantallas deciden distinto si falta una credencial | A41.1 |
| G8 | `SessionContinuity` se declara pero no elige camino | `port.go:193-200` | Reanudación y replay dependen de cada adaptador, no de la capacidad | A41.2 |
| G9 | `required_capabilities` no existe en `pandorx run` ni en `FlowSpec` | `delegate_cmd.go:149`; `flow.go:55-75` | Un flujo no puede exigir una capacidad; solo una delegación | A41.2 |
| G10 | El conjunto declarado no se registra en lineage, recibo ni `FrozenConfig` | `frozen_config.go:14-47`; `receipt.go:266` | El recibo atestigua perfiles, no capacidades del adaptador | A41.1 |
| G11 | El catálogo no declara capacidades por modelo y el contexto máximo solo lo consume una ruta no cableada | `config.go:47-63`; `send_message/service.go:140-163` | Un modelo nuevo no puede expresar sus límites | A42/A45 |

## 3. Disposición de las unidades candidatas

**A41.1 - Confirmada y acotada.** La mecánica existe; lo necesario es hacer la
declaración verdadera y comprobable, definir el estado desconocido y permitir
extender el vocabulario sin tocar consumidores. 2 WUs (WU1, WU2); la lectura de
workspace entra en WU2 porque ya se consume para elegir prompt.

**A41.2 - Confirmada y acotada.** El rechazo y el fallback explícito ya
existen; falta que la capacidad elija el camino de reanudación y que `run`
pueda exigirla. 1 WU (WU3). La dependencia A17 (#43) sigue abierta, pero el
mecanismo de fallback no depende de ella.

**Descartado:**

- Una matriz de capacidades por modelo en el catálogo: no hay consumidor; el
  contexto y el presupuesto son de A42/ADR 0034.
- Sondeo dinámico de los CLIs al arrancar: coste, efectos y respuestas no
  deterministas; la declaración compilada es verificable por prueba.
- Persistir el conjunto declarado en `FrozenConfig`: cambia `ConfigHash` y rompe
  la reanudación de lineages en curso (A36/ADR 0040).
- Un registro o tabla nuevo de capacidades (el vocabulario vive en Go) y cerrar
  #75 automáticamente.

## 4. Contraste con otras épicas

- **A42 / ADR 0034:** A42 ensambla y versiona el prompt; A41 declara el
  comportamiento del adaptador que ese ensamblado consulta (`WorkspaceReader`)
  y no compone prompts. `MaxContextTokens` es consumo de A42.
- **A45 (#79):** A45 posee propiedad y lifecycle de sesión (attach/detach/PTY).
  A41 declara `session_continuity`; no implementa sesiones.
- **A17 (#43):** límites de delegación anidada. A41.2 lo nombra como dependencia,
  pero el fallback explícito ya está entregado.
- **A36/A40:** exigir una capacidad no autoriza nada: la política de delegación
  y el guardarraíl de rol siguen siendo la frontera (ADR 0032/0040).

## 5. Límites

- Auditoría de código y documentos en la base citada, solo lectura; las pruebas de `run_flow`, `governance/domain`, `adapters/providers/...` y `delegate` pasan y no se invocaron proveedores, CLIs reales ni procesos.
- Los desajustes se afirman por lectura del código y sus pruebas; no se ejecutaron contra los binarios reales. La reanudación de Antigravity está probada con un `agy` falso y no se midió comportamiento entre plataformas.

## Fuentes

- `internal/orchestration/app/run_flow/{port.go,capability_requirements.go,explicit_failover_strategy.go,provider_capabilities_test.go,service.go,run_delegated.go,types.go,step_record.go}`; `internal/orchestration/adapters/providers/*/{capabilities.go,materializer.go}`; `internal/orchestration/adapters/{cli/cli_run.go,modelcatalog/modelcatalog.go}`; `internal/orchestration/app/delegate/{service.go,ports.go}`; `cmd/pandorx/{worker_cmd.go,delegate_cmd.go}`
- `internal/governance/domain/{catalog.go,provider_registry.go,config.go,scheduling.go}`; `internal/project/domain/delegate_job.go`; `internal/orchestration/domain/{flow.go,frozen_config.go}`; ADR 0002, 0003, 0012, 0015, 0034, 0035, 0040, 0043; `docs/architecture/{context-package-a42.md,authorization-boundaries-a40.md,workflows-templates-a39.md}`
