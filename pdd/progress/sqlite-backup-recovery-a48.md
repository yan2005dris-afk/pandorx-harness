# Plan: [A48] Migraciones, respaldo y recuperación SQLite

Status: plan
Fecha: 2026-12-20
Issue: [#82](https://github.com/yan2005dris-afk/pandorx-harness/issues/82)
Base: `origin/develop` `f517b70`
Auditoría: `docs/architecture/sqlite-migrations-backup-recovery-a48.md`

## 1. Descripción y alcance

A48 pide documentar versiones, WAL, puntos de backup y restauración, y probar una migración con restauración verificada. La auditoría A48.1 está escrita; esta entrega añade la infraestructura mínima de prueba (A48.1a): una base de versión anterior se migra, el snapshot pre-migración se restaura con `integrity_check` y datos verificados, y un backup corrupto se detecta en vez de usarse.

Alcance:

1. A48.1: auditoría del mecanismo de migración, respaldo (`VACUUM INTO`), estado de la restauración (manual, sin verificación) y procedimiento seguro con WAL.
2. A48.1a: prueba de migración→backup→restore con integridad y datos, más fallo inyectado.

Fuera de alcance: un comando `restore` en producción; retención/poda de backups; A48.2 (validación integral de todas las versiones soportadas), que queda propuesta.

Tamaño estimado: S-M (~200 líneas con pruebas).
Estrategia de entrega: Single PR a develop, máximo 600 líneas contra su base inmediata.

## 2. Dependencias previas

Verificado en `origin/develop` `f517b70`:

| Capacidad | Dónde existe hoy |
|---|---|
| Marcador de versión por scope | `engine.go:799-812`; `workspaceSchemaVersion = 22` |
| Migración idempotente al abrir | `engine.go:231-390` |
| Backup pre-migración | `engine.go:235-252`; `workspace_memory_backup.go:15-29` (`VACUUM INTO`) |
| Pruebas por versión | `engine_test.go:19,75,131,181,232,838,933,974,1284` |
| Checkpoint de WAL al cerrar | `engine.go` `Maintain`/`Close` (ADR 0049 D4) |

Dependencias de issue: A01 (#27) resuelta. A18 (#44) se cita como frontera de eventos.

## 3. Specs numeradas

- **S1 - Versiones documentadas.** Workspace y knowledge con su marcador por scope, la versión esperada y qué hace un consumidor read-only.
- **S2 - WAL documentado.** Copiar solo `.db` con WAL activo pierde transacciones; la copia segura es `VACUUM INTO` o la base cerrada tras checkpoint.
- **S3 - Punto de backup.** El snapshot se toma antes de migrar y vive en `backups/` junto a la base.
- **S4 - Restauración verificada.** El procedimiento verifica `PRAGMA integrity_check` y los datos antes de reemplazar la base; si falla, se conserva la original.
- **S5 - Fallo inyectado.** Un backup truncado no pasa la verificación y nunca se usa en silencio.
- **S6 - Solo recursos temporales.** Bases efímeras en `t.TempDir()`; nunca la base del usuario.

## 4. Contrato de entrada

Issue #82; motor SQLite, migraciones y respaldo citados; pruebas existentes. No se requiere credencial ni servicio externo.

## 5. Contrato de salida

La auditoría `docs/architecture/sqlite-migrations-backup-recovery-a48.md` y `TestWorkspaceMigrationBackupRestoresWithIntegrity` en `internal/shared/platform/sqlite/`. Sin cambios de producción, sin esquema nuevo y sin cerrar #82.

## 6. Seguridad y resiliencia

- **Destructive Testing Plan:** base legacy efímera en `t.TempDir()`; se simula una versión anterior y se migra; se restaura el snapshot sobre una copia; se trunca una copia para probar la detección. Nunca se tocan datos reales ni procesos del usuario. Se verifica que un backup corrupto no se presenta como válido.

## 7. Archivos afectados

- `docs/architecture/sqlite-migrations-backup-recovery-a48.md`
- `internal/shared/platform/sqlite/engine_backup_restore_test.go`
- `pdd/tasks/sqlite-backup-recovery-a48.md`, `pdd/progress/sqlite-backup-recovery-a48.md`
