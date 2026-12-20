# Task: [A48] Migraciones, respaldo y recuperación SQLite

Slug: sqlite-backup-recovery-a48
Status: progress
Date: 2026-12-20
Issue: [#82](https://github.com/yan2005dris-afk/pandorx-harness/issues/82)
Plan: `pdd/progress/sqlite-backup-recovery-a48.md`

## Context

A48 pide documentar versiones, WAL, puntos de backup y restauración de SQLite y probar una migración con restauración verificada. A48.1 es la auditoría `docs/architecture/sqlite-migrations-backup-recovery-a48.md`; A48.1a es la prueba de migración→backup→restore con `integrity_check`, datos preservados y detección de un backup corrupto.

## Specs

S1. Versiones documentadas por scope y qué hace un consumidor read-only.
S2. WAL documentado: copiar solo `.db` pierde transacciones; la copia segura es `VACUUM INTO` o la base cerrada.
S3. El snapshot se toma antes de migrar y vive en `backups/`.
S4. La restauración verifica integridad y datos antes de reemplazar; si falla se conserva la original.
S5. Un backup truncado no pasa la verificación y nunca se usa en silencio.
S6. Solo recursos temporales en las pruebas.

## Out of scope

- Comando `restore` en producción; retención/poda de backups; A48.2 (validación integral de versiones).

## Tasks

- [x] T1 (A48.1): auditar migraciones, respaldo, restauración y procedimiento seguro con WAL.
- [x] T2 (A48.1a): probar migración→backup→restore con integridad, datos y fallo inyectado.

## Log

- L1 (2026-12-20): task y plan scaffolded para "sqlite-backup-recovery-a48" desde la issue #82.
- L2 (2026-12-20): A48.1 en `docs/architecture/sqlite-migrations-backup-recovery-a48.md` (versiones, WAL, punto de backup, restauración manual sin verificación, procedimiento seguro y huecos G1-G4) y A48.1a en `TestWorkspaceMigrationBackupRestoresWithIntegrity` (v6 migrada, snapshot pre-migración restaurado con integridad y datos, backup truncado detectado). Sin cambios de producción ni DDL.
- L3 (2026-12-20): A48.2 en `TestWorkspaceVersionMarkerMatrixMigratesAndRestores` (cada marcador 1..21 migra, preserva datos e integridad y deja un backup restaurable) y `TestWorkspaceMigrationAbortsWhenTheBackupFails` (sin punto de backup escribible la apertura falla sin tocar la base; al restablecerlo migra bien). Límites documentados: sin fixtures de esquemas históricos y sin rollback automático de una migración a medias (el backup es la recuperación). Sin cambios de producción.
