# Task: [A45] Propiedad y lifecycle de sesiones: auditoría y unidades restantes

Slug: sessions-lifecycle-a45
Status: proposed
Date: 2026-12-19
Epic: [#79](https://github.com/yan2005dris-afk/pandorx-harness/issues/79)

## Context

A45 pide separar la sesión del proveedor, el IPC y la terminal, y definir propiedad y
recuperación. La auditoría confirma que el handle del proveedor es un string opaco
guardado en la conversación de chat, en los steps y en las revisiones de plan, sin
proveedor, modelo ni dueño; seis rutas lo reanudan con validaciones distintas; nadie
lo cierra; limpiar o borrar la conversación no lo cierra; y un reintento de Job deja
huérfana la sesión del intento anterior. El proceso del proveedor dura un turno, el
IPC tiene su propia sesión de conexión y no hay PTY. El ADR 0048 fija dueño único,
reanudación verificada, cierre idempotente, reconciliación de huérfanas y errores
tipados. Esta unidad no implementa código de producción.

## Specs

S1. El handle es opaco y lleva proveedor, modelo, dueño y fecha de apertura; el string legado se lee como dueño desconocido y se adopta una vez.
S2. Un dueño único (conversación de chat o lineage); reanudar no cambia de dueño y un dueño ajeno es error tipado.
S3. La apertura es perezosa: solo el primer turno sin handle abre; el adaptador posee el id y el harness lo persiste en el dueño.
S4. Antes de reanudar se verifican dueño, estado reanudable, proveedor y modelo en toda ruta; no hay fallback silencioso a sesión nueva.
S5. El cierre es explícito e idempotente, deja tombstone y nunca reanuda; borrar o limpiar la conversación cierra su sesión.
S6. Las huérfanas se detectan y cierran en reconciliación, con dry-run por defecto; nunca se reutilizan por otro dueño.
S7. Los errores de sesión son tipados: caducada, cerrada, ajena y no disponible; un error transitorio no descarta el handle.
S8. Sesión del proveedor, proceso de invocación, sesión IPC y terminal son conceptos separados; attach/detach es A45.2.
S9. Los payloads son aditivos y el sello del step no cambia; sin segundo store de conversaciones, sin MCP nuevo y sin cierre automático de issues.
S10. El reporte nombra dueño, proveedor, modelo y estado, y no imprime el handle completo (ADR 0013).

## Out of scope

- Implementar las WUs: este work item solo entrega auditoría, ADR, ticket y plan.
- PTY/ConPTY, attach/detach y terminal controlada (A45.2, condicionada a U08a y ADR 0031).
- Re-decidir identidad de conversación (ADR 0041), capacidades (ADR 0044), ExecutionRun (ADR 0040), contexto (ADR 0045) o artefactos (ADR 0047).
- Concurrencia de agentes con lease de reanudación (ADR 0011).
- Retención, redacción o borrado del contenido del chat o del store del proveedor (unidad de privacidad de A37).
- Crear issues individuales o cerrar la épica #79.

## Acceptance criteria

- [ ] Auditoría con citas archivo:línea de creación, propiedad, reanudación, cierre y recuperación de la sesión, con su relación a jobs, worktrees, IPC y terminal.
- [ ] A45.1 confirmada y descompuesta en WU1-WU4; A45.2 condicionada; duplicados descartados con justificación.
- [ ] ADR 0048 con decisiones irreversibles y alternativas, sin re-decidir ADR 0013/0040/0041/0044/0045/0047.
- [ ] Plan con secciones canónicas 1-7 en orden, WUs de 600 líneas o menos, validado con `pdd validate plan` y medido con `pdd pr-size`.
- [ ] Sin cambios de producción, push, PR ni cierre de issues.

## Evidence

- Auditoría y disposición: `docs/architecture/sessions-lifecycle-a45.md`.
- Contrato y plan: `docs/decisions/0048-provider-session-ownership.md`, `pdd/progress/sessions-lifecycle-a45.md`.
- Base: `origin/develop` `ae911a3`.

## Tasks

- [x] T1 (WU1): identidad tipada y dueño de la sesión, con adopción del handle legado.
- [x] T2 (WU2): política de reanudación y errores tipados en todas las rutas.
- [x] T3 (WU3): cierre explícito e idempotente, ligado a la conversación.
- [x] T4 (WU4): reconciliación de sesiones huérfanas con dry-run.
- [ ] T5 (A45.2): PTY/ConPTY controlada, condicionada a U08a y al supervisor de A31.

## Log

- L1 (2026-12-19): auditoría documental en `feat/a45-sessions-audit` sobre `origin/develop` `ae911a3`: A45.1 confirmada y descompuesta en WU1-WU4, A45.2 condicionada, ADR 0048 y plan. Sin código de producción, push ni PR.
- L2 (2026-12-19): WU1 en `feat/a45-session-identity-wu1` sobre `cc2e323`: identidad tipada `ProviderSession` con dueño (chat/lineage), proveedor, modelo y fecha; adopción única del handle legado en lineage y chat; persistencia aditiva en `ChatSession`, `StepRecord` y `PlanRevision`; handle redactado en R8. Sin DDL.
- L3 (2026-12-19): WU2 en `feat/a45-verified-resume-wu2` sobre `63c2077`: reanudación verificada por dueño/proveedor/modelo en todas las rutas (`ResolveProviderSession`, `SessionError` tipado con caducada/cerrada/ajena/no disponible); `SessionResumed` informativo; el chat retira el handle solo si caduca o se cierra y lo conserva ante error transitorio. Sin DDL.
- L4 (2026-12-19): WU3 en `feat/a45-session-close-wu3` sobre `a6bb5a9`: cierre idempotente con tombstone acotado en la conversación (chat) y en la lineage; `ClearSession`/`DeleteSession` cierran el handle antes de limpiar/borrar y el delete reporta el tombstone; el chat reemplaza explícitamente una sesión cuando el proveedor responde otro id; el adaptador de Claude clasifica "No conversation found" como caducada. Sin DDL.
- L5 (2026-12-20): WU4 dividida por límite de tamaño en `feat/a45-orphan-detect-wu4a` (regla única de huérfanas en el dominio, compartida con R8; listado de handles activos por dueño en los stores de chat y lineage) y `feat/a45-orphan-reconcile-wu4b` (`pandorx session reconcile [--workspace] [--json] [--apply]`, dry-run por defecto, cierre por WU3 y nunca reutiliza lo reportado). Sin DDL.
