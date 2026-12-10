# Plan: Proteger expiración administrativa de jobs

Status: progress

## 1. Descripción y alcance

Cerrar la brecha concreta de transición administrativa identificada en #2: `Expire` se documenta como expiración de un job en cola, pero su predicado permite modificar también `running`, `needs_input` y `awaiting_review_approval`. Restringirla atómicamente a `queued` y verificar que no puede interferir con un claim concurrente. Mantener `ExpireClaimed`, que utiliza lease y es la ruta del TTL del worker.

Tamaño estimado: M (~150–350 líneas).
Estrategia de entrega: Single PR a develop actualizado, máximo 600 líneas contra la base real. Si la auditoría detecta más de 600 líneas o dependencias nuevas, parar y proponer Stacked PRs antes de ampliar el alcance.

Fuera de alcance: centralización general de la máquina de estados (#7), cancelación completa de jobs (#10), cambios de proveedores, garantía universal para procesos Windows o efectos remotos ya aceptados. #2 solo se cerrará tras contrastar también esos límites con sus criterios y una decisión humana.

## 2. Dependencias previas

- Base `origin/develop` en `241c336` o posterior; verificar la referencia remota al iniciar la implementación.
- El P0 previo y la serie #22–#25 están integrados. La ruta de TTL utiliza `ExpireClaimed`; `Service.Expire` es un método público de aplicación sin consumidores de producción encontrados mediante búsqueda de referencias en este repositorio. Confirmar navegación y consumidores externos conocidos antes de cambiar el contrato.
- La rama de planificación es `plan/job-expire-governance`, en worktree aislado; preservar el checkout original y cambios no relacionados.
- Delegación seleccionada por el usuario: antes del encargo verificar `pandorx delegation status` y perfiles efectivos; usar CLI con linaje. No activar revisión automática sin autorización específica.

## 3. Specs numeradas

- **S1 — Estado permitido:** `Expire` solo actualiza una fila si `state = 'queued'`; conserva motivo y fecha terminal; rechaza `running`, `needs_input`, `awaiting_review_approval`, `done`, `failed`, `expired`, `skipped` y estados desconocidos, sin modificar ningún campo. Preservar `ErrNotFound` para cero filas, salvo que la auditoría demuestre un contrato distinto y se apruebe el cambio.
- **S2 — Fencing existente:** `ExpireClaimed` solo opera con lease vigente y coincide propietario, generación y estado. Retener sus errores y semántica; probar que un worker antiguo no puede expirar un job reclamado por otro.
- **S3 — Carrera:** ejecutar expiración administrativa y claim con dos conexiones independientes y barreras. En cada ejecución exactamente una transición gana: `expired` sin invocación del proveedor, o `running` con expiración rechazada. Cubrir también un job que se reencola y actualizar el fixture para evitar suposiciones sobre orden.
- **S4 — Auditoría:** inspeccionar llamadas de `Expire`, `ExpireClaimed`, `ResumeWithAnswer`, `ResolveSuspendedJob` y decisiones hijas; registrar qué contratos quedan cubiertos y qué falta para #2. No introducir cambios de comportamiento en otras transiciones sin aprobación.
- **S5 — Gates:** probar matriz de estados, inexistente, terminal, carrera, recuperación, S2 y pruebas existentes de TTL; `go test -race` en paquetes afectados, tests dirigidos de `cmd/pandorx`, builds exigidos por CI y `pandorx pdd pr-size`.

## 4. Contrato de entrada

`Expire(ctx, id, reason, finishedAt)` conserva su firma. Puede solicitarse sobre cualquier ID, pero solo un job `queued` es elegible. `finishedAt` vacío mantiene la normalización existente. `ExpireClaimed(ctx, Lease, reason, finishedAt)` conserva su firma y propiedad de lease. La concurrencia y el estado previo se comprueban en el `UPDATE`, no mediante una lectura previa sin predicado.

## 5. Contrato de salida

- `queued` → `expired`: se guarda motivo y fecha una sola vez; retorno `nil`.
- Job ausente o en otro estado: `ErrNotFound`, sin cambios ni evento de transición.
- `ExpireClaimed` con lease perdido: `ErrLeaseLost`, sin cambios.
- Claim/expiración concurrentes: una sola transición efectiva; no hay ejecución de un job ya expirado ni expiración de uno ya reclamado.
- Las referencias a #2 deben indicar que ningún fencing local revierte publicaciones remotas ya aceptadas ni garantiza procesos que escapan del grupo gestionado. No cerrar el issue automáticamente.

## 6. Seguridad y resiliencia

Pruebas destructivas solo con SQLite en `t.TempDir` y repositorios/ejecutables falsos controlados. Dos conexiones independientes, barreras y plazos acotados; repetir bajo `-race`, verificar estado y datos finales en cada resultado. No intervenir bases, jobs, worktrees ni proveedores reales. Mantener transacciones cortas y consultas parametrizadas. No se requiere migración ni modificación de datos existentes.

## 7. Archivos afectados

- `internal/project/adapters/sqlite/delegate_job_repository_sqlite.go`: predicado de `Expire` y comentarios.
- `internal/project/adapters/sqlite/delegate_job_*test.go`: pruebas de estados, carreras y regresión de fencing.
- `internal/project/app/delegate_jobs/`: solo si la auditoría muestra que los contratos o comentarios requieren ajuste compatible.
- Mocks o consumidores existentes únicamente si las pruebas lo requieren. No modificar `docs/tesis/**`.

## 8. Evidencia

Pendiente de aprobación e implementación. Registrar pruebas rojas y verdes, comandos exactos, salidas, checks CI, tamaño real y límites.

## 9. Revisión y memoria

Pendiente. Revisión humana o automática solo con autorización explícita. Registrar hallazgos, linaje, criterios restantes de #2 y decisiones duraderas con una referencia verificable. Si falta acceso de escritura a memoria, documentar la entrada pendiente y su procedencia. No archivar ni cerrar #2 hasta verificar su alcance completo.
