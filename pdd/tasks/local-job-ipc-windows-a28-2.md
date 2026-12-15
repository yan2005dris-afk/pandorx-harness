# Task: A28.2 — Named pipes Windows para IPC local de Jobs

Slug: local-job-ipc-windows-a28-2
Status: active
Date: 2026-12-14

## Context

Completar la issue #54 con cliente/broker local Windows y recuperación durable del cursor, reutilizando A24/A25 y A28.1b. La base de trabajo es `origin/develop` `5952a48`, que incluye los PR #136 y #137. No cerrar #54 hasta completar las pruebas nativas en Linux, macOS y Windows.

## Specs

S1. Núcleo compartido: extraer sesión de cliente y broker sobre streams/interfaces comunes; preservar adaptadores Unix, A25, límites, orden, backpressure y desconexión no mutante.
S2. Cursor Windows: persistir el mismo cursor e identidad mediante archivos protegidos por DACL/owner de la cuenta autorizada; rechazar reparse points, permisos inesperados, corrupción y errores; confirmar solo después de aceptación del consumidor.
S3. Named pipe Windows: DACL explícita, derechos mínimos, rechazo de clientes remotos, error ante pipe preexistente y fallo cerrado ante error de seguridad.
S4. Evidencia: pruebas nativas Windows para ACL/pipe/cliente/cursor/reconexión/cancelación/backpressure/A25 y job CI Windows dedicado.

## Delivery

Cuatro PRs apilados y medidos contra su base real: PR1a cliente compartido + adaptador/pruebas Unix (`develop`); PR1b broker compartido + adaptador/endpoint/pruebas Unix y ambos documentos PDD (base PR1a); PR2 store de cursor Windows y pruebas nativas (base PR1b); PR3 named pipe, integración, CI y documentación (base PR2). Objetivo ≤400 y máximo estricto 600 líneas por unidad. El diff previo de tres unidades midió 906 líneas y excedía el máximo; el usuario aprobó este split adicional. El detalle y criterios están en `pdd/progress/local-job-ipc-windows-a28-2.md`.

## Tasks

- [ ] T1: Caracterizar la interfaz y validar go-winio v0.6.4 frente a APIs Win32, incluyendo DACL efectiva, derechos, remote reject y cierre.
- [ ] T2a: Extraer el cliente común, conservar el adaptador Unix y probar la sesión cliente (PR1a).
- [ ] T2b: Extraer el broker común, conservar adaptador/endpoint Unix y probar el despacho (PR1b).
- [ ] T3: Implementar store de cursor Windows con ACL explícita y pruebas nativas (PR2).
- [ ] T4: Añadir broker/cliente named pipe al núcleo y pruebas de seguridad (PR3).
- [ ] T5: Añadir CI Windows y documentar matriz/garantías (PR3).

## Decisions

- La frontera de autorización aprobada es la cuenta del SO; no se promete identidad de ejecutable ni aislamiento de procesos de la misma cuenta.
- No se depende de ACL por defecto ni se degrada si controles no disponibles.
- PRs apilados porque la abstracción, persistencia Windows y transporte tienen validaciones separables.

## Log

- L1: PDD preparado en worktree aislado desde `origin/develop` `5952a48`; sin cambios de producción.
- L2: División aprobada en cuatro PRs. PR1a `9bd3081` contiene solo cliente común/adaptador/prueba y pasó `pandorx pdd pr-size --base origin/develop --head 9bd3081` con 487/600 líneas; PDD y broker se mantienen para PR1b.
- L3: PR1b apilado sobre PR1a incluye broker común/adaptador y ambos PDD; `pandorx pdd pr-size --base 9bd3081 --head HEAD` pasó con 449/600 líneas.
