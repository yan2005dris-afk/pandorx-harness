# Propuesta: transporte IPC local autenticado para A27

Fecha de investigación: 2026-12-14
Estado: propuesta del transporte; el límite de confianza está aprobado en [ADR 0032](../decisions/0032-local-ipc-account-trust-boundary.md).
Alcance: diseño; no implementa un listener, named pipe, daemon, credencial ni cambio de producción.

## Recomendación

Diseñar el broker como un transporte **adicional** al protocolo versionado A24 y al binding STDIO A25. Conservar STDIO para el caso en que un host confiable lanza Pandorx como proceso hijo y mantiene los pipes. Añadir un broker solo cuando Studio u otro cliente necesite conectarse a un runtime que ya está activo, descubrirlo o mantener varias sesiones independientes.

Si ese caso de uso se confirma, la opción candidata es:

- Linux y macOS: socket Unix de flujo, en un directorio de runtime privado del usuario, con permisos de directorio/socket y validación de credenciales del peer mediante adaptadores específicos por SO.
- Windows: named pipe local, con descriptor de seguridad explícito y una DACL limitada a la identidad de usuario/sesión elegida; rechazar clientes remotos y comprobar el token del cliente antes de despachar métodos.
- Mantener A24 independiente del transporte. No cambiar el protocolo de eventos/JSON-RPC ni reemplazar A25 como efecto colateral.

Esta opción proporciona identidad del **principal del sistema operativo** y un punto para autorización por conexión. No identifica automáticamente que el cliente sea “la aplicación Studio” y no separa procesos hostiles que comparten el mismo usuario cuando la política autoriza a ese usuario. Si ese aislamiento es requisito, el diseño todavía debe decidir un mecanismo específico de aplicación; no se debe presentar UID/SID, PID ni un token legible por el mismo usuario como prueba suficiente.

## Hallazgos comprobados

| Plataforma | Primitiva y evidencia del SO | Qué identifica | Límite relevante |
|---|---|---|---|
| Linux | `SO_PEERCRED` en socket Unix conectado devuelve credenciales del proceso peer, incluyendo PID, UID y GID. | Proceso y credenciales al conectar. | PID es un dato del proceso, no identidad criptográfica de una aplicación; UID/GID no distinguen programas del mismo usuario. |
| macOS | `getpeereid()` en un socket Unix devuelve UID/GID efectivos del peer. | Principal efectivo del sistema. | No demuestra qué aplicación es ni separa dos procesos del mismo usuario. |
| Windows | Named pipes aceptan un descriptor de seguridad/DACL; la API ofrece PID del cliente e impersonación del cliente para usar su token. | Acceso según ACL y contexto de seguridad/token del cliente. | Usar el PID por sí solo no autoriza; el descriptor debe ser explícito. Microsoft documenta que el descriptor predeterminado también permite lectura a Everyone y Anonymous. |

Go expone una API común de sockets Unix donde están soportados, pero leer credenciales del peer requiere código específico del SO. Windows named pipes tienen APIs y semántica propias; no debe asumirse que un `net.Listener` portable ofrece por sí solo la autorización requerida.

## Modelo de amenazas propuesto

1. **Uso accidental o cliente de otro usuario:** el broker debe rechazarlo con controles del kernel: permisos del directorio/socket y UID/GID en Unix; DACL/token en Windows. No confiar solo en el nombre del endpoint ni en un campo JSON enviado por el cliente.
2. **Cliente autorizado que intenta cambiar de proyecto:** fijar workspace y DB al crear la sesión del runtime. El cliente no debe poder redirigir una solicitud a otro workspace/DB mediante parámetros o entorno.
3. **Cliente autorizado que intenta una operación no permitida:** separar autenticación de autorización. La suscripción/lectura y `jobs/answer` son capacidades distintas; validar job, estado, cursor y autorización de la operación en cada solicitud.
4. **Proceso hostil bajo la misma cuenta:** por defecto, UID/SID iguales no lo distinguen. Si se considera amenaza, la política de solo “mismo usuario” no satisface el requisito y hay que elegir una autoridad de aplicación o conservar un canal de capacidad heredado que el host entrega directamente. Si se excluye esta amenaza, documentarlo como límite explícito.
5. **Cliente local malicioso o defectuoso:** limitar conexiones, tamaño y ritmo de frames, tiempo para completar frame, memoria/cola de salida, duración de escritura y shutdown. Al exceder límites, cerrar esa conexión de forma predecible y dejar que el cliente reanude desde cursor durable.

## Candidato de arquitectura

```text
Studio / cliente local
        │ conexión IPC local + identidad observada por el SO
        ▼
Adaptador de transporte por SO
  ├─ Unix stream socket + credenciales peer (Linux/macOS)
  └─ named pipe + DACL/token (Windows)
        │ protocolo A24, sin identidad declarada por JSON
        ▼
Broker local opcional
  ├─ fija workspace + DB al arranque
  ├─ autentica la conexión y aplica autorización por método/job
  ├─ límites de conexión/frame/tiempo/backpressure
  └─ casos de uso actuales de eventos/checkpoint/respuesta

CLI / host que crea un proceso hijo ── STDIO A25 (se conserva)
```

El broker no debería ser un daemon obligatorio del sistema. Primera opción a evaluar: proceso por usuario iniciado bajo demanda por Studio/runtime y terminado con su supervisor. Solo adoptar un proceso residente si hay un requisito medible de continuidad entre clientes o recuperación de sesiones. La publicación y el ciclo de vida del endpoint deben ser privados por usuario, no exponerse en TCP.

### Controles de arranque y endpoint

- Crear el endpoint de forma exclusiva; fallar si el nombre ya está ocupado por un objeto no verificado. No borrar a ciegas un socket/pipe preexistente.
- En Linux/macOS, ubicarlo en directorio de runtime privado, comprobar owner/permisos y limitar el socket al usuario elegido. Evitar rutas largas o compartidas inseguras.
- En Windows, usar nombre local `\\.\pipe\...`, DACL explícita y estrecha, impedir acceso remoto, limitar instancias y comprobar fallos de token/impersonación de forma fail-closed.
- Validar versión del protocolo y cerrar ante credenciales no disponibles o incompatibles. Nunca caer silenciosamente a “confiar en el cliente”.
- Fijar workspace canónico y ruta efectiva de SQLite una vez; declarar la política para `PANDORX_DB` fuera del workspace.
- Mantener stdout/stderr de STDIO separados como hoy; el broker no debe escribir datos de protocolo a logs diagnósticos.

## Límites iniciales para el diseño de implementación

Los números definitivos requieren pruebas y deben ser configurables con topes seguros. Para la primera implementación candidata:

- máximo de conexiones simultáneas bajo (por ejemplo, 4) y máximo de una sesión de escritura por job;
- conservar el máximo actual de 1 MiB por frame como techo inicial, sujeto a revisión del contrato A24;
- tamaño acotado de cola de salida y deadline de escritura; si el cliente deja de leer, cerrar conexión sin frenar el worker ni perder el cursor durable;
- timeout para completar un frame y límite de solicitudes por intervalo;
- eventos reanudables desde cursor, sin guardar buffers sin límite ni duplicar el lifecycle del Job;
- política explícita de acceso a `jobs/answer`; conexión autenticada no equivale automáticamente a autorización para contestar toda pregunta del usuario.

Los ejemplos numéricos son hipótesis de diseño, no requisitos aprobados. La implementación debe medirlos y probarlos.

## Identidad de cuenta frente a identidad de aplicación

**Opción 1 — confianza de usuario local (recomendada solo si se acepta):** autorizar cualquier proceso bajo la misma cuenta/sesión conforme al control del SO. Es sencilla y multiplataforma, pero no defiende frente a otra aplicación ejecutada por esa misma cuenta.

**Opción 2 — cliente de aplicación específica:** requerir verificación adicional por plataforma, como identidad de código firmado/entitlements donde exista, o una capacidad de un solo uso entregada mediante un canal heredado seguro por el supervisor. Esto aumenta complejidad, requiere estudiar acceso a memoria/credenciales bajo el mismo usuario, define rotación/revocación y no tiene una implementación uniforme en los tres SO. PID solamente no es suficiente.

No recomiendo implementar la Opción 2 hasta establecer que el modelo de amenaza la exige y definir qué identidad de aplicación se acepta en cada SO. Si el requisito es impedir malware con el mismo usuario, un broker con ACL de usuario no resuelve por sí solo ese requisito.

## Matriz de validación para una futura implementación

| Área | Linux | macOS | Windows |
|---|---|---|---|
| Cliente permitido | UDS + credenciales del peer | UDS + credenciales del peer | named pipe + DACL/token |
| Otro usuario denegado | Probar permisos/credencial distinta en runner aislado | Probar usuario distinto en runner aislado | Probar SID/token no permitido |
| Mismo usuario | Confirmar el límite documentado; no afirmar denegación por UID | Confirmar el límite documentado; no afirmar denegación por UID | Confirmar el límite documentado si comparte SID/logon |
| Endpoint ocupado/suplantado | Crear socket/archivo previo y verificar fail-closed | Crear socket/archivo previo y verificar fail-closed | Crear pipe con nombre ocupado/permisos no esperados |
| Proyecto y autorización | Probar workspace/DB fijados, lectura vs respuesta | Igual | Igual |
| Límites | frame, conexiones, tasa, deadline, cola y lector lento | Igual | Igual |
| Recuperación | cierre/crash y reanudación por cursor | Igual | Igual |

Los tests de comportamiento deben ejecutarse nativamente en Ubuntu, macOS y Windows. Un build cruzado no prueba ACL, credenciales peer, locking, ni semántica de cierre del SO.

## Decisión aprobada y decisiones restantes

**Aprobado por el usuario el 2026-12-14 y registrado en ADR 0032:** Pandorx confía en la frontera de cuenta del sistema operativo, y en la sesión solo cuando la API de la plataforma la identifica de forma fiable. Un proceso autorizado bajo la misma cuenta está dentro de la misma frontera; no se promete distinguir Studio de otras aplicaciones de esa cuenta. El broker debe autenticar al principal del SO y fallar cerrado si no puede hacerlo. UID/SID/PID declarado en JSON no cuenta como autenticación.

También se conserva A25/STDIO para el caso anfitrión→proceso hijo. El broker queda como transporte adicional candidato; este ADR no autoriza implementarlo ni hacerlo obligatorio.

**Queda pendiente antes de implementación:** confirmar una necesidad de producto para que Studio se conecte a un runtime ya activo; decidir el lifecycle/supervisor del broker; concretar endpoint, DACL/permisos, autorización por Job y límites; y preparar un PDD con pruebas nativas para los tres sistemas operativos.

La política aprobada no cubre malware ni procesos hostiles que corran bajo la misma cuenta. Si ese requisito cambia, se necesita sustituir ADR 0032 por un diseño de identidad de aplicación específico por plataforma.

## Plan de entrega posterior

1. Política de confianza aprobada y registrada en ADR 0032.
2. Confirmar que Studio realmente necesita conectarse a un runtime independiente del proceso que lo lanza.
3. Si se confirma, crear tareas de implementación pequeñas por frontera: contrato/broker, adaptadores OS, autorización por Job, límites/backpressure y pruebas nativas. Separar por PR para sostener el máximo de 600 líneas.
4. Mantener el binding STDIO A25 y comparar ambos transports contra los mismos contratos A24.

## Fuentes

- Linux man-pages, `unix(7)`, `SO_PEERCRED`: https://man7.org/linux/man-pages/man7/unix.7.html
- Apple, `getpeereid(3)`: https://developer.apple.com/library/archive/documentation/System/Conceptual/ManPages_iPhoneOS/man3/getpeereid.3.html
- Microsoft, Named Pipe Security and Access Rights: https://learn.microsoft.com/en-us/windows/win32/ipc/named-pipe-security-and-access-rights
- Microsoft, `GetNamedPipeClientProcessId`: https://learn.microsoft.com/en-us/windows/win32/api/winbase/nf-winbase-getnamedpipeclientprocessid
- Microsoft, Impersonating a Named Pipe Client: https://learn.microsoft.com/en-us/windows/win32/ipc/impersonating-a-named-pipe-client
- Go `net` package, Unix domain sockets: https://pkg.go.dev/net#UnixListener
- Microsoft `go-winio` package, named pipe support for Go: https://pkg.go.dev/github.com/Microsoft/go-winio
