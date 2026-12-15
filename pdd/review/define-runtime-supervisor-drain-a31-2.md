# Plan: Define runtime supervisor and drain contract (A31.2)

Status: review

## 1. Descripción y alcance

Definir un contrato arquitectónico comprobable para coordinar el apagado ordenado y el drain de recursos que un proceso runtime posee. El contrato debe ser opcional y compatible con la composición CLI actual; no implica introducir un daemon ni un supervisor siempre activo.

La base observada es `develop` en el merge de A31.1, commit `e062b0729887c0cb82c830ba4c6117aa6bdecc05`. La auditoría está en `docs/architecture/runtime-startup-ownership-a31.md`. Identifica que `worker --once` usa `Pool.Drain`, `worker` continuo sirve hasta cancelar contexto, `main` no conecta señales del SO a ese contexto, un worker autoiniciado queda separado del proceso solicitante, el broker cierra listener/conexiones al cancelar su contexto y el cierre de DB está ligado al retorno del comando. Los límites de cancelación de subprocess difieren entre Unix y Windows.

El entregable es `docs/architecture/runtime-supervisor-drain-contract-a31.md`: contrato, estados y secuencia de drain, propietarios y límites de recursos, deadlines, resultado observable, política de trabajos activos y tabla de escenarios que pueda convertirse después en pruebas. Debe identificar explícitamente garantías existentes frente a garantías propuestas y decisiones que sigan abiertas.

Fuera de alcance: código de producción, cambios de CLI/API/protocolo o esquema SQLite; registrar handlers de señales; cambiar políticas de cancelación/reintentos/leases; administrar procesos detached que no son hijos poseídos; prototipo, benchmark o pruebas de ejecución. No decidir la tecnología de implementación salvo donde sea necesaria para expresar una garantía portable.

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR de documentación a `develop`, con PDD incluido y menos de 600 líneas de diff.

## 2. Dependencias previas

- A31.1 integrada en PR #148: inventario de startup, ownership y límites de cierre.
- A15 (#41) cerrada: política de cancelación existente que el contrato debe respetar.
- No requiere completar A31.3 ni cambios de runtime. A31.3 deberá depender de este contrato antes de implementar un drain mínimo.

## 3. Specs numeradas

- **S1 — Propósito y alcance del supervisor:** definirlo como coordinador opcional, ligado al ciclo de vida del proceso/comando que lo compone. Distinguirlo del worker detached y del servicio/daemon persistente.
- **S2 — Admisión y punto de linealización:** especificar cuándo una solicitud de apagado impide nuevas admisiones/claims en los loops que posee ese proceso y cómo se resuelve una carrera con un claim concurrente. Aclarar que otros procesos worker siguen su propia política; no aceptar que el proceso anuncie drain iniciado pero siga reclamando.
- **S3 — Fases, deadline y resultado:** definir fases observables (`running`, `draining`, `stopping`, `stopped` y/o resultado terminal equivalente), deadline monotónico relativo, política al vencerlo y resultado determinista (`drained`, `deadline_exceeded`, `failed`). El documento distinguirá éxito completo de cancelación forzada/incompleta.
- **S4 — Trabajo y recursos activos:** definir el tratamiento contractual del Job activo, heartbeat/lease, provider subprocess, worktree/temporales, pool, broker/listener/conexiones y DB. Ordenar la liberación de recursos para que la persistencia y limpieza no queden bajo un recurso ya cerrado.
- **S5 — Cancelación y portabilidad:** especificar señales/solicitudes como entrada de cancelación del proceso cuando corresponda, preservando la semántica portable. Delimitar qué procesos descendientes son propiedad y cuáles están fuera del alcance; no prometer que Unix process groups y Windows direct-child terminan de forma idéntica.
- **S6 — Escenarios verificables y compatibilidad:** incluir casos normales, cola concurrente, trabajo que finaliza durante el grace period, deadline con provider activo, error de cierre y cancelación repetida. Registrar garantías actuales, propuestas y preguntas pendientes sin afirmar que el comportamiento nuevo ya existe.

## 4. Contrato de entrada

Entrada documental: auditoría A31.1 en la base indicada, política de cancelación A15 (#41) y código/cobertura citados por A31.1. Las diferencias de comportamiento observadas por plataforma y la propiedad explícita/implícita de cada recurso son restricciones del diseño.

## 5. Contrato de salida

Un documento Markdown en `docs/architecture/runtime-supervisor-drain-contract-a31.md` con: propósito y vocabulario; límites de ownership; contrato de solicitud, admisión y deadline; estados y resultados; secuencia de cierre; matriz de comportamiento para Job/provider/broker/DB y recursos de ejecución; garantías portables y límites por SO; escenarios observables para pruebas futuras; decisiones pendientes y una sección de no objetivos.

El documento debe responder de forma explícita: si el drain evita nuevos claims; qué pasa con un claim en carrera; cuánto se espera y cómo se define el deadline; cómo se informa trabajo incompleto; qué proceso puede cancelar cada propietario; cuándo se cierra DB y endpoint; qué pasa con workers detached; y qué condiciones son necesarias para devolver éxito.

## 6. Seguridad y resiliencia

- No ejecutar comandos destructivos ni tocar DB reales; no se requiere prueba destructiva porque el alcance es documental.
- No afirmar que un Job activo puede marcarse cancelado o liberar su lease hasta contrastarlo con A15 y las transiciones vigentes. Diferenciar cancelación solicitada, proceso terminado y estado durable confirmado.
- No cerrar la DB mientras workers, handlers del broker o callbacks aún puedan usarla.
- Un deadline agotado debe ser visible al llamador y no reportarse como drain exitoso. La documentación debe separar recursos propios de procesos detached/externos.
- El plan no añade ni cambia garantías de seguridad de IPC, fencing, lease o recuperación.

## 7. Archivos afectados

- `docs/architecture/runtime-supervisor-drain-contract-a31.md` — contrato arquitectónico (nuevo).
- `pdd/tasks/define-runtime-supervisor-drain-a31-2.md` — especificación del work item.
- `pdd/progress/define-runtime-supervisor-drain-a31-2.md` — este plan vivo durante implementación/revisión.

## 8. Evidencia

Se verificaron `docs/architecture/runtime-startup-ownership-a31.md` y `pdd/progress/cancellation-contract-a15.md` en la misma base de develop. El contrato distingue el drain del proceso de la cancelación explícita de un Job en A15; mantiene como propuesta, no como estado actual, cualquier garantía nueva. La revisión detectó que el barrier solo puede bloquear loops bajo ownership local; el documento aclara que otros procesos worker pueden seguir reclamando Jobs.

| Specs | Verificación | Evidencia | Resultado |
|---|---|---|---|
| S1–S6 | Memoria de proyecto | `pandorx memory search "A31.2 supervisor drain runtime shutdown"` no encontró decisión pertinente. | passed |
| S1–S6 | Fuente A31.1 y A15 | Lectura de la auditoría de ownership y de la sección candidata de A15. Confirmado que `cancelling`/`cancelled` son propuestas de A15, no estados implementados. | passed |
| S1–S6 | Plan estricto | `pandorx pdd validate plan pdd/progress/define-runtime-supervisor-drain-a31-2.md --strict` | passed; 7 secciones canónicas ordenadas. |
| S1–S6 | Consistencia PDD | `pandorx pdd doctor` | passed; `No stale items found.` |
| S1–S6 | Whitespace y diff | `git diff --cached --check`; diff frente a `origin/develop` | passed; sin diagnósticos; solo tres documentos, bajo 600 líneas. |
| S1–S6 | Tests/ejecución | No se ejecutaron; el alcance aprobado es documentación arquitectónica. | not_run |

El diff staged frente a `origin/develop` se volvió a medir después de la revisión final; está bajo el límite de 600 y solo incluye el contrato de arquitectura y sus dos documentos PDD. `git diff --cached --check` no reportó problemas.

## 9. Memoria y decisiones

- `pandorx memory search "A31.2 supervisor drain runtime shutdown"`: ejecutado antes de redactar; no encontró una decisión previa pertinente.
- A31.1 aporta la evidencia de ownership y diferencias de proceso. La decisión final del contrato queda propuesta en el documento de arquitectura; no se registrará como decisión aceptada del proyecto hasta aprobación humana.
- A15 presenta `cancelling`/`cancelled` como diseño candidato que requiere aprobación; este trabajo no lo convierte en comportamiento aceptado ni lo extiende al shutdown del proceso.

### Revisión manual

**Dictamen: sin hallazgos bloqueantes dentro del alcance documental.** Se revisó que el contrato distinga drain local de una parada global de workers, separa shutdown de proceso de cancelación explícita de Job, no presenta los estados candidatos de A15 como implementados y limita las garantías de hijos por plataforma. El mecanismo terminal cuando un recurso propio no responde a la cancelación queda como pregunta para una unidad de implementación, porque la auditoría no acredita una solución portable. No se ejecutaron tests ni se inició revisión automática.
