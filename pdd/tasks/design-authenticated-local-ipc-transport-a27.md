# Task: Diseñar un transporte local autenticado para A27

Slug: design-authenticated-local-ipc-transport-a27
Status: active
Date: 2026-12-14

## Context

Preparar una propuesta de arquitectura para un broker IPC local autenticado, separado del binding STDIO hijo-anfitrión de A25. Comparar Unix domain sockets en Linux/macOS y named pipes en Windows, definir qué identidad verifican realmente las APIs del sistema operativo y recomendar controles, ciclo de vida, límites y pruebas. El diseño no implementa transporte, daemon, autenticación ni cambios de producción; preserva STDIO como transporte válido para procesos hijos lanzados por un host confiable. La propuesta debe dejar explícito si los procesos de la misma cuenta se consideran confiables y no debe afirmar identidad de aplicación cuando solo se ha verificado UID/SID o PID.

## Specs

S1. Modelo de amenazas y niveles de identidad: Distinguir posesión de pipes heredadas, identidad de usuario/grupo/SID, PID y prueba de identidad de aplicación. Definir escenarios accidental, otro usuario y proceso hostil bajo la misma cuenta; decidir explícitamente cuál cubre Pandorx.
S2. Comparación de transportes por plataforma: Evaluar UDS y credenciales del peer en Linux/macOS frente a named pipes, DACL y token del cliente en Windows. Documentar capacidades, limitaciones, dependencias Go/cgo, ruta/nombre, permisos y compatibilidad desktop.
S3. Diseño del broker y vínculo con el protocolo: Definir cuándo se requiere broker de larga vida, cómo publica endpoint, singleton, descubrimiento, ownership, cleanup, versionado, fijación workspace/DB, permisos por método y convivencia con A24/A25. No reemplazar STDIO sin necesidad comprobada.
S4. Límites, fallos y abuso local: Definir fail-closed, ACL/permisos, bloqueo de clientes remotos, carreras y socket preexistente, concurrencia, límite de conexiones, frames, timeouts, backpressure, apagado, credenciales ausentes y errores de autenticación.
S5. Recomendación y validación futura: Entregar una propuesta con decisión recomendada, alternativas, incertidumbres, matriz de pruebas nativas Linux/macOS/Windows, riesgos y unidades de implementación que respeten el límite de 600 líneas por PR.

## Tasks

- [ ] T1: Verificar el modelo de amenazas y los requisitos de Studio/runtime: Usar el informe A27 y distinguir identidad de usuario de identidad de aplicación.
- [ ] T2: Comparar primitivas nativas y límites Go por sistema operativo: Citar documentación oficial y cubrir Linux, macOS y Windows.
- [ ] T3: Definir arquitectura candidata, lifecycle y controles: Mantener A24 independiente del transporte y preservar STDIO A25 donde corresponda.
- [ ] T4: Redactar propuesta, matriz de pruebas y decisiones pendientes: No cambiar producción, abrir listener ni cerrar issue. La política de confianza puede registrarse como ADR después de la aprobación humana; los detalles de implementación requieren otro PDD.

## Log

- L1: Task scaffolded for slug "design-authenticated-local-ipc-transport-a27": Diseñar un transporte local autenticado para A27.
