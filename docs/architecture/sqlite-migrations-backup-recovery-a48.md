# Auditoría A48.1: migraciones, respaldo y recuperación SQLite

Issue: [#82](https://github.com/yan2005dris-afk/pandorx-harness/issues/82) (A48)
Base: `origin/develop` `f517b70`
Relacionadas: A18 (#44) por eventos, A01 (#27) por el motor, ADR 0049 (tuning y mantenimiento).

## 1. Alcance y método

Solo lectura sobre el motor SQLite, sus migraciones y su respaldo. No se abrió ninguna base del usuario. Se citan archivo:línea y las pruebas existentes; lo no probado se declara.

## 2. Versiones y mecanismo de migración

- **Marcador por scope:** `schema_migrations` guarda una versión por scope (`workspace` y `knowledge`), leída con `db.schemaVersion` (`internal/shared/platform/sqlite/engine.go:799-812`). El binario espera `workspaceSchemaVersion = 22` y `currentSchemaVersion = 1` para knowledge (`engine.go:22-25`); `WorkspaceSchemaVersion()` lo expone para consumidores solo-lectura (`engine.go:27-30`).
- **Aplicación idempotente:** `initSchema` ejecuta DDL `CREATE TABLE IF NOT EXISTS`, migraciones incrementales y migraciones legacy antes del DDL (`engine.go:231-390`). Un consumidor read-only no migra: avisa si la versión es anterior (`engine.go:115-143`).
- **Evidencia:** pruebas por versión en `engine_test.go` (v6, v7, v9, v10, v16), marcador por scope (`TestSchemaMigrationMarkerPerScope`) y rollback con payload corrupto (`TestLegacyKnowledgeMigrationRollsBackOnCorruptPayload`).

## 3. Respaldo

- **Punto de respaldo automático:** si la base workspace existe y su versión es anterior a la esperada, `OpenWithConfig` llama a `backupWorkspaceMemoryDatabase` antes de migrar (`engine.go:235-252`).
- **Mecanismo:** `VACUUM INTO '<ruta>'` a `backups/pandorx-memory-<UTC>.db` junto a la base, con permisos 0700 (`workspace_memory_backup.go:15-29`). `VACUUM INTO` produce un snapshot consistente y transaccional: es seguro con WAL y con otra conexión leyendo.
- **Con WAL no se copia solo `.db`:** la base activa puede tener páginas de datos en `-wal`; copiar únicamente `pandorx.db` pierde transacciones confirmadas. La única copia segura es el snapshot (`VACUUM INTO`) o la base cerrada tras el checkpoint (`Close`, ADR 0049 D4). Se documenta en §5.
- **Retención:** ninguna: cada migración deja un backup y nadie los poda. Es un riesgo de disco (G2).

## 4. Restauración

- **No existe comando de restore** en el harness: ni en `cmd/pandorx` ni en `internal/shared/platform/sqlite` (verificado por búsqueda de `restore`). La restauración es manual.
- **Verificación de integridad al restaurar:** no existe (G1). Ningún camino ejecuta `PRAGMA integrity_check` sobre un backup antes de usarlo.
- **Prueba mínima (A48.1a):** se migra una base de versión anterior, se localiza el backup pre-migración y se restaura sobre una copia verificando `integrity_check` y los datos; un backup corrupto se detecta y no se usa. Ver `TestWorkspaceMigrationBackupRestoresWithIntegrity`.
- **Matriz de versiones (A48.2):** para cada marcador anterior a la versión actual (hoy 1..22; el test es dinámico) se migra, se preservan datos e integridad y el backup restaura. Para el fallo inyectado, si el punto de backup no es escribible la apertura falla sin tocar la base, y al restablecerlo migra bien (`TestWorkspaceVersionMarkerMatrixMigratesAndRestores`, `TestWorkspaceMigrationAbortsWhenTheBackupFails`).
- **Límite real de recuperación:** un fallo a mitad de migración no se revierte automáticamente; el backup pre-migración es la vía de restauración (§5). La matriz fija el marcador sobre el esquema actual: no hay fixtures de esquemas históricos.

## 5. Procedimiento de restauración seguro (documentado)

1. Detener cualquier proceso que use la base (worker, TUI, broker).
2. Conservar la base actual: mover `pandorx.db`, `pandorx.db-wal` y `pandorx.db-shm` a un lado (nunca borrar antes de verificar).
3. Copiar el backup (`backups/pandorx-memory-<fecha>.db`) a `pandorx.db`.
4. Verificar con `PRAGMA integrity_check;` (debe devolver `ok`) y abrir con el binario; si el schema es anterior, migrará y creará su propio backup.
5. Si la verificación falla, devolver los archivos originales; el backup no se usó.

## 6. Requisitos de eventos (A18)

La migración no emite eventos: `delegation_group_events` deriva de transiciones de Job, no de migraciones. Los requisitos de A18 se incorporan aquí solo como frontera: si una migración futura necesita dejar rastro de eventos, debe usar el feed existente, no una tabla nueva. No se decide en esta unidad.

## 7. Hallazgos y huecos

- **G1 - Sin verificación de integridad al restaurar.** Cubierto por A48.1a con procedimiento y prueba.
- **G2 - Backups sin retención ni poda.** Cada migración deja un archivo; documentar y podar es trabajo de operación (posible unidad futura).
- **G3 - Restore manual.** No hay comando; el procedimiento de §5 es la referencia hasta que exista.
- **G4 - Migración con otra conexión activa.** El backup se toma antes de migrar, pero la migración en sí no toma un lock exclusivo del proceso: la apertura múltiple se amortigua con WAL y busy_timeout (ADR 0049). Documentado, no cambiado.

## 8. Unidades propuestas

- **A48.1a (entregada):** procedimiento de restore seguro con WAL (§5) y prueba de migración→backup→restore con `integrity_check` y datos preservados, más detección de backup corrupto.
- **A48.2 (entregada):** matriz de marcadores 1..21 con migración, integridad, datos y restore, más fallo inyectado en el punto de backup (fail-closed) y límites de recuperación documentados.
