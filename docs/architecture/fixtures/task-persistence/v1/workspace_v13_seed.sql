-- Post-migration board state for S8: apply AFTER the v12 -> v13 migration.
-- dual-store-item's markdown has no Revision: (0) while the mirror says 5:
-- the clocks are independent (ADR 0033 D3) and the authority rule orders them.

UPDATE tasks SET revision = 5 WHERE slug = 'dual-store-item';
UPDATE tasks SET revision = 1 WHERE slug = 'divergent-status-item';
UPDATE tasks SET revision = 0 WHERE slug = 'sqlite-only-item';
