# Task: Rediseño visual completo de Pandorx Studio (Tailwind v4 + primitivos Radix/shadcn sobre Aurora v1)

Slug: studio-visual-redesign
Status: progress
Date: 2026-12-30
Plan: `pdd/progress/studio-visual-redesign.md`

## Context

La auditoría de `studio/frontend/` detectó deuda visual y de mantenibilidad típica de un PoC: header repetitivo de ~130px en todas las vistas, badge `● Demo` siempre fijo, sidebar de 56px solo con iconos sin tooltips accesibles, fuentes `Geist` declaradas pero no cargadas, solo 4 primitivos en `shared/ui/` (causando duplicación de `Badge`, `Select` y `Dialog` en 4–5 archivos CSS con alturas inconsistentes), ancho limitado a `1080px` y sombras con RGB fijo que no se adaptan al modo oscuro.

Se adopta **Tailwind CSS v4 + primitivos headless Radix/shadcn** conectados directamente a los tokens CSS existentes de **Aurora v1** (`SettingsModal` + modo claro/oscuro/sistema + overrides) con estética desktop limpia tipo Linear/Codex, entregado en 4 PRs incrementales.

## Specs

S1. **Fundación Tailwind v4 + Aurora v1**: configurar Tailwind v4 en Vite (`@tailwindcss/vite`), cargar fuentes reales (`@fontsource-variable/geist` y `@fontsource-variable/geist-mono`) y mapear `@theme` a los tokens existentes `--color-*` de Aurora v1 añadiendo tokens de elevación/sombra para modo claro y oscuro sin romper `theme-service` ni `SettingsModal`.
S2. **Carcasa desktop (`StudioShell`)**: sidebar colapsable (`216px` expandida con icono + texto / `56px` colapsada con Tooltip accesible), topbar compacta que muestre el workspace real (ocultando el indicador `Demo` cuando hay proyecto abierto), eliminación del `page-heading` gigante repetitivo y limpieza de `index.html` (`Pandorx Studio`, `theme-color` consistente).
S3. **Biblioteca de primitivos en `src/shared/ui/`**: `Button` (`primary`, `secondary`, `ghost`, `danger`), `Badge` semántico, `Card`/`Surface`, `Tabs` (Radix), `Dialog` (Radix/nativo accesible), `Tooltip` (Radix), `EmptyState`, `Field` y `SelectField` con alturas y radios unificados.
S4. **Vista `Overview`**: densidad de herramienta desktop, métricas con `tabular-nums`, estados `loading`/`empty`/`error` unificados y controles de demo visibles solo cuando no hay workspace real abierto.
S5. **Vista `Tasks` (Kanban)**: tablero a ancho y alto completo sin cajas anidadas redundantes, tarjetas con jerarquía clara, `Badge` compartido y `TaskDetail` sobre el `Dialog` compartido.
S6. **Vista `Chat`**: layout split a ancho completo, lista de conversaciones + lector + composer anclado al pie estilo Codex/Linear, bloques `!` y paleta `/` pulidos.
S7. **Vista `Events`**: consola maestro-detalle a ancho completo, timeline limpio con `Badge` compartido y `QuestionPanel` destacado para checkpoints humanos.
S8. **Vistas `Providers` y `SettingsModal`**: migradas a `Tabs`, `Badge`, `Dialog` y `Select` compartidos, manteniendo 100% la personalización de colores Aurora v1.
S9. **Verificación y cero regresiones**: `bun run build` (`tsc && vite build`), `bun run test` (`vitest run`), navegación por teclado, `:focus-visible`, `prefers-reduced-motion`, contraste AA en claro/oscuro y limpieza de CSS legacy no usado.

## Out of scope

- Cambiar contratos Go/Wails (`studio/*.go`), bindings IPC o puertos de dominio en `studio/frontend/src/*/ports/`.
- Introducir plantillas genéricas de dashboard/BI o librerías CSS pesadas ajenas a Aurora v1.

## Tasks

- [x] PR1 (S1, S2, S3): Fundación Tailwind v4 + fuentes Geist + `StudioShell` desktop colapsable + primitivos compartidos en `src/shared/ui/`.
- [x] PR2 (S4, S5): Rediseño de `Overview` y `Tasks` (Kanban + `TaskDetail`).
- [x] PR3 (S6, S7): Rediseño de `Chat` y `Events` (`EventConsole`, `EventFeed`, `QuestionPanel`).
- [ ] PR4 (S8, S9): Rediseño de `Providers` + `SettingsModal` + limpieza de CSS legacy y auditoría final.

## Log

- L1 (2026-12-30): Spec y plan multi-PR creados tras auditar `studio/frontend/` y acordar dirección visual (Tailwind v4 + primitivos Radix/shadcn sobre tokens Aurora v1).
