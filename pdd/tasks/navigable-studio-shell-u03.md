# Task: Shell navegable de Studio con mocks (U03)

Issue: [#59 — U03](https://github.com/yan2005dris-afk/pandorx-harness/issues/59)
Plan aprobado: task SQLite `navigable-studio-shell-u03`; informe de ejecución en [`pdd/progress/navigable-studio-shell-u03.md`](../progress/navigable-studio-shell-u03.md).

## Alcance

Shell visual navegable para el PoC Wails + React/TypeScript: navegación lateral, panel, navegación accesible por teclado y mocks con estados de carga, vacío y error. El frontend se organiza por capacidades y mantiene límites hexagonales pragmáticos. No incluye bindings Wails/IPC, servicios reales ni duplicación del tablero U04 o la vista de eventos U05.

## Specs

- **S1 — Base y vocabulario:** caracterizar archivos, dependencias y tareas del frontend; usar términos de producto del plan Studio.
- **S2 — Screaming Architecture:** `app/` compone navegación y dependencias; capacidades viven en `src/`; controles agnósticos en `shared/ui/`; sin capas vacías.
- **S3 — Frontera hexagonal:** el panel consume un port propio; `mock/` implementa el adapter y `app/` lo selecciona; React no accede al mock concreto, filesystem, base de datos ni APIs Wails.
- **S4 — Shell:** sidebar y panel semánticos, seleccionables por teclado y con foco visible; placeholders sin duplicar U04/U05.
- **S5 — Estados:** etiqueta persistente de datos ficticios; estados deterministas de carga, vacío y error; ninguna apariencia de Jobs reales.
- **S6 — Verificación:** build pnpm, teclado/foco/estados/ancho manuales, evidencia registrada; no añadir dependencias de producción.