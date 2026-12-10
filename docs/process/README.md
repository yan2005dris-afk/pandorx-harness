# Procesos

Documentación de los procesos que se van implementando en pandorx. Cada
proceso vive en su propia carpeta y describe un flujo de trabajo concreto con
la evidencia que lo respalda.

## Relación con PDD

Este árbol **no** define la metodología. La metodología es
[PDD — Plan-Driven Development](../pdd/README.md) (ADR 0016), y dice en qué
orden y con qué reglas se hace el trabajo.

`docs/process/` describe **cómo el harness implementa cada capacidad** que PDD
usa. La dirección es una sola: un documento de proceso nunca redefine una regla
de PDD, y PDD nunca describe un mecanismo de proceso.

## Contenido

| Proceso | Descripción | Estado |
|---|---|---|
| [scan](./scan/scan.md) | Detección de agentes instalados (Claude Code, Codex, Antigravity): rutas de configuración, precedencia y qué se puede escribir | en curso |
| [apply](./apply/apply.md) | Cómo pandorx coloca las configuraciones: qué escribe en cada agente, en qué scope, con qué mecanismo de referencia y con qué reglas de seguridad | decidido, sin implementar |
| [coordination](./coordination/coordination.md) | Delegación entre agentes y tablero de tareas: el orquestador delega por herramienta, el contexto se pasa por referencia y el trabajo es un ticket con estado propio | decidido, sin implementar |

> **Nota de vocabulario.** `apply` acá es **materializar configuración en cada
> agente**. El rol de PDD que escribe código de producción se llama
> [Implementer](../pdd/roles/implementer.md). Son ortogonales a propósito
> (ADR 0016 §4).

## Convenciones

- **Un proceso por carpeta.** `docs/process/<proceso>/`.
- **La evidencia va con la afirmación.** Si una ruta o un comportamiento no
  está verificado contra la documentación oficial o contra la máquina, se
  marca como supuesto.
- **Los documentos por agente cuelgan del documento del proceso**, no al revés:
  el proceso define el mecanismo, el agente define sus rutas.
- **La referencia se cita por tag**, no por working tree. Verificar contra el
  tag instalado antes de portar código.

## Relación con `pdd/tasks/`

`pdd/tasks/` contiene las **feature documents** de PDD: la especificación con
`S#` (specs), tareas y log de una implementación concreta.

`docs/process/` contiene el **conocimiento de proceso**: cómo funciona algo,
qué rutas existen, qué trampas hay. Es documentación de referencia, consultable
sin leer el historial de una implementación.

Un proceso puede anteceder a su feature document (este caso: el scan se
documentó antes de implementar el registry de Codex) o ser la referencia desde
la que se escribe la feature document.

## Relación con `pdd/<work-item>/`

`pdd/<work-item>/` contiene los **artefactos de contexto** de un ítem de
trabajo: lo que el flujo produjo, escrito en Markdown. `plan.md` es lo que
especificó el Orchestrator, `apply.md` lo que escribió el Implementer y
`review.md` lo que encontró el Reviewer. No hay índice derivado del árbol (`pdd/board.md` se retiró, ADR 0027): el estado de un ítem sale de su documento y de `git`.

Un feature document de `pdd/tasks/` describe **por qué** se construyó algo; el
árbol de `pdd/` describe **qué** produjo. Los dos leen del mismo nombre de
trabajo y no se pisan: uno es la especificación de una implementación, el otro
es su rastro.

## Migración desde `odd/` (ADR 0016)

El árbol se llamaba `odd/` y pasó a `pdd/`. El código lee `odd/` mientras un
workspace no tenga `pdd/`, así que nada se pierde; migrar es mover el
directorio:

```bash
git mv odd pdd
```

En este repositorio la migración ya está hecha: `pdd/tasks/` es la misma
historia, con el mismo contenido.
