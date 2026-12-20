# Plan: [U06] Cliente IPC y reconexión para Studio

Status: progress
Fecha: 2026-12-20
Issue: [#62](https://github.com/yan2005dris-afk/pandorx-harness/issues/62)
Base: `origin/develop`
Contratos: [`studio-contracts-a46.md`](../architecture/studio-contracts-a46.md); [`job-subscription-local-ipc-v1.md`](../architecture/job-subscription-local-ipc-v1.md)

## 1. Descripción y alcance

Studio consume el contrato real de suscripción de eventos por IPC: reanuda por cursor, marca datos obsoletos y nunca abre SQLite. Además expone desde la UI las mutaciones de checkpoint y revisión con los contratos A46. El cliente de suscripción vive hoy en `cmd/pandorx` (no importable), así que la primera unidad lo extrae a un paquete interno.

Alcance:

1. WU0: promover el PoC a `studio/` en este repo (movimiento puro).
2. WU1: extraer el cliente de suscripción y su cursor store a `internal/project/adapters/ipc` sin cambiar comportamiento.
3. WU2: servicio Go de Studio que expone la suscripción real (start/stop, cursor, stale).
4. WU3: mutaciones de checkpoint y revisión desde Studio con command id y errores A46.
5. WU4: frontend real (sustituir mocks) y pruebas.

Fuera de alcance: terminal PTY (U08a), artefactos/diff (U08b), ejecutar `wails3 dev` (requiere GTK4/WebKitGTK 6.0, ausentes en esta máquina), decidir un repo separado de Studio.

Tamaño estimado: L (~1,400-1,800 líneas con pruebas).
Estrategia de entrega: Stacked PRs por Work Unit (WU0..WU4), cada PR <=600 líneas contra su base inmediata.

## 2. Dependencias previas

| Capacidad | Dónde existe hoy |
|---|---|
| Contrato de suscripción | `docs/architecture/job-subscription-local-ipc-v1.md`; `project.DelegateJobEvent` |
| Cliente de suscripción | `cmd/pandorx/job_subscription_client.go`, `job_stdio.go`, `job_unix_client.go` |
| Cursor persistido | `cmd/pandorx/job_cursor_store*.go` |
| Contratos de Studio (A46) | `docs/architecture/studio-contracts-a46.md`; fixtures en `docs/architecture/fixtures/studio-contracts/` |
| UI del PoC (U03/U05) | `experiments/studio-wails-poc/frontend/src/{events,tasks}` con puertos, mocks y paneles |
| Marco de escritorio | Wails v3 (ADR 0003); módulo `experiments/studio-wails-poc` |

Dependencias de issue: A25 (#51), A26 (#52), A27 (#53), A28 (#54) y U05 (#61) resueltas en su alcance.

Límite del entorno: en esta máquina `wails3 dev/package` falla por `pkg-config` sin GTK4/WebKitGTK 6.0. Se validará el build del frontend y las pruebas Go; la ejecución nativa queda para una máquina o CI con esas dependencias y se declara.

## 3. Specs numeradas

- **S1 - Protocolo en paquete interno.** El cliente de suscripción y los tipos de mensaje viven en `internal/project/adapters/ipc`; `cmd/pandorx` los importa y su comportamiento y pruebas no cambian.
- **S2 - Cursor durable.** El cursor confirmado se persiste y una reconexión reanuda desde él, sin reentregar eventos ya confirmados ni saltarse páginas.
- **S3 - Datos obsoletos marcados.** Si se pierde la continuidad (cursor no disponible, broker reiniciado, gap), la UI marca los datos como obsoletos hasta resuscribirse; nunca presenta datos viejos como frescos.
- **S4 - Sin SQLite.** Studio habla por IPC; el backend Go no abre la base del workspace para leer eventos.
- **S5 - Mutaciones gobernadas.** Responder un checkpoint y decidir una revisión usan los casos de uso existentes y sus guardas (orquestador raíz); el frontend no declara rol ni actor.
- **S6 - Contratos A46.** Las peticiones y respuestas de mutación siguen `checkpoint_answer/v1` y `review_decision/v1`: command id, versión esperada, errores cerrados y `accepted` distinto de `transition.confirmed`.
- **S7 - UI con puerto y adaptadores.** La UI depende de los puertos existentes; el adaptador real (Wails) reemplaza al mock y el mock se conserva para pruebas.
- **S8 - Pruebas y límites.** Pruebas frontend con el mock y de Go contra socket temporal; se registra lo que no se pudo ejecutar.

## 4. Contrato de entrada

Issue #62; contrato de suscripción A24; contratos A46; código del cliente en `cmd/pandorx`; PoC del frontend. No se requiere proveedor real ni la base del usuario.

## 5. Contrato de salida

El PoC promovido a `studio/`, el cliente de suscripción importable, el backend Go de Studio con servicios de suscripción y mutación, el frontend usando el adaptador real y sus pruebas. Sin cambios de esquema y sin cerrar #62.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** socket Unix temporal y base SQLite efímera en `t.TempDir()` para el broker de prueba; jamás se tocan la base, Jobs o procesos reales. Se prueba: reconexión desde cursor, gap marcado obsoleto, cliente sin rol mutando por IPC directo (debe rechazarse), command id repetido y versión obsoleta en las mutaciones.
- El handle del proveedor nunca se imprime completo; Studio no abre la base.

## 7. Archivos afectados

- `studio/` (promoción del PoC: `main.go`, `go.mod`, `frontend/`, `Taskfile.yml`, `build/`)
- `internal/project/adapters/ipc/` (cliente de suscripción y cursor)
- `cmd/pandorx/` (wiring: importa el paquete extraído)
- `studio/backend/` o servicios en `studio/main.go` (suscripción y mutaciones)
- `studio/frontend/src/{events,tasks}/` (adaptadores reales y pruebas)
- `pdd/tasks/studio-ipc-client-u06.md`, `pdd/progress/studio-ipc-client-u06.md`

## 8. Unidades propuestas

### WU0 - Promover el PoC a `studio/` (S1)
- **Alcance:** `git mv experiments/studio-wails-poc studio` y el module path a `.../studio`. Movimiento puro: sin cambios de contenido.
- **Pruebas:** el frontend compila igual (`pnpm run build` en la máquina con Node) y el diff de contenido es cero.
- **Estimación:** 0-20 líneas contadas (renames); si `pr-size` cuenta el movimiento, se documenta la excepción.

### WU1 - Extraer el cliente de suscripción (S1, S2)
- **Alcance:** mover `job_subscription_client.go` y el cursor store a `internal/project/adapters/ipc`; `cmd/pandorx` los importa. Sin cambio de protocolo.
- **Pruebas:** las pruebas del cliente y cursor se mueven con el código y siguen pasando.
- **Estimación:** 400-550 líneas (movimiento contado por git).

### WU2 - Servicio de suscripción de Studio (S2, S3, S4, S8)
- **Alcance:** servicio Go del backend Wails: `Start(jobID, afterCursor)`, `Stop`, estado `connected|stale|closed`; cursor persistido en disco del usuario; sin abrir SQLite.
- **Pruebas:** contra socket temporal; reanudación; gap → stale; broker caído → reconexión con backoff acotado.
- **Estimación:** 350-450 líneas.

### WU3 - Mutaciones desde Studio (S5, S6, S8)
- **Alcance:** servicios `AnswerCheckpoint` y `DecideReview` sobre los casos de uso existentes; command id acuñado en el backend; errores A46 proyectados; guarda de orquestador raíz.
- **Pruebas:** rol delegado rechazado; comando repetido idempotente; versión obsoleta; aceptación vs confirmación.
- **Estimación:** 350-450 líneas.

### WU4 - Frontend real y pruebas (S7, S8)
- **Alcance:** adaptador Wails para `event-console-reader` y `task-repository`; estados de conexión y stale en los paneles; mocks conservados para tests.
- **Pruebas:** tests del frontend con mock; build de producción; límite documentado de no haber ejecutado la ventana Wails.
- **Estimación:** 300-450 líneas.

## 9. Orden, dependencias y entrega

WU0 -> WU1 -> WU2 -> WU3 -> WU4 en Stacked PRs; WU3 y WU4 pueden ir en paralelo tras WU2 si no comparten archivos. Cada PR se mide con `pdd pr-size` contra su base inmediata y no supera 600 líneas.

## 10. Riesgos

- **R1 - Mover código rompe el CLI.** WU1 es un movimiento con pruebas: el comportamiento no cambia y la suite de `cmd/pandorx` lo prueba.
- **R2 - Wails no ejecutable aquí.** Se valida build del frontend y Go; la ventana queda pendiente y declarada.
- **R3 - Doble fuente de eventos.** Studio no lee SQLite; el único camino es el IPC (S4).
- **R4 - Mutaciones desde un rol delegado.** La guarda se mantiene en el caso de uso, no en la UI.
- **R5 - Promoción del PoC.** Un movimiento puro se detecta como rename; si el conteo excede, se hace en un PR propio con la excepción documentada.

## 11. Decisiones propuestas para aprobación humana

- **D1:** Studio vive en `studio/` de este repo (que más adelante puede pasar a ser `pandorx-studio`).
- **D2:** U06 incluye lectura y mutaciones (checkpoint/review).
- **D3:** U07 será el flujo mínimo end-to-end; U08 se divide en artefactos (primero) y terminal (después).
- **D4:** No cerrar #62 ni issues relacionados automáticamente.

## 12. Estado final y verificación

| Check | Requerido | Comando | Estado |
|---|---|---:|---|
| Validación del plan | Sí | `go run ./cmd/pandorx pdd validate plan pdd/progress/studio-ipc-client-u06.md` | pending |
| Frontend | Sí | `cd studio/frontend && pnpm run build` | pending |
| Go de Studio | Sí | `cd studio && go build ./...` | pending (requiere GTK en esta máquina) |
| Cliente extraído | Sí | `go test ./internal/project/adapters/ipc/ ./cmd/pandorx/` | pending |
| Tamaño por PR | Sí | `pandorx pdd pr-size --base <base> --head HEAD` | pending |

## 13. Mapa criterio de aceptación de la issue -> prueba

| Criterio | Prueba / evidencia | WU |
|---|---|---|
| Consume contrato real y reanuda por cursor | `TestSubscriptionResumesFromCursor` contra socket temporal | WU1, WU2 |
| Marca datos obsoletos | `TestGapMarksEventsStale` | WU2 |
| No accede directamente a SQLite | Revisión de imports del backend y prueba sin abrir la base | WU2 |
| Pruebas, resultados y limitaciones | Sección de evidencia del PR; límite de Wails no ejecutado | WU4 |
| Preserva contratos y datos reales | Recursos temporales; suite existente de `cmd/pandorx` | WU1 |
