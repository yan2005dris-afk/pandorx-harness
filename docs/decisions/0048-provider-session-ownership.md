# ADR 0048: La sesión del proveedor tiene dueño único, cierre explícito y reconciliación

- **Status:** Proposed (para aprobación humana; sin implementación)
- **Date:** 2026-12-19
- **Deciders:** Pandorx project owner
- **Work item:** `sessions-lifecycle-a45` (A45.1, épica #79)
- **Related:** ADR 0011 (chat y agentes concurrentes, propuesta), ADR 0013 (sesión persistente del orquestador), ADR 0031 (ownership de runtime), ADR 0040 (ExecutionRun), ADR 0041 (identidad de conversación), ADR 0044 (capacidades de proveedores), ADR 0045 (contexto reproducible), ADR 0047 (artefactos); A28 (#54), A31 (#65), A36 (#70), A37 (#71), A41 (#75), A44 (#78), U08a (#64), A46 (#80)
- **Extiende:** ADR 0013 (el harness posee el lifecycle del lado del harness) y ADR 0041 D5 (sin segundo store de conversaciones), sin reemplazar ADR 0040/0044/0045.

## Contexto

La auditoría [A45](../architecture/sessions-lifecycle-a45.md) encontró que el handle
del proveedor es un string opaco guardado en `ChatSession.ProviderSessionID`, en
`StepRecord.ProviderSessionID` y en `PlanRevision.ProviderSessionID`, sin proveedor,
modelo ni dueño. Se reanuda desde seis rutas con validaciones distintas; solo el
worker delegado comprueba proveedor y modelo. Ningún código cierra una sesión: el
chat la descarta ante cualquier error y limpiar o borrar la conversación no la
cierra. Un reintento de Job abre una lineage nueva y deja huérfana la sesión
anterior. El proceso del proveedor dura un turno; el IPC y la terminal no comparten
ese handle.

Este ADR fija las decisiones irreversibles de propiedad y lifecycle. No implementa
nada: las unidades están en [`pdd/progress/sessions-lifecycle-a45.md`](../../pdd/progress/sessions-lifecycle-a45.md).

## Decisión

### D1. La sesión es un handle opaco con dueño y proveedor declarados

Una sesión de proveedor se representa por un valor durable con el id opaco que dio
el proveedor, el proveedor y modelo que la abrieron, el dueño (`chat` con id de
conversación, o `lineage` con id de lineage) y la fecha de apertura. El id sigue
siendo opaco: no se interpreta ni se deriva del workspace.

Razón: hoy la misma cadena se envía a cualquier adaptador y un cambio de modelo del
rol la entrega a otro proveedor. El dueño no puede inferirse de dónde está guardada
si el handle se copia.

### D2. Un dueño único; reanudar no cambia de dueño

Una sesión pertenece al objeto durable que la abrió y solo ese dueño puede
reanudarla. Reanudar no transfiere propiedad, no crea otra sesión y no la comparte.
Presentar un handle a otro dueño, a otro proveedor o a otro modelo es un error
tipado; nunca se reanuda "por parecido" ni se adopta en silencio.

La propiedad de una sesión de chat es de la conversación, no del workspace ni del
proceso TUI; la de un flujo es de la lineage, no del intento ni del worktree. Un
`ExecutionRun` referencia la lineage (ADR 0040) y no duplica la propiedad.

### D3. Apertura perezosa y adopción declarada del handle legado

La sesión la abre el proveedor en el primer turno que no recibe handle y el harness
la persiste en su dueño. Un handle legado sin metadatos se lee como dueño
desconocido y se adopta **una sola vez**, cuando un turno lo usa con éxito, quedando
sellado con proveedor, modelo y dueño de ese turno. Si el turno falla, no se adopta.
No se reescriben payloads históricos in place.

### D4. Reanudación verificada, sin fallback silencioso

Antes de reanudar se comprueba que el dueño exista, que siga siendo reanudable y que
proveedor y modelo coincidan. Si no:
- el handle no se envía al adaptador;
- se devuelve un error tipado;
- no se abre una sesión nueva en silencio: el llamador decide y lo declara.

`SessionResumed` es informativo: hay adaptadores que lo derivan de la petición, así
que la propiedad nunca se decide por ese flag.

### D5. Cierre explícito e idempotente

Cerrar una sesión deja un tombstone durable (estado cerrado, fecha y causa) y borra
el handle activo del dueño mutable. Cerrar dos veces es no-op; cerrar un handle
desconocido no es error. Una sesión cerrada nunca se reanuda.

El cierre es del harness. Si el adaptador ofrece una operación del proveedor para
borrar o cerrar su sesión, se usa y el reporte lo dice; si no, se declara que el
cierre es solo del lado del harness y no se promete limpiar el store del proveedor.

### D6. Borrar la conversación cierra su sesión

`DeleteSession` cierra (o marca) el handle antes de borrar la fila y `ClearSession`
lo cierra al limpiar los mensajes. La sesión no sobrevive al borrado de su
conversación. Un handle que quedara en una fila borrada no es reutilizable por otro
dueño.

### D7. Errores tipados

Los errores de sesión se distinguen: **caducada** (el proveedor ya no la conoce),
**cerrada** (tombstone), **ajena** (dueño, proveedor o modelo distinto) y **no
disponible** (fallo transitorio). Un error transitorio no descarta el handle; uno
caducado o cerrado lo retira. No se reintenta en bucle.

### D8. Separación de sesión, proceso, IPC y terminal

La sesión del proveedor es un handle durable sobre un store externo. El proceso que
la invoca es efímero y lo posee `cliexec`/el contexto del llamador. La sesión IPC es
una conexión al broker. La terminal es la TUI y, si algún día existe, un PTY con
attach/detach. A45.1 define solo la primera; attach/detach y PTY son A45.2 y no
cambian la propiedad de la sesión del proveedor.

### D9. Persistencia aditiva y gobernanza

Los campos nuevos son opcionales en los payloads existentes; el string legado se
sigue leyendo. El sello del step no incluye el handle (`receipt.go:171-210`), así que
la adopción y el cierre no rompen identidades selladas. No se crea un segundo store
de conversaciones (ADR 0041 D5); los tombstones viven con su dueño o en un ledger de
cierres acotado, nunca en un store paralelo de conversaciones. Sin MCP nuevo y
ningún código cierra issues: #79 la cierra un humano.

## Consecuencias

- Un cambio de modelo o proveedor deja de reanudar una sesión ajena: falla con un error que se puede explicar.
- El chat deja de perder sesiones válidas por errores transitorios.
- Limpiar o borrar una conversación deja de dejar un handle resumible.
- Las sesiones de intentos fallidos y de Jobs podados quedan visibles como huérfanas y se pueden cerrar en reconciliación.
- El reporte distingue cierre del harness de borrado del proveedor; la retención de datos del proveedor sigue fuera del alcance (unidad de privacidad de A37).
- No hay PTY ni attach/detach en esta cadena.

## Alternativas consideradas

1. **Un registro global de sesiones abiertas como store autoritativo.** Rechazada: duplica el handle que el dueño ya guarda y el problema es propiedad, no falta de tabla; un ledger de cierres basta.
2. **Reutilizar cualquier handle por proveedor/modelo aunque cambie el dueño.** Rechazada: mezcla conversaciones y contradice la propiedad única.
3. **TTL y caducidad local como mecanismo principal.** Rechazada: el proveedor no publica caducidad; un TTL inventado cerraría sesiones vivas o mantendría muertas. Se detecta al reanudar y se reconcilia.
4. **Descartar el handle ante cualquier error (comportamiento actual).** Rechazada: pierde sesiones válidas y no distingue la causa.
5. **PTY/attach ahora.** Diferida a A45.2: no hay consumidor hasta que Studio decida destino y exista supervisor (ADR 0031).
6. **Persistir el handle en el sello del step.** Rechazada: rompe identidades históricas sin aportar autoridad.

## Fuentes

- `docs/architecture/sessions-lifecycle-a45.md` (auditoría con citas).
- `internal/orchestration/{app/run_flow,domain,adapters/providers,adapters/tui}`; `internal/chat/{domain,adapters/sqlite,app/manage_session}`; `internal/project/domain`; `cmd/pandorx/{setup_chat.go,pdd_chat.go,worker_cmd.go,job_prune.go}`.
- ADR 0011, 0013, 0031, 0040, 0041, 0044, 0045, 0047.
