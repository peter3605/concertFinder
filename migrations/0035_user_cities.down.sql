-- Drops what 0035 added. Safe at any time: the release before it never reads the table.
-- Extra cities are lost, and their snapshots are pruned by the janitor.
BEGIN;
DROP TABLE IF EXISTS user_cities;
COMMIT;
