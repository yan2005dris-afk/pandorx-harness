# Auditoría A49.1a: amenazas y permisos del IPC local

Issue: [#83](https://github.com/yan2005dris-afk/pandorx-harness/issues/83) (A49)
Base: `origin/develop`
Dependencias: A24 (#50) contrato de suscripción, A27 (#53) transporte autenticado.

## 1. Alcance y método

Solo lectura sobre el transporte IPC local de eventos de Job: Unix socket en Linux/macOS y named pipe en Windows. No se ejecutaron procesos con otro UID ni se tocaron datos reales. La frontera de confianza es la cuenta del sistema operativo (ADR 0032): este documento describe lo que el harness comprueba y lo que no promete.

## 2. Matriz de identidad y aislamiento

| Aspecto | Qué hace el harness | Evidencia |
|---|---|---|
| Ámbito | Un socket por workspace; el broker solo sirve la base de ese workspace | `job_unix_broker.go`; `serveJobSubscriptionBroker(workspace, dbPath)` |
| Directorio del socket | Debe existir, ser directorio real (no symlink) y tener modo 0700 del UID propio | `job_unix_endpoint.go:57-70`; `TestListenJobUnixEndpointRejectsSymlinkAndUnsafeDirectory` |
| Socket | Se crea con permisos restringidos y se verifica su UID y modo | `job_unix_endpoint.go:145-153`; `TestJobUnixEndpointRestrictsSocketAndAuthenticatesPeer` |
| Identidad del cliente | Linux: `SO_PEERCRED`; macOS: `LOCAL_PEERCRED`; se rechaza si el UID no es el dueño | `job_unix_peer_linux.go:12-40`, `job_unix_peer_darwin.go`; `job_unix_endpoint.go:162-176,227` |
| Socket viejo | Solo se reemplaza si está muerto y pertenece al mismo UID | `job_unix_endpoint.go:96-110`; `TestListenJobUnixEndpointReplacesStaleSocket` |
| Windows | Named pipe con security descriptor limitado al SID del usuario actual | `job_windows_endpoint.go:107-119` |
| Cliente | Solo suscribe; no hay método de escritura sobre Jobs | `job_subscription_broker.go:112-114`; `TestJobUnixBrokerStreamsEventsAndEOFDoesNotMutateJob` |

Conclusión: un cliente de otra cuenta no puede conectarse (permisos del socket y chequeo de credenciales) y uno de otro workspace no alcanza esta base porque el socket es por workspace. La cuenta del SO es la frontera real: un proceso de la misma cuenta puede todo, y el harness no lo presenta como frontera de seguridad.

## 3. Tamaños y disponibilidad

- Límites del broker: conexiones máximas, timeouts de lectura/escritura por frame (`job_subscription_broker.go:28-37`) y rechazo de frames sobredimensionados (`TestJobUnixBrokerRejectsOversizedFrame`).
- Un cliente lento no bloquea a los demás: conexiones acotadas y aislamiento por goroutine (`TestJobUnixBrokerBoundsConnectionsAndIsolatesSlowClient`).
- El broker no muta el Job al desconectarse el cliente (EOF cubierto por la prueba citada).

## 4. Secretos y contenido expuesto

El evento IPC es `project.DelegateJobEvent` (`delegate_group.go:56-76`): cursor, ids, estados, actor, causa, generación de lease, datos de PR y `detail` acotado y saneado. **No** lleva la tarea, la pregunta, la respuesta, la salida del Job ni el handle completo del proveedor; `Detail` es JSON de decisión de scheduling, nunca texto del proveedor (`delegate_group.go:73-75`; sanitización en `delegate_job_events_sqlite.go:85,108`).

## 5. Actor declarado por JSON

El protocolo IPC no acepta un actor: el cliente solo suscribe. Los campos `actor`/`cause_code` del evento los escribe el harness al mutar el Job. No se confía en un actor declarado por el cliente. Fuera del IPC, `native-fallback reconcile` registra `os.Getenv("USER")` como actor de una operación administrativa de CLI; es un dato de auditoría, no una autorización.

## 6. Autorización de mutaciones humanas

Responder un checkpoint o decidir una revisión no viaja por el broker de solo lectura: pasa por los comandos protegidos con `requireParentOrchestrator` (A17), de modo que un rol delegado no puede mutar por esta vía. El broker solo registra la superficie de respuesta (`project.AnswerSurfaceBroker`) cuando corresponde.

## 7. Huecos y límites declarados

- **G1 - Rechazo de otro UID no probado en ejecución:** requiere root o dos cuentas; se sostiene por código y por la prueba existente del camino de credenciales.
- **G2 - Windows solo revisado por código:** no se ejecutó en esta máquina; sus pruebas existen en CI (`job_windows_ipc_test.go`).
- **G3 - Sin cifrado:** es IPC local de la misma máquina; el contenido ya excluye secretos (§4).
- **G4 - Windows en ejecución nativa** aplica igual a la parte de artefactos.

## Parte B (A49.1b): almacén de artefactos

El almacén es inmutable, content-addressed y de un solo dueño por store (`artifact_store.go:18-45`, ADR 0047).

| Aspecto | Qué hace el harness | Evidencia |
|---|---|---|
| Rutas | `<root>/sha256/<2 hex>/<64 hex>`; el hash del ref se valida como 64 hex en minúsculas y el acceso pasa por `os.Root` confinado | `artifact_store.go:204-211`; `artifact_ref.go:81-100` |
| Identidad | El owner se valida al abrir; un ref de otro owner se rechaza en `Resolve` y `Path` | `artifact_store.go:37-45,140-142,171-173` |
| Permisos | Raíz y directorios 0700, objetos 0600, creación exclusiva `O_EXCL` | `artifact_store.go:27,71,215-232,237-250`; `TestArtifactStoreWritesMinimalPermissions` |
| Integridad | Al leer se verifica tamaño y hash; corrupción es `ErrArtifactCorrupt`; un objeto existente nunca se sobreescribe | `artifact_store.go:159-161,183-202`; `TestArtifactStoreResolveReturnsTypedErrors`, `TestArtifactStoreNeverOverwritesAnExistingObject` |
| Symlinks | Rechazados al escribir y al leer (`os.Root` + `Lstat`) | `artifact_store.go:188-190,229-231`; `TestArtifactStoreRejectsSymlinks` |
| Retención | `prune` explícito con cutoff, retención del owner y referencias vivas protegidas; `Force` rompe y reporta | `artifact_prune.go:14-50`; `TestArtifactPruneDryRunThenApplyHonorsCutoff`, `TestArtifactPruneProtectsReferencesAndRetention` |
| Concurrencia | Escritores concurrentes del mismo contenido no se pisan | `TestArtifactStoreConcurrentWritersDoNotClobber` |
| Secretos | El store guarda los bytes del dueño; un reporte nombra owner, media type, tamaño y hash, nunca el contenido (ADR 0013) | `ArtifactRef` (`artifact_ref.go`) |

## A49.3: validación integral

Mapeo criterio -> evidencia existente: rutas (refs validados + `os.Root`), identidad (owner), permisos (0700/0600), integridad y fallos representativos (corrupto, ausente, symlink, ajeno) y retención (prune con referencias vivas). La evidencia ya cubre el criterio, así que no se añade una prueba que la duplique; se declara el límite de no haber ejecutado Windows/macOS en esta máquina.
