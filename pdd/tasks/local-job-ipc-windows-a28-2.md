# Task: A28.2 — Named pipes Windows para IPC local de Jobs

Slug: local-job-ipc-windows-a28-2
Status: active
Date: 2026-12-14

## Context

Completar la issue #54 con cliente/broker local Windows y recuperación durable del cursor, reutilizando A24/A25 y A28.1b. La base de trabajo actual es `origin/develop` `fa67849d5a5378457995b85c079b319208002db9`, que incluye los PR #136, #137, #139 y #140. No cerrar #54 hasta completar las pruebas nativas en Linux, macOS y Windows.

## Specs

S1. Núcleo compartido: extraer sesión de cliente y broker sobre streams/interfaces comunes; preservar adaptadores Unix, A25, límites, orden, backpressure y desconexión no mutante.
S2. Cursor Windows: persistir el mismo cursor e identidad mediante archivos protegidos por DACL/owner de la cuenta autorizada; rechazar reparse points, permisos inesperados, corrupción y errores; confirmar solo después de aceptación del consumidor.
S3. Named pipe Windows: DACL explícita, derechos mínimos, rechazo de clientes remotos, error ante pipe preexistente y fallo cerrado ante error de seguridad.
S4. Evidencia: pruebas nativas Windows para ACL/pipe/cliente/cursor/reconexión/cancelación/backpressure/A25. Reutilizar el job `job-stdio` cuya matriz ya contiene `windows-latest`: PR2 incluye `TestJobWindowsCursor.*`; PR3 amplía ese mismo job con pruebas named-pipe, sin duplicar runner.

## Delivery

Cuatro PRs en el split aprobado: PR1a cliente común integrado en #139 y PR1b broker común integrado en #140. La unidad restante PR2 contiene cursor Windows, pruebas y extensión del job `job-stdio`, apunta directamente a `develop` en `fa67849`; PR3 añade named pipe y amplía el mismo job, sin runner duplicado. Objetivo ≤400 y máximo estricto 600 líneas por unidad. El diff previo de tres unidades midió 906 líneas y excedía el máximo; el usuario aprobó este split. El detalle y criterios están en `pdd/progress/local-job-ipc-windows-a28-2.md`.

## Tasks

- [ ] T1: Caracterizar la interfaz y validar go-winio v0.6.4 frente a APIs Win32, incluyendo DACL efectiva, derechos, remote reject y cierre.
- [x] T2a: Extraer el cliente común, conservar el adaptador Unix y probar la sesión cliente (PR1a, integrado en #139).
- [x] T2b: Extraer el broker común, conservar adaptador/endpoint Unix y probar el despacho (PR1b, integrado en #140).
- [ ] T3: Reaplicar store de cursor Windows sobre el develop actual, extender `job-stdio` con `TestJobWindowsCursor.*` y completar las pruebas nativas Windows (PR2).
- [ ] T4: Añadir broker/cliente named pipe al núcleo y pruebas de seguridad (PR3).
- [ ] T5: PR2 amplía el job CI Windows existente; PR3 añade tests named-pipe al mismo `job-stdio` y documenta matriz/garantías.

## Decisions

- La frontera de autorización aprobada es la cuenta del SO; no se promete identidad de ejecutable ni aislamiento de procesos de la misma cuenta.
- No se depende de ACL por defecto ni se degrada si controles no disponibles.
- PRs apilados porque la abstracción, persistencia Windows y transporte tienen validaciones separables.

## Log

- L1: PDD preparado en worktree aislado desde `origin/develop` `5952a48`; sin cambios de producción.
- L2: División aprobada en cuatro PRs. PR1a `9bd3081` contiene solo cliente común/adaptador/prueba y pasó `pandorx pdd pr-size --base origin/develop --head 9bd3081` con 487/600 líneas; PDD y broker se mantienen para PR1b.
- L3: PR1b apilado sobre PR1a incluye broker común/adaptador y ambos PDD; `pandorx pdd pr-size --base 9bd3081 --head HEAD` pasó con 449/600 líneas.
- L4: PR1a y PR1b quedaron integrados por los PR #139/#140; la base actual es `origin/develop` `fa67849d5a5378457995b85c079b319208002db9`. Se verifica que contiene los archivos comunes Unix, CI y los documentos PDD.
- L5: Antes de reaplicar producción, actualizar PDD para que PR2 apunte directamente a este `develop` y extienda `job-stdio` con `TestJobWindowsCursor.*`; PR3 reutilizará el mismo job. La ejecución nativa Windows sigue pendiente de CI.
