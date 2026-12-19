# Plan: [A41] Capacidades de proveedores: declaración veraz y consumo seguro

Slug: provider-capabilities-a41
Status: progress
Fecha: 2026-12-18
Epic: [#75](https://github.com/yan2005dris-afk/pandorx-harness/issues/75)
Base: `origin/develop` `1ca7f57` · Worktree: `.pandorx/worktrees/a41-provider-capabilities-audit` (`feat/a41-provider-capabilities-audit`)
Auditoría: `docs/architecture/provider-capabilities-a41.md`
ADR: `docs/decisions/0044-provider-capabilities.md`

## 1. Descripción y alcance

Completar A41 sin duplicar lo que A42 (prompts y contexto), A45 (sesiones) y
A17 (delegación anidada) poseen: hacer que la capacidad del adaptador sea un
dato declarado, verificado contra el comportamiento, conservador cuando es
desconocido, aditivo al extenderlo, y consumido para elegir el camino de
reanudación y el fallback. El ADR 0044 fija el contrato.

Alcance: declaraciones corregidas contra el adaptador; conformidad por
capacidad; vocabulario único con desconocido explícito; lectura de workspace
incorporada; disponibilidad y credencial derivadas del registro; sesión
consumida para reanudar o reenviar; `--require-capability` en `pandorx run`.

Fuera de alcance: implementar las WUs, una matriz por modelo, sesión o PTY
(A45), presupuesto de contexto (A42), persistir el conjunto en `FrozenConfig`,
un registro nuevo, cerrar #75.
Tamaño estimado: L (~1,000-1,300 líneas con pruebas para las WUs; este PR documental es S).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU3), cada una ≤600 líneas contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `1ca7f57`:

| Capacidad | Dónde existe hoy |
|---|---|
| `ProviderCapabilitySet` y reporter | `internal/orchestration/app/run_flow/port.go:139-164` |
| Nombres, normalización y validación | `internal/orchestration/app/run_flow/capability_requirements.go:11-86` |
| Fallback explícito validado | `internal/orchestration/app/run_flow/explicit_failover_strategy.go:20-57`; `internal/governance/domain/scheduling.go:103-129` |
| Requisito en Job y `FrozenConfig` | `internal/project/domain/delegate_job.go:103-106`; `internal/orchestration/domain/frozen_config.go:14-47`; `cmd/pandorx/delegate_cmd.go:149` |
| Registro de proveedores y catálogo de modelos | `internal/governance/domain/provider_registry.go:6-148`; `catalog.go:29-253`; `internal/orchestration/adapters/modelcatalog/modelcatalog.go:143-161` |

A01 (#27) está cerrada; A17 (#43) sigue abierta. A33-A39 están integradas. A42
está auditada (ADR 0034) y A45 no está implementada: se citan como frontera,
no como dependencia. Se requiere aprobación humana del plan antes de
implementar.

## 3. Specs numeradas

- **S1 - Declaración del adaptador.** Una capacidad la declara el adaptador que la implementa; el nombre del modelo no la infiere.
- **S2 - Conformidad.** Cada capacidad declarada se prueba contra comportamiento observable; una no declarada se trata como ausente.
- **S3 - Desconocido no es soportado.** El cero significa "no soporta"; un requisito ausente falla con error tipado que nombra proveedor y capacidad.
- **S4 - Fuente única.** El registro de gobernanza posee hechos estáticos; `ProviderCapabilitySet` posee comportamientos opcionales; el consumidor no mantiene mapas paralelos.
- **S5 - Vocabulario aditivo.** Añadir una capacidad no rompe consumidores; quitar o renombrar exige un nombre nuevo.
- **S6 - Adaptador, no modelo.** El catálogo conserva identidad, precio y contexto; no duplica capacidades por modelo.
- **S7 - Sesión consumida.** Sin `SessionContinuity` se reenvía historial y no se pasa id de sesión; con ella se pasa la sesión.
- **S8 - Requisito expresable.** `pandorx run` puede exigir una capacidad y se valida antes de invocar; el fallback solo elige candidatos que la satisfacen.
- **S9 - Gobernanza y entrega.** Sin MCP nuevo, sin cierre automático; #75 sigue abierta. Auditoría, ADR, ticket y plan validados; sin código de producción, push, PR ni cierre de issues.

## 4. Contrato de entrada

Épica #75 y sus unidades A41.1/A41.2; auditoría A41.1; A42 auditada; A45 no
implementada; A17 abierta. Base `origin/develop` `1ca7f57`, worktree
`a41-provider-capabilities-audit`. Contratos vigentes: ADR 0002 (skills/MCP),
0012 (registro de agentes), 0015 (MCP de delegación), 0034 (contexto), 0035
(delegación anidada), 0040 (run autorizado), 0043 (plantillas) y 0044 (este
contrato). Se requiere aprobación humana del plan y un modo de ejecución
acordado.

## 5. Contrato de salida

Este PR entrega la auditoría A41.1, el ADR 0044, el ticket y este plan. Las WUs
futuras entregan: declaraciones corregidas con conformidad; un vocabulario
único con `workspace_reading` y disponibilidad derivada del registro; y
`SessionContinuity` consumida con `--require-capability` en `run`. No se
promete una matriz por modelo ni se cierra la épica.

## 6. Seguridad y resiliencia

Este PR es documental: solo lectura. Las WUs tocan adaptadores de proveedor y
pruebas con CLIs falsos, no datos reales:

- **Destructive Testing Plan:** solo binarios falsos y directorios
  `t.TempDir()`; nunca se abren la base, los Jobs, los worktrees ni los procesos
  reales del usuario. Probar: un adaptador que declara salida en vivo escribe y
  uno que no la declara no la recibe; reanudar con sesión no reenvía historial y
  sin sesión no se pasa el id; materializar registros no vacíos produce
  configuración legible o error tipado; un requisito desconocido o ausente no
  invoca al proveedor; el fallback rechaza un candidato sin la capacidad antes
  de ejecutar. Cada recurso se limpia incluso al fallar.
- La autorización no cambia: la política de delegación y `requireParentOrchestrator`
  (A40, ADR 0032/0040) siguen siendo la frontera. Un requisito de capacidad
  selecciona camino, no concede permiso.
- Sin secretos nuevos: los registros materializados conservan `EnvRefs`, nunca
  valores.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/provider-capabilities-a41.md`
- `docs/decisions/0044-provider-capabilities.md`
- `pdd/tasks/provider-capabilities-a41.md`
- `pdd/progress/provider-capabilities-a41.md`

WUs futuras: `internal/orchestration/app/run_flow/` (`port.go`,
`capability_requirements.go`, `service.go`, `run_delegated.go`, pruebas),
`internal/orchestration/adapters/providers/*/` (`capabilities.go`,
`materializer.go` y pruebas), `internal/orchestration/adapters/cli/cli_run.go`,
`internal/governance/domain/` (`catalog.go`, `provider_registry.go` y pruebas) y
`cmd/pandorx/` (`delegate_cmd.go`, `worker_cmd.go`, pruebas).

## 8. Unidades propuestas

### WU1 - Declaraciones veraces y prueba de conformidad
- **Base:** `develop`. **Alcance:** S1, S2, S6.
- **Diseño:** corregir las declaraciones contra el comportamiento: Antigravity
  declara `SessionContinuity` (lo prueba `antigravity_session_test.go:14-65`);
  Ollama deja de declarar `LiveOutput` mientras no escriba `req.LiveWriter`
  (`ollama.go:205,242`); Gemini y MiniMax dejan de declarar `CapabilityRecords`
  porque su materializer es no-op documentado. Añadir una prueba de
  conformidad por capacidad con los falsos existentes: salida en vivo llega al
  writer; reanudar devuelve `SessionResumed`; materializar registros no vacíos
  produce configuración o error tipado. El test tabular queda como tabla
  documentada, no como única prueba.
- **Pruebas:** antigravity declara y reanuda; ollama no declara y `--live` avisa;
  gemini/minimax no declaran y un requisito de registros falla con
  `provider_capability_unavailable`; un adaptador que declara en vivo escribe.
- **Archivos y estimación:** `adapters/providers/*/capabilities.go` y pruebas,
  `run_flow/provider_capabilities_test.go`; 350-450 líneas.

### WU2 - Vocabulario único, desconocido y extensión aditiva
- **Base:** WU1. **Alcance:** S3, S4, S5.
- **Diseño:** una tabla de descriptores (nombre, campo tipado, getter) que
  gobierna normalización, validación y documentación; añadir una capacidad es
  un campo con cero falso y una fila. Incorporar `workspace_reading` respaldada
  por `WorkspaceReader` (`port.go:118-137`), ya consumida para elegir prompt
  (`review_lineage.go:182`; `run_delegated.go:504`). El cero es "no soporta" y
  un proveedor no registrado no tiene capacidades. `RuntimeHasAdapter` delega en
  `HasFlowAdapter` y `CredentialFor` en el registro; una prueba afirma que cada
  campo del conjunto está en la tabla.
- **Pruebas:** nombre desconocido rechazado; campo sin fila falla; exigir `workspace_reading` a un proveedor que no lee falla con el código saneado; `RuntimeHasAdapter == HasFlowAdapter` para todos.
- **Archivos y estimación:** `run_flow/{port.go,capability_requirements.go}`,
  `governance/domain/{catalog.go,provider_registry.go}`, pruebas;
  300-400 líneas.

### WU3 - La capacidad elige el camino: sesión y requisito en `run`
- **Base:** WU2. **Alcance:** S7, S8, S9.
- **Diseño:** en el motor, decidir reanudar o reenviar según `SessionContinuity`:
  sin ella no se pasa `SessionID` y se usa `History`; con ella se pasa la sesión
  y el adaptador puede ignorar el historial. Añadir `--require-capability` a
  `pandorx run`, que llena `RunFlowRequest.RequiredCapabilities` y se valida por
  step antes de invocar (y antes de resolver el fallback). El fallback ya valida
  candidatos (`explicit_failover_strategy.go:52`): una prueba falsa fija que un
  candidato sin `live_output` se rechaza al resolver y uno que lo tiene se elige.
- **Pruebas:** proveedor falso sin sesión recibe historial y ningún id; con
  sesión recibe el id; requisito en `run` rechaza antes de invocar; fallback
  rechaza/elige candidato con prueba falsa.
- **Archivos y estimación:** `run_flow/{service.go,types.go,run_delegated.go}`,
  `adapters/cli/cli_run.go`, pruebas; 350-450 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3, en Stacked PRs. Cada WU se mide contra su base inmediata con
`pdd pr-size` y no supera 600 líneas. Total estimado: 1,000-1,300 líneas con
pruebas. Esta entrega documental es un solo commit, sin push, PR ni cierre.

## 10. Riesgos

- **R1 - Corregir una declaración cambia elegibilidad.** Antigravity pasa a ser elegible para `session_continuity`; Ollama deja de fingir salida en vivo. WU1 corrige primero y se documenta y prueba.
- **R2 - Conformidad que fija implementación.** Se prueban contratos observables (bytes en el writer, id de sesión, archivo materializado), no detalles internos.
- **R3 - `workspace_reading` rechaza Jobs existentes.** Solo aplica si se exige; es aditivo y no cambia el default.
- **R4 - Unificar la disponibilidad destapa Codex en la TUI.** El adaptador existe y el motor lo ejecuta; se cubre con las pruebas de la TUI.
- **R5 - Número de ADR ocupado.** 0044 está libre; si otra rama lo toma, se renumera. Sin registro del conjunto declarado, el recibo no lo atestigua: se acepta y documenta (G10), sin tocar `FrozenConfig`.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0044 como contrato de A41.1/A41.2.
- **D2:** Corregir la declaración para que siga al comportamiento (recomendada) frente a cambiar el comportamiento para que siga a la declaración.
- **D3:** Eliminar `runtimesWithoutAdapter` y delegar en el registro (recomendada), sin persistir el conjunto declarado en `FrozenConfig` para no romper reanudaciones.
- **D4:** Incorporar `workspace_reading` ahora (recomendada) frente a dejar `WorkspaceReader` fuera del vocabulario.
- **D5:** Exponer `--require-capability` en `pandorx run` (recomendada) frente a mantenerlo solo en `delegate`.
- **D6:** No cerrar la épica #75 ni issues relacionados automáticamente.

## 12. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/provider-capabilities-a41.md` | passed |
| Whitespace y alcance del worktree | Sí | `git diff --cached --check`; `git status --short --branch` | 4 archivos previstos |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed |

## 13. Mapa criterio de aceptación de la épica -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A41.1: tabla de `ProviderCapabilitySet`, soporte declarado/desconocido y tests; no inferir capacidad ausente | §1.2 y la tabla de descriptores; `TestProviderCapabilities`, con conformidad y `workspace_reading` | WU1/WU2 |
| A41.1: `ProviderCapabilitySet` veraz y sin lista duplicada en el consumidor | `TestAntigravityDeclaresSession`, `TestOllamaDoesNotDeclareLiveOutput`, `TestHTTPProvidersDoNotDeclareRecords`, `TestEveryCapabilitySetFieldHasExactlyOneRow`, `TestRuntimeHasAdapterFollowsTheRegistry` | WU1/WU2 |
| A41.2: un caso de resume rechaza o usa alternativa explícita cuando falta capacidad | `TestReplayWithoutSessionContinuity`, `TestResumeWithSessionContinuity` | WU3 |
| A41.2: fallback con alternativa explícita y tests falsos | `TestExplicitFailoverRejectsCandidateWithoutCapability`, `TestExplicitFailoverPicksCapableCandidate` (parte ya entregada por JOB-10 WU6) | WU3 |
| A41.2: un requisito en `run` se rechaza antes de invocar | `TestRunRejectsRequiredCapabilityBeforeInvoking` | WU3 |
| Épica: auditar, documentar con ADR, resolver unidades y preservar gobernanza | Auditoría, ADR 0044, §3 y esta tabla; #75 sigue abierta | Documental |
