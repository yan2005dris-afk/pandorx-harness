# Plan: Studio Chat: borrador persistente, paleta accesible y remitente localizado

Status: plan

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
- Ninguno
