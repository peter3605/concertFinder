-- Drops what 0034 added. Safe at any time: the release before it neither reads nor
-- writes the columns. Share links stop resolving until the migration is applied
-- again and the start-up fill has run.
BEGIN;
DROP INDEX IF EXISTS concerts_event_key_idx;
ALTER TABLE concerts DROP COLUMN IF EXISTS event_key;
ALTER TABLE concerts DROP COLUMN IF EXISTS tm_lineup;
COMMIT;
