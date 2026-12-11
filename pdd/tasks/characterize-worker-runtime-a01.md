# Task: Caracterizar worker, claim, heartbeat, checkpoints y native overflow

Slug: characterize-worker-runtime-a01
Status: active
Issue: [#27](https://github.com/yan2005dris-afk/pandorx-harness/issues/27)
Date: 2026-12-11

## Context

Caracterizar el runtime existente para la issue #27 antes de refactorizarlo. Entregar un inventario versionado de entrypoints, consumidores, estados y pruebas para worker, claim, heartbeat, checkpoints, native overflow y caminos CLI/MCP; documentar una ejecución reproducible usando recursos temporales y sin proveedor externo; contrastar hallazgos con el Plan Maestro v3.0. No cambiar código ni comportamiento de producción. Preservar contratos, no tocar datos reales y no cerrar automáticamente issues relacionadas.

## Specs

- **S1 — Inventario:** documentar entrypoints, consumidores y rutas CLI/MCP activas o retiradas con referencias a archivo y símbolo.
- **S2 — Ciclo de Job:** caracterizar worker, claim/recuperación, lease/fencing, heartbeat, cancelación y terminales que intervienen en el flujo.
- **S3 — Checkpoint:** mapear worktree y checkpoint Git, incluyendo pérdida de lease, cancelación y timeout.
- **S4 — Native overflow:** documentar decisión, política/autorización, fallback y evidencia de pruebas.
- **S5 — Estados y persistencia:** enlazar transiciones relevantes con repositorio, esquema y eventos existentes.
- **S6 — Ejecución reproducible:** registrar una prueba existente aislada con SQLite/directorios temporales y dobles, sin proveedor real.
- **S7 — Comparación:** contrastar línea base y responsabilidades con `../docs/pandorx-plan-maestro.md`, separando hechos, objetivos y desconocidos.

## Tasks

- [x] T1: Inventariar los entrypoints, composición, productores y consumidores para CLI/MCP.
- [x] T2: Mapear lifecycle, lease, heartbeat y estados relacionados.
- [x] T3: Mapear checkpoints y native overflow con referencias a pruebas.
- [x] T4: Documentar la prueba reproducible sin proveedor y sus límites.
- [x] T5: Comparar con Plan Maestro v3.0, revisar evidencia y preparar PR documental.

## Log

- L1: Task scaffolded for slug "characterize-worker-runtime-a01": Caracterizar worker, claim, heartbeat, checkpoints y native overflow.
- L2: Plan aprobado por la persona; ejecución directa en el orquestador por ser una caracterización documental.
- L3: Inventario creado en `docs/architecture/runtime-characterization-v1.md`; prueba de éxito aislada pasó con provider mock y SQLite temporal. No se modificó código de producción ni se ejecutaron otras pruebas.
