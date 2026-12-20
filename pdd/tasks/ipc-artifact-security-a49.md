# Task: [A49] Seguridad de IPC y artefactos: auditoría y frontera de autorización

Slug: ipc-artifact-security-a49
Status: progress
Date: 2026-12-20
Issue: [#83](https://github.com/yan2005dris-afk/pandorx-harness/issues/83)
Plan: `pdd/progress/ipc-artifact-security-a49.md`

## Context

A49 pide auditar amenazas y permisos del IPC local y probar su frontera básica. A49.1a queda en `docs/architecture/local-ipc-security-a49.md` (identidad por UID, aislamiento por workspace, límites, secretos y actor no confiado) y A49.2 en `TestJobUnixBrokerStreamsNoPrivateJobContent`. A49.1b (artefactos) y A49.3 quedan propuestos.

## Specs

S1. El broker solo atiende al UID dueño del socket (`SO_PEERCRED`/`LOCAL_PEERCRED`).
S2. Aislamiento por workspace: un socket por workspace y su base.
S3. Conexiones, timeouts y frames acotados con prueba.
S4. El evento IPC no lleva tarea, pregunta, respuesta, salida ni handle completo.
S5. El protocolo no acepta actor declarado por JSON.
S6. Solo lectura: sin métodos de mutación y EOF no cambia el Job.
S7. Los límites de lo no probado se declaran.

## Out of scope

- A49.1b/A49.3 (almacén de artefactos), cifrado del IPC, suplantación de otra cuenta del SO, Windows en ejecución nativa.

## Tasks

- [x] T1 (A49.1a): matriz de amenazas y permisos del IPC local.
- [x] T2 (A49.2): prueba de frontera (evento saneado, solo lectura).

## Log

- L1 (2026-12-20): task y plan scaffolded para "ipc-artifact-security-a49" desde la issue #83.
- L2 (2026-12-20): A49.1a en `docs/architecture/local-ipc-security-a49.md` y A49.2 en `TestJobUnixBrokerStreamsNoPrivateJobContent` (el broker no filtra tarea ni pregunta privadas; mutación/EOF cubierta por la prueba existente). Sin cambios de producción.
- L3 (2026-12-20): A49.1b documentada en la Parte B de `docs/architecture/local-ipc-security-a49.md` (rutas confinadas con os.Root, owner validado, 0700/0600, integridad por hash, symlinks rechazados, retención con referencias protegidas) y A49.3 mapeada a la evidencia existente: sin prueba nueva que duplique. Límite declarado: Windows/macOS no ejecutados.
