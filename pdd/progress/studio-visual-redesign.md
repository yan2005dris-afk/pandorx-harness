# Plan: Rediseño visual completo de Pandorx Studio (Tailwind v4 + primitivos Radix/shadcn sobre Aurora v1)

Status: progress
Fecha: 2026-12-30
Task: `pdd/tasks/studio-visual-redesign.md`

## 1. Descripción y alcance

Transformar `studio/frontend/` de un prototipo PoC a una aplicación desktop pulida (estética limpia tipo Linear/Codex) manteniendo intacta la arquitectura de puertos/adaptadores, los tests de Vitest y el sistema de temas personalizables **Aurora v1**.

### Estrategia de entrega (4 PRs independientes contra `develop`, cada uno ≤ 500–600 líneas)

1. **PR 1 — Fundación + Carcasa + Primitivos (S1–S3)**
   - Instalar `tailwindcss`, `@tailwindcss/vite`, `@fontsource-variable/geist`, `@fontsource-variable/geist-mono`, `@radix-ui/react-tooltip`, `@radix-ui/react-tabs`, `@radix-ui/react-dialog` (usando `bun`).
   - Configurar `@theme` en `src/App.css` mapeado a las variables existentes `--color-*` de Aurora v1 + añadir tokens `--shadow-sm`, `--shadow-md`, `--shadow-lg` para modo claro y oscuro.
   - Rediseñar `StudioShell.tsx`: sidebar colapsable (`216px` / `56px` con `Tooltip`), topbar compacta que oculte `● Demo` al abrir un workspace real, eliminar el `page-heading` gigante repetitivo y actualizar `index.html`.
   - Ampliar `src/shared/ui/` con `Button` (`primary`/`secondary`/`ghost`/`danger`), `Badge`, `Card`, `Tabs`, `Dialog`, `Tooltip`, `EmptyState`, `Field` y `SelectField` consistentes.
2. **PR 2 — `Overview` y `Tasks` (S4–S5)**
   - Reconstruir `OverviewPanel` y `StudioSelectionPanel` con métricas tabulares limpias y controles de demo visibles solo sin workspace.
   - Reconstruir `TaskBoard`, `TaskDetail` y `TaskEditor` aprovechando el 100% del viewport, usando `Badge`, `Dialog` y controles compartidos; eliminar `tasks.css` redundante.
3. **PR 3 — `Chat` y `Events` (S6–S7)**
   - Reconstruir `ChatPanel` con layout split a ancho completo, composer anclado y bloques `!` / paleta `/` limpios.
   - Reconstruir `EventConsole`, `EventFeed`, `ConnectionPanel` y `QuestionPanel` con `Badge` y tarjetas sin bordes anidados redundantes.
4. **PR 4 — `Providers`, `SettingsModal` y limpieza final (S8–S9)**
   - Migrar `ProvidersPanel` (`Tabs`, tabla de modelos, tarjetas de roles) y `SettingsModal` a los primitivos compartidos preservando todos los overrides de Aurora v1.
   - Eliminar CSS legacy muerto, revisar accesibilidad (teclado, foco, contraste, `prefers-reduced-motion`) y validar `bun run build` + `bun run test`.

## 2. Dependencias previas

- Stack verificado en `studio/frontend/package.json`: React `18.2.0`, TypeScript `5.2.2`, Vite `8.2.4`, Vitest `5.1.2`, Bun `1.4.5`, `@wailsio/runtime 3.1.0`.
- Sistema de temas verificado en `src/theme/domain/theme.ts` y `src/theme/application/theme-service.ts`: aplica overrides como `--<token>` en `document.documentElement` y `data-theme="dark"`.
- Hooks de repo (`lefthook`): ejecutan `studio-typecheck` y `studio-go-vet` cuando hay archivos staged en `studio/`.

## 3. Contratos y riesgos

- **Invariante Aurora v1**: los 15 tokens de `themeTokens` (`color-surface-canvas`, `color-accent`, etc.) deben seguir controlando los colores en runtime vía CSS custom properties; Tailwind v4 consumirá esas mismas variables (`--color-*`) en `@theme inline`.
- **Invariante de accesibilidad**: preservar `<dialog>` / Radix focus trap, `skip-link`, `aria-current`, `aria-pressed`, `aria-selected`, `prefers-reduced-motion` y tamaños de target adecuados.
- **Invariante de tests**: los tests existentes en `studio/frontend/src/**/*.test.ts` deben seguir pasando en cada PR sin mockear la UI innecesariamente.

## 4. Plan de verificación (en cada PR)

1. `cd studio/frontend && bun run test` (`vitest run`)
2. `cd studio/frontend && bun run build` (`tsc && vite build`)
3. `cd studio && go test ./...` (verificar que los bindings Go de Studio siguen intactos)
4. Revisión visual en `bun run dev` / navegador (modo claro, modo oscuro, sidebar expandida/colapsada, ancho desktop y estrecho).
