# Task: [A42.1-A42.2] Auditar el contexto y definir el manifiesto del paquete

Slug: context-package-audit-a42
Status: review
Date: 2026-12-17

## Context

[A42.1] Auditar prompt builder, compactación y presupuesto, y [A42.2] definir el manifiesto versionado de un paquete de contexto.

Epic: [#76](https://github.com/yan2005dris-afk/pandorx-harness/issues/76) (A42 Contexto y paquetes reproducibles). Criterio de A42.1: grafo de productores/consumidores, precedencia y procedencia; identificar dónde se aplica cada presupuesto. Criterio de A42.2: fixture reproduce bloques y procedencia sin secretos; adaptador existente conserva comportamiento. A42.1 entregó `docs/architecture/context-package-a42.md`; A42.2 entrega `docs/decisions/0034-context-package-manifest.md` sin tocar código de producción.

## Specs

S1. Mapear productores y consumidores del contexto: localizar quién produce cada bloque que llega al modelo (tarea, plantilla del paso, perfil de proyecto, memoria recuperada, conocimiento técnico, salida previa, mandato de lente, capacidades, historial de chat, sesión de proveedor) y quién lo consume, con archivo:línea. Distinguir rutas vivas de componentes sin consumidor de producción.

S2. Documentar precedencia y procedencia: describir el orden en que las fuentes se concatenan o prependen por rol, dónde se sustituyen variables de plantilla, qué pasa cuando falta una fuente y qué procedencia queda registrada (StepRecord, Lineage, CompactionEvent) frente a la que no se conserva.

S3. Inventariar presupuestos y puntos de aplicación: tabular cada límite de contexto/tokens (inyección de memoria, candidatos, historial, disparo de compactación, ventana declarada, gates de tokens/costo, líneas de corrección, diff, destilación, spans de traza, snippets de UI) con valor, punto de aplicación, alcance y si es medido o estimado.

S4. Registrar riesgos y decisión de seguimiento: identificar truncados silenciosos o pérdidas de procedencia, confirmar o descartar A42.2 y alimentar A43.1; no proponer implementación ni modificar código de producción.

S5. Definir el esquema versionado del manifiesto (`pandorx.context_package/v1`): bloques con rol, fuente, presupuesto aplicado, truncamiento y hash; invariante de reconstrucción; identidad determinista `package_id` y `prompt_hash` separado.

S6. Definir la precedencia global única por rol y la semántica tipada de variables: `previous_output` siempre como referencia, contenido en variables explícitas, y política de placeholders desconocidos o faltantes.

S7. Definir el dueño único de presupuestos (aplicación, doble conteo, bypass), el límite del conocimiento técnico y su punto de aplicación, y la relación con `pandorx.prompt/v1`, `pandorx.compaction/v1` y `pandorx.context_mgmt/v1`.

S8. Definir compatibilidad y migración por fases, la interfaz con A36.1 (ExecutionRun) y los criterios para A43.1 y A44.

## Tasks

- [x] T1: Auditar productores/consumidores de contexto en la base de develop
- [x] T2: Mapear precedencia, sustitución de variables y procedencia
- [x] T3: Inventariar presupuestos y sus puntos de aplicación
- [x] T4: Documentar hallazgos, riesgos, límites y decisión A42.2/A43.1
- [x] T5: Validar estructura PDD y revisar el diff documental
- [x] T6: Redactar el ADR 0034 con el esquema del manifiesto, precedencia y semántica de variables
- [x] T7: Decidir dueño de presupuestos, tope del conocimiento técnico y relación con los esquemas existentes
- [x] T8: Definir compatibilidad/migración, interfaz con A36.1 y criterios de A43.1/A44
- [x] T9: Actualizar plan y ticket, validar `pandorx pdd validate plan ... --strict` y revisar el diff

## Log

- L1: Task scaffolded for slug "context-package-audit-a42": [A42.1] Auditar prompt builder, compactación y presupuesto.
- L2: Auditoría documental read-only en base 98f4c98; mapeadas rutas vivas de chat y run_flow, componentes de context_mgmt sin consumidor, procedencia por step y ocho familias de presupuesto.
- L3: A42.2 confirmada como unidad de diseño; A43.1 confirmada y parcialmente alimentada por el mapa de presupuestos. No se ejecutaron tests ni procesos; sin cambios de producción.
- L4: A42.2 completada el 2026-12-17: ADR 0034 aceptado con `pandorx.context_package/v1`, rango global de precedencia, `previous_output` como referencia, dueño único de presupuestos y tope de 1000 tokens para conocimiento técnico. Sin cambios de producción.
- L5: Plan validado con `pandorx pdd validate plan pdd/progress/context-package-audit-a42.md --strict` (7 secciones canónicas presentes y ordenadas) y bloque JSON del ADR parseado. Diff limitado a ADR, plan y ticket.
