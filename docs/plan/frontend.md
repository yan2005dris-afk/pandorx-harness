# Plan de UI de Studio

Estado: **Fase 1 aprobada e implementada** (PRs #322–#326). **Fase 2 aprobada
por el humano**; su alcance y orden están fijados en la sección de Fase 2.

Fuentes del concepto:

- `pandorx-plan-maestro-v3.1.pdf`: concepto de producto y capturas de referencia.
- Gr8r: referencia visual elegida por el usuario (tokens extraídos de su CSS).
- ADR 0050: el harness es el núcleo; TUI, CLI y Studio son clientes de los mismos
  contratos y ninguna UI posee lógica de negocio.
- Contratos A46/A48/A49/A50 ya implementados (`pkg/ipc`, `docs/architecture/studio-contracts-a46.md`).

## Objetivo

Convertir Studio en un espacio de trabajo calmado y estructurado para gestionar
proyectos, tareas, runs y revisiones, con la misma información que la TUI y el CLI,
y sin duplicar reglas del harness. La mejora es incremental ("de poco en poco"):
cada PR deja la aplicación funcionando y verificable.

## Principios

1. **La UI es un cliente.** Toda decisión (roles, autorización, aprobación,
   identidad) vive en el harness; Studio solo invoca métodos del broker.
2. **TUI y desktop siguen siendo viables.** Nada de la capa de dominio depende
   de React, Wails ni del sistema operativo.
3. **Honestidad de datos.** Cada vista indica si muestra datos reales (binding
   Wails) o de demostración ("DATOS DE DEMOSTRACIÓN").
4. **Accesibilidad primero (WCAG 2.2 AA).** Foco visible y gestionado, roles
   `status`/`alert`, contraste ≥ 4.5, targets ≥ 44px, `prefers-reduced-motion`.
5. **Sin dependencias nuevas de UI** salvo aprobación explícita: React + CSS plano.

## Dirección visual

Referencia: Gr8r (calma, jerarquía clara, densidad media, acento sobrio).

| Token | Valor de referencia |
|---|---|
| Fondo de lienzo | `#fbfaf8` |
| Fondo de barra lateral | `#f4f3f0` |
| Texto primario | `#1d1c1a` |
| Acento | `#4b5bd6` |
| Estado en curso | ámbar |
| Estado en revisión | violeta |
| Estado completado | verde |
| Tipografía | Geist / Geist Mono (fallback a la sans del sistema) |
| Tamaño base | 13.5px |
| Radios | 4–10px |
| Movimiento | easing `.23, 1, .32, 1`, con alternativa `reduced-motion` |
| Barra lateral | 252px |
| Barra superior | 46px |

Los valores se mapean a los tokens semánticos existentes (`--color-surface-canvas`,
`--color-accent`, …) para que el esquema de tema Aurora v1
(`studio/frontend/src/theme/aurora-theme.schema.json`) siga siendo válido: se
cambian los valores por defecto, no el contrato.

## Estructura de la UI

Se conserva el layout por capacidad ya existente:

```
src/
  app/        composición y shell
  overview/   resumen del proyecto
  tasks/      tablero, detalle y editor
  events/     consola de eventos, feed, conexión, preguntas
  review/     decisión de revisión (lógica pura + tests)
  studio/     binding Wails y panel de selección
  shared/ui/  primitivas compartidas
  theme/      contrato de tema
```

Reglas de dependencia dentro del frontend: `domain → ports → application → adapters/ui`.
La UI solo habla con `application`/`ports`; nunca con Wails directamente.

`shared/ui/components.tsx` crece con primitivas mínimas cuando cada PR las necesite
(Badge, Toolbar, Drawer, EmptyState), sin librería de componentes externa.

## Pantallas objetivo

1. **Shell.** Barra lateral de 252px con marca y navegación por secciones; barra
   superior de 46px con contexto (conexión al broker, Job activo, workspace);
   área de contenido enfocada.
2. **Resumen.** Tarjetas de estado del proyecto (tareas por fase, runs activos,
   últimos eventos) como punto de entrada.
3. **Tareas.** Tablero kanban por fase con tarjetas densas; el detalle pasa de
   vista completa a **drawer lateral** en pantallas anchas (vista completa en
   narrow); editor de creación/edición.
4. **Eventos.** Consola de Jobs: lista de Jobs, feed de eventos durables,
   checkpoint de cursor, panel de conexión y panel de pregunta humana.
5. **Revisión.** Panel de decisión (aprobar / rechazar / pedir cambios) con
   feedback y badges del resultado, conectado a `jobs/review`.
6. **Proveedores, Capacidades y Ajustes.** Placeholders honestos ("espacio
   reservado") hasta que exista contrato real; el esquema de tema ya existe pero
   no hay loader ni persistencia.

## Estados por vista

`loading`, `empty`, `error`, `ready` en todas las vistas de datos, con anuncios
`role="status"` y `role="alert"` separados, y `aria-busy` durante la carga.

## Secuencia de PRs

Cada PR es independiente, pequeño (≤600 líneas contadas por `pandorx pdd pr-size`)
y debe dejar `npm run build && npm test` en verde.

| PR | Alcance | Entregable |
|---|---|---|
| 1 | Tokens Gr8r + shell | `App.css` con tokens, `StudioShell` 252/46px, navegación y barra superior. Sin cambios funcionales. |
| 2 | Tablero de tareas + drawer de detalle | Tarjetas densas, columnas por fase, detalle en drawer, editor pulido. |
| 3 | Consola de eventos | Lista de Jobs, feed, conexión, preguntas y checkpoint con la nueva jerarquía visual. |
| 4 | Revisión + Resumen | Panel de revisión redesñado y resumen con tarjetas útiles. |
| 5 | Placeholders y pulido | Proveedores/Capacidades/Ajustes honestos, revisión final de accesibilidad y movimiento. |

Relación con las issues abiertas de Studio: #62 (cliente IPC y reconexión) ya
tiene su cliente entregado y se beneficia del rediseño, pero no se cierra con
esta secuencia. #64 (terminales y artefactos) cubre una funcionalidad que queda
fuera de este plan de UI y no se da por cubierta.

## Criterios de aceptación

- `cd studio/frontend && npm run build && npm test` en verde en cada PR.
- `cd studio && go vet -mod=mod ./... && go test -mod=mod ./...` en verde cuando el PR
  toque Go o contratos.
- Sin regresión funcional: los escenarios de demostración y los adapters Wails
  siguen operando igual.
- Cada vista mantiene foco gestionado, anuncios accesibles y `reduced-motion`.
- Verificación visual del PR (captura o ejecución de la ventana) adjunta a la PR.

## No objetivos

- No se mueve lógica de negocio al frontend.
- No se añade framework ni librería de componentes.
- No se rediseña la TUI ni el CLI.

## Fase 2: chrome de escritorio y tablero interactivo

Decisiones del humano: menú nativo de escritorio, tarjetas movibles con puntero y
teclado, Ajustes con tema y colores personalizados, en ese orden. Tres PRs, cada
uno verificado con build/tests y CI verde antes de fusionar.

### PR 6: menú nativo de escritorio

- Menú de la aplicación Wails v3 en `studio/` (Go): **File** (Cerrar ventana, Salir),
  **Edit** (deshacer/rehacer, cortar/copiar/pegar, seleccionar todo con roles
  nativos), **View** (recargar, zoom +/-, zoom normal, herramientas de desarrollo),
  **Help** (Acerca de Studio).
- Atajos estándar: `Ctrl/Cmd+Q` salir, `Ctrl/Cmd+R` recargar, `Ctrl/Cmd+±/0` zoom,
  `Ctrl/Cmd+Z/Y/X/C/V/A` edición.
- Solo escritorio: la vista de navegador no muestra menú. No cambia el frontend.
- Verificación: `cd studio && go vet -mod=mod ./... && go test -mod=mod ./...` y
  prueba manual de la ventana.

### PR 7: tarjetas de tarea movibles entre estados

- Arrastrar con puntero (ratón/táctil) entre columnas Pendiente / En curso /
  Completada, con zona de drop resaltada y sin reordenar dentro de la columna.
- Alternativa de teclado: botones «Mover a …» en la tarjeta (o en el detalle) y
  anuncio `role="status"` del nuevo estado.
- El movimiento actualiza la tarea en el repositorio de demostración en memoria
  (`board.update`); sin backend real todavía.
- Foco gestionado tras mover: la tarjeta conserva/reencuentra el foco.
- Tests unitarios del helper de transición y del anuncio; los escenarios de
  demostración siguen funcionando.

### PR 8: Ajustes de tema

- Implementa el loader del esquema Aurora v1 en el frontend: validación propia
  (sin dependencias) de `schemaVersion`, `mode` y `overrides` allowlisted, con
  fallback a Aurora ante entrada inválida o desconocida.
- Aplica `mode` (`system`/`light`/`dark`) y los overrides como custom properties;
  `system` sigue `prefers-color-scheme`.
- Modo oscuro: se definen tokens oscuros por defecto (paleta cálida, contraste AA)
  para todos los tokens semánticos; los overrides se aplican encima.
- Pantalla Ajustes: selector de modo, inputs de color para cada token permitido,
  vista previa y «Restablecer». Persistencia en `localStorage` (sin IPC nuevo).
- Tests: validación (campos desconocidos, token no permitido, hex inválido,
  fallback) y aplicación/restauración.
- Si el PR excede 600 líneas contadas, se divide en motor de tema y pantalla.

## Fase 3: ajustes como modal y navegación con iconos

- La barra lateral muestra solo la marca (el logo) y cada sección lleva un icono SVG inline de 16px (`shared/ui/icons.tsx`), sin dependencias nuevas.
- Ajustes deja de ser una sección del shell: se abre como modal nativo `<dialog>` desde el pie de la barra lateral (`aria-haspopup="dialog"`), con sidebar interna de categorías (Apariencia, Colores), panel de contenido con scroll propio y pie con restablecer/cerrar.
- El modal conserva todo el contrato del tema (modo, 15 tokens, overrides y reset) y se apoya en `showModal()` para el foco atrapado, Escape y la devolución del foco al disparador; pasa a una columna por debajo de 640px.

## Fase 4: conexión de Studio con el proyecto real

La Fase 4 conecta Studio al proyecto abierto sin abrir nunca su base de datos: el
frontend habla IPC con el broker local.

- PRs previos: #333 (rutas compartidas del workspace), #334 (selector de
  carpeta), #335 (broker en proceso) y #336 (cliente IPC de lectura
  `ipc.StudioClient` en `pkg/ipc`).
- Este tablero: `WorkspaceService` guarda el cliente IPC del workspace abierto y
  expone `Tasks`/`Task`; el tablero usa el repositorio Wails cuando «Abrir
  carpeta…» tiene éxito y mantiene el mock con escenarios en modo demo.
- Decisión: el tablero real muestra las **4 columnas canónicas del harness**
  (`plan`, `progress`, `review`, `done`, tomadas del `TaskStatus` de
  `internal/pdd`) y es de **solo lectura**: no crea, edita ni mueve tareas; esas
  acciones siguen solo en la demostración.

## Decisiones abiertas

- Modo oscuro: los valores concretos de la paleta oscura se proponen en el PR 8.
- Persistencia de ajustes: `localStorage` en Fase 2; un contrato IPC de
  preferencias queda para cuando el harness lo defina.
