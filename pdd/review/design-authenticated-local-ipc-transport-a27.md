# Plan: Diseñar un transporte local autenticado para A27

Status: review

## 1. Descripción y alcance
Preparar una propuesta de arquitectura para un broker IPC local autenticado, separado del binding STDIO hijo-anfitrión de A25. Comparar Unix domain sockets en Linux/macOS y named pipes en Windows, definir qué identidad verifican realmente las APIs del sistema operativo y recomendar controles, ciclo de vida, límites y pruebas. El diseño no implementa transporte, daemon, autenticación ni cambios de producción; preserva STDIO como transporte válido para procesos hijos lanzados por un host confiable. La propuesta debe dejar explícito si los procesos de la misma cuenta se consideran confiables y no debe afirmar identidad de aplicación cuando solo se ha verificado UID/SID o PID.

Tamaño estimado: M (~100-400 líneas).
Estrategia de entrega: Documento de diseño en un worktree separado desde origin/develop. Revisión humana antes de aceptar un ADR o crear tareas de implementación. No abrir PR de producción ni cerrar #53 durante esta fase.

## 2. Dependencias previas
- Auditoría A27: audit-local-job-stdio-security-a27; informe manualmente revisado en el worktree correspondiente
- A24 protocolo versionado (#50) y A25 binding STDIO (#51)

## 3. Specs numeradas
- **S1**: Modelo de amenazas y niveles de identidad — Distinguir posesión de pipes heredadas, identidad de usuario/grupo/SID, PID y prueba de identidad de aplicación. Definir escenarios accidental, otro usuario y proceso hostil bajo la misma cuenta; decidir explícitamente cuál cubre Pandorx.
- **S2**: Comparación de transportes por plataforma — Evaluar UDS y credenciales del peer en Linux/macOS frente a named pipes, DACL y token del cliente en Windows. Documentar capacidades, limitaciones, dependencias Go/cgo, ruta/nombre, permisos y compatibilidad desktop.
- **S3**: Diseño del broker y vínculo con el protocolo — Definir cuándo se requiere broker de larga vida, cómo publica endpoint, singleton, descubrimiento, ownership, cleanup, versionado, fijación workspace/DB, permisos por método y convivencia con A24/A25. No reemplazar STDIO sin necesidad comprobada.
- **S4**: Límites, fallos y abuso local — Definir fail-closed, ACL/permisos, bloqueo de clientes remotos, carreras y socket preexistente, concurrencia, límite de conexiones, frames, timeouts, backpressure, apagado, credenciales ausentes y errores de autenticación.
- **S5**: Recomendación y validación futura — Entregar una propuesta con decisión recomendada, alternativas, incertidumbres, matriz de pruebas nativas Linux/macOS/Windows, riesgos y unidades de implementación que respeten el límite de 600 líneas por PR.

## 4. Contrato de entrada
Entradas: informe A27 de STDIO actual, issue #53, contrato A24, binding A25 y fuentes oficiales de Linux, Apple, Microsoft y Go citadas. Restricción: la documentación de peer credentials prueba identidad de cuenta/proceso según plataforma, no identidad universal de aplicación ni protección automática frente a procesos de la misma cuenta.

## 5. Contrato de salida
Crear docs/architecture/local-ipc-auth-transport-a27-proposal.md y actualizar el PDD vivo con evidencias por S1-S5. Tras la aprobación humana de la política A, registrar el límite de confianza aceptado en docs/decisions/0032-local-ipc-account-trust-boundary.md. No implementar el broker ni modificar código de producción; su lifecycle y controles requieren otro PDD.

## 6. Seguridad y resiliencia
No abrir listener ni named pipe; no guardar secretos; no inspeccionar datos de Jobs reales; no ejecutar tests de producción durante diseño. No registrar tokens/prompts. Tratar PID como dato volátil, no como credencial suficiente. Si la identidad por aplicación exige controles no portables, declararlo en vez de degradar silenciosamente a identidad de usuario.

## 7. Archivos afectados
- `pdd/tasks/design-authenticated-local-ipc-transport-a27.md`
- `pdd/plan/design-authenticated-local-ipc-transport-a27.md`
- `pdd/progress/design-authenticated-local-ipc-transport-a27.md` y `pdd/review/design-authenticated-local-ipc-transport-a27.md` (según ciclo PDD)
- `docs/architecture/local-ipc-auth-transport-a27-proposal.md`
- `docs/decisions/0032-local-ipc-account-trust-boundary.md` (decisión A aprobada por el usuario)

## 8. Verificación y evidencia

| Spec | Estado | Evidencia | Límite |
|---|---|---|---|
| S1 Modelo de amenazas | passed | El informe define confianza en pipes heredadas, principal del SO y aplicación específica; analiza otro usuario, proyecto equivocado y proceso hostil de la misma cuenta. Véase `docs/architecture/local-ipc-auth-transport-a27-proposal.md`, secciones “Modelo de amenazas propuesto” y “Identidad de cuenta frente a identidad de aplicación”. | El usuario aprobó la política A; ADR 0032 acepta la frontera de cuenta; una sesión solo se distingue donde el SO exponga esa identidad. |
| S2 Comparación por plataforma | passed | Linux `SO_PEERCRED`; macOS `getpeereid`; Windows named-pipe DACL, PID y token; Go net y go-winio citados en la tabla y fuentes. | No se compiló ni ejecutó código específico de SO. La implementación deberá probarse nativamente. |
| S3 Broker y protocolo | passed | Se propone broker adicional y opcional, A24 transport-independent y A25 STDIO conservado; se especifican endpoint, fijación workspace/DB y autorización por método. | No hay decisión aceptada de servicio residente ni requisito confirmado de Studio que exija broker. |
| S4 Límites y abuso | passed | El documento especifica controles fail-closed, límites de conexiones/frame/tiempo/backpressure, endpoint preexistente y shutdown; indica números provisionales. | Valores son hipótesis, no medidos ni aprobados; no se abrieron sockets/pipes. |
| S5 Recomendación y validación | passed | Incluye recomendación condicional, matriz Linux/macOS/Windows, y secuencia de entrega en PRs bajo 600 líneas. ADR 0032 registra la política A aprobada. | No se creó issue de implementación ni se autorizó código. |

### Registro de investigación

- `pandorx memory search "A27 local IPC security broker OS peer identity STDIO"` — completado; 5 resultados, incluidos los dos linajes de auditoría A27; no se encontró una decisión durable aprobada sobre broker/identidad.
- Linux man-pages `unix(7)` — `SO_PEERCRED` entrega credenciales peer en sockets Unix conectados: https://man7.org/linux/man-pages/man7/unix.7.html
- Apple `getpeereid(3)` — entrega UID/GID efectivos del peer Unix: https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/getpeereid.3.html
- Microsoft Named Pipe Security — descriptor explícito controla acceso; el descriptor predeterminado incluye lectura a Everyone y Anonymous: https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights
- Microsoft `GetNamedPipeClientProcessId` e impersonación — PID y token son APIs separadas: https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeclientprocessid y https://learn.microsoft.com/en-us/windows/win32/ipc/impersonating-a-named-pipe-client
- Go `net` y Microsoft `go-winio` — interfaces de Unix sockets y transporte named pipe: https://pkg.go.dev/net#UnixListener y https://pkg.go.dev/github.com/Microsoft/go-winio
- `git diff --check` y escaneo AWK de ambos Markdown — passed, exit 0; no trailing whitespace.
- Tests y CI — no ejecutados; esta unidad es diseño y no modifica código.

## 9. Memoria y procedencia

- La investigación se basa en la auditoría A27 del repositorio y en las fuentes oficiales de Linux, Apple, Microsoft y Go enlazadas en el informe.
- La política A fue confirmada por el usuario el 2026-12-14 y quedó registrada en ADR 0032. Memoria de proyecto verificada: `a27-local-ipc-trusts-os-account-boundary` (decision, approved, human_confirmed). El diseño concreto del broker sigue pendiente de PDD y aprobación.
- No se tocaron código, tests, CI, base de Jobs ni configuración global. No se ejecutó reviewer automático y no se abrió PR.
