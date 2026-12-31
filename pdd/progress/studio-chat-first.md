# Plan: Studio chat-first con hilo enfocado e historial bajo demanda

Status: progress
Revision: 1

## 1. Descripción y alcance
Studio chat-first con hilo enfocado e historial bajo demanda

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR focalizado en la rama de trabajo, sin cambios de backend ni dependencias nuevas.

## 2. Dependencias previas
- studio-visual-redesign: Aurora v1, shell de Studio y vista Chat existentes; su S6 describe una lista siempre visible y no cubre el nuevo layout focused-thread.

## 3. Specs numeradas
- **S1**: Entrada directa a Chat — Studio inicia en Chat; Overview, Tasks, Events, Providers y Capabilities siguen accesibles por navegación secundaria sin alterar sus funciones.
- **S2**: Hilo enfocado — El transcript y el composer son el centro de la pantalla; la lista de conversaciones se abre y cierra bajo demanda desde un control accesible, y conserva selección/reanudación.
- **S3**: Contexto y capacidades reales — Agente y contexto de tarea quedan disponibles desde controles compactos; no se muestran roles indisponibles como operativos, y workspace ausente/error/loading mantienen recuperación clara.
- **S4**: Comportamiento existente — Streaming, persistencia/reanudación, comandos slash, comandos locales confirmados, cancelación y estados/error siguen funcionando sin cambios de backend.
- **S5**: Responsive y verificable — La vista funciona con teclado y en 320px, desktop ancho y tema claro/oscuro; los controles no se recortan y el composer permanece localizable.

## 4. Contrato de entrada
La selección de composición focused-thread, el PRODUCT.md de Studio, la implementación existente de React/TypeScript y los contratos actuales de Chat/Wails.

## 5. Contrato de salida
App.tsx abre Chat por defecto; ChatPanel y sus estilos implementan hilo centrado e historial accesible bajo demanda, preservando capacidades; documentación PDD registra evidencia y revisión. Sin cambios en backend, bindings ni dependencias.

## 6. Seguridad y resiliencia
Solo presentación frontend; conservar autorización/confirmación de comandos locales, semántica y estados del flujo de chat existentes. No alterar contratos Wails ni persistencia.
- Destructive Testing Plan:
  No hay operaciones destructivas; validación en datos mock/sandbox del frontend y revisión de teclado, errores, loading, vacío, narrow viewport y temas.

## 7. Archivos afectados
- `studio/frontend/src/app/App.tsx`
- `studio/frontend/src/app/StudioShell.tsx`
- `studio/frontend/src/app/StudioShell.css`
- `studio/frontend/src/chat/ui/ChatPanel.tsx`
- `studio/frontend/src/chat/ui/chat.css`
- `studio/frontend/src/shared/i18n/messages.ts`
- `studio/frontend/src/chat/ui/ChatPanel.test.tsx (si el test harness existente permite probar la UI sin añadir dependencias)`
- `studio/PRODUCT.md`
- `studio/.impeccable/surfaces/frontend-src-chat-ui-chatpanel-tsx.md`

## 8. Evidencia

- `cd studio/frontend && bun run build` → exit 0; `tsc` y `vite build` completados.
- `cd studio/frontend && bun run test` → 11 archivos y 65 pruebas pasan.
- Impeccable `first-viewport` → capturas de escritorio (1440×900) y móvil (390×844) válidas; detector de pliegue sin acción desplazada y espacios vacíos de 300 px y 441 px respectivamente.
- Impeccable `shot 'http://127.0.0.1:9245/' --viewport 320x800 --out '../.impeccable/review'` → genera `studio/.impeccable/review/320x800.png`; inspección visual confirma que las seis secciones de navegación y el contenido caben sin desplazamiento horizontal.
- Impeccable `detect --json --changed` → `[]` antes de los últimos ajustes responsive y de bienvenida; no se repitió para respetar el límite de una pasada del detector, así que no cubre esos cambios finales.
- La captura Vite no cuenta con Wails runtime: el hilo real y el panel abierto no se ejercitaron en navegador. La revisión de código sí comprobó que el foco entra al panel en apertura y vuelve al disparador al cerrar; teclado real queda sin probar.
- `file pandorx` → binario `Mach-O 64-bit x86_64`, incompatible con Linux; el CLI desde Go no arranca por entradas `go.sum` ausentes. No se instalaron dependencias ni se modificaron los módulos.
- La referencia de semilla de la ronda original no está en el checkout y el usuario confirma que no la conserva. La cadena raw proporcionada y su prefijo no validan como referencia; no se registró la clave ni se inventó un valor.

## 9. Revisión

- La auto-revisión autorizada (no independiente) detectó el foco de teclado fuera del panel al abrir Historial; se corrigió con `historyClose` y el retorno al disparador, y se volvieron a pasar build y pruebas.
- Pendiente: se autorizó revisión independiente, pero no hay subagente de código disponible (solo `junie-cli-docs`) y el CLI Pandorx es incompatible con el host. El usuario no conserva el `SEED REFERENCE` y no autorizó una nueva selección; tampoco está el HTML de la composición seleccionada en el checkout. No declarar el PDD cerrado ni integrar hasta resolver estos puntos.
