# Plan: Definir el contrato entre eventos, actividad y logs (A22)

Status: progress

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

Pendiente. Registrar la revisión de `develop`, comandos exactos, salidas de pruebas y gates, decisión final sobre retención/cursor y límites de replay.

## 9. Memoria y revisión

- Recuperados como antecedentes de ejecución: `3570b9297f69c9b3` (A18), `fed13cdd4e61788f` (A19) y `40b3c88c9d111820` (A20). Son registros de trabajo, no decisiones duraderas ni evidencia del código vigente.
- Issue y dependencias comprobadas en GitHub el 2026-12-13: #44, #46 y #47 cerradas; #48 abierta.
- Plan aprobado por el usuario el 2026-12-13; modo elegido: directo en el Orquestador.
- Revisión automática no autorizada; al terminar, el resultado se presentará para revisión manual.
