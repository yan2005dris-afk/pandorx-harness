# Task: Studio chat-first con hilo enfocado e historial bajo demanda

Slug: studio-chat-first
Status: active
Date: 2026-12-31

## Context

Studio chat-first con hilo enfocado e historial bajo demanda

## Specs

S1. Entrada directa a Chat: Studio inicia en Chat; Overview, Tasks, Events, Providers y Capabilities siguen accesibles por navegación secundaria sin alterar sus funciones.
S2. Hilo enfocado: El transcript y el composer son el centro de la pantalla; la lista de conversaciones se abre y cierra bajo demanda desde un control accesible, y conserva selección/reanudación.
S3. Contexto y capacidades reales: Agente y contexto de tarea quedan disponibles desde controles compactos; no se muestran roles indisponibles como operativos, y workspace ausente/error/loading mantienen recuperación clara.
S4. Comportamiento existente: Streaming, persistencia/reanudación, comandos slash, comandos locales confirmados, cancelación y estados/error siguen funcionando sin cambios de backend.
S5. Responsive y verificable: La vista funciona con teclado y en 320px, desktop ancho y tema claro/oscuro; los controles no se recortan y el composer permanece localizable.

## Tasks

- [x] T1: Ajustar composición y navegación: Iniciar la app en Chat y mantener Overview y las demás herramientas como secciones secundarias.
- [x] T2: Reorganizar la pantalla de Chat: Aplicar la composición focused-thread, con historial colapsable bajo demanda y controles accesibles para conversación, tarea y agente.
- [ ] T3: Verificar comportamiento y responsive: Ejecutar pruebas/build, comprobar controles por teclado y capturar estados relevantes en escritorio y viewport estrecho.
- [x] T4: Registrar dirección y evidencia: Actualizar el brief de superficie y documentar comandos/resultados para cerrar la revisión PDD.

## Log

- L1: Task scaffolded for slug "studio-chat-first": Studio chat-first con hilo enfocado e historial bajo demanda.
- L2: T1/T2 implementadas; T4 documentada. T3 queda abierta: el preview Vite no ofrece bindings Wails para probar un hilo real ni el comportamiento de teclado del panel de historial. La autorización de revisión independiente se concedió, pero no hay un subagente de revisión de código disponible.
