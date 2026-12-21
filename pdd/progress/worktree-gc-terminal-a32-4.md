# Plan: [A32.4] GC de worktrees preservados de Jobs terminales

Status: progress
Revision: 1
Fecha: 2026-12-20
Issue: [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66) (épica A32)
Auditoría: [`docs/architecture/recovery-a32.md`](../../docs/architecture/recovery-a32.md) (riesgo R5, unidad propuesta A32.4 en §7)
Base: `origin/develop`

## 1. Descripción y alcance

La auditoría A32.1 dejó abierto R5: los worktrees que el worker preserva de un Job
terminal se acumulan en disco para siempre. El único barrido actual
(`CollectOrphanWorktrees`) solo borra un worktree cuyo repositorio de origen ya no
existe; uno preservado de un Job terminado, con repositorio vivo, no tiene
caducidad. A32.4 añade un GC explícito para ese caso.

Alcance:

1. Una evidencia durable que asocie cada worktree gestionado con su Job, sin
   adivinar por el nombre del directorio.
2. Una regla de elegibilidad estricta: solo worktrees de Jobs terminales, con
   antigüedad demostrable y sin lease viva.
3. Persistir patch y rama antes de borrar; si la persistencia falla, no se borra.
4. Extender `pandorx worktree gc` con `--terminal`, `--older-than`, `--apply` y
   `--workspace`, manteniendo intacto el barrido de huérfanos.
5. Pruebas unitarias y de integración con git real, SQLite temporal y ningún
   recurso del usuario.

Fuera de alcance (qué NO entra):

- Worktrees de Jobs no terminales (`queued`, `running`, `cancelling`,
  `needs_input`, `awaiting_review_approval`): nunca se tocan, ni siquiera en
  dry-run como candidatos.
- Worktrees de ticket (`<base>/<project>/<slug>`): son artefactos durables y
  reutilizables por `--resume`; no se borran en esta unidad.
- Borrar ramas: la rama es el registro del trabajo y se conserva. Un
  `--delete-branch` queda como decisión futura.
- GC automático al arrancar el worker: el comando es manual y con antigüedad.
- Cambios de esquema, del artifact store o del contrato de `jobs`.
- Reescribir la auditoría ni cerrar #66.

Tamaño estimado: L (~650-800 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit (2 PRs ≤600 líneas contra su base inmediata).

## 2. Dependencias previas

| Capacidad | Dónde existe hoy |
|---|---|
| Creación, reapertura y cierre de worktrees | `internal/worktree/worktree.go` (`CreateWithOptions`, `ReopenInput`, `Cleanup`, `Preserve`, `persist`) |
| Estrategias de retención | `internal/worktree/worktree_strategy.go`; `worktree_retention.go` (`--worktree-retention preserve\|cleanup`) |
| GC de huérfanos | `internal/worktree/worktree_gc.go` (`CollectOrphanWorktrees`); `internal/cli/worktree_cmd.go` |
| Estado durable de Jobs | `delegation_jobs` (`internal/sqlite/schema_workspace.go`); `jobs.DelegateJobState.Terminal()` (`internal/jobs/delegate_job.go`); `JobRepository.Get/List` |
| Apertura de la base del workspace | `workerDBPath`, `sqlite.Open`/`OpenReadOnly` (`internal/cli/worker_cmd.go`, `internal/cli/job_prune.go`) |
| Auditoría del hueco | `docs/architecture/recovery-a32.md` R5 y §7 |

Dependencias de issue: A32.1 (#66, auditoría) entregada. La política de retención
de A31 ya existe como flag del worker (`--worktree-retention`): A32.4 no la
cambia, la complementa cuando el worktree ya quedó preservado. No se requiere
proveedor, credencial ni servicio externo.

## 3. Specs numeradas

- **S1 - Evidencia durable worktree→Job.** Al crear o reanudar un worktree se escribe un marcador en su gitdir con `job_id`, `branch`, `base_sha`, `repo_root` y `created_at`. El nombre del directorio no es evidencia: `sanitizeWorktreeName` lo trunca a 80 caracteres y puede perder el id del Job.
- **S2 - Compatibilidad con worktrees existentes.** Sin marcador, la única evidencia aceptada es `<repo>/.pandorx/worktrees/<job saneado>.branch` (la que ya escribe `persist`), mapeando una rama registrada a un único Job. Si dos evidencias se contradicen o hay ambigüedad, el worktree se conserva.
- **S3 - Elegibilidad estricta.** Solo es candidato si: está registrado en el repo del workspace, es hijo directo del base dir, no es el worktree principal, el Job existe, es terminal (`done`/`failed`/`cancelled`/`expired`/`skipped`), tiene `finished_at` no nulo y la antigüedad supera `--older-than`. Un lease vigente lo descalifica aunque el estado diga terminal.
- **S4 - Nunca borrar sin evidencia.** Job desconocido, sin mapeo, sin timestamp, no terminal, rama que no coincide con el marcador o directorio fuera del base dir ⇒ se conserva y se reporta el motivo. Nunca se sigue un symlink.
- **S5 - Persistencia antes de borrar.** Antes de eliminar se escribe el patch binario completo (incluidos untracked y cambios sucios) y el nombre de rama en `.pandorx/worktrees/`. Si la persistencia falla, no se borra. Un patch previo nunca se sobrescribe: si difiere, se escribe con sufijo.
- **S6 - Dry-run por defecto.** Con `--terminal` no se borra nada sin `--apply`; `--dry-run` es explícito y compatible. El barrido de huérfanos sin `--terminal` conserva su comportamiento actual.
- **S7 - Idempotencia.** Repetir el comando tras un borrado no falla ni duplica trabajo; dos GC concurrentes toleran que `git worktree remove` pierda la carrera tratando el directorio ausente como ya resuelto.
- **S8 - Salida legible.** Cada worktree inspeccionado se reporta con acción (`would remove`, `removed`, `kept`, `failed`), Job, estado, antigüedad y motivo; al final hay contadores. Un fallo por ítem no impide procesar el resto, pero el comando termina con error.
- **S9 - Solo el árbol gestionado.** Se considera únicamente lo registrado por `git worktree list` del workspace y contenido en el base dir de worktrees; se excluyen el worktree principal, los de ticket y cualquier ruta externa. La base de datos se abre en solo lectura.
- **S10 - Sin cambios de esquema.** Se reutilizan `JobRepository.Get/List`; el filtro por estado y antigüedad se hace en memoria. No hay migración ni tabla nueva.
- **S11 - Pruebas con recursos temporales.** Git real y SQLite efímeros en `t.TempDir()`, con `PANDORX_WORKTREE_DIR`, `PANDORX_HOME` y `PANDORX_DB` apuntando a ese árbol; nunca `~/.pandorx`, la base del usuario ni worktrees reales.
- **S12 - Referencias.** El plan y el PR citan #66, R5 y la sección A32.4 de la auditoría; la documentación del comando explica qué no hace.

## 4. Contrato de entrada

Issue #66 (A32) y la auditoría `recovery-a32.md` (R5). El workspace es un repositorio git con su base SQLite de workspace (`delegation_jobs`), el base dir de worktrees (`PANDORX_WORKTREE_DIR` o `~/.pandorx/worktrees`) y, si existen, worktrees preservados con o sin marcador. No se necesita proveedor, credencial, red ni datos del usuario.

## 5. Contrato de salida

`pandorx worktree gc --terminal [--older-than 168h] [--apply] [--workspace DIR]`:

- Sin `--terminal`: mismo barrido de huérfanos de hoy (`--dry-run` opcional).
- Con `--terminal` y sin `--apply`: informe de candidatos y conservados, sin mutaciones.
- Con `--terminal --apply`: elimina solo los candidatos elegibles, dejando patch, rama y registro; conserva el resto.

Sin cambios de esquema, sin borrar ramas, sin tocar worktrees de Jobs vivos o de ticket, y sin cerrar #66.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** repositorio git real y base SQLite efímeros en `t.TempDir()`, con `PANDORX_WORKTREE_DIR`, `PANDORX_HOME` y `PANDORX_DB` dentro de ese árbol; nunca se tocan `~/.pandorx`, la base del usuario ni worktrees reales. Se prueba: Job no terminal jamás borrado, ausencia de evidencia conserva, fallo de persistencia con directorio read-only no borra, dos GC concurrentes no corrompen, symlink y worktree principal rechazados, y re-ejecución idempotente.
- Un estado terminal nunca vuelve a no terminal, así que una carrera con el worker solo puede conservar de más, nunca borrar de menos.
- Toda ruta se normaliza y se comprueba contenida en el base dir antes de cualquier `RemoveAll`/`worktree remove`; los enlaces simbólicos no se siguen.
- El marcador vive en `.git/worktrees/<name>/` (fuera del árbol de trabajo), se escribe de forma atómica y es best-effort: si falla, el Job sigue y el GC conserva por falta de evidencia.

## 7. Archivos afectados

- `internal/worktree/worktree.go` (marcador de evidencia al crear/reanudar; helper de listado registrado)
- `internal/worktree/worktree_gc.go` (colector terminal sobre el GC existente; sin archivo nuevo en la raíz del contexto)
- `internal/cli/worktree_cmd.go` (flags `--terminal`, `--older-than`, `--apply`, `--workspace`; salida y contadores)
- `internal/worktree/worktree_terminal_gc_test.go` (nuevo; unitarias con git real en `t.TempDir()`)
- `internal/cli/worktree_terminal_gc_test.go` (nuevo; integración CLI + SQLite temporal)
- `pdd/plan/worktree-gc-terminal-a32-4.md` (este plan)
- `docs/architecture/recovery-a32.md` (solo si la implementación ajusta la referencia de R5; no se reescribe la auditoría)

## 8. Diseño propuesto: superficie

```
pandorx worktree gc [--dry-run]                     # comportamiento actual: huérfanos
pandorx worktree gc --terminal [--older-than 168h] [--apply] [--workspace DIR]
```

- `--terminal` activa el barrido nuevo; en la misma pasada se ejecuta también el de huérfanos.
- `--older-than` es una duración (`time.ParseDuration`) con default `168h` (7 días); negativa es error. `0` solo tiene sentido en pruebas y se imprime el valor efectivo.
- `--apply` es la confirmación explícita. Con `--terminal` sin `--apply` el comando es dry-run; `--dry-run` explícito se acepta y `--dry-run --apply` juntos es error.
- `--workspace` resuelve el repositorio y la base como el resto del CLI (`PANDORX_WORKSPACE`, luego cwd); `PANDORX_DB` sigue teniendo prioridad para la base.
- `--json` queda fuera de v1: la salida de texto es estable y contrastable en pruebas.

## 9. Diseño propuesto: evidencia worktree→Job

**Marcador (nuevo).** Tras un `git worktree add` correcto se lee el gitdir del worktree (el `.git` file ya lo parsea `worktreeGitdir`) y se escribe `<gitdir>/pandorx-job.json`:

```json
{"schema":"pandorx.worktree/v1","job_id":"job-...","branch":"...","base_sha":"...","repo_root":"...","created_at":"RFC3339"}
```

- Se valida que el gitdir esté dentro de `<repo>/.git/worktrees/`; si no, no se escribe.
- Escritura atómica (temporal + `rename`) y best-effort: un fallo se registra en stderr y no falla el Job.
- `git worktree remove/prune` se lleva el marcador con el registro; no queda basura.
- Se escribe en creación normal y en `resumeTicketWorktree`; los worktrees de ticket quedan fuera del GC por ruta de todos modos.

**Fallback legacy.** Se leen los `.branch` de `<repo>/.pandorx/worktrees/` (formato `rama\n`, nombre de archivo saneado con `sanitizeWorktreeName`) y se construye `rama → conjunto de Jobs`. Solo se acepta un mapeo único y sin contradicción con un marcador presente. No se parsea el nombre del directorio.

**Razones de conservación** (se reportan tal cual): `not_registered`, `outside_base_dir`, `main_worktree`, `ticket_worktree`, `symlink`, `no_job_evidence`, `ambiguous_evidence`, `job_unknown`, `job_not_terminal`, `no_finished_at`, `too_recent`, `lease_alive`, `no_base_sha`, `persist_failed`, `remove_failed`.

## 10. Diseño propuesto: elegibilidad y persistencia

**Elegibilidad (todas se cumplen):**

1. Registrado por `git worktree list --porcelain` del workspace y distinto del worktree principal.
2. Hijo directo del base dir resuelto (los de ticket están un nivel más abajo y quedan fuera).
3. Mapeado a exactamente un Job con evidencia S1/S2.
4. `jobs.DelegateJobState(job.State).Terminal()` verdadero.
5. `finished_at` no nulo y `now - finished_at >= older-than`.
6. Sin lease vigente (`lease_expires_at` vacío o pasado).

**Persistencia (antes de cualquier borrado):**

1. `git add -A` dentro del worktree (mismo criterio que `stagePaths`; `.pandorx` ya está ignorado).
2. Base del patch: `base_sha` del marcador si resuelve y es ancestro de `HEAD`; si no, `git merge-base HEAD <HEAD del worktree principal>`. Sin base resoluble ⇒ se conserva.
3. `git diff --binary <base>` captura tracked, staged y untracked ya agregados. No se hace commit: la rama de un Job terminal puede estar publicada y el GC no debe añadirle commits.
4. Patch a temporal en `.pandorx/worktrees/`, `fsync`, `rename` a `<job saneado>.patch`; si ya existe y difiere, `<job saneado>.<unixnano>.patch` (nunca se pierde evidencia previa). `<job saneado>.branch` se escribe con la rama.
5. Una línea en `.pandorx/worktrees/gc.log` con `removed_at`, Job, estado, rama, patch y worktree; y otra en el log del Job (`jobs.AppendJobLog`).
6. `git worktree remove --force <dir>` + `git worktree prune`. La rama se conserva.

Si (1)-(5) falla, no se ejecuta (6). Si (6) falla porque el directorio ya no existe, se trata como éxito idempotente y se conserva el patch. Cualquier otro fallo se reporta y el comando termina con error tras procesar el resto.

**Salida (ejemplo):**

```
worktree gc: 4 worktree(s) registered under /home/u/.pandorx/worktrees
  keep         /.../a  reason=job_not_terminal job=job-1 state=running
  keep         /.../b  reason=no_job_evidence
  would remove /.../c  job=job-2 state=failed age=192h patch=.pandorx/worktrees/job-2.patch branch=feat/c
worktree gc: would remove 1, kept 2, failed 0 (dry run; use --apply)
```

## 11. Pruebas

Unitarias (`internal/worktree/worktree_terminal_gc_test.go`):

- Tabla de elegibilidad: terminal antiguo ⇒ candidato; terminal reciente, no terminal (todos los estados), Job desconocido, `finished_at` cero y lease viva ⇒ conservados.
- Marcador escrito al crear y reanudar; rama del marcador que no coincide ⇒ conservado.
- Fallback `.branch` único; dos Jobs declarando la misma rama ⇒ conservado.
- Worktree sucio (tracked + untracked): `--apply` escribe patch con todo y `.branch`, elimina el directorio, conserva la rama.
- Fallo de persistencia (directorio read-only o `git diff` forzado a fallar) ⇒ no se borra.
- Sin evidencia, symlink, worktree principal y ruta de ticket ⇒ conservados.
- Re-ejecución tras borrado: no-op sin error.
- Dos GC concurrentes sobre el mismo worktree: uno borra, el otro no falla.
- El test existente de huérfanos sigue pasando sin cambios.

Integración (`internal/cli/worktree_terminal_gc_test.go`):

- Workspace git + DB temporal sembrada con Jobs en cada estado; worktrees reales.
- `--terminal` sin `--apply` no muta el sistema de archivos; `--apply` solo borra el elegible.
- La base se abre en solo lectura en dry-run (sin crear `-wal`/`-shm` escribibles).
- Salida con contadores y motivos; exit no cero si un ítem falla.
- Todos los tests fijan `PANDORX_WORKTREE_DIR`, `PANDORX_HOME` y `PANDORX_DB` a `t.TempDir()`.

## 12. Criterios de aceptación

| Criterio | Verificación |
|---|---|
| Solo borra worktrees de Jobs terminales y antiguos | Tabla de elegibilidad + integración por estado |
| Nunca toca Jobs vivos | Test por cada estado no terminal, aun con antigüedad 0 |
| Nunca borra sin evidencia de estado | Tests de Job desconocido, sin mapeo y evidencia ambigua |
| Persiste patch y rama antes de borrar | Test de worktree sucio con tracked/untracked y verificación del patch |
| Un fallo de persistencia impide el borrado | Test con directorio read-only |
| Dry-run por defecto con `--terminal` | Test de integración sin `--apply` |
| Idempotente y seguro en concurrencia | Re-ejecución y dos GC |
| No toca worktrees de ticket ni el principal | Tests de ruta |
| El GC de huérfanos no cambia | `go test ./internal/worktree/ ./internal/cli/ -run WorktreeGC` |
| Tamaño por PR ≤600 | `pandorx pdd pr-size --base origin/develop --head HEAD` |

## 13. Unidades de entrega

### WU1 - Evidencia y colector (~350-450 líneas)
Marcador en creación/reanudación, helper de listado, `CollectTerminalWorktrees` con dry-run y persistencia, y sus unitarias. Sin flags nuevas. Base: `develop`.

### WU2 - Superficie CLI e integración (~300-400 líneas)
Flags `--terminal`, `--older-than`, `--apply`, `--workspace`; composición con `jobs`/SQLite; salida y contadores; integración; documentación del comando. Base: WU1.

Cada PR se mide contra su base inmediata. Si WU1 supera 600 líneas, se separa el marcador (WU1a) del colector (WU1b).

## 14. Riesgos

- **R1 - Mapeo erróneo ⇒ borrado de trabajo.** Se exige evidencia única, estado terminal y persistencia previa; en el peor caso el patch queda como recuperación. La ambigüedad siempre conserva.
- **R2 - Los patches también se acumulan.** `.pandorx/worktrees/*.patch` no tiene prune (el propio `artifact prune` lo declara). A32.4 libera el checkout completo; un prune de patches con la misma antigüedad queda como seguimiento.
- **R3 - `job prune` borra la evidencia del estado.** Un worktree de un Job ya podado queda sin mapeo y se conserva para siempre. Se documenta ejecutar `worktree gc --terminal` antes de `job prune`; opcionalmente `job prune` puede advertir.
- **R4 - Worktrees legacy sin marcador ni `.branch`.** Se conservan por diseño; se limpian solo si un humano aporta el mapeo. Un flag `--job <id>` explícito queda como decisión futura.
- **R5 - Diferencias de plataforma.** `worktree remove` puede fallar por bloqueos en Windows; el fallo se reporta y se reintenta en otra pasada.
- **R6 - Crecimiento del PR.** Stacked por WU.

## 15. Decisiones abiertas para aprobación humana

- **D1 (recomendada):** `--terminal` es dry-run por defecto y `--apply` es la confirmación. Alternativa: borrar por defecto y exigir `--dry-run`.
- **D2 (recomendada):** `--older-than` default `168h` impreso en la salida. Alternativa: exigirlo explícitamente.
- **D3 (recomendada):** conservar la rama tras persistir el patch. Alternativa: `--delete-branch` cuando el patch es completo.
- **D4 (recomendada):** persistir en la ruta declarada `.pandorx/worktrees/` (la de `persist`). Alternativa: artifact store con un owner nuevo y su ciclo de referencias.
- **D5 (recomendada):** fallback legacy solo por `.branch`, sin parsear logs ni nombres de directorio. Alternativa: `--from-logs` con matching exacto de `worktree=<dir>`.
- **D6 (recomendada):** no hacer GC automático en el arranque del worker; solo comando manual. Alternativa: barrido con antigüedad larga al arrancar.
- **D7:** no cerrar #66 ni issues relacionados automáticamente.

## 16. Verificación

| Check | Requerido | Comando | Estado |
|---|---|---|---|
| Validación del plan | Sí | `pandorx pdd validate plan pdd/plan/worktree-gc-terminal-a32-4.md --strict` | pending |
| Unitarias | Sí | `go test ./internal/worktree/` | pending |
| Integración CLI | Sí | `go test ./internal/cli/ -run Worktree` | pending |
| Regresión de huérfanos | Sí | `go test ./internal/worktree/ ./internal/cli/ -run WorktreeGC` | pending |
| Tamaño por PR | Sí | `pandorx pdd pr-size --base origin/develop --head HEAD` | pending |

## 17. Referencias

- Épica [#66](https://github.com/yan2005dris-afk/pandorx-harness/issues/66) (A32).
- Auditoría A32.1: `docs/architecture/recovery-a32.md`, riesgo R5 (§5) y unidad A32.4 (§7).
- Código: `internal/worktree/worktree.go`, `worktree_gc.go`, `worktree_strategy.go`, `worktree_retention.go`; `internal/cli/worktree_cmd.go`, `worker_cmd.go`; `internal/jobs/delegate_job.go`.
