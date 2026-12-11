# Plan: Caracterizar status watch y espera de grupos (A04)

Status: review

## 1. Descripción y alcance
Caracterizar status watch y espera de grupos (A04)

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Un PR a develop, estimado por debajo del límite de 600 líneas; cambios solo de pruebas y seams mínimos de inyección para observar los fallos de fsnotify, sin alterar contratos ni comportamiento.

## 2. Dependencias previas
- Issue #30 A04; A01 (#27) y A03 (#29) completadas

## 3. Specs numeradas
- **S1**: Caracterizar checkpoints, desconexión y heartbeat en status --watch — Añadir pruebas que documenten que status --watch emite solo cambios, termina limpiamente ante needs_input y awaiting_review_approval, respeta cancelación/desconexión e informa pérdida de heartbeat; cubrir el recheck periódico sin escrituras.
- **S2**: Caracterizar cursor y terminación de job wait --group — Añadir pruebas aisladas con DB temporal que verifiquen cursor/eventos, retorno al requerir atención, finalización del grupo y cancelación, preservando el contrato actual.
- **S3**: Caracterizar disponibilidad y fallo de fsnotify por comando — Probar la conducta actual ante fallo de creación/registro de watcher: status --watch conserva el polling periódico; job wait --group devuelve el error actual. Mantener ambos comportamientos y documentar la diferencia sin unificarlos.
- **S4**: Registrar evidencia verificable de A04 — Actualizar el documento PDD con comandos, resultados, rutas y limitaciones comprobadas para la implementación y revisión.

## 4. Contrato de entrada
Comportamiento existente de `pandorx status <job_id|lineage_id> --watch` y `pandorx job wait --group <group_id> --until needs-attention` en develop; pruebas con contexto, SQLite y filesystem temporales.

## 5. Contrato de salida
Pruebas de caracterización reproducibles y evidencia PDD que describe los contratos existentes, sin cambios funcionales en CLI, eventos, cursor ni política de espera.

## 6. Seguridad y resiliencia
Las pruebas usan exclusivamente t.TempDir, SQLite temporal y contextos cancelables. No leen ni escriben la base real de Pandorx ni datos de usuario. Mantener separados los contratos de status-watch y group-wait.
- Destructive Testing Plan:
  Toda prueba destructiva o de fallos de watcher usa filesystem efímero y bases SQLite creadas en t.TempDir; no se requiere rollback de datos reales.

## 7. Archivos afectados
- `cmd/pandorx/status_watch_test.go`
- `cmd/pandorx/status_cmd.go`
- `cmd/pandorx/job_group_wait_test.go`
- `cmd/pandorx/job_group_wait.go`
- `pdd/progress/characterize-status-watch-a04.md`

## 8. Evidencia verificable
- Specs: S1, S2; Required: sí; State: passed; Check: `go test ./cmd/pandorx -run 'TestWatchTaskStatus|TestJobWaitGroup|TestWaitForGroup' -count=1`; exit code: 0; output: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 0.220s`; link: no disponible (salida local no persistida).
- Specs: S1, S2, S3; Required: sí; State: failed; Check: `go test -race ./cmd/pandorx -run 'TestWatchTaskStatus|TestStatusWatchFallsBack|TestJobWaitGroup|TestWaitForGroup' -count=3`; exit code: 1; output: `TestJobWaitGroupWakesOnStateEventAndReturnsCursorAndMetrics` observó `WaitNotifications:0`; se corrigió la prueba para no exigir una notificación cuando la primera lectura ya refleja el estado y se añadió una prueba sincronizada que verifica el wake de atención; link: no disponible.
- Specs: S1, S2, S3; Required: sí; State: passed; Check: `env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run 'TestWatchTaskStatus|TestStatusWatchFallsBack|TestJobWaitGroup|TestWaitForGroup' -count=3`; exit code: 0; output: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.464s`; link: no disponible.
- Specs: S1, S2, S3; Required: sí; State: passed; Check: `gofmt -d cmd/pandorx/status_cmd.go cmd/pandorx/status_watch_test.go cmd/pandorx/job_group_wait.go cmd/pandorx/job_group_wait_test.go`; exit code: 0; output: vacío (sin diferencias); link: no disponible.
- Specs: S4; Required: sí; State: passed; Check: `git diff --check develop`; exit code: 0; output: vacío (sin errores de whitespace); link: no disponible.
- Specs: S4; Required: sí; State: passed; Check: `git diff --numstat develop | awk '{added += $1; removed += $2} END {printf "added=%d removed=%d total=%d\n", added, removed, added + removed}'`; exit code: 0; output inicial: `added=364 removed=44 total=408`; tras prueba sincronizada y revisión: `added=429 removed=57 total=486`; límite: 600 líneas; link: no disponible.
- Specs: S1–S4; Required: no; State: failed; Check: `go test ./cmd/pandorx`; exit code: 1; output: fallaron tests de comandos por `PANDORX_DELEGATED_ROLE=implementer` heredado en el entorno; la guarda rechaza los comandos de delegación de pruebas; link: no disponible.
- Specs: S1–S4; Required: no; State: inconclusive; Check: `env -u PANDORX_DELEGATED_ROLE go test ./cmd/pandorx`; resultado: el proceso excedió el timeout externo de 600s y fue terminado sin salida ni código de salida verificable; link: no disponible.
- Specs: S1–S4; Required: no; State: not_run; Check: CI; resultado: no se inició un job CI porque no se publicó PR, conforme al alcance; link: no disponible.
- Limitaciones: la evidencia funcional usa SQLite y filesystem temporales; no valida proveedores reales ni CI. La suite completa del paquete permanece sin resultado verificable por el timeout indicado; las pruebas dirigidas requeridas pasan bajo `-race -count=3`.
- Corrección manual tras revisión: la prueba de finalización ahora sincroniza la lectura inicial del grupo, completa el job después de iniciar la espera, exige una notificación de filesystem y valida el cursor y el último evento `done`. El test CLI separado cubre un grupo ya completado. Primer intento dirigido falló porque la secuencia incluye también el evento `running` del claim; se ajustó la aserción al último evento. Reejecución: `env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run 'TestJobWaitGroup|TestWaitForGroup' -count=3`; exit code: 0; output: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.691s`.
- Verificación final conjunta después de la corrección: `env -u PANDORX_DELEGATED_ROLE go test -race ./cmd/pandorx -run 'TestWatchTaskStatus|TestStatusWatchFallsBack|TestJobWaitGroup|TestWaitForGroup' -count=3`; exit code: 0; output: `ok github.com/yan2005dris-afk/pandorx/cmd/pandorx 3.990s`.
- Revisión automática: no hay veredicto; el reviewer OpenCode falló con HTTP 429 por límite de uso gratuito. La corrección automática no modificó código/pruebas; el usuario autorizó completar la prueba directamente en el Orquestador.

## 9. Revisión
- Revisión manual del Orquestador completada sobre el diff contra `develop`: contratos de `status --watch` y `job wait --group` siguen separados; la nueva sincronización demuestra el wake de finalización sin espera fija; archivos inspeccionados: `cmd/pandorx/status_cmd.go`, `cmd/pandorx/status_watch_test.go`, `cmd/pandorx/job_group_wait.go`, `cmd/pandorx/job_group_wait_test.go`.
- Hallazgo de determinismo corregido antes de cerrar revisión: el test de finalización ahora acepta los eventos `running` y `done` y verifica el último evento, cursor y notificación; la ejecución conjunta final bajo `-race -count=3` pasó.
- Estado de revisión: sin hallazgos manuales abiertos. Revisión automática pendiente de proveedor por HTTP 429; no se atribuye aprobación a esa lente.
