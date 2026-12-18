# Plan: Soporte de Devin CLI como proveedor

Slug: devin-provider
Status: progress
Fecha: 2026-12-18
Issue: [#204](https://github.com/yan2005dris-afk/pandorx-harness/issues/204)
Base: `origin/develop` · Worktree: `.pandorx/worktrees/devin-provider-plan` (`feat/devin-provider-plan`)
Investigación: documentación de Devin CLI (https://docs.devin.ai/cli) y el catálogo local

## 1. Descripción y alcance

Añadir Devin CLI (Cognition) como proveedor `devin` del harness de orquestación, reutilizando la arquitectura de adaptadores CLI existente. Devin CLI es un agente de terminal local con binario `devin`, modo no interactivo `devin -p -- "<prompt>"`, selección de modelo (`--model`), modos de permiso (`--permission-mode`), sandbox opcional (`--sandbox`), reanudación de sesión (`-c`/`-r`), y soporte de AGENTS.md, servidores MCP, skills, hooks y plugins de Claude Code.

Alcance:
- Adaptador `devin` que implementa `run_flow.Provider` sobre `cliexec`.
- Materializer de skills y servidores MCP resueltos por gobernanza.
- Continuidad de sesión y salida viva.
- Entradas de catálogo para los modelos gratuitos de la familia SWE.
- Registro en `buildProviders`, constante de gobernanza y configuración del binario.
- Pruebas con fakebin, documentación y matriz de capacidades.

Fuera de alcance:
- Devin Cloud (`--cloud`, `/handoff`, SSH): el worker es local y con worktree aislado.
- Devin Desktop y Fusion (emparejamiento lead/sidekick) más allá de pasar `--model`.
- Parseo del export ATIF (`--export`) en esta primera entrega.

## 2. Dependencias previas

- Puerto `run_flow.Provider` y `ProviderCapabilitySet` (`internal/orchestration/app/run_flow/port.go`).
- `cliexec` compartido: ejecución de procesos, árbol de procesos Unix/Windows (JOB-09), entorno limpio y directorio temporal.
- Patrón de materializer de `claude` (`.pandorx/materialized/<provider>` con `SKILL.md` y configuración MCP).
- Continuidad de sesión existente (claude con `--session-id`/`--resume`).
- `demuxer` y `textutil` para salida viva y parseo de texto.
- `RequiredCapabilities` y señal tipada `ProviderRateLimit` (JOB-10).
- Worktree aislado por Job (JOB-08/09), timeout de ejecución (#161) y cancelación controlada.

## 3. Specs numeradas

- S1. Adaptador en `internal/orchestration/adapters/providers/devin` que implementa `run_flow.Provider`: `Name()` = `"devin"`, `Complete` invoca `devin -p -- <prompt>` vía `cliexec`, `CountChangedLines` reutiliza la lógica de comparación existente.
- S2. La invocación no es interactiva: sin TTY, con `--model` cuando el FlowSpec fije modelo, `--permission-mode` según configuración y `--respect-workspace-trust false` para evitar el prompt de confianza en scripts.
- S3. Materializer: skills y servidores MCP resueltos por gobernanza se escriben en `.pandorx/materialized/devin` (permisos 0700/0600) con allowlist de comandos; AGENTS.md del proyecto se respeta sin reescribirlo.
- S4. Continuidad de sesión con `-r <id>` entre turnos del mismo flujo, declarada en `ProviderCapabilitySet.SessionContinuity`.
- S5. Capacidades declaradas: `LiveOutput` (demuxer sobre la salida), `SessionContinuity`, `CapabilityRecords` y `WorkspaceReader` (lee el workspace).
- S6. Catálogo: constante `ProviderDevin` y entradas `devin/swe-2`, `devin/swe-2-1`, `devin/swe-2-flash` marcadas "(Gratis)" con $0/$0 mientras la oferta del plan sea gratuita, roles recomendados y contexto 262K; `(Gratis)` solo cuando la tarifa sea $0. Una entrada de catálogo no se añade antes que el adaptador (evita resolución de roles rota).
- S7. Registro: rama `devin` (y alias `devin:<alias>`) en `buildProviders` (`internal/orchestration/adapters/cli/cli_run.go`) y configuración del binario como el resto de proveedores.
- S8. Señal tipada de rate limit solo si el adaptador puede demostrarla (p. ej. HTTP 429 real); el texto libre de stderr nunca la produce y un fallo ambiguo no se reintenta.
- S9. Windows soportado (Devin CLI lo soporta) usando el árbol de procesos de `cliexec`; pruebas específicas si aplica.
- S10. Documentación de uso (flags, modos de permiso, modelos gratuitos, limitaciones) y matriz de capacidades frente a los demás proveedores.

## 4. Contrato de entrada

- `pandorx run --provider=devin` (o Flowspec con `provider: devin`), modelo opcional `--model`.
- Binario `devin` en PATH o configurado en la configuración del proveedor.
- Sesión autenticada por el usuario (`devin auth login`); el harness no gestiona credenciales de Devin.
- Prompt resuelto por el flujo (texto) y contexto del proyecto materializado.

## 5. Contrato de salida

- `ProviderResponse` con el texto impreso por `devin -p` en stdout.
- Tokens y coste desconocidos (`Known=false`) en esta entrega: `-p` no documenta uso estructurado; el export ATIF es una mejora posterior.
- Errores de ejecución tipados por `cliexec` (fallo, timeout, cancelación) y señal de rate limit solo si es demostrable.

## 6. Seguridad y resiliencia

- Se ejecuta dentro del worktree aislado del Job; nunca en el workspace del usuario.
- `--permission-mode bypass` solo es aceptable con el aislamiento del worktree; se documenta `--sandbox` (modo autonomous) como alternativa con sandbox del SO.
- Entorno limpio por `cliexec`; ningún secreto viaja en argumentos ni se registra.
- Timeout por Job (#161) y cancelación por árbol de procesos (JOB-09) aplican al subproceso.
- La materialización de skills/MCP usa allowlist y permisos restringidos; no se copian secretos, solo referencias.
- Un proveedor colgado hereda la clasificación de timeout: pre-efecto reintenta, post-efecto indeterminado.

## 7. Archivos afectados

Nuevos:
- `internal/orchestration/adapters/providers/devin/devin.go`
- `internal/orchestration/adapters/providers/devin/capabilities.go`
- `internal/orchestration/adapters/providers/devin/materializer.go`
- `internal/orchestration/adapters/providers/devin/session.go`
- `internal/orchestration/adapters/providers/devin/*_test.go` (fakebin)

Modificados:
- `internal/orchestration/adapters/cli/cli_run.go` (registro `buildProviders`, ayuda)
- `internal/governance/domain/catalog.go` (constante y entradas de modelos)
- `internal/governance/domain/*` (constante `ProviderDevin` donde vivan las demás)
- `docs/pandorx/cli-configuracion-estado.md` y `README.md` (documentación)
- `pdd/tasks/devin-provider.md`, `pdd/progress/devin-provider.md`

## 8. Estado actual verificado

- No existe ningún rastro de Devin en el repositorio (`grep -ri devin` sin resultados de código).
- El contrato mínimo de proveedor es `Provider` (`port.go:97`: `Name`, `Complete`, `CountChangedLines`); capacidades opcionales vía `ProviderCapabilityReporter` (`port.go:153`).
- `claude` declara `LiveOutput: true, SessionContinuity: true, CapabilityRecords: true` (`claude/capabilities.go`).
- El registro es un switch en `buildProviders` (`cli_run.go:408`) con rama por proveedor y alias `provider:alias`.
- El catálogo marca los gratuitos de opencode con "(Gratis)" y $0.00/$0.00 (`catalog.go:604-644`).
- Devin CLI (docs, dic 2026): binario `devin`; `-p` no interactivo; `--model`; `--permission-mode normal|accept-edits|smart|dangerous|autonomous`; `--sandbox`; `-c`/`-r`; `--export` ATIF; MCP/skills/plugins de Claude Code; AGENTS.md; Windows soportado.
- Modelos gratuitos: SWE-2 Flash en plan Free (Medium); SWE-2, SWE-2.1 y SWE-2 Flash gratis en Pro/Max/Teams (Desktop y CLI).

## 9. Unidades propuestas

- WU1. Adaptador mínimo y registro (S1, S2, S5, S7, S9): paquete `devin`, `Complete` con `cliexec`, `capabilities.go`, `ProviderDevin`, rama en `buildProviders`, config del binario y pruebas fakebin (una invocación, errores, timeout). Estimado 350–450.
- WU2. Materializer (S3, S10 parcial): skills y MCP en `.pandorx/materialized/devin`, allowlist y permisos; AGENTS.md respetado; pruebas de materialización. Estimado 400–500.
- WU3. Sesión, salida viva y rate limit (S4, S8): reanudación `-r`, demuxer para `LiveOutput` y señal tipada solo si es demostrable; pruebas. Estimado 250–350.
- WU4. Catálogo, documentación y verificación (S6, S10): entradas `devin/*` gratuitas, guía de usuario, matriz de capacidades y verificación final criterio → prueba. Estimado 200–300.

Cada unidad cabe en ≤600 líneas de diff contra su base inmediata.

## 10. Orden, dependencias y entrega

Orden WU1 → WU2 → WU3 → WU4 en PRs apilados: WU2 depende del paquete de WU1; WU3 de la invocación de WU1; WU4 del catálogo y del adaptador completo. Se entregan como pila y se rebasan al mergear cada base (squash). La issue #204 no se cierra automáticamente al mergear; se cierra al completar todas las unidades.

## 11. Riesgos

- Devin CLI `-p` no documenta salida JSON: el parseo de texto puede ser frágil. Mitigación: tratar el stdout completo como respuesta y añadir el export ATIF como mejora.
- La disponibilidad de modelos gratuitos depende del plan de la cuenta: el catálogo debe reflejar $0 solo cuando aplique y no prometer gratis donde no lo es.
- Los modos de permiso pueden abrir demasiado: `bypass` solo con worktree aislado y documentado.
- Rate limits no demostrables desde `-p`: se clasifican como fallo ambiguo, sin reintento inventado.
- Las rutas de configuración de skills/MCP de Devin pueden cambiar: el materializer debe degradar sin romper el run si el CLI no las lee.
- Windows: aunque Devin CLI lo soporte, el CI actual no tiene leg Windows para `cliexec` (pendiente en #172).

## 12. Decisiones propuestas para aprobación humana

- D1. Modo de permiso por defecto en ejecución no atendida: `bypass` dentro del worktree aislado; `autonomous`+`--sandbox` documentado como alternativa endurecida.
- D2. Catálogo inicial limitado a la familia SWE gratuita; el resto de modelos frontera se pasan por `--model` sin entrada de catálogo hasta que se necesiten.
- D3. Sin parseo ATIF en la primera entrega: tokens y coste quedan desconocidos (≠ cero).
- D4. `--respect-workspace-trust false` siempre en modo no interactivo.
- D5. `devin` como nombre estable del proveedor y prefijo `devin/` de modelos, alineado con `opencode/` y `junie/`.

## 13. Evidencia de exploración

- Fuentes externas: https://docs.devin.ai/cli (quickstart, essential commands, commands & flags, models), https://devin.ai/cli, https://github.com/CognitionAI/devin-cli, https://providers.dev/providers/devin/.
- Código: `internal/orchestration/app/run_flow/port.go:97-164`, `internal/orchestration/adapters/providers/claude/{capabilities,claude,session,materializer}.go`, `internal/orchestration/adapters/cli/cli_run.go:408`, `internal/governance/domain/catalog.go:604-644`, `internal/orchestration/adapters/providers/cliexec/`.
- Ausencia verificada: `grep -ri "devin"` sin coincidencias en el código del repositorio.

## 14. Estado final y verificación (WU4)

Estado: WU1-WU4 implementadas en la pila de PRs; pendiente de revisión humana y
de mergear la pila. La issue #204 no se cierra desde esta serie.

### 14.1 Mapa criterio de aceptación (#204) → prueba

| Criterio | Prueba(s) | Qué demuestra |
|---|---|---|
| `pandorx run --provider=devin` ejecuta un turno y devuelve la respuesta | `TestBuildProvidersSupportsDevinAndItsAliases`, `TestCompleteInvokesPrintModeWithFlags`, `TestCompleteCommandError`, `TestCompleteTimeout` | El registro resuelve `devin` y sus alias; el fakebin recibe `-p -- <prompt>` y el stdout vuelve como `ProviderResponse`; el fallo y el timeout se clasifican. |
| Skills y servidores MCP materializados y cargados | `TestCompleteMaterializesCapabilities`, `TestMaterializeCapabilities`, `TestMaterializePermissions`, `TestMaterializeCarriesToolAllowlist`, `TestMaterializeKeepsExistingProjectConfig`, `TestMaterializeSkipsUnsafeSkillIDs` | Bundle en `.pandorx/materialized/devin` con 0700/0600, proyección efímera a `.devin`, allowlist propagada, config previa respetada y ids inseguros omitidos. |
| Sesión reanudada con el id propio | `TestCompleteResumesTheSessionItWasGiven`, `TestCompleteFirstTurnReportsNoSession`, `TestCompleteIgnoresBlankSession` | `-r <id>` solo con un id que el llamante ya tiene; el primer turno no inventa sesión y un id en blanco no produce flag. |
| El catálogo resuelve roles a los `devin/*` gratuitos sin romper lo existente | `TestTheDevinSweFamilyIsTheCuratedFreeOffer`, `TestTheCatalogOffersTheModelsEachAgentOffers`, `TestTheCatalogHasNoModelTwice`, `TestTheDefaultModelsOfTheRolesExistInTheCatalog`, `TestTheRuntimesThatCarryTheirOwnSessionNeedNoCredential` | Las tres entradas declaran `ProviderDevin`, prefijo `devin/`, 262K, $0 y "(Gratis)" bajo la oferta; el agrupado por agente sigue ordenado y sin duplicados. |
| Pruebas con fakebin y `-race`; documentación y matriz de capacidades | Suite `-race` de §14.3, `TestProviderCapabilities`, addendum de docs y README | Capacidades declaradas (LiveOutput/SessionContinuity/CapabilityRecords/WorkspaceReader) y guía de uso publicada. |
| Windows soportado con el árbol de procesos de `cliexec` | `GOOS=windows go build` de `devin` y `cliexec`; sin pierna de CI en #172 | El adaptador y el árbol de procesos compilan para Windows; la prueba de ejecución en Windows queda pendiente de CI. |
| Rate limit (S8) | `TestCompleteDoesNotTypeRateLimitFromText` | Un 429 en texto libre no se convierte en `ProviderRateLimit`: el fallo queda ambiguo y no se reintenta por conjetura. |

### 14.2 Tamaño por unidad (`pdd pr-size`)

| WU | Base → head | Medición |
|---|---|---|
| WU4 | `e915dc1` → HEAD | 282/600 |

WU1-WU3 se midieron en sus propios PRs apilados; esta unidad es la última de la
pila y su base es el HEAD de WU3 (`e915dc1`).

### 14.3 Comandos ejecutados y resultados

- `go build ./...` → OK.
- `go vet ./...` → OK.
- `go test -race -count=1 ./internal/governance/domain/ ./internal/orchestration/adapters/providers/devin/ ./internal/orchestration/adapters/cli/ ./internal/orchestration/app/run_flow/` → PASS (domain 1.05s, devin 12.45s, cli 3.38s, run_flow 3.13s).
- `go test -race -count=1 ./cmd/pandorx/` → PASS (218.71s).
- `GOOS=windows GOARCH=amd64 go build ./internal/orchestration/adapters/providers/devin/ ./internal/orchestration/adapters/providers/cliexec/` → OK.
- `go run ./cmd/pandorx pdd validate plan pdd/progress/devin-provider.md` → OK.
- `go run ./cmd/pandorx pdd pr-size --base e915dc1 --head HEAD` → ver §14.2.

### 14.4 Decisiones tomadas

- `AgentDevin` se declara en el catálogo de gobernanza (constante de string propia del contexto), no en el registro de `internal/agents`: el catálogo ya no depende de ese contexto por diseño y WU4 no necesita tocar la mitad de detección/instalación.
- 262K se registra como 262000 tokens, el valor conservador de la ventana.
- Roles recomendados: `swe-2` orquestador/implementador, `swe-2-1` orquestador/revisor, `swe-2-flash` implementador/revisor, de modo que la familia cubra los tres roles.
- Los $0 y "(Gratis)" son condicionales a la oferta del plan y así se documentan; cuando Cognition cobre por token, la entrada debe llevar el precio real y perder la marca. Los modelos frontera fuera de la familia se pasan por `--model` sin entrada.
- La documentación entra como addendum marcado en el inventario histórico (precedente de JOB-12); el README actualiza estado, requisitos, autenticación y apunta a la matriz.
- La matriz de capacidades se limita a los adaptadores CLI locales; `minimax` aparece como transporte API con rate limit tipado y `gemini` se anota fuera por ser transporte HTTP.
- Devin no tiene fuente en `modelcatalog.Lister`: el catálogo curado es su fallback y la pantalla dice que la consulta no respondió.

### 14.5 Pendientes conocidos

- Parseo del export ATIF (`--export`): tokens y coste quedan desconocidos (no cero).
- Pierna de CI en Windows (#172) para ejecutar, no solo compilar, el árbol de procesos.
- Precios reales de la familia SWE si termina la oferta gratuita.
- Fuente viva de modelos de Devin si el CLI llega a exponer una.
- Cerrar #204 tras mergear la pila y la revisión humana.
