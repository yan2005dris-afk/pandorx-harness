# Task: A28.2 — Named pipes Windows para IPC local de Jobs

Slug: local-job-ipc-windows-a28-2
Status: active
Date: 2026-12-14

## Context

Completar la issue #54 con cliente/broker local Windows y recuperación durable del cursor, reutilizando A24/A25 y A28.1b. El cursor Windows y el endpoint Win32 de PR3a están integrados en PR #144; PR3b implementa el broker y cliente sobre el merge `86128a04763e5522fdd020e274718615ad2e6b97`. No cerrar #54 hasta completar las pruebas nativas en Linux, macOS y Windows.

## Specs

S1. Núcleo compartido: extraer sesión de cliente y broker sobre streams/interfaces comunes; preservar adaptadores Unix, A25, límites, orden, backpressure y desconexión no mutante.
S2. Cursor Windows: persistir el mismo cursor e identidad mediante archivos protegidos por DACL/owner de la cuenta autorizada; rechazar reparse points, permisos inesperados, corrupción y errores; confirmar solo después de aceptación del consumidor.
S3. Named pipe Windows: endpoint de ocho slots con instancia exclusiva, owner y DACL explícitos por cuenta, `PIPE_REJECT_REMOTE_CLIENTS`, y derechos de cliente exactamente `FILE_READ_DATA | FILE_WRITE_DATA | FILE_READ_ATTRIBUTES | SYNCHRONIZE`; denegar `FILE_CREATE_PIPE_INSTANCE`, `FILE_APPEND_DATA` y `GENERIC_WRITE`. Fallar cerrado ante colisión o error de seguridad.
S4. Evidencia: Windows nativo verifica ACL/owner, colisión, acceso adicional denegado, conexión, round-trip, deadline, cierre y recreación. La prueba UNC a loopback no demuestra rechazo desde un host remoto. Añadir los tests PR3a al `job-stdio` existente; las pruebas de broker/cliente, cursor/reconexión/backpressure/cancelación y A25 siguen para PR3b.

## Delivery

PR1a cliente común y PR1b broker común están integrados en #139/#140; PR2 (cursor Windows) y el spike #143 también están en `develop`. PR3a (#144) añadió endpoint/tests al job `job-stdio`; PR3b se apila sobre su merge real y añade broker, cliente, pruebas de integración y documentación. Objetivo ≤400 y máximo estricto 600 líneas por unidad. El usuario aprobó este corte; el detalle y criterios están en `pdd/progress/local-job-ipc-windows-a28-2.md`.

## Tasks

- [ ] T1: Caracterizar la interfaz y validar go-winio v0.6.4 frente a APIs Win32, incluyendo DACL efectiva, derechos, remote reject y cierre.
- [ ] T3: Implementar store de cursor Windows con ACL explícita y pruebas nativas (PR2).
- [x] T4: PR3a entregó endpoint Win32 y pruebas de seguridad en PR #144.
- [ ] T5: PR3b integra broker/cliente Windows, pruebas nativas y documentación; pendiente de CI Windows y revisión manual.

## Decisions

- La frontera de autorización aprobada es la cuenta del SO; no se promete identidad de ejecutable ni aislamiento de procesos de la misma cuenta.
- No se depende de ACL por defecto ni se degrada si controles no disponibles.
- El cliente inspecciona owner y DACL con `GetSecurityInfo` en el handle del pipe; `READ_CONTROL` se pide solo para esa lectura y el ACE de datos conserva exactamente los derechos aprobados. No se usa `GetNamedPipeServerProcessId`, cuya documentación exige un handle `CreateNamedPipe` del servidor, no el handle cliente de `CreateFile`.
- PRs apilados porque la abstracción, persistencia Windows y transporte tienen validaciones separables.
- PR3a es solo endpoint: usar ocho slots con `FILE_FLAG_FIRST_PIPE_INSTANCE`, DACL/owner por cuenta y `PIPE_REJECT_REMOTE_CLIENTS`; el test debe usar Win32 directo y no depender del cliente/broker PR3b.

## Log

- L1: PDD preparado en worktree aislado desde `origin/develop` `5952a48`; sin cambios de producción.
- L2: División aprobada en cuatro PRs. PR1a `9bd3081` contiene solo cliente común/adaptador/prueba y pasó `pandorx pdd pr-size --base origin/develop --head 9bd3081` con 487/600 líneas; PDD y broker se mantienen para PR1b.
- L3: PR1b apilado sobre PR1a incluye broker común/adaptador y ambos PDD; `pandorx pdd pr-size --base 9bd3081 --head HEAD` pasó con 449/600 líneas.
- L4: PR3a aprobado contra `origin/develop` `c782b46`: endpoint Win32 de ocho slots y test directo del endpoint; no integrar cliente/broker, no cerrar #54 ni abrir/marcar PR ready. `job-stdio` se amplía en su lugar. UNC a loopback no prueba acceso desde un host remoto; la ejecución nativa de PR3a queda pendiente de CI Windows.
- L5: Suite focalizada Linux (5.763s), vet Linux/Windows, cross-compile Windows, formato, whitespace y `pandorx pdd doctor` pasaron. Medición manual completa 585/600; Windows nativo sigue `not_run` en host Linux.
- L6: PR3b autorizado en el tablero SQLite y basado en el merge real de PR #144 `86128a04763e5522fdd020e274718615ad2e6b97`. Cliente/broker Windows y tests sintéticos implementados; tests Linux focalizados (5.764s), vet Linux/Windows, cross-compile, formato, whitespace y PDD doctor pasaron. El job `job-stdio` ya selecciona `TestJobWindowsIPC.*`; no hubo cambio de workflow. Worktree: 588/600 líneas (objetivo orientativo 400); `pr-size` no mide cambios sin commit. CI Windows nativo y suite completa siguen pendientes; dejar checkpoint manual, no cerrar #54 ni marcar PR ready.
