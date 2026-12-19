# Plan: [A39] Workflows y plantillas versionadas: identidad de plantilla y fijación en la instancia

Slug: workflows-templates-a39
Status: progress
Fecha: 2026-12-18
Epic: [#73](https://github.com/yan2005dris-afk/pandorx-harness/issues/73)
Base: `origin/develop` `d92c350` · Worktree: `.pandorx/worktrees/a39-workflows-audit` (`feat/a39-workflows-audit`)
Auditoría: `docs/architecture/workflows-templates-a39.md`
ADR: `docs/decisions/0043-versioned-flow-templates.md`

## 1. Descripción y alcance

Completar A39.2 sin duplicar lo que A35 (aprobaciones versionadas), A36
(ExecutionRun con revisión y configuración congeladas), A38 (checkpoints
humanos) y A42 (paquete de contexto) ya entregaron o contrataron: dar identidad
explícita a la plantilla de flujo, fijar la identidad exacta en cada instancia y
probar la compatibilidad de un flujo existente sin omitir la aprobación
obligatoria. El ADR 0043 fija el contrato.

Alcance: `FlowSpec` con `schema` y `version`, hash canónico del contenido
ejecutable normalizado, inmutabilidad de una versión publicada, fijación
`(schema, version, hash)` en el lineage, deriva tipada al reanudar, adopción
única de instancias legacy, fixture versionado del flujo PDD y verificación de
que el checkpoint de plan y el ledger de aprobaciones siguen aplicándose.

Fuera de alcance: implementar las WUs, un registro o motor genérico de
plantillas, versionar prompts por separado (A42/ADR 0034), documentos PDD
(A33/A35), perfiles de dominio, capacidades o hooks, actualizar instancias en
curso, la superficie TUI de checkpoints (A38.3), Studio (A46) y cerrar la épica.

Tamaño estimado: L (~1,200-1,500 líneas con pruebas para las WUs; este PR documental es S).
Estrategia de entrega: Stacked PRs por Work Unit (WU1..WU3), cada una ≤600 líneas contra su base inmediata; esta entrega documental es un solo commit medido.

## 2. Dependencias previas

Verificado en `origin/develop` `d92c350`:

| Capacidad | Dónde existe hoy |
|---|---|
| `FlowSpec` YAML, validación y carga | `internal/orchestration/domain/flow.go:40-54,70-235,259-277` |
| Flujo PDD integrado (código) | `cmd/pandorx/setup_flow.go:183-204` |
| Flujo delegado sintetizado | `internal/orchestration/app/run_flow/run_delegated.go:893-920` |
| Identidad del lineage y tabla `lineages` | `internal/orchestration/domain/lineage.go:39,325-334`; `internal/shared/platform/sqlite/schema_workspace.go:8-17` |
| Reanudación por nombre y tarea | `internal/orchestration/app/run_flow/service.go:748` |
| Configuración congelada por despacho | `internal/orchestration/domain/frozen_config.go:14-47`; `lineage.go:119-121,195-209` |
| Aprobaciones versionadas (A35) | ADR 0039; `internal/pdd/app/refinement/ledger.go:39-66` |
| ExecutionRun (A36) | ADR 0040; `internal/project/domain/execution_run.go` |
| Checkpoints humanos (A38) | ADR 0042; `internal/project/domain/delegate_checkpoint.go` |
| Paquete de contexto (A42) | ADR 0034; `docs/architecture/context-package-a42.md` |
| Precedentes de versionado | `internal/governance/domain/capability.go:125-137`; `internal/governance/domain/config.go:28-30`; `internal/shared/platform/sqlite/engine.go:24` |

A01 (#27) y A07 (#33) están cerradas; la épica A40 (#74) está cerrada y su
auditoría ya decidió A40.2. A33-A38 están integradas. A42.2 no está
implementada: se cita como frontera, no como dependencia. Se requiere aprobación
humana del plan antes de implementar.

## 3. Specs numeradas

- **S1 - Identidad de plantilla.** `FlowSpec` declara `schema` (`pandorx.flow/v1`) y `version`; un hash canónico cubre el contenido ejecutable normalizado (providers ordenados, steps en orden, lentes y dependencias ordenadas, vars y perfiles).
- **S2 - Inmutabilidad.** Misma identidad `(schema, name, version)` implica mismo hash; cambiar contenido exige copiar y editar con versión nueva, nunca mutar la publicada.
- **S3 - Instancia fijada.** El lineage guarda `(schema, version, hash)` al crearse; reanudar exige coincidencia exacta y una instancia en curso no cambia de versión.
- **S4 - Compatibilidad legacy.** Un lineage sin pin adopta uno una sola vez al reanudar y después nunca se re-fija; documentos viejos siguen legibles.
- **S5 - Migración aditiva.** La identidad viaja en el payload del lineage, sin DDL; si luego se necesita columna o índice, es una migración posterior a v21 con backup e idempotencia.
- **S6 - Aprobación preservada.** El versionado no omite checkpoints de plan/revisión ni el ledger ADR 0039; una aprobación repetida sigue siendo idempotente y no re-ejecuta trabajo.
- **S7 - Fixture versionado.** Las plantillas existentes (ejemplos y flow PDD integrado) tienen manifiesto dorado `(name, version, hash)` y prueba de estabilidad/unicidad.
- **S8 - Visibilidad.** `lineage show` expone schema, versión y hash; la deriva es un error tipado y accionable que nombra ambas identidades.
- **S9 - Gobernanza.** Sin MCP nuevo, sin cierre automático de issues; #73 sigue abierta.
- **S10 - Entrega documental.** Auditoría, ADR, ticket y plan validados; sin código de producción, push, PR ni cierre de issues.

## 4. Contrato de entrada

Épica #73 y sus unidades A39.1/A39.2; auditoría A39.1; A33-A38 integradas; A40
cerrada; A42 auditada. Base `origin/develop` `d92c350`, worktree
`a39-workflows-audit`. Contratos vigentes: ADR 0032 (cuenta local), 0033
(revisión de tarea), 0034 (paquete de contexto), 0039 (aprobaciones), 0040
(run autorizado), 0042 (checkpoint humano) y 0043 (esta plantilla). Se requiere
aprobación humana del plan PDD y un modo de ejecución acordado.

## 5. Contrato de salida

Este PR entrega la auditoría A39.1, el ADR 0043, el ticket y este plan. Las WUs
futuras entregan: identidad de plantilla con hash canónico; instancias que fijan
su versión exacta y rechazan la deriva con error tipado; adopción legacy única; y
un fixture versionado que demuestra compatibilidad y que la aprobación
obligatoria no se omite. No se promete un registro de plantillas ni se cierra la
épica.

## 6. Seguridad y resiliencia

Este PR es documental: solo lectura. Las WUs tocan el payload del lineage y la
ruta de reanudación, y leen la base SQLite del workspace, por lo que el plan
exige pruebas destructivas explícitas:

- **Destructive Testing Plan:** solo bases SQLite temporales (`t.TempDir`) y
  lineages sintéticos. Probar: workspace v21 abierto en read-only sin migrar;
  copia y rollback antes/después de reanudar; dos conexiones reanudando la misma
  instancia legacy para comprobar que la adopción es idempotente; un pin
  existente que no se reescribe; una instancia v1 reanudada mientras el archivo
  es v2 (debe fallar sin ejecutar providers); y una aprobación repetida que no
  re-ejecuta trabajo. Nunca se abren la base, los Jobs, los worktrees ni los
  procesos reales del usuario; cada recurso se limpia incluso al fallar.
- La autorización no cambia: `requireParentOrchestrator` y la política de
  delegación (A40, ADR 0032) siguen siendo la frontera. La fijación de versión
  es integridad de lo ejecutado, no permiso para ejecutarlo.
- La identidad no incluye secretos: el hash se calcula sobre la plantilla y
  solo se persiste el hash, no el texto de la plantilla.
- Sin MCP nuevo y sin cierre automático de issues.

## 7. Archivos afectados

Este PR documental:

- `docs/architecture/workflows-templates-a39.md`
- `docs/decisions/0043-versioned-flow-templates.md`
- `pdd/tasks/workflows-templates-a39.md`
- `pdd/progress/workflows-templates-a39.md`

WUs futuras (por contexto, sin tocar en este PR): `internal/orchestration/`
(`domain/flow.go`, `domain/lineage.go`, `app/run_flow/`, `adapters/cli/cli_lineage.go`),
`cmd/pandorx/` (`setup_flow.go` y pruebas), `internal/shared/platform/sqlite/` solo
si una migración aditiva posterior resulta necesaria, `examples/` para fixtures y
`docs/pdd/README.md` para la documentación.

## 8. Unidades propuestas

### WU1 - Identidad de plantilla de flujo y hash canónico
- **Base:** `develop`. **Alcance:** S1, S2, S7.
- **Diseño:** añadir `Schema` y `Version` a `FlowSpec` en `flow.go`, con
  validación (schema conocido, patrón de versión seguro, versión exige schema) y
  `CanonicalHash()` sobre la forma normalizada ejecutable. `description` queda
  fuera del hash porque no cambia la ejecución; providers se ordenan por nombre,
  lentes y dependencias se ordenan, y los steps conservan su orden. El flow PDD
  (`pddFlowSpec`) y el delegado (`delegatedFlowSpec`) declaran schema y versión
  constantes. Una plantilla legacy sin schema/versión sigue cargando.
- **Pruebas:** hash estable ante el mismo spec; `description` no lo cambia;
  cambio de prompt, provider, modelo, lente, var, presupuesto o `review_plan`
  sí; reordenar providers o lentes no; reordenar steps sí; schema desconocido y
  versión inválida se rechazan; los ejemplos existentes siguen parseando.
- **Archivos y estimación:** `internal/orchestration/domain/flow.go` y pruebas,
  `cmd/pandorx/setup_flow.go`, `internal/orchestration/app/run_flow/run_delegated.go`;
  400-500 líneas.

### WU2 - Fijación en la instancia y deriva tipada
- **Base:** WU1. **Alcance:** S3, S4, S5, S8.
- **Diseño:** `Lineage` gana `FlowSchema`, `FlowVersion` y `FlowHash` (payload
  JSON, sin columna). Se fijan al crear el lineage, en `run_flow` y en el
  camino delegado y de diseño inicial, con escritura única. Reanudar exige
  nombre, schema, versión y hash; el desacuerdo devuelve un error tipado con
  ambas identidades. Un lineage legacy sin pin calcula y persiste el pin una vez
  antes de ejecutar; después nunca se re-fija. `lineage show` imprime los tres
  campos. El `PolicyHash` del recibo atestigua el pin cuando existe y conserva
  el hash del nombre cuando no.
- **Pruebas:** misma identidad reanuda; otra versión u otro hash se rechaza sin
  invocar providers; instancia v1 sigue con v1 aunque el archivo sea v2; legacy
  adopta una vez y luego rechaza el cambio; dos reanudaciones concurrentes de la
  misma plantilla convergen al mismo pin y una distinta se rechaza tras la
  adopción; el recibo refleja el pin.
- **Archivos y estimación:** `internal/orchestration/domain/lineage.go`,
  `internal/orchestration/app/run_flow/` (`service.go`, `run_delegated.go`,
  `initial_design.go`, `types.go`), `internal/orchestration/adapters/cli/cli_lineage.go`
  y pruebas; 450-550 líneas.

### WU3 - Fixture versionado, compatibilidad y aprobación preservada
- **Base:** WU2. **Alcance:** S2, S6, S7, S9.
- **Diseño:** añadir un fixture `v1`/`v2` del flujo PDD gobernado y un manifiesto
  dorado `(name, version, hash)` de las plantillas enviadas. Una prueba afirma
  que cada identidad es única y estable, y falla si un prompt cambia sin subir la
  versión. Una prueba de compatibilidad crea un lineage con v1, reemplaza el
  fixture por v2 y comprueba que reanudar con v1 funciona y con v2 se rechaza.
  Otra prueba confirma que el checkpoint de plan sigue pausando y que una
  aprobación repetida devuelve lo guardado sin re-ejecutar el trabajo.
  `docs/pdd/README.md` documenta la regla de copiar y editar. La reanudación
  delegada reconstruye el `FlowSpec` del request: se decide que el caller
  conserva la plantilla original y se documenta (el pin detecta la deriva, no
  restaura una plantilla perdida).
- **Pruebas:** manifiesto estable y sin duplicados; mutación de prompt sin bump
  falla; reanudación v1/v2 según lo esperado (v1 fijada reanuda con v2 publicada;
  v2 sobre una instancia v1 es deriva tipada que nombra ambas identidades);
  aprobación obligatoria, replay y aprobación propia de v2; reanudación
  delegada solo con el request original.
- **Archivos y estimación:** `cmd/pandorx/setup_flow_test.go`,
  `internal/orchestration/app/run_flow/` (pruebas, `testdata/` y comentario en
  `run_delegated.go`), `docs/pdd/README.md`; 350-450 líneas.

## 9. Orden, dependencias y entrega

WU1 -> WU2 -> WU3, en Stacked PRs. Cada WU se mide contra su base inmediata con
`pdd pr-size` y no supera 600 líneas. Total estimado: 1,200-1,500 líneas con
pruebas. Esta entrega documental es un solo commit; no se hace push, no se abre
PR y no se cierra la épica.

## 10. Riesgos

- **R1 - Hash inestable.** Normalizar de menos hace que el orden de un mapa cambie el hash; se prueba el reordenamiento inocuo.
- **R2 - Deriva de instancias legacy.** La adopción en la primera reanudación es best effort y la escritura del lineage no tiene CAS (A36 G7); se documenta y se prueba la idempotencia, no una garantía más fuerte.
- **R3 - Pin que bloquea la recuperación.** Una instancia cuyo archivo v1 desapareció no puede reanudar; el error debe decir qué versión falta y el operador decide restaurarla. No hay auto-upgrade.
- **R4 - Duplicar A42.** El hash cubre el texto del prompt, no la composición; el manifiesto de contexto sigue siendo de A42/ADR 0034.
- **R5 - Aprobación percibida como reemplazada.** El ADR 0043 D6 y la prueba de WU3 afirman que el checkpoint y el ledger no cambian.
- **R6 - Golden que se vuelve ruido.** El manifiesto se limita a plantillas enviadas; las del usuario se detectan por pin al reanudar.
- **R7 - Migración innecesaria.** Se evita el DDL; si se añade una columna, se hace aditiva y con backup.
- **R8 - Número de ADR ocupado.** 0043 está libre; si otra rama lo toma, se renumera al integrar.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Aprobar el ADR 0043 como contrato de A39.2.
- **D2:** Identidad `(schema, name, version)` + hash canónico (recomendada) frente a solo hash o solo versión.
- **D3:** Fijar la identidad en el lineage y rechazar la deriva (recomendada) frente a reanudar por nombre como hoy.
- **D4:** Adopción única del pin para lineages legacy (recomendada) frente a dejarlos sin pin.
- **D5:** Mantener `PolicyHash` del recibo atestiguando el pin (recomendada) frente a dejarlo como hash del nombre.
- **D6:** Sin registro ni tabla de plantillas; inmutabilidad por manifiesto dorado y pin (recomendada).
- **D7:** No cerrar la épica #73 ni issues relacionados automáticamente.

## 12. Evidencia de exploración

En `feat/a39-workflows-audit` sobre `origin/develop` `d92c350`:

- `gh issue view 73`, `27`, `33` y `74`.
- Lectura de las rutas y puertos citados en la auditoría; contraste con ADR 0033,
  0034, 0039, 0040, 0041, 0042 y con las auditorías A35, A36, A38, A40 y A42.
- `go test ./internal/orchestration/domain ./internal/pdd/app/plan_scaffold ./internal/chat/app/send_message -count=1`:
  en verde.
- Búsqueda de llamadores de producción de `send_message.NewService` y de
  `DirectFulfillment`: sin consumidores cableados fuera del diseño inicial.

## 13. Estado final y verificación (este PR)

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/workflows-templates-a39.md` | passed |
| Whitespace | Sí | `git diff --cached --check` antes del commit | passed |
| Tamaño del commit | Sí | `go run ./cmd/pandorx pdd pr-size --base origin/develop --head HEAD` | passed |
| Alcance del worktree | Sí | `git status --short --branch` | 4 archivos previstos |

## 14. Mapa criterio de aceptación de la épica -> prueba

Todos los criterios de A39.2 quedan implementados en WU1-WU3. Las pruebas viven
en `internal/orchestration/domain`, `internal/orchestration/app/run_flow` y
`cmd/pandorx`.

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| A39.1: mapa de puntos de extensión y permisos sin plantilla nueva ni motor genérico | Tablas y §3 de la auditoría; no se añadió tabla ni registro de plantillas | Documental |
| A39.2: fixture versionado y compatibilidad de flujo existente | `TestGovernedFlowGoldenManifest`, `TestGovernedFlowV2IsACopyOfV1`, `TestPinnedInstanceNeverSwitchesVersion` sobre `pdd-governed-v1/v2` en `internal/orchestration/app/run_flow/testdata/flows` | WU1/WU3 |
| A39.2: la aprobación obligatoria no se omite | `TestPinnedVersionKeepsMandatoryPlanApproval`: checkpoint de plan, replay del ledger ADR 0039 sin re-ejecutar y aprobación propia de v2 | WU2/WU3 |
| A39.2: una versión publicada no muta | `TestGovernedFlowGoldenManifest`, `TestPublishedFlowVersionIsImmutable`; dorados `pddFlowGoldenHash` y `delegatedFlowGoldenHash` | WU1/WU3 |
| A39.2: las instancias en curso no cambian de versión | `TestPinnedInstanceNeverSwitchesVersion`, `TestResumeRequiresThePinnedFlow`, `TestDelegatedResumeNeedsTheOriginalTemplate` | WU2/WU3 |
| A39.2: la versión fijada desaparecida es un error claro, no silencioso | `TestPinnedInstanceNeverSwitchesVersion`: la deriva nombra `pdd-governed@1`, `pdd-governed@2`, ambos hashes y "restore the pinned template" | WU3 |
| A39.2: adopción legacy única sin re-fijar | `TestLegacyLineageAdoptsItsPinOnce`, `TestPinFlowIsWriteOnce` | WU2 |
| Épica: auditar, documentar con ADR, resolver unidades y preservar gobernanza | Auditoría, ADR 0043, §3 y esta tabla; #73 sigue abierta | Documental |

### Decisión WU3: reanudación delegada

`RunDelegated` reconstruye el `FlowSpec` del request en cada reanudación
(`delegatedFlowSpec`) y el lineage guarda solo el pin `(schema, version, hash)`,
nunca el texto de la plantilla (ADR 0043 D1). Decisión: **el caller conserva los
campos originales del request** (prompts, lentes, roles y modelos) mientras la
instancia viva. Conservarlos es necesario y suficiente:
`TestDelegatedResumeNeedsTheOriginalTemplate` comprueba que con la plantilla
editada la reanudación falla como deriva sin invocar providers y que con la
original reanuda. Si la plantilla se pierde, el error nombra el pin pero el
runtime no puede restaurarla; no hay auto-upgrade.

## 15. Verificación WU3

| Check | Comando | Estado |
|---|---|---|
| Build | `go build ./...` | passed |
| Vet | `go vet ./...` | passed |
| Pruebas con carrera | `go test -race` de `internal/orchestration/{domain,app/run_flow,adapters/cli,adapters/sqlite}`, `internal/pdd/app/refinement`, `internal/shared/platform/sqlite` y `cmd/pandorx` | passed |
| Plan válido | `go run ./cmd/pandorx pdd validate plan pdd/progress/workflows-templates-a39.md` | passed |
| Tamaño del PR | `go run ./cmd/pandorx pdd pr-size --base 777e5a8 --head HEAD` | passed |
