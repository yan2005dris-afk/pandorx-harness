# Task: [A42.1] Auditar prompt builder, compactación y presupuesto

Slug: context-package-audit-a42
Status: review
Date: 2026-12-17

## Context

[A42.1] Auditar prompt builder, compactación y presupuesto

Epic: [#76](https://github.com/yan2005dris-afk/pandorx-harness/issues/76) (A42 Contexto y paquetes reproducibles). Criterio de la unidad: grafo de productores/consumidores, precedencia y procedencia; identificar dónde se aplica cada presupuesto.

## Specs

S1. Mapear productores y consumidores del contexto: localizar quién produce cada bloque que llega al modelo (tarea, plantilla del paso, perfil de proyecto, memoria recuperada, conocimiento técnico, salida previa, mandato de lente, capacidades, historial de chat, sesión de proveedor) y quién lo consume, con archivo:línea. Distinguir rutas vivas de componentes sin consumidor de producción.

S2. Documentar precedencia y procedencia: describir el orden en que las fuentes se concatenan o prependen por rol, dónde se sustituyen variables de plantilla, qué pasa cuando falta una fuente y qué procedencia queda registrada (StepRecord, Lineage, CompactionEvent) frente a la que no se conserva.

S3. Inventariar presupuestos y puntos de aplicación: tabular cada límite de contexto/tokens (inyección de memoria, candidatos, historial, disparo de compactación, ventana declarada, gates de tokens/costo, líneas de corrección, diff, destilación, spans de traza, snippets de UI) con valor, punto de aplicación, alcance y si es medido o estimado.

S4. Registrar riesgos y decisión de seguimiento: identificar truncados silenciosos o pérdidas de procedencia, confirmar o descartar A42.2 y alimentar A43.1; no proponer implementación ni modificar código de producción.

## Tasks

- [x] T1: Auditar productores/consumidores de contexto en la base de develop
- [x] T2: Mapear precedencia, sustitución de variables y procedencia
- [x] T3: Inventariar presupuestos y sus puntos de aplicación
- [x] T4: Documentar hallazgos, riesgos, límites y decisión A42.2/A43.1
- [x] T5: Validar estructura PDD y revisar el diff documental

## Log

- L1: Task scaffolded for slug "context-package-audit-a42": [A42.1] Auditar prompt builder, compactación y presupuesto.
- L2: Auditoría documental read-only en base 98f4c98; mapeadas rutas vivas de chat y run_flow, componentes de context_mgmt sin consumidor, procedencia por step y ocho familias de presupuesto.
- L3: A42.2 confirmada como unidad de diseño; A43.1 confirmada y parcialmente alimentada por el mapa de presupuestos. No se ejecutaron tests ni procesos; sin cambios de producción.
