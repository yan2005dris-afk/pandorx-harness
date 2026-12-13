# Plan: Definir el contrato entre eventos, actividad y logs (A22)

Status: review

## 1. Descripción y alcance

Definir un contrato observable y documentado para separar el feed durable de eventos de ciclo de vida, la actividad que presenta el seguimiento en vivo y los logs/spans/output. Precisar qué información se conserva, qué se agrupa y qué puede recuperarse mediante cursor. Añadir una prueba que proteja esa distinción.

Tamaño estimado: S (100–250 líneas).
Estrategia de entrega: Single Pull Request a develop.
Límite: máximo 600 líneas frente a la base inmediata.

No crear otro journal, agregar retención/pruning, cambiar schema ni implementar replay de logs. La auditoría A18 observó que eventos de estado y eventos de PR comparten feed durable, los spans están separados y `job events` pagina por cursor; A20 estableció cursor global, exclusivo y retención indefinida. Cada hecho se revalidará contra el `develop` actual.

## 2. Dependencias previas

- A18 (#44): cerrada; auditoría del feed de grupo/Job integrada.
- A20 (#46): cerrada; consulta individual por cursor integrada.
- A21 (#47): cerrada; seguimiento de checkpoints integrado.
- Issue A22 #48 abierta y desbloqueada.

## 3. Specs numeradas

- **S1 — Clasificar los tres conceptos:** verificar en código los productores, persistencia, consumidores y campos de (a) eventos durables, (b) actividad/snapshot de `status --watch` y `job wait`, y (c) logs, output y spans. Distinguir señales de despertar de datos durables.
- **S2 — Definir el cursor y recuperación:** documentar alcance real del cursor, su secuencia, filtros por Job/grupo, orden ascendente, consulta exclusiva `after`, paginación, retención y qué puede reconstruirse después de desconectar. No atribuir al cursor datos que no están en el feed.
- **S3 — Definir agrupación:** documentar qué eventos de Job/grupo devuelve cada consumidor, cómo se relacionan con los snapshots actuales de Jobs y qué no se agrupa ni reproduce. Aclarar si una vista de grupo contiene logs o solo eventos/snapshots.
- **S4 — Proteger la semántica:** añadir una prueba de contrato en la superficie `job events` que compruebe que la respuesta representa eventos durables y no incluye o promete replay de actividad/logs/output. Reutilizar pruebas y tipos existentes; no fijar campos accidentales sin una necesidad contractual.
- **S5 — Documentar y verificar:** crear un documento conciso de arquitectura, ejecutar solo las pruebas focalizadas acordadas durante la implementación, `git diff --check` y `pandorx pdd pr-size --base <base-real> --head HEAD`; registrar resultados y límites.

## 4. Contrato de entrada

- Issue [#48 — A22](https://github.com/yan2005dris-afk/pandorx-harness/issues/48).
- En `develop` existen `DelegateJobEvent`, el feed compartido, `ListJobEvents`, `pandorx job events`, seguimiento de estado/actividad y `followJobCheckpoints`; se deben revalidar versiones y callers antes de editar.
- Antecedentes de A18: `pdd/review/audit-group-events-a18.md`. Antecedentes de A20: `pdd/tasks/query-job-events-by-cursor-a20.md` y su evidencia de progreso.

## 5. Contrato de salida

- Un contrato de arquitectura que separa lo durable de lo observado en vivo y de logs/spans/output, describiendo recuperación por cursor sin ambigüedad.
- Una prueba de regresión que evite afirmar que el cursor de estado permite replay de logs.
- Sin cambio de comportamiento de producción, persistencia o schema. Si la prueba revela una incompatibilidad real que requiera esos cambios, detenerse y traer evidencia para aprobar una ampliación.

## 6. Seguridad y resiliencia

- Solo inspección del código y pruebas; toda reproducción usa DB y datos sintéticos bajo `t.TempDir`.
- No abrir ni modificar bases locales de Pandorx, Jobs reales ni archivos de log de usuario.
- No exponer contenido de prompts/output en el documento o fixtures.
- No añadir logs al feed durable ni extender el alcance a una implementación de transporte.

### Destructive Testing Plan

No se planean pruebas destructivas. Cualquier prueba de lectura o paginación usará una base SQLite sintética y efímera en `t.TempDir`, cerrada y descartada al terminar; no se abrirán bases reales ni se cambiarán datos persistentes.

## 7. Archivos afectados

- `docs/architecture/job-event-activity-log-contract.md` (nuevo contrato).
- `cmd/pandorx/job_events_test.go` (prueba focalizada; ampliar solo si la evidencia lo justifica).
- `pdd/tasks/define-event-activity-log-contract-a22.md`.
- `pdd/progress/define-event-activity-log-contract-a22.md` (este plan se moverá aquí con `pandorx pdd move`).

No modificar código de producción, schema ni otras pruebas sin detenerse y pedir aprobación de alcance.

## 8. Evidencia verificable

### Hallazgos revalidados en `develop` (`2b883291`)

- `delegation_group_events` contiene eventos `job_state` y `pr_published`. `appendJobEventTx` registra metadatos de ciclo de vida en la misma transacción que el CAS; el payload no incluye task, output, error ni líneas de log.
- `ListJobEvents` filtra por `job_id`, usa `cursor > afterCursor`, orden ascendente y límite; `ListGroupEvents` filtra por `group_id` y también usa cursor global ascendente exclusivo. Los huecos son normales al filtrar un cursor global. No hay pruning implementado; la retención actual es indefinida.
- `status --watch` emite snapshots con observación, estado, fase, actividad derivada del Job y del tail de log, heartbeat y review. Fsnotify/database son señales de despertar y el polling detecta cambios sin escritura; los snapshots no tienen cursor durable.
- `status --follow-checkpoints` consume eventos durables por cursor, pero la pregunta se lee del estado actual del Job. `job wait --group` combina eventos de grupo con Jobs actuales; su watcher del directorio SQLite solo despierta al consumidor.
- Logs por Job son archivos con append best-effort y lectura acotada a 256 KiB / 20 líneas por defecto. Job output/error son campos del Job actual. Los spans viven en `agent_spans`, se consultan por trace y secuencia y no forman parte del cursor de Job.
- El contrato resultante está en `docs/architecture/job-event-activity-log-contract.md`. La prueba de `job events --json` exige un evento durable de estado y rechaza campos de actividad/contenido.

### Verificación

- `go test ./cmd/pandorx -run '^TestJobEventsCommandPaginatesJSONWithoutJobContent$' -count=1`: pasó (`ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.017s`). El primer intento fue bloqueado por escritura de caché en sandbox; se reintentó con permiso y pasó.
- `git diff --check`: pasó.
- `pandorx pdd pr-size --base develop --head HEAD`: pasó, `206/600` líneas (`+206 -0`, merge base `2b88329135f368d82ac2cec3b2212ba99cded4c9`). Incluye el snapshot PDD inicial versionado en la rama.

No se modificó código de producción, schema ni persistencia. La prueba no promete replay de actividad, logs, Job output o spans.

## 9. Memoria y revisión

- Recuperados como antecedentes de ejecución: `3570b9297f69c9b3` (A18), `fed13cdd4e61788f` (A19) y `40b3c88c9d111820` (A20). Son registros de trabajo, no decisiones duraderas ni evidencia del código vigente.
- Issue y dependencias comprobadas en GitHub el 2026-12-13: #44, #46 y #47 cerradas; #48 abierta.
- Plan aprobado por el usuario el 2026-12-13; modo elegido: directo en el Orquestador.
- Revisión automática no autorizada; al terminar, el resultado se presentará para revisión manual.
- Revisión manual del Orquestador (2026-12-13): sin hallazgos bloqueantes. El contrato coincide con los productores y consumidores inspeccionados; la prueba protege la salida durable de `job events` frente a campos de actividad y contenido. No se ejecutó la suite completa.
