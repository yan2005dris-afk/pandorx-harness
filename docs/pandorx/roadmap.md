# Roadmap de Pandorx

## Prioridad vigente

La prioridad actual es **consolidar y completar la TUI inicial que ya existe**.
Su menú permite configurar agentes, detectar instalaciones, ajustar modelos y
credenciales, y entrar al chat con el Orquestador para ejecutar un flujo. El
chat y su monitor de ejecución forman parte de la TUI actual.

El detalle de qué falta para considerar completa esta experiencia debe
mantenerse en un work item aprobado de `pdd/tasks/`; esta página no inventa
criterios de cierre ni estados de implementación. La entrada actual está
documentada en [`project-summary.md`](./project-summary.md), y el work item
[`global-config-and-setup-tui.md`](../../pdd/tasks/global-config-and-setup-tui.md)
registra terminadas las pantallas iniciales de setup. La conversación del chat
continúa evolucionando por sus propios work items.

## Después de la prioridad actual

No hay un siguiente hito de producto aprobado en este documento. La cobertura
de proveedores, el endurecimiento, el empaquetado y otras mejoras se priorizan
cuando se definan con evidencia y se acuerden en su work item.

Una interfaz de escritorio puede evaluarse **después de consolidar la TUI**,
pero no está aprobada ni secuenciada. Las ideas de expansión más amplias se
registran en [`futuro-no-comprometido.md`](./futuro-no-comprometido.md), fuera
del roadmap vigente.

## Decisiones históricas

Los ADRs de interfaces anteriores describen decisiones tomadas en su momento.
No son por sí solos tareas activas ni una autorización para retomar Wails. La
lista está en [`README.md`](./README.md); revisar el estado de cada ADR antes de
usarlo como dirección vigente.
