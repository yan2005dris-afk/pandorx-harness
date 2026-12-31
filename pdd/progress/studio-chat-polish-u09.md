# Plan: Studio Chat: borrador persistente, paleta accesible y remitente localizado

Status: progress
Revision: 1

## 1. Descripción y alcance
Corrige hallazgos de la crítica impeccable del Chat (lineage d06d2daaa9959189). S1 (F2, P1): el borrador del composer se conserva por conversación al salir de la vista Chat y volver (estado elevado o sessionStorage por clave workspace+conversación; se limpia al enviar). S2 (F1, P1): la paleta de comandos de ChatPanel expone semántica listbox/option con aria-activedescendant desde el textarea y aria-selected en la opción activa, sin cambiar la navegación por teclado existente. S3 (F5, P2): el remitente del mensaje se muestra localizado ('Tú'/'Orquestador' en es, 'You'/'Orchestrator' en en) con nuevas claves i18n en vez de imprimir message.role. Fuera de alcance: lineage/receipt por turno (F4) y mensajes de error (F6). TDD con vitest en studio/frontend; verificar con bunx tsc --noEmit y bun run test.

Tamaño estimado: S (~10-50 líneas).
Estrategia de entrega: Commits en la rama studio-chat-first; sin PR a develop sin solicitud.

## 2. Dependencias previas
- Ninguna

## 3. Specs numeradas
- **S1**: Studio Chat: borrador persistente, paleta accesible y remitente localizado — Corrige hallazgos de la crítica impeccable del Chat (lineage d06d2daaa9959189). S1 (F2, P1): el borrador del composer se conserva por conversación al salir de la vista Chat y volver (estado elevado o sessionStorage por clave workspace+conversación; se limpia al enviar). S2 (F1, P1): la paleta de comandos de ChatPanel expone semántica listbox/option con aria-activedescendant desde el textarea y aria-selected en la opción activa, sin cambiar la navegación por teclado existente. S3 (F5, P2): el remitente del mensaje se muestra localizado ('Tú'/'Orquestador' en es, 'You'/'Orchestrator' en en) con nuevas claves i18n en vez de imprimir message.role. Fuera de alcance: lineage/receipt por turno (F4) y mensajes de error (F6). TDD con vitest en studio/frontend; verificar con bunx tsc --noEmit y bun run test.

## 4. Contrato de entrada
A definir por el orquestador.

## 5. Contrato de salida
A definir por el orquestador.

## 6. Seguridad y resiliencia
- Sin riesgos adicionales identificados. Validación existente cubre regresiones.

## 7. Archivos afectados
- `studio/frontend/src/app/App.tsx`
- `studio/frontend/src/chat/ui/ChatPanel.tsx`
- `studio/frontend/src/chat/ui/ChatPanel.test.ts`
- `studio/frontend/src/chat/ui/chat-accessibility.ts`
- `studio/frontend/src/chat/ui/chat-drafts.ts`
- `studio/frontend/src/chat/ui/chat-messages.ts`
- `studio/frontend/src/shared/i18n/messages.ts`

## 8. Evidencia

| Specs | Required | Check | State | Resultado observado | Enlace |
|---|---|---|---|---|---|
| S1–S3 | Sí (dependencia para validar) | `cd studio/frontend && bun install` | failed | Exit 127: `bun: orden no encontrada`. Resuelto con la instalación por ruta explícita de abajo. | Sin enlace (salida local) |
| S1–S3 | Sí (dependencia para validar) | `~/.bun/bin/bun install` | passed | Exit 0; Bun 1.5.0; instalados 101 paquetes. `bun.lock` no cambió. | Sin enlace (salida local) |
| S1–S3 | Sí (fase TDD previa a implementación) | `~/.bun/bin/bun run test -- src/chat/ui/ChatPanel.test.ts` (antes de implementar helpers) | failed | Exit 1, esperado en rojo: el helper `chat-accessibility` aún no existía. | Sin enlace (salida local) |
| S1–S3 | Sí | `~/.bun/bin/bun run test -- src/chat/ui/ChatPanel.test.ts` (después de implementar) | passed | Exit 0; 1 archivo y 6 pruebas pasaron. | Sin enlace (salida local) |
| S1–S3 | Sí | `~/.bun/bin/bun run test` | passed | Exit 0; 12 archivos y 71 pruebas pasaron. Node emitió un aviso experimental de `localStorage` no disponible. | Sin enlace (salida local) |
| S1–S3 | Sí | `~/.bun/bin/bunx tsc --noEmit` | passed | Exit 0; sin errores ni salida. | Sin enlace (salida local) |
| S1–S3 | No (higiene del diff) | `git diff --check` | passed | Exit 0; sin errores de whitespace. | Sin enlace (salida local) |
| S2 | Sí (ajuste post-revisión `role="none"`) | `cd studio/frontend && ~/.bun/bin/bunx tsc --noEmit` | passed | Exit 0; sin errores. | Sin enlace (salida local) |
| S1–S3 | Sí (integración en `studio-chat-first`) | `cd studio/frontend && ~/.bun/bin/bun run test` | passed | Exit 0; 12 archivos, 71 pruebas pasaron. Aviso experimental de `localStorage`. | Sin enlace (salida local) |
| S1–S3 | No (sanity build) | `cd studio/frontend && ~/.bun/bin/bun run build` | passed | Exit 0; `dist/assets/index-DO1E0P1h.js` (411.92 kB), built in 263ms. | Sin enlace (salida local) |

### Notas de integración
- Integrado desde el checkpoint `d4e1534` (`feat/studio-chat-polish-u09`, job `job-1798726012674010781`, lineage `bf5a043368ae4d29`) y ajustado `<li key={command.id} role="none">` dentro de `<ul role="listbox">` en `ChatPanel.tsx`.
- **Seguimiento pendiente (bug de Pandorx):** `pandorx review approve bf5a043368ae4d29` falló por `flow template drift` (`delegate:implementer@2`: pinned `sha256:bf76722f…` vs loaded `sha256:2b551690…`) sin cambios en `~/.pandorx/config.json`, `.pandorx/delegation.json` ni `~/.local/bin/pandorx`. Investigar en tarea PDD separada qué campo del `FlowHash` difiere entre el `worker` (con `--ticket`/worktree) y `delegation.DecideReview`.
