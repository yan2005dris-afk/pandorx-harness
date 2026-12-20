# Plan: [A49] Seguridad de IPC y artefactos: auditoría y frontera de autorización

Status: plan
Fecha: 2026-12-20
Issue: [#83](https://github.com/yan2005dris-afk/pandorx-harness/issues/83)
Base: `origin/develop`
Auditoría: `docs/architecture/local-ipc-security-a49.md`

## 1. Descripción y alcance

A49 pide auditar amenazas y permisos del IPC local (A49.1a) y probar su frontera básica de autorización (A49.2): un cliente no autorizado no lee ni muta proyecto ajeno y los datos sensibles no aparecen en el evento elegido. Esta entrega cubre ambas; el lado de artefactos (A49.1b) y su validación integral (A49.3) quedan propuestos porque dependen de la auditoría de artefactos de A44.

Alcance:

1. A49.1a: matriz de identidad, aislamiento, tamaños, secretos y actor no confiado.
2. A49.2: prueba de frontera del broker: evento saneado y cliente solo-lectura.

Fuera de alcance: A49.1b/A49.3 (almacén de artefactos), cifrado del IPC (no lo hay y el contenido no lleva secretos), ataques con otra cuenta del SO (requiere root), Windows en ejecución nativa.

Tamaño estimado: S-M (~200 líneas).
Estrategia de entrega: Single PR a develop, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop`: A24 (#50) y A27 (#53) resueltas. El transporte ya comprueba el UID del peer (`job_unix_endpoint.go:162-176,227`), restringe directorio (0700) y socket, y limita conexiones y frames (`job_subscription_broker.go:28-37`). La frontera de confianza es la cuenta del SO (ADR 0032).

## 3. Specs numeradas

- **S1 - Identidad local.** El broker solo atiende al UID dueño del socket; Linux usa `SO_PEERCRED` y macOS `LOCAL_PEERCRED`.
- **S2 - Aislamiento por workspace.** Un socket por workspace y el broker solo sirve la base de ese workspace; no hay acceso cruzado.
- **S3 - Tamaños acotados.** Conexiones, timeouts y frames sobredimensionados tienen límite y prueba.
- **S4 - Sin secretos en el evento.** El evento IPC lleva la lista blanca de campos y nunca tarea, pregunta, respuesta, salida ni handle completo.
- **S5 - Actor no confiado.** El protocolo no acepta actor declarado por JSON; los actores los escribe el harness.
- **S6 - Solo lectura.** El broker no expone métodos de mutación y el EOF del cliente no cambia el Job.
- **S7 - Límites declarados.** Lo que no se probó (otro UID, Windows nativo) se declara, no se presenta como verificado.

## 4. Contrato de entrada

Issue #83; transporte IPC, contrato de suscripción (A24) y la auditoría de autenticación (A27); pruebas existentes del broker y del endpoint. No se requiere credencial ni servicio externo.

## 5. Contrato de salida

La auditoría `docs/architecture/local-ipc-security-a49.md` y `TestJobUnixBrokerStreamsNoPrivateJobContent` en `cmd/pandorx/`. Sin cambios de producción, sin cifrado nuevo y sin cerrar #83.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** broker real sobre socket temporal en `t.TempDir()` y base SQLite efímera; se siembra un Job con tarea y pregunta privadas y se verifica que el stream no las contiene. No se usan Jobs, procesos ni datos del usuario. No se intenta suplantar otro UID.

## 7. Archivos afectados

- `docs/architecture/local-ipc-security-a49.md`
- `cmd/pandorx/job_unix_broker_redaction_test.go`
- `pdd/tasks/ipc-artifact-security-a49.md`, `pdd/progress/ipc-artifact-security-a49.md`
